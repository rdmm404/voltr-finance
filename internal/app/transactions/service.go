package transactions

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	appcash "rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/patch"
)

// Ten whole digits and two decimals is what NUMERIC(12,2) holds.
var moneyPattern = regexp.MustCompile(`^-?[0-9]{1,10}(\.[0-9]{1,2})?$`)

func ParseCents(value string) (int64, error) {
	if value == "" {
		return 0, apperrors.Validation("amount is required")
	}
	if !moneyPattern.MatchString(value) {
		return 0, apperrors.Validation(fmt.Sprintf("amount must be a number like 12.34, without $ or commas; got %q", value))
	}
	whole, fraction, _ := strings.Cut(value, ".")
	cents, err := strconv.ParseInt(whole+(fraction+"00")[:2], 10, 64)
	if err != nil {
		return 0, apperrors.Internal(err)
	}
	if cents == 0 {
		return 0, apperrors.Validation("amount must not be zero")
	}
	return cents, nil
}

func FormatCents(cents int64) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}

type Service struct {
	repo       Repository
	identities IdentityResolver
	categories CategoryResolver
	accounts   Accounts
}

func NewService(repo Repository, identities IdentityResolver, categories CategoryResolver, accounts Accounts) *Service {
	return &Service{repo: repo, identities: identities, categories: categories, accounts: accounts}
}

func (s *Service) Create(ctx context.Context, input CreateInput) (Transaction, error) {
	newTransaction, err := s.prepareCreate(ctx, input)
	if err != nil {
		return Transaction{}, err
	}
	item, err := s.repo.Create(ctx, newTransaction)
	return item, apperrors.WrapInternal("create transaction", err)
}

func (s *Service) CreateBatch(ctx context.Context, inputs []CreateInput) BulkResult {
	return runBulk(inputs, func(CreateInput) *int64 { return nil }, func(input CreateInput) (int64, error) {
		item, err := s.Create(ctx, input)
		return item.ID, err
	})
}

func (s *Service) Get(ctx context.Context, id int64, includeDeleted bool) (Transaction, error) {
	if id == 0 {
		return Transaction{}, apperrors.Validation("transaction id is required")
	}
	item, err := s.repo.Get(ctx, id, includeDeleted)
	return item, apperrors.WrapInternal("get transaction", err)
}

func (s *Service) GetMany(ctx context.Context, ids []int64, includeDeleted bool) ([]Transaction, error) {
	items := make([]Transaction, 0, len(ids))
	for _, id := range ids {
		item, err := s.Get(ctx, id, includeDeleted)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func (s *Service) List(ctx context.Context, filter ListFilter) ([]Transaction, error) {
	if filter.Sort == "" {
		filter.Sort = "transaction_date"
	}
	if filter.SortOrder == "" {
		filter.SortOrder = "desc"
	}
	if filter.Limit == 0 {
		filter.Limit = 100
	}
	items, err := s.repo.List(ctx, filter)
	if items == nil && err == nil {
		items = []Transaction{}
	}
	return items, apperrors.WrapInternal("list transactions", err)
}

func (s *Service) Update(ctx context.Context, input UpdateInput) (Transaction, error) {
	if input.ID == 0 {
		return Transaction{}, apperrors.Validation("transaction id is required")
	}
	mutation, err := s.prepareUpdate(ctx, input)
	if err != nil {
		return Transaction{}, err
	}
	item, err := s.repo.Update(ctx, input.ID, mutation)
	return item, apperrors.WrapInternal("update transaction", err)
}

func (s *Service) UpdateBatch(ctx context.Context, inputs []UpdateInput) BulkResult {
	return runBulk(inputs, func(input UpdateInput) *int64 { return knownID(input.ID) }, func(input UpdateInput) (int64, error) {
		item, err := s.Update(ctx, input)
		return item.ID, err
	})
}

func (s *Service) SoftDelete(ctx context.Context, input DeleteInput) (Transaction, error) {
	if input.ID == 0 || input.DeletedByUserID == 0 {
		return Transaction{}, apperrors.Validation("transaction id and deleted by user id are required")
	}
	item, err := s.repo.SoftDelete(ctx, input)
	return item, apperrors.WrapInternal("delete transaction", err)
}

func (s *Service) DeleteBatch(ctx context.Context, ids []int64, deletedByUserID int64, reason *string) BulkResult {
	return runBulk(ids, knownID, func(id int64) (int64, error) {
		item, err := s.SoftDelete(ctx, DeleteInput{ID: id, DeletedByUserID: deletedByUserID, Reason: reason})
		return item.ID, err
	})
}

func (s *Service) Restore(ctx context.Context, input RestoreInput) (Transaction, error) {
	if input.ID == 0 || input.RestoredByUserID == 0 {
		return Transaction{}, apperrors.Validation("transaction id and restored by user id are required")
	}
	item, err := s.repo.Restore(ctx, input)
	return item, apperrors.WrapInternal("restore transaction", err)
}

func (s *Service) RestoreBatch(ctx context.Context, ids []int64, restoredByUserID int64) BulkResult {
	return runBulk(ids, knownID, func(id int64) (int64, error) {
		item, err := s.Restore(ctx, RestoreInput{ID: id, RestoredByUserID: restoredByUserID})
		return item.ID, err
	})
}

func (s *Service) prepareCreate(ctx context.Context, input CreateInput) (NewTransaction, error) {
	cents, err := ParseCents(input.Amount)
	if err != nil {
		return NewTransaction{}, err
	}
	at, err := resolveCreateDate(input.On, input.At)
	if err != nil {
		return NewTransaction{}, err
	}
	authorID, err := s.identities.ResolveUserID(ctx, input.Author)
	if err != nil {
		return NewTransaction{}, apperrors.Normalize(err)
	}
	categoryID, err := s.categories.ResolveActiveCategoryID(ctx, input.CategoryID, input.CategoryCode)
	if err != nil {
		return NewTransaction{}, apperrors.Normalize(err)
	}
	var month appcash.Date
	if input.BudgetMonth != nil {
		if month, err = budgetMonth(*input.BudgetMonth); err != nil {
			return NewTransaction{}, err
		}
	}
	if err := checkBudgetMonth(month, at); err != nil {
		return NewTransaction{}, err
	}
	var accountID *int64
	if input.Account != nil {
		id, err := s.accounts.ResolveAccountID(ctx, authorID, *input.Account)
		if err != nil {
			return NewTransaction{}, apperrors.Normalize(err)
		}
		accountID = &id
	}
	if err := s.accounts.CheckTransaction(ctx, authorID, accountID, at, nil); err != nil {
		return NewTransaction{}, apperrors.Normalize(err)
	}
	return NewTransaction{AmountCents: cents, TransactionDate: at, BudgetMonth: month, Description: input.Description, Notes: input.Notes, CategoryID: categoryID, HouseholdID: input.HouseholdID, AccountID: accountID, AuthorID: authorID}, nil
}

func (s *Service) prepareUpdate(ctx context.Context, input UpdateInput) (Mutation, error) {
	date, err := resolveUpdateDate(input.On, input.At)
	if err != nil {
		return Mutation{}, err
	}
	mutation := Mutation{TransactionDate: date, Description: input.Description, Notes: input.Notes, HouseholdID: input.HouseholdID}
	if input.Amount != nil {
		cents, err := ParseCents(*input.Amount)
		if err != nil {
			return Mutation{}, err
		}
		mutation.AmountCents = &cents
	}
	if input.BudgetMonth.Present() {
		mutation.BudgetMonth = patch.Clear[appcash.Date]()
		if value := input.BudgetMonth.Value(); value != nil {
			month, err := budgetMonth(*value)
			if err != nil {
				return Mutation{}, err
			}
			mutation.BudgetMonth = patch.Set(month)
		}
	}
	if input.Category.Present() {
		selector := input.Category.Value()
		if selector == nil {
			mutation.CategoryID = patch.Clear[int64]()
		} else {
			categoryID, err := s.categories.ResolveActiveCategoryID(ctx, selector.ID, selector.Code)
			if err != nil {
				return Mutation{}, apperrors.Normalize(err)
			}
			if categoryID == nil {
				mutation.CategoryID = patch.Clear[int64]()
			} else {
				mutation.CategoryID = patch.Set(*categoryID)
			}
		}
	}
	if input.Author != nil {
		authorID, err := s.identities.ResolveUserID(ctx, *input.Author)
		if err != nil {
			return Mutation{}, apperrors.Normalize(err)
		}
		mutation.AuthorID = &authorID
	}
	return mutation, s.checkMerged(ctx, input, &mutation)
}

// checkMerged checks an update that moves a transaction between accounts, days,
// months or people against what is stored. Any other edit needs no check.
func (s *Service) checkMerged(ctx context.Context, input UpdateInput, mutation *Mutation) error {
	moved := input.Account.Present() || mutation.AuthorID != nil || mutation.TransactionDate != nil
	if !moved && mutation.BudgetMonth.Value() == nil {
		return nil
	}
	existing, err := s.repo.Get(ctx, input.ID, true)
	if err != nil {
		return apperrors.WrapInternal("get transaction", err)
	}
	authorID := existing.AuthorID
	if mutation.AuthorID != nil {
		authorID = *mutation.AuthorID
	}
	if input.Account.Present() {
		mutation.AccountID = patch.Clear[int64]()
		if selector := input.Account.Value(); selector != nil {
			id, err := s.accounts.ResolveAccountID(ctx, authorID, *selector)
			if err != nil {
				return apperrors.Normalize(err)
			}
			mutation.AccountID = patch.Set(id)
		}
	}
	merged := mutation.Apply(existing)
	if err := checkBudgetMonth(merged.BudgetMonth, merged.TransactionDate); err != nil || !moved {
		return err
	}
	return apperrors.Normalize(s.accounts.CheckTransaction(ctx, authorID, merged.AccountID, merged.TransactionDate, existing.AccountID))
}

func resolveCreateDate(on string, at *time.Time) (time.Time, error) {
	if on != "" && at != nil {
		return time.Time{}, apperrors.Validation("give on (YYYY-MM-DD) or at (RFC3339), not both")
	}
	if on == "" && at == nil {
		return time.Time{}, apperrors.Validation("either on (YYYY-MM-DD) or at (RFC3339) is required")
	}
	if on != "" {
		day := appcash.Date(on)
		if !day.Valid() {
			return time.Time{}, apperrors.Validation(fmt.Sprintf("on must be a date like 2027-01-31; got %q", on))
		}
		return appcash.Noon(day), nil
	}
	if at.IsZero() {
		return time.Time{}, apperrors.Validation("at must be a valid RFC3339 timestamp")
	}
	return *at, nil
}

func resolveUpdateDate(on *string, at *time.Time) (*time.Time, error) {
	if on != nil && at != nil {
		return nil, apperrors.Validation("give on (YYYY-MM-DD) or at (RFC3339), not both")
	}
	if on != nil {
		day := appcash.Date(*on)
		if !day.Valid() {
			return nil, apperrors.Validation(fmt.Sprintf("on must be a date like 2027-01-31; got %q", *on))
		}
		noon := appcash.Noon(day)
		return &noon, nil
	}
	if at != nil {
		if at.IsZero() {
			return nil, apperrors.Validation("at must be a valid RFC3339 timestamp")
		}
		value := *at
		return &value, nil
	}
	return nil, nil
}

func budgetMonth(value string) (appcash.Date, error) {
	month, ok := appcash.ParseMonth(value)
	if !ok {
		return "", apperrors.Validation("budget month is a month like 2027-03")
	}
	return month, nil
}

// checkBudgetMonth refuses a month more than a year from the date: a mistyped
// year would hide the spending in a budget nobody looks at.
func checkBudgetMonth(month appcash.Date, at time.Time) error {
	paid := appcash.DateOf(at).MonthStart()
	if month != "" && (month < paid.AddMonths(-12) || month > paid.AddMonths(12)) {
		return apperrors.Validation(fmt.Sprintf("budget month %s is more than a year from the transaction date %s", month[:7], appcash.DateOf(at)))
	}
	return nil
}

func runBulk[T any](inputs []T, known func(T) *int64, action func(T) (int64, error)) BulkResult {
	result := BulkResult{Succeeded: make([]Succeeded, 0, len(inputs)), Failed: make([]Failed, 0)}
	for index, input := range inputs {
		id, err := action(input)
		if err != nil {
			result.Failed = append(result.Failed, Failed{Index: index, ID: known(input), Error: err})
			continue
		}
		result.Succeeded = append(result.Succeeded, Succeeded{Index: index, ID: id})
	}
	return result
}

func knownID(id int64) *int64 {
	if id == 0 {
		return nil
	}
	return &id
}
