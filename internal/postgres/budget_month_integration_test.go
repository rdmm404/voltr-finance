package postgres_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	appbudgets "rdmm404/voltr-finance/internal/app/budgets"
	"rdmm404/voltr-finance/internal/app/patch"
	apptransactions "rdmm404/voltr-finance/internal/app/transactions"
	postgresbudgets "rdmm404/voltr-finance/internal/postgres/budgets"
	postgrestransactions "rdmm404/voltr-finance/internal/postgres/transactions"
)

// A report counts a transaction in the month given by hand, else that of the
// bill it paid, whether a person linked it or its name did, else its date's.
func TestReportsCountTheBudgetMonth(t *testing.T) {
	if os.Getenv("VOLTR_INTEGRATION_TEST") == "" {
		t.Skip("set VOLTR_INTEGRATION_TEST=1 to run against PostgreSQL")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, sql, args...)
		ok(err)
	}
	// Removed in reverse order once the test is done.
	create := func(table, sql string, args ...any) int64 {
		t.Helper()
		var id int64
		ok(pool.QueryRow(ctx, sql, args...).Scan(&id))
		t.Cleanup(func() {
			if _, err := pool.Exec(context.Background(), `DELETE FROM `+table+` WHERE id=$1`, id); err != nil {
				t.Errorf("clean %s: %v", table, err)
			}
		})
		return id
	}
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	user := create("users", `INSERT INTO users(name) VALUES($1) RETURNING id`, "Months "+suffix)
	partner := create("users", `INSERT INTO users(name) VALUES($1) RETURNING id`, "Partner "+suffix)
	household := create("household", `INSERT INTO household(name,guild_id) VALUES($1,$1) RETURNING id`, "months-"+suffix)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM household_user WHERE household_id=$1`, household)
	})
	exec(`INSERT INTO household_user(household_id,user_id) VALUES($1,$2),($1,$3)`, household, user, partner)
	category := func(name string) int64 {
		return create("category", `INSERT INTO category(code,name) VALUES($1,$1) RETURNING id`, name+"-"+suffix)
	}
	rent, food, loose := category("rent"), category("food"), category("loose")

	budgets := map[string]int64{}
	month := func(name string, household, owner *int64) {
		start, err := time.Parse("2006-01", name[:7])
		ok(err)
		budgets[name] = create("budget", `INSERT INTO budget(household_id,user_id,period_start,period_end) VALUES($1,$2,$3,$4) RETURNING id`, household, owner, start, start.AddDate(0, 1, -1))
		for line, category := range map[string]int64{"Rent": rent, "Food": food} {
			exec(`WITH l AS (INSERT INTO budget_line(budget_id,name,allocation_amount,sort_order) VALUES($1,$2,3000,$3) RETURNING id)
				INSERT INTO budget_line_category(budget_id,budget_line_id,category_id) SELECT $1,id,$3 FROM l`, budgets[name], line, category)
		}
	}
	month("2026-12", &household, nil)
	month("2027-02", &household, nil)
	month("2026-12 mine", nil, &user)
	month("2027-01 mine", nil, &user)

	service := apptransactions.NewService(postgrestransactions.NewRepository(pool), identityResolver{id: user}, categoryResolver{}, noAccounts{})
	spend := func(amount float64, on string, household *int64, category int64, description string) int64 {
		at, err := time.Parse(time.RFC3339, on+"T18:00:00Z")
		ok(err)
		return create("transaction", `INSERT INTO transaction(amount,author_id,household_id,category_id,transaction_date,description,transaction_id)
			VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING id`, amount, partner, household, category, at, description, description+on+suffix)
	}
	setMonth := func(id int64, value patch.Field[string]) apptransactions.Transaction {
		t.Helper()
		item, err := service.Update(ctx, apptransactions.UpdateInput{ID: id, BudgetMonth: value})
		ok(err)
		return item
	}

	// The rent of the last day is for the next month. The partner pays it; the
	// bill is the user's.
	bill := create("planned_cost", `INSERT INTO planned_cost(user_id,name,kind,first_due_on,every_count,every_unit,category_id,household_id,budget_month_offset)
		VALUES($1,'Rent','bill','2026-11-30',1,'month',$2,$3,1) RETURNING id`, user, rent, household)
	exec(`INSERT INTO planned_cost_price(planned_cost_id,starts_on,amount) VALUES($1,'2026-11-30',2000)`, bill)
	november := spend(2001, "2026-11-30", &household, rent, "Rent") // found by its name
	december := spend(2002, "2026-12-30", &household, rent, "e-transfer")
	exec(`INSERT INTO planned_cost_occurrence(planned_cost_id,due_on,status) VALUES($1,'2026-12-30','expected')`, bill)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM planned_cost_payment WHERE transaction_id=$1`, december)
	})
	exec(`INSERT INTO planned_cost_payment(transaction_id,planned_cost_id,due_on) VALUES($1,$2,'2026-12-30')`, december, bill)

	groceries := spend(100, "2026-12-10", &household, food, "groceries")
	stockUp := spend(40, "2026-12-26", &household, food, "stock up")
	extra := spend(7, "2026-12-27", &household, loose, "no line")
	mine := spend(5, "2026-12-28", nil, food, "snack")
	exec(`UPDATE transaction SET author_id=$2 WHERE id=$1`, mine, user)

	january := patch.Set("2027-01")
	before := setMonth(stockUp, january)
	if before.BudgetMonth != "2027-01-01" || before.TransactionDate.UTC().Format(time.DateOnly) != "2026-12-26" {
		t.Fatalf("%+v", before)
	}
	setMonth(extra, january)
	setMonth(mine, january)
	month("2027-01", &household, nil) // made after they were bought

	repository := postgresbudgets.NewRepository(pool)
	reports := func(want map[string]string) {
		t.Helper()
		for name, id := range budgets {
			report, err := repository.LoadReportSnapshot(ctx, id)
			ok(err)
			got := map[string]string{}
			for _, line := range report.Lines {
				got[line.Name] = line.ActualAmount
			}
			billActual := "none"
			for _, b := range report.Bills {
				if b.Name == "Rent" {
					billActual = b.ActualAmount
				}
			}
			if text := fmt.Sprintf("rentLine %s rentBill %s food %s, %d outside", got["Rent"], billActual, got["Food"], len(report.UnmappedTransactions)); text != want[name] {
				t.Errorf("%s: %s, want %s", name, text, want[name])
			}
			// The page shows the same transactions under each line and bill.
			owner := appbudgets.Owner{HouseholdID: &household}
			if report.Budget.Owner.UserID != nil {
				owner = appbudgets.Owner{UserID: &user}
			}
			detailed, err := repository.LoadDetailedMonthlySnapshot(ctx, owner, report.Budget.PeriodStart, report.Budget.PeriodEnd)
			ok(err)
			count := len(detailed.UnmappedTransactions)
			for _, line := range detailed.Lines {
				if line.ActualAmount != got[line.Name] {
					t.Errorf("%s: the page has %s at %s", name, line.Name, line.ActualAmount)
				}
				count += len(line.Transactions)
			}
			billCount := 0
			for _, b := range detailed.Bills {
				billCount += len(b.Transactions)
			}
			if total := map[string]int{"2026-12": 1, "2027-01": 2, "2027-01 mine": 1}[name]; count != total {
				t.Errorf("%s: the page lists %d manual transactions, want %d", name, count, total)
			}
			if total := map[string]int{"2026-12": 1, "2027-01": 1}[name]; billCount != total {
				t.Errorf("%s: the page lists %d bill transactions, want %d", name, billCount, total)
			}
		}
	}
	// Recurring bill payments (november, december) count against the Rent bill in
	// its budget month (respecting budget_month_offset=1) and NEVER eat manual
	// budget lines (even though a manual Rent line shares the rent category).
	reports(map[string]string{
		"2026-12":      "rentLine 0 rentBill 2001.00 food 100.00, 0 outside",
		"2027-01":      "rentLine 0 rentBill 2002.00 food 40.00, 1 outside",
		"2027-02":      "rentLine 0 rentBill 0.00 food 0, 0 outside",
		"2026-12 mine": "rentLine 0 rentBill none food 0, 0 outside",
		"2027-01 mine": "rentLine 0 rentBill none food 5.00, 0 outside",
	})

	// Manual budget_month overrides move manual transactions between months,
	// while recurring bill payments stay excluded from manual budget lines.
	setMonth(groceries, january)
	actual := func(budget, line, want string) {
		t.Helper()
		report, err := repository.LoadReportSnapshot(ctx, budgets[budget])
		ok(err)
		for _, l := range report.Lines {
			if l.Name == line && l.ActualAmount != want {
				t.Errorf("%s %s = %s, want %s", budget, line, l.ActualAmount, want)
			}
		}
	}
	actual("2026-12", "Rent", "0")
	actual("2027-01", "Rent", "0")
	actual("2027-01", "Food", "140.00")
	if item := setMonth(stockUp, patch.Clear[string]()); item.BudgetMonth != "" {
		t.Fatalf("%+v", item)
	}
	actual("2026-12", "Food", "40.00")
	if _, err := pool.Exec(ctx, `UPDATE transaction SET budget_month='2027-01-02' WHERE id=$1`, november); err == nil {
		t.Fatal("a day that starts no month was stored")
	}
}
