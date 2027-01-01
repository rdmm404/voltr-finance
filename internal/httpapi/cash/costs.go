package cash

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"rdmm404/voltr-finance/internal/api"
	appcash "rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/patch"
)

// ListOccurrences reaches at most this far.
const maxAheadDays = 1100

// labels names the accounts and categories costs refer to.
type labels struct {
	accounts   map[int64]string
	categories map[int64]string
}

func (h *Handler) labels(ctx context.Context, userID int64) (labels, error) {
	result := labels{accounts: map[int64]string{}, categories: map[int64]string{}}
	var err error
	if result.accounts, err = h.accountNames(ctx, userID); err != nil {
		return result, err
	}
	categories, err := h.categories.List(ctx, true)
	for _, v := range categories {
		result.categories[v.ID] = v.Code
	}
	return result, err
}

// position names the accounts in a part of the position.
func (l labels) position() names { return names{accounts: l.accounts} }

func (l labels) account(id *int64) string {
	if id == nil {
		return ""
	}
	return l.accounts[*id]
}

func (l labels) cost(item appcash.PlannedCost, today appcash.Date) api.PlannedCost {
	result := api.PlannedCost{
		ID: item.ID, Name: item.Name, Kind: string(item.Kind), Amount: money(item.PriceOn(max(today, item.FirstDueOn))),
		Rough: item.Varies, FirstDueOn: string(item.FirstDueOn), EndsOn: string(item.EndsOn), HouseholdID: item.HouseholdID,
		StatementNames: item.Statement, SaveUp: item.SaveUp, SaveFrom: month(item.SaveFrom),
		FromAccount: l.account(item.PaidFromAccountID), BudgetMonthOffset: item.BudgetMonthOffset,
		Notes: item.Notes,
	}
	if item.CategoryID != nil {
		result.Category = l.categories[*item.CategoryID]
	}
	if item.Every != nil {
		result.Every = &api.Every{Count: item.Every.Count, Unit: string(item.Every.Unit)}
	}
	if len(item.Prices) > 0 {
		result.Prices = append(result.Prices, api.Price{StartsOn: string(item.FirstDueOn), Amount: money(item.AmountCents)})
		for _, price := range item.Prices {
			result.Prices = append(result.Prices, api.Price{StartsOn: string(price.StartsOn), Amount: money(price.AmountCents)})
		}
	}
	return result
}

// saved is a cost after a write, and the budgets that followed.
func (h *Handler) saved(ctx context.Context, userID int64, item appcash.SavedCost) (api.SavedCost, error) {
	names, err := h.labels(ctx, userID)
	result := api.SavedCost{PlannedCost: names.cost(item.PlannedCost, h.today()), BudgetChanges: make([]api.BudgetLineChange, 0, len(item.Budgets)), Remarks: item.Notes}
	for _, change := range item.Budgets {
		result.BudgetChanges = append(result.BudgetChanges, api.BudgetLineChange{
			HouseholdID: change.HouseholdID, Budget: change.Budget, Month: string(change.Month)[:7], Line: change.Line,
			Before: money(change.BeforeCents), After: money(change.AfterCents), Recurring: money(change.RecurringCents),
		})
	}
	return result, err
}

func (l labels) occurrence(item appcash.CostItem, today appcash.Date) api.Occurrence {
	return api.Occurrence{
		Cost: item.Name, Kind: string(item.Kind), DueOn: string(item.DueOn), Date: string(item.Date), Amount: money(item.AmountCents), Status: string(item.Status),
		Overdue: item.Status == appcash.Expected && item.Date < today,
		Paid:    money(item.PaidCents), PaidOn: string(item.PaidOn), FromAccount: l.account(item.PaidFromAccountID),
		TransactionIDs: item.TransactionIDs, MoreComing: item.MoreComing,
	}
}

// resolveCost finds a cost by name; one that has not ended wins.
func (h *Handler) resolveCost(ctx context.Context, userID int64, name string) (appcash.PlannedCost, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return appcash.PlannedCost{}, apperrors.Validation("cost is required")
	}
	items, err := h.service.ListPlannedCosts(ctx, userID)
	if err != nil {
		return appcash.PlannedCost{}, err
	}
	var found *appcash.PlannedCost
	known := []string{}
	for i, item := range items {
		if item.EndsOn == "" || item.EndsOn >= h.today() {
			known = append(known, item.Name)
		}
		if strings.EqualFold(item.Name, name) && (found == nil || item.EndsOn == "") {
			found = &items[i]
		}
	}
	if found == nil {
		return appcash.PlannedCost{}, notFoundAmong("planned cost", name, known)
	}
	return *found, nil
}

// findOccurrence returns one due date, or says which dates would work.
func (h *Handler) findOccurrence(ctx context.Context, userID int64, cost appcash.PlannedCost, dueOn appcash.Date) (appcash.CostItem, error) {
	to := min(max(dueOn, h.today()).AddDays(400), h.today().AddDays(maxAheadDays))
	items, err := h.service.Dues(ctx, userID, &appcash.Ref{ID: cost.ID}, to)
	if err != nil {
		return appcash.CostItem{}, err
	}
	for _, item := range items {
		if item.DueOn == dueOn {
			return item, nil
		}
	}
	for _, item := range items {
		if item.Date == dueOn {
			return item, apperrors.Validation(fmt.Sprintf("%s was moved to %s; use its original due date %s", cost.Name, dueOn, item.DueOn))
		}
	}
	byDue := slices.SortedFunc(slices.Values(items), func(a, b appcash.CostItem) int { return strings.Compare(string(a.DueOn), string(b.DueOn)) })
	// The last date before and the two after are the likely intentions.
	i, _ := slices.BinarySearchFunc(byDue, dueOn, func(o appcash.CostItem, d appcash.Date) int { return strings.Compare(string(o.DueOn), string(d)) })
	near := []string{}
	for _, item := range byDue[max(i-1, 0):min(i+2, len(byDue))] {
		near = append(near, string(item.DueOn))
	}
	message := fmt.Sprintf("%s is not due on %s", cost.Name, dueOn)
	if len(near) > 0 {
		message += "; nearby due dates: " + strings.Join(near, ", ")
	}
	return appcash.CostItem{}, apperrors.Validation(message)
}

// markCost applies a write to one due date and returns it as it now stands.
func (h *Handler) markCost(ctx context.Context, userID int64, name, dueValue string, write func(appcash.Ref, appcash.Date) error) (api.Occurrence, error) {
	dueOn, err := requiredDate("dueOn", dueValue)
	if err != nil {
		return api.Occurrence{}, err
	}
	cost, err := h.resolveCost(ctx, userID, name)
	if err != nil {
		return api.Occurrence{}, err
	}
	// This names the nearby due dates when the day is not one.
	if _, err := h.findOccurrence(ctx, userID, cost, dueOn); err != nil {
		return api.Occurrence{}, err
	}
	if err := write(appcash.Ref{ID: cost.ID}, dueOn); err != nil {
		return api.Occurrence{}, err
	}
	after, err := h.findOccurrence(ctx, userID, cost, dueOn)
	if err != nil {
		return api.Occurrence{}, err
	}
	names, err := h.labels(ctx, userID)
	return names.occurrence(after, h.today()), err
}

func (h *Handler) listCosts(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	ctx := request.Context()
	items, err := h.service.ListPlannedCosts(ctx, userID)
	result := make([]api.PlannedCost, 0, len(items))
	if err == nil {
		var names labels
		names, err = h.labels(ctx, userID)
		for _, item := range items {
			result = append(result, names.cost(item, h.today()))
		}
	}
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) addCost(w http.ResponseWriter, request *http.Request) {
	var body api.CreatePlannedCostRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	result, err := h.createCost(request.Context(), body)
	h.reply(w, request, http.StatusCreated, result, err)
}

// monthStart reads a month like 2027-03, or nothing.
func monthStart(field, value string) (appcash.Date, error) {
	if value == "" {
		return "", nil
	}
	first := appcash.Date(value + "-01")
	if !first.Valid() {
		return "", apperrors.Validation(field + " is a month like 2027-03")
	}
	return first, nil
}

func every(value *api.Every) *appcash.Every {
	if value == nil {
		return nil
	}
	return &appcash.Every{Count: value.Count, Unit: appcash.Unit(value.Unit)}
}

func (h *Handler) createCost(ctx context.Context, body api.CreatePlannedCostRequest) (api.SavedCost, error) {
	input := appcash.PlannedCostInput{
		Name: body.Name, Kind: appcash.CostKind(body.Kind), Varies: body.Rough, Every: every(body.Every),
		CategoryCode: body.Category, HouseholdID: body.HouseholdID, Statement: body.StatementNames, SaveUp: body.SaveUp,
		AlreadyInBudget:   body.AlreadyInBudget,
		BudgetMonthOffset: body.BudgetMonthOffset, Notes: body.Notes,
	}
	var err error
	if input.AmountCents, err = parseMoney("amount", body.Amount); err != nil {
		return api.SavedCost{}, err
	}
	if input.FirstDueOn, err = requiredDate("firstDueOn", body.FirstDueOn); err != nil {
		return api.SavedCost{}, err
	}
	if input.EndsOn, err = date("endsOn", body.EndsOn); err != nil {
		return api.SavedCost{}, err
	}
	if input.SaveFrom, err = monthStart("saveFrom", body.SaveFrom); err != nil {
		return api.SavedCost{}, err
	}
	if body.FromAccount != "" {
		input.PaidFrom = &appcash.Ref{Name: body.FromAccount}
	}
	created, err := h.service.AddPlannedCost(ctx, body.UserID, input)
	if err != nil {
		if body.FromAccount != "" {
			err = h.unknownAccount(ctx, body.UserID, err, body.FromAccount)
		}
		return api.SavedCost{}, err
	}
	return h.saved(ctx, body.UserID, created)
}

func (h *Handler) updateCost(w http.ResponseWriter, request *http.Request) {
	var body api.UpdatePlannedCostRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	result, err := h.editCost(request.Context(), body)
	h.reply(w, request, http.StatusOK, result, err)
}

func field[T any](value *T, clear bool, name string) (patch.Field[T], error) {
	if value != nil && clear {
		return patch.Field[T]{}, apperrors.Validation("set " + name + " or clear it, not both")
	}
	if clear {
		return patch.Clear[T](), nil
	}
	if value != nil {
		return patch.Set(*value), nil
	}
	return patch.Unchanged[T](), nil
}

func (h *Handler) categoryID(ctx context.Context, code string) (int64, error) {
	items, err := h.categories.List(ctx, false)
	if err != nil {
		return 0, err
	}
	known := []string{}
	for _, item := range items {
		if strings.EqualFold(item.Code, code) {
			return item.ID, nil
		}
		known = append(known, item.Code)
	}
	return 0, notFoundAmong("category", code, known)
}

func (h *Handler) costPatch(ctx context.Context, body api.UpdatePlannedCostRequest) (appcash.PlannedCostPatch, error) {
	var edit appcash.PlannedCostPatch
	var err error
	if body.Name != nil {
		edit.Name = patch.Set(*body.Name)
	}
	if body.Amount != nil {
		amount, err := parseMoney("amount", *body.Amount)
		if err != nil {
			return edit, err
		}
		edit.AmountCents = patch.Set(amount)
	}
	if body.FirstDueOn != nil {
		due, err := requiredDate("firstDueOn", *body.FirstDueOn)
		if err != nil {
			return edit, err
		}
		edit.FirstDueOn = patch.Set(due)
	}
	if body.Kind != nil {
		edit.Kind = patch.Set(appcash.CostKind(*body.Kind))
	}
	if edit.PriceFrom, err = date("priceFrom", body.PriceFrom); err != nil {
		return edit, err
	}
	if body.PriceFrom != "" && body.Amount == nil {
		return edit, apperrors.Validation("priceFrom says when a new amount starts; give the amount too")
	}
	if body.Rough != nil {
		edit.Varies = patch.Set(*body.Rough)
	}
	if edit.Every, err = field(every(body.Every), body.ClearEvery, "every"); err != nil {
		return edit, err
	}
	if edit.SaveUp, err = field(body.SaveUp, body.ClearSaveUp, "saveUp"); err != nil {
		return edit, err
	}
	if body.SaveFrom != nil {
		from, err := monthStart("saveFrom", *body.SaveFrom)
		if err != nil {
			return edit, err
		}
		edit.SaveFrom = patch.Set(from)
	}
	if body.StatementNames != nil {
		edit.Statement = patch.Set(*body.StatementNames)
	}
	if body.EndsOn != nil {
		ends, err := date("endsOn", *body.EndsOn)
		if err != nil {
			return edit, err
		}
		edit.EndsOn = patch.Set(ends)
		if ends == "" {
			edit.EndsOn = patch.Clear[appcash.Date]()
		}
	}
	var categoryID *int64
	if body.Category != nil {
		id, err := h.categoryID(ctx, *body.Category)
		if err != nil {
			return edit, err
		}
		categoryID = &id
	}
	if edit.CategoryID, err = field(categoryID, body.ClearCategory, "category"); err != nil {
		return edit, err
	}
	if edit.HouseholdID, err = field(body.HouseholdID, body.ClearHouseholdID, "householdId"); err != nil {
		return edit, err
	}
	if body.BudgetMonthOffset != nil {
		edit.BudgetMonthOffset = patch.Set(*body.BudgetMonthOffset)
	}
	// A household and a budget month only mean something with a category.
	if body.ClearCategory {
		edit.HouseholdID, edit.BudgetMonthOffset = patch.Clear[int64](), patch.Clear[int]()
	}
	var account *appcash.Ref
	if body.FromAccount != nil {
		account = &appcash.Ref{Name: *body.FromAccount}
	}
	if edit.PaidFrom, err = field(account, body.ClearFromAccount, "fromAccount"); err != nil {
		return edit, err
	}
	if body.Notes != nil {
		edit.Notes = patch.Set(*body.Notes)
	}
	return edit, nil
}

func (h *Handler) editCost(ctx context.Context, body api.UpdatePlannedCostRequest) (api.SavedCost, error) {
	unchanged := api.UpdatePlannedCostRequest{UserID: body.UserID, Cost: body.Cost}
	if body == unchanged {
		return api.SavedCost{}, apperrors.Validation("give at least one thing to change")
	}
	edit, err := h.costPatch(ctx, body)
	if err != nil {
		return api.SavedCost{}, err
	}
	cost, err := h.resolveCost(ctx, body.UserID, body.Cost)
	if err != nil {
		return api.SavedCost{}, err
	}
	item, err := h.service.EditPlannedCost(ctx, body.UserID, appcash.Ref{ID: cost.ID}, edit)
	if err != nil {
		if body.FromAccount != nil {
			err = h.unknownAccount(ctx, body.UserID, err, *body.FromAccount)
		}
		return api.SavedCost{}, err
	}
	return h.saved(ctx, body.UserID, item)
}

func (h *Handler) endCost(w http.ResponseWriter, request *http.Request) {
	var body api.EndPlannedCostRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	ctx := request.Context()
	var result api.SavedCost
	var cost appcash.PlannedCost
	var item appcash.SavedCost
	last, err := requiredDate("lastOn", body.LastOn)
	if err == nil {
		cost, err = h.resolveCost(ctx, body.UserID, body.Cost)
	}
	if err == nil {
		item, err = h.service.EndPlannedCost(ctx, body.UserID, appcash.Ref{ID: cost.ID}, last)
	}
	if err == nil {
		result, err = h.saved(ctx, body.UserID, item)
	}
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) upcoming(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	result, err := h.unpaid(request.Context(), userID, request.URL.Query().Get("to"))
	h.reply(w, request, http.StatusOK, result, err)
}

// unpaid lists what is still owed up to a day, overdue included, 60 days ahead
// by default.
func (h *Handler) unpaid(ctx context.Context, userID int64, toValue string) ([]api.Occurrence, error) {
	to, err := date("to", toValue)
	if err != nil {
		return nil, err
	}
	if to == "" {
		to = h.today().AddDays(60)
	}
	items, err := h.service.Dues(ctx, userID, nil, to)
	if err != nil {
		return nil, err
	}
	names, err := h.labels(ctx, userID)
	if err != nil {
		return nil, err
	}
	result := []api.Occurrence{}
	for _, item := range items {
		if item.Status == appcash.Expected && item.Date <= to {
			result = append(result, names.occurrence(item, h.today()))
		}
	}
	slices.SortStableFunc(result, func(a, b api.Occurrence) int { return strings.Compare(a.Date, b.Date) })
	return result, nil
}

func (h *Handler) skipCost(w http.ResponseWriter, request *http.Request) {
	var body api.OccurrenceRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	ctx := request.Context()
	result, err := h.markCost(ctx, body.UserID, body.Cost, body.DueOn, func(ref appcash.Ref, dueOn appcash.Date) error {
		return h.service.SkipOccurrence(ctx, body.UserID, ref, dueOn)
	})
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) undoCost(w http.ResponseWriter, request *http.Request) {
	var body api.OccurrenceRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	ctx := request.Context()
	result, err := h.markCost(ctx, body.UserID, body.Cost, body.DueOn, func(ref appcash.Ref, dueOn appcash.Date) error {
		return h.service.UndoOccurrence(ctx, body.UserID, ref, dueOn)
	})
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) changeCost(w http.ResponseWriter, request *http.Request) {
	var body api.ChangeOccurrenceRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	ctx := request.Context()
	var result api.Occurrence
	var amount *int64
	movedTo, err := date("movedTo", body.MovedTo)
	given := body.MovedTo != "" || body.Amount != nil
	if err == nil && given == body.Reset {
		err = apperrors.Validation("give movedTo, amount or both, or reset alone")
	}
	if err == nil && body.Amount != nil {
		var cents int64
		cents, err = parseMoney("amount", *body.Amount)
		amount = &cents
	}
	if err == nil {
		result, err = h.markCost(ctx, body.UserID, body.Cost, body.DueOn, func(ref appcash.Ref, dueOn appcash.Date) error {
			if body.Reset {
				return h.service.ResetOccurrence(ctx, body.UserID, ref, dueOn)
			}
			return h.service.ChangeOccurrence(ctx, body.UserID, ref, dueOn, movedTo, amount)
		})
	}
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) linkCost(w http.ResponseWriter, request *http.Request) {
	var body api.LinkTransactionRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	ctx := request.Context()
	result, err := h.markCost(ctx, body.UserID, body.Cost, body.DueOn, func(ref appcash.Ref, dueOn appcash.Date) error {
		return h.service.LinkTransactions(ctx, body.UserID, ref, dueOn, appcash.Link{TransactionIDs: body.TransactionIDs, Close: body.Close, More: body.More})
	})
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) unlinkCost(w http.ResponseWriter, request *http.Request) {
	var body api.UnlinkTransactionRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	ctx := request.Context()
	result, err := h.markCost(ctx, body.UserID, body.Cost, body.DueOn, func(ref appcash.Ref, dueOn appcash.Date) error {
		return h.service.UnlinkTransactions(ctx, body.UserID, ref, dueOn, body.TransactionIDs)
	})
	h.reply(w, request, http.StatusOK, result, err)
}

// ---- bills and subscriptions ----

func (h *Handler) recurring(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	households, ok := h.queryHouseholds(w, request, userID)
	if !ok {
		return
	}
	ctx := request.Context()
	items, err := h.service.Recurring(ctx, userID, households)
	if err != nil {
		h.support.Fail(w, request, err)
		return
	}
	names, err := h.labels(ctx, userID)
	accounts := names.position()
	result := api.RecurringPayments{Payments: make([]api.RecurringPayment, 0, len(items))}
	var month, year int64
	for _, item := range items {
		payment := api.RecurringPayment{
			PlannedCost: names.cost(item.PlannedCost, h.today()), State: string(item.State),
			NextDueOn: string(item.NextDueOn), NextAmount: money(item.PriceCents), DueOn: string(item.DueOn),
			LastPaidOn: string(item.LastPaidOn), PerMonth: money(item.MonthCents), PerYear: money(item.YearCents), NoBudgetLine: item.NoBudgetLine,
		}
		if item.PaidSoFar != 0 {
			payment.PaidSoFar = money(item.PaidSoFar)
		}
		if item.LastPaidOn != "" {
			payment.LastPaid = money(item.LastPaid)
		}
		if item.Saved != nil {
			bill := accounts.savedBill(*item.Saved)
			payment.Saved = &bill
		}
		month, year = month+item.MonthCents, year+item.YearCents
		result.Payments = append(result.Payments, payment)
	}
	result.PerMonth, result.PerYear = money(month), money(year)
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) suggestions(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	ctx := request.Context()
	items, err := h.service.Suggestions(ctx, userID)
	if err != nil {
		h.support.Fail(w, request, err)
		return
	}
	names, err := h.labels(ctx, userID)
	result := make([]api.SuggestedPayment, 0, len(items))
	for _, item := range items {
		suggestion := api.SuggestedPayment{
			Name: item.Name, Amount: money(item.AmountCents), Rough: item.Varies, Every: api.Every{Count: item.Every.Count, Unit: string(item.Every.Unit)},
			LastOn: string(item.LastOn), NextDueOn: string(item.NextDueOn), Charges: item.Charges, HouseholdID: item.HouseholdID,
			FromAccount: names.account(item.AccountID), TransactionIDs: item.IDs,
		}
		if item.CategoryID != nil {
			suggestion.Category = names.categories[*item.CategoryID]
		}
		result = append(result, suggestion)
	}
	h.reply(w, request, http.StatusOK, result, err)
}

// ---- saving ahead ----

func (h *Handler) postponeCost(w http.ResponseWriter, request *http.Request) {
	var body api.PostponeRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	result, err := h.postpone(request.Context(), body)
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) postpone(ctx context.Context, body api.PostponeRequest) (api.PostponedSaving, error) {
	if err := h.requireMember(ctx, body.UserID, body.HouseholdIDs); err != nil {
		return api.PostponedSaving{}, err
	}
	cost, err := h.resolveCost(ctx, body.UserID, body.Cost)
	if err != nil {
		return api.PostponedSaving{}, err
	}
	item, err := h.service.PostponeSaving(ctx, body.UserID, body.HouseholdIDs, appcash.Ref{ID: cost.ID}, appcash.Postpone{Spread: body.Spread, Undo: body.Undo, Save: body.Save})
	if err != nil {
		return api.PostponedSaving{}, err
	}
	side := func(s appcash.PostponedSide) api.PostponeSide {
		return api.PostponeSide{
			Target: money(s.TargetCents), HeldInChequing: money(s.HeldCents), NextTarget: money(s.NextCents), ShareAfter: money(s.ShareCents),
			FreeToSpend: optionalMoney(s.FreeCents), NextMonthLeft: optionalMoney(s.LeftCents),
		}
	}
	return api.PostponedSaving{
		Cost: item.Cost.Name, DueOn: string(item.DueOn), Saved: item.Saved, NextMonth: month(item.Next),
		Before: side(item.Before), After: side(item.After),
	}, nil
}
