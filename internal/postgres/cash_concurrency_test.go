package postgres_test

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	appcash "rdmm404/voltr-finance/internal/app/cash"
	postgrescash "rdmm404/voltr-finance/internal/postgres/cash"
)

// Two writes to one pay or due date at once must both last. It needs committed
// rows, so it makes its own user and removes it.
func TestConcurrentCashMarksAreBothKept(t *testing.T) {
	if os.Getenv("VOLTR_INTEGRATION_TEST") != "1" {
		t.Skip("set VOLTR_INTEGRATION_TEST=1 to run integration tests")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var userID int64
	ok(pool.QueryRow(ctx, `INSERT INTO users(discord_id,name) VALUES('concurrent-marks','Demo') RETURNING id`).Scan(&userID))
	defer func() {
		for _, sql := range []string{
			`DELETE FROM planned_cost_payment WHERE planned_cost_id IN (SELECT id FROM planned_cost WHERE user_id=$1)`,
			`DELETE FROM transaction WHERE author_id=$1`,
			`DELETE FROM planned_cost_occurrence WHERE planned_cost_id IN (SELECT id FROM planned_cost WHERE user_id=$1)`,
			`DELETE FROM planned_cost WHERE user_id=$1`,
			`DELETE FROM paycheque WHERE income_source_id IN (SELECT id FROM income_source WHERE user_id=$1)`,
			`DELETE FROM income_source WHERE user_id=$1`,
			`DELETE FROM cash_settings WHERE user_id=$1`,
			`DELETE FROM account_reading WHERE account_id IN (SELECT id FROM account WHERE user_id=$1)`,
			`DELETE FROM account WHERE user_id=$1 AND parent_account_id IS NOT NULL`,
			`DELETE FROM account WHERE user_id=$1`,
			`DELETE FROM users WHERE id=$1`,
		} {
			if _, err := pool.Exec(ctx, sql, userID); err != nil {
				t.Errorf("clean up: %v", err)
			}
		}
	}()

	service := appcash.NewService(postgrescash.NewRepository(pool), time.Now)
	today := appcash.DateOf(time.Now())
	monthly := appcash.Every{Count: 1, Unit: appcash.Months}
	net := int64(100_000)
	source, err := service.AddIncomeSource(ctx, userID, appcash.IncomeSourceInput{Name: "Pay", Frequency: appcash.Weekly, AnchorOn: today.AddDays(-140), FixedNetCents: &net})
	ok(err)
	cost, err := service.AddPlannedCost(ctx, userID, appcash.PlannedCostInput{Name: "Cost", AmountCents: 5_000, FirstDueOn: today.AddDays(-20), Every: &monthly})
	ok(err)
	var payments []int64
	for i := range 3 {
		var id int64
		ok(pool.QueryRow(ctx, `INSERT INTO transaction(amount,author_id,transaction_date,transaction_id) VALUES(20,$1,$2,$3) RETURNING id`,
			userID, appcash.Noon(today.AddDays(-20)), fmt.Sprintf("concurrent-%d-%d", userID, i)).Scan(&id))
		payments = append(payments, id)
	}
	both := func(a, b func() error) {
		t.Helper()
		var wg sync.WaitGroup
		for _, f := range []func() error{a, b} {
			wg.Go(func() {
				if err := f(); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
	}
	ref, costRef, due := appcash.Ref{ID: source.ID}, appcash.Ref{ID: cost.ID}, today.AddDays(-20)
	for i := range 20 {
		payOn := today.AddDays(-140 + 7*i)
		both(
			func() error {
				return service.ReceivePay(ctx, userID, ref, payOn, 100_000, nil, appcash.When{On: today})
			},
			func() error {
				return service.ReceivePay(ctx, userID, ref, payOn, 100_000, nil, appcash.When{On: today})
			})
		rows, err := service.ListPays(ctx, userID, ref, payOn, payOn)
		ok(err)
		if len(rows) != 1 || rows[0].ReceivedOn() == "" {
			t.Fatalf("round %d: %+v", i, rows)
		}

		ok(service.UndoOccurrence(ctx, userID, costRef, due))
		higher := int64(6_000)
		link := func(id int64) func() error {
			return func() error {
				return service.LinkTransactions(ctx, userID, costRef, due, appcash.Link{TransactionIDs: []int64{id}})
			}
		}
		both(link(payments[0]), func() error { return service.ChangeOccurrence(ctx, userID, costRef, due, "", &higher) })
		both(link(payments[1]), link(payments[2]))
		items, err := service.Dues(ctx, userID, &costRef, today)
		ok(err)
		if o := items[0]; o.Status != appcash.Paid || o.AmountCents != higher || len(o.TransactionIDs) != 3 {
			t.Fatalf("round %d lost a mark on the due date: %+v", i, o)
		}

		horizon, age := 10+i, i
		both(
			func() error {
				_, err := service.ChangeSettings(ctx, userID, func(s *appcash.Settings) { s.UpcomingCostsDays = horizon })
				return err
			},
			func() error {
				_, err := service.ChangeSettings(ctx, userID, func(s *appcash.Settings) { s.TransactionsStaleAfterDays = age })
				return err
			})
		settings, err := service.Settings(ctx, userID)
		ok(err)
		if settings.UpcomingCostsDays != horizon || settings.TransactionsStaleAfterDays != age {
			t.Fatalf("round %d lost a setting: %+v", i, settings)
		}
	}

	// Closed with a payment that is deleted later, it is open again until someone
	// closes it with what is left.
	status := func() appcash.OccurrenceStatus {
		t.Helper()
		items, err := service.Dues(ctx, userID, &costRef, today)
		ok(err)
		return items[0].Status
	}
	closing := appcash.Link{Close: true}
	ok(service.LinkTransactions(ctx, userID, costRef, due, closing))
	if _, err := pool.Exec(ctx, `UPDATE transaction SET deleted_at=now(), deleted_by_user_id=$2, delete_reason='test' WHERE id=$1`, payments[0], userID); err != nil {
		t.Fatal(err)
	}
	if got := status(); got != appcash.Expected {
		t.Fatalf("a payment is gone and it is still %s", got)
	}
	ok(service.LinkTransactions(ctx, userID, costRef, due, closing))
	if got := status(); got != appcash.Paid {
		t.Fatalf("closed again, it is %s", got)
	}

	// A pocket is not added to an account that is being closed.
	zero := int64(0)
	for i := range 20 {
		name := fmt.Sprintf("Savings %d", i)
		_, err := service.AddAccount(ctx, userID, appcash.AccountInput{Name: name, Kind: appcash.Savings, OpeningCents: &zero})
		ok(err)
		var added, closed error
		var wg sync.WaitGroup
		wg.Go(func() {
			_, added = service.AddAccount(ctx, userID, appcash.AccountInput{Name: "Pocket " + name, PocketOf: &appcash.Ref{Name: name}})
		})
		wg.Go(func() { _, closed = service.CloseAccount(ctx, userID, appcash.Ref{Name: name}, today) })
		wg.Wait()
		if (added == nil) == (closed == nil) {
			t.Fatalf("round %d: adding a pocket: %v, closing its account: %v", i, added, closed)
		}
	}
}
