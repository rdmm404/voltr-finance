package postgres_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	appcash "rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/patch"
	"rdmm404/voltr-finance/internal/database/sqlc"
	postgrescash "rdmm404/voltr-finance/internal/postgres/cash"
)

// Everything happens in one transaction that is rolled back.
func TestCashAdapterEndToEnd(t *testing.T) {
	if os.Getenv("VOLTR_INTEGRATION_TEST") == "" {
		t.Skip("set VOLTR_INTEGRATION_TEST=1 to run against PostgreSQL")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	insert := func(sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := tx.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	rejects := func(what, sql string, args ...any) {
		t.Helper()
		nested, err := tx.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer nested.Rollback(ctx) //nolint:errcheck
		if _, err := nested.Exec(ctx, sql, args...); err == nil {
			t.Fatalf("%s was accepted", what)
		}
	}
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	kind := func(err error, want apperrors.Kind) {
		t.Helper()
		if !apperrors.IsKind(err, want) {
			t.Fatalf("error=%v, want %s", err, want)
		}
	}
	at := func(value string) time.Time {
		t.Helper()
		parsed, err := time.Parse(time.RFC3339, value)
		ok(err)
		return parsed
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	userID := insert(`INSERT INTO users(name) VALUES($1) RETURNING id`, "Cash "+suffix)
	stranger := insert(`INSERT INTO users(name) VALUES($1) RETURNING id`, "Stranger "+suffix)
	householdID := insert(`INSERT INTO household(name,guild_id) VALUES($1,$2) RETURNING id`, "Cash "+suffix, "cash-"+suffix)
	exec(`INSERT INTO household_user(household_id,user_id) VALUES($1,$2)`, householdID, userID)
	code := "cash-rent-" + suffix
	category := insert(`INSERT INTO category(code,name) VALUES($1,$1) RETURNING id`, code)
	budgetFor := func(start, end string) int64 {
		budget := insert(`INSERT INTO budget(household_id,period_start,period_end) VALUES($1,$2,$3) RETURNING id`, householdID, start, end)
		line := insert(`INSERT INTO budget_line(budget_id,name,allocation_amount,sort_order) VALUES($1,'Rent',2000.50,1) RETURNING id`, budget)
		exec(`INSERT INTO budget_line_category(budget_id,budget_line_id,category_id) VALUES($1,$2,$3)`, budget, line, category)
		return budget
	}
	november := budgetFor("2026-11-01", "2026-11-30")
	december := budgetFor("2026-12-01", "2026-12-31")

	spend := func(amount float64, when string) int64 {
		return insert(`INSERT INTO transaction(amount,author_id,household_id,category_id,transaction_date,created_at,transaction_id)
			VALUES($1,$2,$3,$4,$5,$5,$6) RETURNING id`, amount, userID, householdID, category, at(when), "cash-"+suffix+when)
	}

	// Rule 9: 21:00 on November 30 in Toronto is December in UTC, and stays in
	// November in the budget report as in the cash position.
	spend(9.99, "2026-12-01T02:00:00Z")
	// A date stored as midnight UTC is moved to noon Toronto on that date.
	midnight := spend(1.00, "2026-12-01T00:00:00Z")
	migration, err := os.ReadFile("../../db/migrations/20261224010000_cash_core.sql")
	ok(err)
	exec(regexp.MustCompile(`(?s)UPDATE transaction\nSET transaction_date.*?;`).FindString(string(migration)))
	var moved time.Time
	ok(tx.QueryRow(ctx, `SELECT transaction_date FROM transaction WHERE id=$1`, midnight).Scan(&moved))
	if !moved.Equal(at("2026-12-01T17:00:00Z")) {
		t.Fatalf("midnight row moved to %s", moved.UTC())
	}
	for budget, want := range map[int64]string{november: "9.99", december: "1.00"} {
		lines, err := sqlc.New(tx).ListBudgetReportLines(ctx, budget)
		ok(err)
		value, err := lines[0].ActualAmount.Value()
		ok(err)
		if value != want {
			t.Fatalf("budget %d actual=%v want %s", budget, value, want)
		}
	}
	spend(100.10, "2026-12-15T17:00:00Z")
	deleted := spend(500, "2026-12-16T17:00:00Z")
	exec(`UPDATE transaction SET deleted_at=now() WHERE id=$1`, deleted)

	now := at("2026-12-22T17:00:00Z")
	service := appcash.NewService(postgrescash.NewRepository(tx), func() time.Time { return now })

	// Accounts and balances, by name.
	_, err = service.AddAccount(ctx, userID, "Chequing", appcash.Chequing)
	ok(err)
	card, err := service.AddAccount(ctx, userID, "Visa", appcash.Card)
	ok(err)
	_, err = service.AddAccount(ctx, userID, "Buffer", appcash.Savings)
	ok(err)
	_, err = service.AddAccount(ctx, userID, "visa", appcash.Card)
	kind(err, apperrors.KindConflict)
	_, err = service.AddAccount(ctx, userID, "Other", appcash.Chequing)
	kind(err, apperrors.KindConflict)
	ok(service.RenameAccount(ctx, userID, appcash.Ref{ID: card.ID}, "Card"))
	record := func(when appcash.When, chequing, cardCents int64) {
		t.Helper()
		ok(service.RecordBalances(ctx, userID, []appcash.BalanceInput{
			{Account: appcash.Ref{Name: "chequing"}, AmountCents: chequing},
			{Account: appcash.Ref{Name: "card"}, AmountCents: cardCents},
			{Account: appcash.Ref{Name: "buffer"}, AmountCents: 900000},
		}, when, ""))
	}
	record(appcash.When{On: "2026-12-19"}, 1, 1)
	record(appcash.When{At: at("2026-12-20T17:00:00Z")}, 500000, 50000)
	kind(service.RecordBalances(ctx, stranger, []appcash.BalanceInput{{Account: appcash.Ref{ID: card.ID}}}, appcash.When{}, ""), apperrors.KindNotFound)
	kind(service.RecordBalances(ctx, userID, []appcash.BalanceInput{{Account: appcash.Ref{Name: "card"}}}, appcash.When{On: "2026-12-23"}, ""), apperrors.KindValidation)
	history, err := service.ListBalances(ctx, userID, appcash.Ref{Name: "card"})
	ok(err)
	if len(history) != 2 || history[0].AmountCents != 50000 {
		t.Fatalf("history=%+v", history)
	}
	// The newest reading and the one before it; a correction replaces its moment.
	budgetFor("2027-01-01", "2027-01-31")
	snapshot, err := postgrescash.NewRepository(tx).Load(ctx, userID, []int64{householdID}, now)
	ok(err)
	for _, a := range snapshot.Accounts {
		if a.Name == "Chequing" && (a.Balance.AmountCents != 500000 || a.Previous == nil || a.Previous.AmountCents != 1) {
			t.Fatalf("chequing=%+v previous=%+v", a.Balance, a.Previous)
		}
	}
	if len(snapshot.NextBudgets) != 1 || snapshot.NextBudgets[0].Lines[0].AllocationCents != 200050 {
		t.Fatalf("next budgets=%+v", snapshot.NextBudgets)
	}
	ok(service.SetCheckpoint(ctx, userID, "2026-12-18"))
	ok(service.SetCheckpoint(ctx, userID, "2026-12-20"))
	checkpoints, err := service.ListCheckpoints(ctx, userID)
	ok(err)
	if len(checkpoints) != 2 || checkpoints[0].CompleteThrough != "2026-12-20" {
		t.Fatalf("checkpoints=%+v", checkpoints)
	}
	ok(service.SaveSettings(ctx, userID, appcash.Settings{CushionCents: 150000, HorizonDays: 14, MaxAgeDays: 3}))

	// Pay: a schedule loaded twice, then revised.
	_, err = service.AddIncomeSource(ctx, userID, appcash.IncomeSourceInput{Name: "Job", Frequency: appcash.Biweekly, AnchorOn: "2026-12-11", AmountCents: 250000})
	ok(err)
	job := appcash.Ref{Name: "job"}
	holiday := int64(260000)
	schedule := []appcash.ScheduledPay{{PayOn: "2026-12-11"}, {PayOn: "2026-12-24", AmountCents: &holiday}, {PayOn: "2027-01-08"}}
	pays := func() []appcash.Paycheque {
		t.Helper()
		out, err := service.ListPaycheques(ctx, userID, job, "2026-12-01", "2027-01-31")
		ok(err)
		return out
	}
	ok(service.LoadSchedule(ctx, userID, job, schedule))
	ok(service.LoadSchedule(ctx, userID, job, schedule))
	if got := pays(); len(got) != 4 || got[1].PayOn != "2026-12-24" || *got[1].ExpectedCents != 260000 {
		t.Fatalf("pays=%+v", got)
	}
	ok(service.LoadSchedule(ctx, userID, job, []appcash.ScheduledPay{{PayOn: "2026-12-11"}, {PayOn: "2026-12-23", AmountCents: &holiday}, {PayOn: "2027-01-08"}}))
	if got := pays(); len(got) != 4 || got[1].PayOn != "2026-12-23" {
		t.Fatalf("revised pays=%+v", got)
	}
	ok(service.LoadSchedule(ctx, userID, job, schedule))

	// A received pay is never changed by a reload.
	ok(service.ReceivePay(ctx, userID, job, "2026-12-11", 249999, appcash.When{On: "2026-12-11"}))
	ok(service.LoadSchedule(ctx, userID, job, schedule))
	if got := pays()[0]; got.ReceivedCents == nil || *got.ReceivedCents != 249999 || got.ReceivedAt != nil {
		t.Fatalf("received=%+v", got)
	}
	kind(service.ReceivePay(ctx, userID, job, "2026-12-13", 1, appcash.When{}), apperrors.KindValidation)

	// Set-asides: a choice blocks a schedule that drops its date.
	amount := int64(30000)
	kind(service.MarkSetAsideMoved(ctx, userID, job, "2026-12-24", &appcash.When{}), apperrors.KindValidation)
	ok(service.ChooseSetAside(ctx, userID, job, "2026-12-24", &amount))
	kind(service.LoadSchedule(ctx, userID, job, []appcash.ScheduledPay{{PayOn: "2026-12-11"}, {PayOn: "2027-01-08"}}), apperrors.KindConflict)
	rule, err := service.AddSetAsideRule(ctx, userID, job, appcash.SetAsideRule{AmountCents: &amount, StartsOn: "2027-02-01"})
	ok(err)
	ok(service.EndSetAsideRule(ctx, userID, rule.ID, "2027-02-28"))
	kind(service.EndSetAsideRule(ctx, stranger, rule.ID, "2027-02-28"), apperrors.KindNotFound)
	rules, err := service.ListSetAsideRules(ctx, userID, job)
	ok(err)
	if len(rules) != 1 || rules[0].EndsOn != "2027-02-28" {
		t.Fatalf("rules=%+v", rules)
	}
	ok(service.EditIncomeSource(ctx, userID, job, appcash.IncomeSourcePatch{AmountCents: patch.Set(int64(250000))}))

	// Planned costs.
	monthly := 1
	_, err = service.AddPlannedCost(ctx, userID, appcash.PlannedCostInput{Name: "Festival", AmountCents: 40000, FirstDueOn: "2026-12-30", PaidFrom: &appcash.Ref{Name: "card"}})
	ok(err)
	_, err = service.AddPlannedCost(ctx, userID, appcash.PlannedCostInput{
		Name: "Rent", AmountCents: 200000, FirstDueOn: "2026-12-31", EveryMonths: &monthly,
		CategoryCode: code, HouseholdID: &householdID, BudgetMonthOffset: 1,
	})
	ok(err)
	_, err = service.AddPlannedCost(ctx, userID, appcash.PlannedCostInput{Name: "rent", AmountCents: 1, FirstDueOn: "2027-01-01"})
	kind(err, apperrors.KindConflict)
	_, err = service.AddPlannedCost(ctx, stranger, appcash.PlannedCostInput{Name: "x", AmountCents: 1, FirstDueOn: "2027-01-01", CategoryCode: code, HouseholdID: &householdID})
	kind(err, apperrors.KindNotFound)
	rentRef, festival := appcash.Ref{Name: "rent"}, appcash.Ref{Name: "festival"}

	position := func() appcash.Position {
		t.Helper()
		p, err := service.Position(ctx, userID, []int64{householdID}, now)
		ok(err)
		if p.Status != appcash.StatusOK {
			t.Fatalf("reasons=%+v", p.Reasons)
		}
		return p
	}
	// 5000 + 2600 (holiday pay) - 500 - (2000.50 - 100.10 - 1.00) - 300 set aside.
	const wiggle = 500000 + 260000 - 50000 - (200050 - 10010 - 100) - 30000
	p := position()
	if *p.WiggleCents != wiggle || *p.FreeCents != wiggle-40000-200000-150000 {
		t.Fatalf("wiggle=%d free=%d totals=%+v", *p.WiggleCents, *p.FreeCents, p.Totals)
	}

	// Pay, skip, move and undo.
	ok(service.PayOccurrence(ctx, userID, festival, "2026-12-30", appcash.Payment{When: appcash.When{On: "2026-12-19"}}))
	if got := *position().FreeCents; got != wiggle-200000-150000 {
		t.Fatalf("after paying: %d", got)
	}
	ok(service.UndoOccurrence(ctx, userID, festival, "2026-12-30"))
	ok(service.SkipOccurrence(ctx, userID, festival, "2026-12-30"))
	if got := *position().FreeCents; got != wiggle-200000-150000 {
		t.Fatalf("after skipping: %d", got)
	}
	higher := int64(45000)
	ok(service.ChangeOccurrence(ctx, userID, festival, "2026-12-30", "2027-03-01", &higher))
	ok(service.UndoOccurrence(ctx, userID, festival, "2026-12-30"))
	kind(service.SkipOccurrence(ctx, userID, festival, "2026-12-29"), apperrors.KindValidation)
	kind(service.SkipOccurrence(ctx, stranger, festival, "2026-12-30"), apperrors.KindNotFound)

	// Linking a logged transaction marks the cost paid, once.
	logged := spend(399.00, "2026-12-21T17:00:00Z")
	ok(service.LinkTransaction(ctx, userID, festival, "2026-12-30", logged))
	kind(service.LinkTransaction(ctx, userID, rentRef, "2026-12-31", logged), apperrors.KindConflict)
	kind(service.LinkTransaction(ctx, userID, rentRef, "2026-12-31", deleted), apperrors.KindNotFound)
	occurrences, err := service.ListOccurrences(ctx, userID, festival, "2027-01-31")
	ok(err)
	if len(occurrences) != 1 || occurrences[0].Status != appcash.Paid || occurrences[0].PaidOn != "2026-12-21" {
		t.Fatalf("occurrences=%+v", occurrences)
	}
	kind(service.EditPlannedCost(ctx, userID, festival, appcash.PlannedCostPatch{FirstDueOn: patch.Set(appcash.Date("2027-01-01"))}), apperrors.KindConflict)
	ok(service.EditPlannedCost(ctx, userID, rentRef, appcash.PlannedCostPatch{AmountCents: patch.Set(int64(210000)), Notes: patch.Set("raised")}))
	ok(service.EndPlannedCost(ctx, userID, rentRef, "2026-12-01"))
	costs, err := service.ListPlannedCosts(ctx, userID)
	ok(err)
	if len(costs) != 2 || costs[1].AmountCents != 210000 || costs[0].PaidFromAccountID == nil {
		t.Fatalf("costs=%+v", costs)
	}
	ok(service.EndIncomeSource(ctx, userID, job, "2026-12-24"))
	if got := pays(); len(got) != 2 {
		t.Fatalf("pays after the job ends=%+v", got)
	}
	ok(service.CloseAccount(ctx, userID, appcash.Ref{Name: "buffer"}, ""))
	accounts, err := service.ListAccounts(ctx, userID)
	ok(err)
	if len(accounts) != 3 {
		t.Fatalf("accounts=%+v", accounts)
	}

	// A pay said not to have landed is kept until it is received.
	_, err = service.AddIncomeSource(ctx, userID, appcash.IncomeSourceInput{Name: "Side", Frequency: appcash.Monthly, AnchorOn: "2026-12-22", AmountCents: 1000})
	ok(err)
	side := appcash.Ref{Name: "side"}
	due := func() appcash.Paycheque {
		t.Helper()
		out, err := service.ListPaycheques(ctx, userID, side, "2026-12-22", "2026-12-22")
		ok(err)
		return out[0]
	}
	ok(service.WaitForPay(ctx, userID, side, "2026-12-22"))
	if got := due(); got.WaitingAsOf == nil || !got.WaitingAsOf.Equal(now) {
		t.Fatalf("waiting=%+v", got)
	}
	rejects("a received pay still waited for", `UPDATE paycheque SET received_on='2026-12-22', received_amount=1 WHERE waiting_as_of IS NOT NULL`)
	ok(service.ReceivePay(ctx, userID, side, "2026-12-22", 1000, appcash.When{}))
	if got := due(); got.WaitingAsOf != nil {
		t.Fatalf("received=%+v", got)
	}
	kind(service.WaitForPay(ctx, userID, side, "2026-12-22"), apperrors.KindValidation)
	kind(service.WaitForPay(ctx, stranger, side, "2026-12-22"), apperrors.KindNotFound)

	// The schema holds the invariants on its own.
	rejects("a balance update", `UPDATE balance_snapshot SET amount=0`)
	rejects("a checkpoint update", `UPDATE transaction_checkpoint SET complete_through='2027-01-01'`)
	rejects("a receipt without an amount", `UPDATE paycheque SET received_on='2026-12-24' WHERE pay_on='2026-12-24'`)
	rejects("paid without a day", `UPDATE planned_cost_occurrence SET paid_on=NULL WHERE status='paid'`)
	rejects("a budget month without a category", `UPDATE planned_cost SET budget_month_offset=1 WHERE category_id IS NULL AND user_id=$1`, userID)
	rejects("paying from someone else's account", `INSERT INTO planned_cost(user_id,name,amount,first_due_on,paid_from_account_id) VALUES($1,'x',1,'2027-01-01',$2)`, stranger, card.ID)
}
