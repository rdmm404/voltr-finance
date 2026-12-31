package postgres_test

import (
	"context"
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
			`DELETE FROM planned_cost_occurrence WHERE planned_cost_id IN (SELECT id FROM planned_cost WHERE user_id=$1)`,
			`DELETE FROM planned_cost WHERE user_id=$1`,
			`DELETE FROM paycheque WHERE income_source_id IN (SELECT id FROM income_source WHERE user_id=$1)`,
			`DELETE FROM income_source WHERE user_id=$1`,
			`DELETE FROM cash_settings WHERE user_id=$1`,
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
	source, err := service.AddIncomeSource(ctx, userID, appcash.IncomeSourceInput{Name: "Pay", Frequency: appcash.Weekly, AnchorOn: today.AddDays(-140), AmountCents: 100_000})
	ok(err)
	cost, err := service.AddPlannedCost(ctx, userID, appcash.PlannedCostInput{Name: "Cost", AmountCents: 5_000, FirstDueOn: today.AddDays(-20), Every: &monthly})
	ok(err)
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
		payOn, amount := today.AddDays(-140+7*i), int64(20_000)
		both(
			func() error {
				return service.ReceivePay(ctx, userID, ref, payOn, 100_000, appcash.When{On: today})
			},
			func() error { return service.ChooseSetAside(ctx, userID, ref, payOn, &amount) })
		rows, err := service.ListPaycheques(ctx, userID, ref, payOn, payOn)
		ok(err)
		if len(rows) != 1 || rows[0].ReceivedOn == "" || rows[0].SetAsideCents == nil {
			t.Fatalf("round %d lost a mark on the pay: %+v", i, rows)
		}

		ok(service.UndoOccurrence(ctx, userID, costRef, due))
		higher := int64(6_000)
		both(
			func() error { return service.PayOccurrence(ctx, userID, costRef, due, appcash.Payment{}) },
			func() error { return service.ChangeOccurrence(ctx, userID, costRef, due, "", &higher) })
		items, err := service.ListOccurrences(ctx, userID, costRef, today)
		ok(err)
		if o := items[0]; o.Status != appcash.Paid || o.AmountCents == nil || *o.AmountCents != higher {
			t.Fatalf("round %d lost a mark on the due date: %+v", i, o)
		}

		horizon, age := 10+i, i
		both(
			func() error {
				_, err := service.ChangeSettings(ctx, userID, func(s *appcash.Settings) { s.HorizonDays = horizon })
				return err
			},
			func() error {
				_, err := service.ChangeSettings(ctx, userID, func(s *appcash.Settings) { s.MaxAgeDays = age })
				return err
			})
		settings, err := service.Settings(ctx, userID)
		ok(err)
		if settings.HorizonDays != horizon || settings.MaxAgeDays != age {
			t.Fatalf("round %d lost a setting: %+v", i, settings)
		}
	}
}
