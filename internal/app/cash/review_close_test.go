package cash_test

import (
	"context"
	"testing"
	"time"

	appcash "rdmm404/voltr-finance/internal/app/cash"
)

type closing struct {
	appcash.Repository
	costs  []appcash.PlannedCost
	closed bool
}

func (c *closing) Atomically(_ context.Context, fn func(appcash.Repository) error) error {
	return fn(c)
}
func (c *closing) Lock(context.Context, int64, appcash.Rows) error { return nil }
func (c *closing) ListAccounts(context.Context, int64) ([]appcash.Account, error) {
	return []appcash.Account{{ID: 1, Name: "old", Kind: appcash.Chequing}}, nil
}
func (c *closing) ListPlannedCosts(context.Context, int64) ([]appcash.PlannedCost, error) {
	return c.costs, nil
}
func (c *closing) Load(context.Context, int64, []int64, time.Time) (appcash.Snapshot, error) {
	return appcash.Snapshot{UserID: 1, Settings: appcash.DefaultSettings(), Costs: c.costs}, nil
}
func (c *closing) UpdateAccount(context.Context, int64, appcash.Account) error {
	c.closed = true
	return nil
}

func TestAnAccountAnOpenCostNamesStaysOpen(t *testing.T) {
	account, monthly := int64(1), appcash.Every{Count: 1, Unit: appcash.Months}
	cost := appcash.PlannedCost{Name: "Rent", AmountCents: 100, FirstDueOn: "2026-12-01", PaidFromAccountID: &account}
	paid := []appcash.Occurrence{{DueOn: "2026-12-01", Status: appcash.Paid, PaidOn: "2026-12-01"}}
	recurring, ended, once, done := cost, cost, cost, cost
	recurring.Every, recurring.Occurrences = &monthly, paid
	ended.Every, ended.EndsOn, ended.Occurrences = &monthly, "2026-12-01", paid
	done.Occurrences = paid
	now := func() time.Time { return time.Date(2026, 12, 22, 17, 0, 0, 0, time.UTC) }
	for name, c := range map[string]struct {
		cost   appcash.PlannedCost
		closes bool
	}{"recurring": {recurring, false}, "unpaid": {once, false}, "ended and paid": {ended, true}, "paid once": {done, true}} {
		repo := &closing{costs: []appcash.PlannedCost{c.cost}}
		err := appcash.NewService(repo, now).CloseAccount(context.Background(), 1, appcash.Ref{ID: 1}, "")
		if repo.closed != c.closes || (err == nil) != c.closes {
			t.Fatalf("%s: closed=%v err=%v", name, repo.closed, err)
		}
	}
}
