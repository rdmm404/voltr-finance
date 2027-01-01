package transactions

import (
	"context"
	"strings"
	"testing"
	"time"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/patch"
)

// fakeAccounts has one account, "Visa" with id 5. With strict set a transaction
// has to name one, unless it is unchanged.
type fakeAccounts struct {
	strict bool
	asked  *[]string
}

func (f fakeAccounts) ResolveAccountID(_ context.Context, _ int64, s AccountSelector) (int64, error) {
	if (s.Name != nil && strings.EqualFold(*s.Name, "visa")) || (s.ID != nil && *s.ID == 5) {
		return 5, nil
	}
	return 0, apperrors.Validation("there is no such account")
}

func (f fakeAccounts) CheckTransaction(_ context.Context, _ int64, account *int64, at time.Time, _ *int64) error {
	if f.asked != nil {
		*f.asked = append(*f.asked, at.Format(time.DateOnly))
	}
	if f.strict && account == nil {
		return apperrors.Validation("name the account")
	}
	return nil
}

func TestTransactionsNameAnAccount(t *testing.T) {
	ctx, repo := context.Background(), newFakeRepository()
	var asked []string
	service := NewService(repo, fakeIdentities{}, fakeCategories{}, fakeAccounts{strict: true, asked: &asked})
	at, visa, other := time.Date(2026, 5, 5, 15, 0, 0, 0, time.UTC), "visa", "nope"
	if _, err := service.Create(ctx, CreateInput{Amount: 3, TransactionDate: at}); err == nil || !strings.Contains(err.Error(), "name the account") {
		t.Fatalf("no account: %v", err)
	}
	if _, err := service.Create(ctx, CreateInput{Amount: 3, TransactionDate: at, Account: &AccountSelector{Name: &other}}); err == nil {
		t.Fatal("an unknown account was taken")
	}
	created, err := service.Create(ctx, CreateInput{Amount: 3, TransactionDate: at, Account: &AccountSelector{Name: &visa}})
	if err != nil {
		t.Fatal(err)
	}
	if got := repo.items[created.ID].AccountID; got == nil || *got != 5 {
		t.Fatalf("account = %v", got)
	}

	// Only what decides about the account asks again.
	asked = nil
	notes, day := "lunch", time.Date(2026, 5, 6, 15, 0, 0, 0, time.UTC)
	if _, err := service.Update(ctx, UpdateInput{ID: created.ID, Notes: patch.Set(notes)}); err != nil || len(asked) != 0 {
		t.Fatalf("a note: %v, asked %v", err, asked)
	}
	if _, err := service.Update(ctx, UpdateInput{ID: created.ID, TransactionDate: &day}); err != nil || len(asked) != 1 {
		t.Fatalf("a new date: %v, asked %v", err, asked)
	}
}
