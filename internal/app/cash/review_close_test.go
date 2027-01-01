package cash_test

import (
	"context"
	"strings"
	"testing"
	"time"

	appcash "rdmm404/voltr-finance/internal/app/cash"
	"rdmm404/voltr-finance/internal/app/patch"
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
	return appcash.Snapshot{UserID: 1, Settings: appcash.DefaultSettings(), Costs: c.costs,
		Transactions: []appcash.Transaction{{ID: 7, AuthorID: 1, AmountCents: 100, At: appcash.Noon("2026-12-01")}}}, nil
}
func (c *closing) UpdateAccount(context.Context, int64, appcash.Account) error {
	c.closed = true
	return nil
}

func TestAnAccountAnOpenCostNamesStaysOpen(t *testing.T) {
	account, monthly := int64(1), appcash.Every{Count: 1, Unit: appcash.Months}
	cost := appcash.PlannedCost{Name: "Rent", AmountCents: 100, FirstDueOn: "2026-12-01", PaidFromAccountID: &account}
	paid := []appcash.Occurrence{{DueOn: "2026-12-01", Status: appcash.Expected, Payments: []int64{7}}}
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

type twoCards struct{ appcash.Repository }

func (twoCards) ListAccounts(context.Context, int64) ([]appcash.Account, error) {
	return []appcash.Account{{ID: 1, Name: "main", Kind: appcash.Chequing}, {ID: 2, Name: "visa", Kind: appcash.Card}, {ID: 3, Name: "pot", Kind: appcash.Savings}}, nil
}

func (twoCards) ListReadings(context.Context, int64) ([]appcash.Reading, error) {
	opened := func(account int64, on appcash.Date) appcash.Reading {
		return appcash.Reading{AccountID: account, Kind: appcash.Opening, AsOf: appcash.Noon(on)}
	}
	return []appcash.Reading{opened(1, "2026-12-01"), opened(2, "2026-12-10"), opened(3, "2026-12-20")}, nil
}

// A purchase from before a card was added may have been on that card, and is
// then in its opening balance.
func TestSpendingBeforeTheLastCardNeedsNoAccount(t *testing.T) {
	service, main, visa := appcash.NewService(twoCards{}, time.Now), int64(1), int64(2)
	for _, tc := range []struct {
		on      appcash.Date
		account *int64
		ok      bool
	}{{"2026-12-05", nil, true}, {"2026-12-05", &main, true}, {"2026-12-05", &visa, false}, {"2026-12-15", nil, false}, {"2026-12-15", &visa, true}} {
		if err := service.CheckTransaction(context.Background(), 1, tc.account, appcash.Noon(tc.on), nil); (err == nil) != tc.ok {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}

type oldCard struct{ closing }

func (c *oldCard) Atomically(_ context.Context, fn func(appcash.Repository) error) error {
	return fn(c)
}
func (*oldCard) ListAccounts(context.Context, int64) ([]appcash.Account, error) {
	return []appcash.Account{{ID: 1, Name: "old visa", Kind: appcash.Card, ClosedOn: "2026-11-01"}}, nil
}

func TestAClosedAccountPaysNoNewCost(t *testing.T) {
	repo := &oldCard{closing{costs: []appcash.PlannedCost{{ID: 3, Name: "Rent", AmountCents: 100, FirstDueOn: "2027-01-01"}}}}
	service, card := appcash.NewService(repo, func() time.Time { return appcash.Noon("2026-12-22") }), appcash.Ref{ID: 1}
	_, added := service.AddPlannedCost(context.Background(), 1, appcash.PlannedCostInput{Name: "Trip", AmountCents: 100, FirstDueOn: "2027-01-01", PaidFrom: &card})
	_, edited := service.EditPlannedCost(context.Background(), 1, appcash.Ref{ID: 3}, appcash.PlannedCostPatch{PaidFrom: patch.Set(card)})
	for _, err := range []error{added, edited} {
		if err == nil || !strings.Contains(err.Error(), "old visa is closed") {
			t.Fatalf("%v", err)
		}
	}
}

type withPocket struct{ twoCards }

func (withPocket) ListAccounts(ctx context.Context, userID int64) ([]appcash.Account, error) {
	parent := int64(3)
	accounts, err := twoCards{}.ListAccounts(ctx, userID)
	return append(accounts, appcash.Account{ID: 4, Name: "trip", Kind: appcash.Pocket, ParentID: &parent}), err
}

func (withPocket) ListReadings(ctx context.Context, userID int64) ([]appcash.Reading, error) {
	readings, err := twoCards{}.ListReadings(ctx, userID)
	return append(readings, appcash.Reading{AccountID: 4, Kind: appcash.Opening, AsOf: appcash.Noon("2026-12-20")}), err
}

func TestATransactionNamesAPocketWhereThereAreAny(t *testing.T) {
	service, pot, trip := appcash.NewService(withPocket{}, time.Now), int64(3), int64(4)
	check := func(account, unchanged *int64) error {
		return service.CheckTransaction(context.Background(), 1, account, appcash.Noon("2026-12-22"), unchanged)
	}
	if err := check(&pot, nil); err == nil || !strings.Contains(err.Error(), "pot has pockets, so say which one: trip") {
		t.Fatalf("%v", err)
	}
	if err := check(&trip, nil); err != nil {
		t.Fatal(err)
	}
	if err := check(&pot, &pot); err != nil { // logged there before it had any
		t.Fatal(err)
	}
	if err := check(nil, nil); err == nil || strings.Contains(err.Error(), "pot") {
		t.Fatalf("%v", err)
	}
}
