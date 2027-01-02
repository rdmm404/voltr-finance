package transactions

import (
	"context"
	"errors"
	"testing"
	"time"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/patch"
)

type fakeRepository struct {
	nextID         int64
	items          map[int64]Transaction
	createCalls    int
	failCreateCall int
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{nextID: 100, items: map[int64]Transaction{}}
}
func (f *fakeRepository) Create(_ context.Context, input NewTransaction) (Transaction, error) {
	f.createCalls++
	if f.failCreateCall == f.createCalls {
		return Transaction{}, errors.New("database unavailable")
	}
	f.nextID++
	item := Transaction{ID: f.nextID, AmountCents: input.AmountCents, TransactionDate: input.TransactionDate, BudgetMonth: input.BudgetMonth, AuthorID: input.AuthorID, HouseholdID: input.HouseholdID, AccountID: input.AccountID, CategoryID: input.CategoryID, Description: input.Description, Notes: input.Notes}
	f.items[item.ID] = item
	return item, nil
}
func (f *fakeRepository) Get(_ context.Context, id int64, includeDeleted bool) (Transaction, error) {
	item, ok := f.items[id]
	if !ok || (item.DeletedAt != nil && !includeDeleted) {
		return Transaction{}, apperrors.NotFound(apperrors.CodeTransactionNotFound, "transaction not found", nil)
	}
	return item, nil
}
func (*fakeRepository) List(context.Context, ListFilter) ([]Transaction, error) { return nil, nil }
func (f *fakeRepository) Update(_ context.Context, id int64, update Mutation) (Transaction, error) {
	item, ok := f.items[id]
	if !ok {
		return Transaction{}, apperrors.NotFound(apperrors.CodeTransactionNotFound, "transaction not found", nil)
	}
	item = update.Apply(item)
	f.items[id] = item
	return item, nil
}
func (f *fakeRepository) SoftDelete(_ context.Context, input DeleteInput) (Transaction, error) {
	item, ok := f.items[input.ID]
	if !ok {
		return Transaction{}, apperrors.NotFound(apperrors.CodeTransactionNotFound, "transaction not found", nil)
	}
	now := time.Now()
	item.DeletedAt = &now
	item.DeletedByUserID = &input.DeletedByUserID
	f.items[input.ID] = item
	return item, nil
}
func (f *fakeRepository) Restore(_ context.Context, input RestoreInput) (Transaction, error) {
	item, ok := f.items[input.ID]
	if !ok {
		return Transaction{}, apperrors.NotFound(apperrors.CodeTransactionNotFound, "transaction not found", nil)
	}
	item.DeletedAt = nil
	f.items[input.ID] = item
	return item, nil
}

type fakeIdentities struct{}

func (fakeIdentities) ResolveUserID(context.Context, IdentitySelector) (int64, error) { return 7, nil }

type fakeCategories struct{}

func (fakeCategories) ResolveActiveCategoryID(_ context.Context, id *int64, _ *string) (*int64, error) {
	return id, nil
}

func TestSingleTransactionLifecycle(t *testing.T) {
	repo := newFakeRepository()
	service := NewService(repo, fakeIdentities{}, fakeCategories{}, fakeAccounts{})
	householdID, categoryID := int64(2), int64(42)
	date := time.Date(2026, 5, 8, 12, 0, 0, 0, time.UTC)
	description := "Coffee"
	created, err := service.Create(context.Background(), CreateInput{Amount: "19.99", At: &date, Description: &description, HouseholdID: &householdID, CategoryID: &categoryID})
	if err != nil {
		t.Fatalf("Create error=%v", err)
	}
	if created.AmountCents != 1999 || created.Amount() != "19.99" {
		t.Fatalf("amount=%d (%q) want 1999 (19.99)", created.AmountCents, created.Amount())
	}
	amount := "5"
	updated, err := service.Update(context.Background(), UpdateInput{ID: created.ID, Amount: &amount, Category: patch.Clear[CategorySelector]()})
	if err != nil || updated.AmountCents != 500 || updated.Amount() != "5.00" || updated.CategoryID != nil {
		t.Fatalf("Update=%+v error=%v", updated, err)
	}
	if _, err := service.SoftDelete(context.Background(), DeleteInput{ID: created.ID, DeletedByUserID: 7}); err != nil {
		t.Fatalf("SoftDelete error=%v", err)
	}
	if _, err := service.Get(context.Background(), created.ID, false); !apperrors.IsKind(err, apperrors.KindNotFound) {
		t.Fatalf("Get deleted error=%v", err)
	}
	if _, err := service.Restore(context.Background(), RestoreInput{ID: created.ID, RestoredByUserID: 7}); err != nil {
		t.Fatalf("Restore error=%v", err)
	}
	items, err := service.List(context.Background(), ListFilter{})
	if err != nil || items == nil {
		t.Fatalf("List=%#v error=%v", items, err)
	}
}

func TestCreateAllowsPersonalAndIdenticalSameDayTransactions(t *testing.T) {
	repo := newFakeRepository()
	service := NewService(repo, fakeIdentities{}, fakeCategories{}, fakeAccounts{})
	desc := "Morning coffee"

	first, err := service.Create(context.Background(), CreateInput{
		Amount:      "4.75",
		On:          "2026-07-22",
		Description: &desc,
	})
	if err != nil {
		t.Fatalf("Create first error=%v", err)
	}
	second, err := service.Create(context.Background(), CreateInput{
		Amount:      "4.75",
		On:          "2026-07-22",
		Description: &desc,
	})
	if err != nil {
		t.Fatalf("Create identical second error=%v", err)
	}
	if first.AuthorID != 7 || first.HouseholdID != nil || first.ID == second.ID {
		t.Fatalf("first=%+v second=%+v, want distinct IDs", first, second)
	}
}

func TestTransactionAmountsAllowRefundsAndValidateExactDecimals(t *testing.T) {
	repo := newFakeRepository()
	service := NewService(repo, fakeIdentities{}, fakeCategories{}, fakeAccounts{})
	householdID := int64(2)

	created, err := service.Create(context.Background(), CreateInput{
		Amount:      "-9.77",
		On:          "2026-07-16",
		HouseholdID: &householdID,
	})
	if err != nil {
		t.Fatalf("Create refund error=%v", err)
	}
	if created.AmountCents != -977 || created.Amount() != "-9.77" {
		t.Fatalf("created amount=%d (%q) want=-977 (-9.77)", created.AmountCents, created.Amount())
	}

	amount := "-0.05"
	updated, err := service.Update(context.Background(), UpdateInput{ID: created.ID, Amount: &amount})
	if err != nil {
		t.Fatalf("Update credit error=%v", err)
	}
	if updated.AmountCents != -5 || updated.Amount() != "-0.05" {
		t.Fatalf("updated amount=%d (%q) want=-5 (-0.05)", updated.AmountCents, updated.Amount())
	}

	for _, bad := range []string{"", "0", "0.00", "-0.00", "12.345", "abc", "$12.34", "1,234.56", "+12.34", ".50", "12."} {
		if _, err := service.Create(context.Background(), CreateInput{Amount: bad, On: "2026-07-16"}); !apperrors.IsKind(err, apperrors.KindValidation) {
			t.Errorf("Create(amount=%q) error=%v, want validation error", bad, err)
		}
		badCopy := bad
		if _, err := service.Update(context.Background(), UpdateInput{ID: created.ID, Amount: &badCopy}); !apperrors.IsKind(err, apperrors.KindValidation) {
			t.Errorf("Update(amount=%q) error=%v, want validation error", bad, err)
		}
	}
}

func TestBatchMarksInfrastructureFailureAndContinues(t *testing.T) {
	repo := newFakeRepository()
	repo.failCreateCall = 1
	service := NewService(repo, fakeIdentities{}, fakeCategories{}, fakeAccounts{})
	householdID := int64(2)
	result := service.CreateBatch(context.Background(), []CreateInput{
		{Amount: "10.00", On: "2026-05-08", HouseholdID: &householdID},
		{Amount: "20.00", On: "2026-05-08", HouseholdID: &householdID},
	})
	if len(result.Failed) != 1 || result.Failed[0].Index != 0 || apperrors.CodeOf(result.Failed[0].Error) != apperrors.CodeInternal {
		t.Fatalf("Failed=%+v, want safe internal failure at index 0", result.Failed)
	}
	if len(result.Succeeded) != 1 || result.Succeeded[0].Index != 1 {
		t.Fatalf("Succeeded=%+v, want index 1 committed", result.Succeeded)
	}
}

func TestBatchesAccountForEveryInputInOrder(t *testing.T) {
	repo := newFakeRepository()
	service := NewService(repo, fakeIdentities{}, fakeCategories{}, fakeAccounts{})
	householdID := int64(2)
	inputs := []CreateInput{
		{Amount: "10.00", On: "2026-05-08", HouseholdID: &householdID},
		{Amount: "0", On: "2026-05-08", HouseholdID: &householdID},
		{Amount: "10.00", On: "2026-05-08", HouseholdID: &householdID},
	}
	result := service.CreateBatch(context.Background(), inputs)
	if len(result.Succeeded) != 2 || result.Succeeded[0].Index != 0 || result.Succeeded[1].Index != 2 {
		t.Fatalf("Succeeded=%+v, want indices 0 and 2", result.Succeeded)
	}
	if len(result.Failed) != 1 || result.Failed[0].Index != 1 {
		t.Fatalf("Failed=%+v, want only index 1 (zero amount)", result.Failed)
	}

	deleteResult := service.DeleteBatch(context.Background(), []int64{result.Succeeded[0].ID, 999}, 7, nil)
	if len(deleteResult.Succeeded) != 1 || deleteResult.Succeeded[0].Index != 0 || len(deleteResult.Failed) != 1 || deleteResult.Failed[0].Index != 1 || deleteResult.Failed[0].ID == nil || *deleteResult.Failed[0].ID != 999 {
		t.Fatalf("DeleteBatch=%+v", deleteResult)
	}
	restoreResult := service.RestoreBatch(context.Background(), []int64{999, result.Succeeded[0].ID}, 7)
	if len(restoreResult.Failed) != 1 || restoreResult.Failed[0].Index != 0 || len(restoreResult.Succeeded) != 1 || restoreResult.Succeeded[0].Index != 1 {
		t.Fatalf("RestoreBatch=%+v", restoreResult)
	}
}
