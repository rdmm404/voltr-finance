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
	"rdmm404/voltr-finance/internal/httpapi"
)

// ListOccurrences reaches at most this far.
const maxAheadDays = 1100

// labels names the accounts and categories costs refer to.
type labels struct {
	accounts   map[int64]string
	closed     map[int64]bool
	categories map[int64]string
}

func (h *Handler) labels(ctx context.Context, userID int64) (labels, error) {
	result := labels{closed: map[int64]bool{}, categories: map[int64]string{}}
	accounts, err := h.service.ListAccounts(ctx, userID)
	if err != nil {
		return result, err
	}
	result.accounts = appcash.Names(accounts)
	for _, v := range accounts {
		result.closed[v.ID] = v.ClosedOn != ""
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

// pocket names where a cost is saved up. That of a cost that is done is closed.
func (l labels) pocket(id *int64) string {
	if id == nil || l.closed[*id] {
		return ""
	}
	return l.accounts[*id]
}

func (l labels) pocketID(id *int64) *int64 {
	if id == nil || l.closed[*id] {
		return nil
	}
	return id
}

func (l labels) cost(item appcash.PlannedCost, today appcash.Date) api.PlannedCost {
	result := api.PlannedCost{
		ID: item.ID, Name: item.Name, Kind: string(item.Kind), Amount: money(item.PriceOn(max(today, item.FirstDueOn))),
		Rough: item.Varies, FirstDueOn: string(item.FirstDueOn), EndsOn: string(item.EndsOn), HouseholdID: item.HouseholdID,
		StatementPattern: item.Statement, Pocket: l.pocket(item.PocketID), PocketID: l.pocketID(item.PocketID), SaveUp: item.SaveUp, SaveFrom: month(item.SaveFrom),
		FromAccount: l.account(item.PaidFromAccountID), FromAccountID: item.PaidFromAccountID, BudgetMonthOffset: item.BudgetMonthOffset,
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

func (h *Handler) costReply(ctx context.Context, userID int64, item appcash.PlannedCost) (api.PlannedCost, error) {
	names, err := h.labels(ctx, userID)
	return names.cost(item, h.today()), err
}

func (l labels) occurrence(item appcash.CostItem, today appcash.Date) api.Occurrence {
	return api.Occurrence{
		CostID: item.PlannedCostID, Cost: item.Name, Kind: string(item.Kind), DueOn: string(item.DueOn), Date: string(item.Date), Amount: money(item.AmountCents), Status: string(item.Status),
		Overdue: item.Status == appcash.Expected && item.Date < today,
		Paid:    money(item.PaidCents), PaidOn: string(item.PaidOn), FromAccount: l.account(item.PaidFromAccountID),
		TransactionIDs: item.TransactionIDs, MoreComing: item.MoreComing,
	}
}

func (h *Handler) costByID(ctx context.Context, userID, id int64) (appcash.PlannedCost, error) {
	items, err := h.service.ListPlannedCosts(ctx, userID)
	if err != nil {
		return appcash.PlannedCost{}, err
	}
	i := slices.IndexFunc(items, func(item appcash.PlannedCost) bool { return item.ID == id })
	if i < 0 {
		return appcash.PlannedCost{}, apperrors.NotFound(appcash.CodeNotFound, "planned cost was not found", nil)
	}
	return items[i], nil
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
func (h *Handler) markCost(ctx context.Context, userID, costID int64, dueOn appcash.Date, write func(appcash.Ref, appcash.Date) error) (api.Occurrence, error) {
	cost, err := h.costByID(ctx, userID, costID)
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
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	var body api.CreatePlannedCostRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	result, err := h.createCost(request.Context(), userID, body)
	h.reply(w, request, http.StatusCreated, result, err)
}

// monthStart reads a month like 2027-03, or nothing.
func monthStart(field, value string) (appcash.Date, error) {
	if value == "" {
		return "", nil
	}
	first, ok := appcash.ParseMonth(value)
	if !ok {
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

func (h *Handler) createCost(ctx context.Context, userID int64, body api.CreatePlannedCostRequest) (api.PlannedCost, error) {
	input := appcash.PlannedCostInput{
		Name: body.Name, Kind: appcash.CostKind(body.Kind), Varies: body.Rough, Every: every(body.Every),
		CategoryCode: body.Category, HouseholdID: body.HouseholdID, Statement: body.StatementPattern, SaveUp: body.SaveUp,
		BudgetMonthOffset: body.BudgetMonthOffset, Notes: body.Notes,
	}
	var err error
	if input.AmountCents, err = parseMoney("amount", body.Amount); err != nil {
		return api.PlannedCost{}, err
	}
	if input.FirstDueOn, err = requiredDate("firstDueOn", body.FirstDueOn); err != nil {
		return api.PlannedCost{}, err
	}
	if input.EndsOn, err = date("endsOn", body.EndsOn); err != nil {
		return api.PlannedCost{}, err
	}
	if input.SaveFrom, err = monthStart("saveFrom", body.SaveFrom); err != nil {
		return api.PlannedCost{}, err
	}
	if body.FromAccountID != nil {
		if *body.FromAccountID < 1 {
			return api.PlannedCost{}, apperrors.Validation("fromAccountId must be a positive integer")
		}
		input.PaidFrom = &appcash.Ref{ID: *body.FromAccountID}
	}
	if body.PocketID != nil {
		if *body.PocketID < 1 {
			return api.PlannedCost{}, apperrors.Validation("pocketId must be a positive integer")
		}
		input.Pocket = &appcash.Ref{ID: *body.PocketID}
	}
	created, err := h.service.AddPlannedCost(ctx, userID, input)
	if err != nil {
		return api.PlannedCost{}, err
	}
	return h.costReply(ctx, userID, created)
}

func (h *Handler) updateCost(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	costID, ok := h.pathID(w, request)
	if !ok {
		return
	}
	var body api.UpdatePlannedCostRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	result, err := h.editCost(request.Context(), userID, costID, body)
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
	if body.StatementPattern != nil {
		edit.Statement = patch.Set(*body.StatementPattern)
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
	if body.FromAccountID != nil {
		if *body.FromAccountID < 1 {
			return edit, apperrors.Validation("fromAccountId must be a positive integer")
		}
		account = &appcash.Ref{ID: *body.FromAccountID}
	}
	if edit.PaidFrom, err = field(account, body.ClearFromAccount, "fromAccountId"); err != nil {
		return edit, err
	}
	var pocket *appcash.Ref
	if body.PocketID != nil {
		if *body.PocketID < 1 {
			return edit, apperrors.Validation("pocketId must be a positive integer")
		}
		pocket = &appcash.Ref{ID: *body.PocketID}
	}
	if edit.Pocket, err = field(pocket, body.ClearPocket, "pocketId"); err != nil {
		return edit, err
	}
	if body.Notes != nil {
		edit.Notes = patch.Set(*body.Notes)
	}
	return edit, nil
}

func (h *Handler) editCost(ctx context.Context, userID, costID int64, body api.UpdatePlannedCostRequest) (api.PlannedCost, error) {
	if body == (api.UpdatePlannedCostRequest{}) {
		return api.PlannedCost{}, apperrors.Validation("give at least one thing to change")
	}
	edit, err := h.costPatch(ctx, body)
	if err != nil {
		return api.PlannedCost{}, err
	}
	item, err := h.service.EditPlannedCost(ctx, userID, appcash.Ref{ID: costID}, edit)
	if err != nil {
		return api.PlannedCost{}, err
	}
	return h.costReply(ctx, userID, item)
}

func (h *Handler) endCost(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	costID, ok := h.pathID(w, request)
	if !ok {
		return
	}
	var body api.EndPlannedCostRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	ctx := request.Context()
	var result api.PlannedCost
	var item appcash.PlannedCost
	last, err := requiredDate("lastOn", body.LastOn)
	if err == nil {
		item, err = h.service.EndPlannedCost(ctx, userID, appcash.Ref{ID: costID}, last)
	}
	if err == nil {
		result, err = h.costReply(ctx, userID, item)
	}
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) upcoming(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	costID, err := httpapi.QueryInt64(request, "costId")
	if err != nil {
		httpapi.WriteValidationError(w, err.Error())
		return
	}
	result, err := h.unpaid(request.Context(), userID, costID, request.URL.Query().Get("to"))
	h.reply(w, request, http.StatusOK, result, err)
}

// unpaid lists what is still owed up to a day, overdue included, 60 days ahead
// by default.
func (h *Handler) unpaid(ctx context.Context, userID int64, costID *int64, toValue string) ([]api.Occurrence, error) {
	to, err := date("to", toValue)
	if err != nil {
		return nil, err
	}
	if to == "" {
		to = h.today().AddDays(60)
	}
	var ref *appcash.Ref
	if costID != nil {
		ref = &appcash.Ref{ID: *costID}
	}
	items, err := h.service.Dues(ctx, userID, ref, to)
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
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	costID, ok := h.pathID(w, request)
	if !ok {
		return
	}
	dueOn, ok := h.pathDate(w, request)
	if !ok {
		return
	}
	ctx := request.Context()
	result, err := h.markCost(ctx, userID, costID, dueOn, func(ref appcash.Ref, dueOn appcash.Date) error {
		return h.service.SkipOccurrence(ctx, userID, ref, dueOn)
	})
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) undoCost(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	costID, ok := h.pathID(w, request)
	if !ok {
		return
	}
	dueOn, ok := h.pathDate(w, request)
	if !ok {
		return
	}
	ctx := request.Context()
	result, err := h.markCost(ctx, userID, costID, dueOn, func(ref appcash.Ref, dueOn appcash.Date) error {
		return h.service.UndoOccurrence(ctx, userID, ref, dueOn)
	})
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) changeCost(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	costID, ok := h.pathID(w, request)
	if !ok {
		return
	}
	dueOn, ok := h.pathDate(w, request)
	if !ok {
		return
	}
	var body api.ChangeOccurrenceRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	ctx := request.Context()
	var result api.Occurrence
	var amount *int64
	movedTo, err := date("movedTo", body.MovedTo)
	changed := body.MovedTo != "" || body.Amount != nil
	if err == nil && changed == body.Reset {
		err = apperrors.Validation("give movedTo, amount or both, or reset alone")
	}
	if err == nil && body.Amount != nil {
		var cents int64
		cents, err = parseMoney("amount", *body.Amount)
		amount = &cents
	}
	if err == nil {
		result, err = h.markCost(ctx, userID, costID, dueOn, func(ref appcash.Ref, dueOn appcash.Date) error {
			if body.Reset {
				return h.service.ResetOccurrence(ctx, userID, ref, dueOn)
			}
			return h.service.ChangeOccurrence(ctx, userID, ref, dueOn, movedTo, amount)
		})
	}
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) linkCost(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	costID, ok := h.pathID(w, request)
	if !ok {
		return
	}
	dueOn, ok := h.pathDate(w, request)
	if !ok {
		return
	}
	var body api.LinkTransactionRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	ctx := request.Context()
	result, err := h.markCost(ctx, userID, costID, dueOn, func(ref appcash.Ref, dueOn appcash.Date) error {
		return h.service.LinkTransactions(ctx, userID, ref, dueOn, appcash.Link{TransactionIDs: body.TransactionIDs, Close: body.Close, More: body.More})
	})
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) unlinkCost(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	costID, ok := h.pathID(w, request)
	if !ok {
		return
	}
	dueOn, ok := h.pathDate(w, request)
	if !ok {
		return
	}
	var body api.UnlinkTransactionRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	ctx := request.Context()
	result, err := h.markCost(ctx, userID, costID, dueOn, func(ref appcash.Ref, dueOn appcash.Date) error {
		return h.service.UnlinkTransactions(ctx, userID, ref, dueOn, body.TransactionIDs)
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
			LastPaidOn: string(item.LastPaidOn), PerMonth: money(item.MonthCents), PerYear: money(item.YearCents),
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
