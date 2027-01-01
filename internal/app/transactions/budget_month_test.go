package transactions

import (
	"context"
	"strings"
	"testing"
	"time"

	"rdmm404/voltr-finance/internal/app/patch"
)

func TestBudgetMonthIsAMonthNearTheDate(t *testing.T) {
	ctx, repo := context.Background(), newFakeRepository()
	service := NewService(repo, fakeIdentities{}, fakeCategories{}, fakeAccounts{})
	boxingDay := time.Date(2026, 12, 26, 18, 0, 0, 0, time.UTC)
	refused := func(err error, mentions string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), mentions) {
			t.Fatalf("error=%v, want one about %q", err, mentions)
		}
	}
	for value, mentions := range map[string]string{"january": "a month like", "2027-13": "a month like", "2027-01-15": "a month like", "": "a month like", "2072-01": "more than a year"} {
		_, err := service.Create(ctx, CreateInput{Amount: 3, TransactionDate: boxingDay, BudgetMonth: &value})
		refused(err, mentions)
	}
	january := "2027-01"
	created, err := service.Create(ctx, CreateInput{Amount: 3, TransactionDate: boxingDay, BudgetMonth: &january})
	if err != nil || created.BudgetMonth != "2027-01-01" || !created.TransactionDate.Equal(boxingDay) {
		t.Fatalf("created=%+v error=%v", created, err)
	}

	update := func(input UpdateInput) (Transaction, error) {
		input.ID = created.ID
		return service.Update(ctx, input)
	}
	earlier := boxingDay.AddDate(-2, 0, 0)
	_, err = update(UpdateInput{TransactionDate: &earlier})
	refused(err, "more than a year")
	_, err = update(UpdateInput{BudgetMonth: patch.Set("2029-01")})
	refused(err, "more than a year")
	if item, err := update(UpdateInput{Notes: patch.Set("sale")}); err != nil || item.BudgetMonth != "2027-01-01" {
		t.Fatalf("a note: %+v, %v", item, err)
	}
	if item, err := update(UpdateInput{BudgetMonth: patch.Set("2027-02")}); err != nil || item.BudgetMonth != "2027-02-01" {
		t.Fatalf("another month: %+v, %v", item, err)
	}
	if item, err := update(UpdateInput{BudgetMonth: patch.Clear[string](), TransactionDate: &earlier}); err != nil || item.BudgetMonth != "" {
		t.Fatalf("cleared: %+v, %v", item, err)
	}
}
