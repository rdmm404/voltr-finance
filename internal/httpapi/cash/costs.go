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
	accounts, err := h.service.ListAccounts(ctx, userID)
	if err != nil {
		return result, err
	}
	for _, v := range accounts {
		result.accounts[v.ID] = v.Name
	}
	categories, err := h.categories.List(ctx, true)
	for _, v := range categories {
		result.categories[v.ID] = v.Code
	}
	return result, err
}

func (l labels) account(id *int64) string {
	if id == nil {
		return ""
	}
	return l.accounts[*id]
}

func (l labels) cost(item appcash.PlannedCost) api.PlannedCost {
	result := api.PlannedCost{
		ID: item.ID, Name: item.Name, Amount: money(item.AmountCents), FirstDueOn: string(item.FirstDueOn),
		EveryMonths: item.EveryMonths, EndsOn: string(item.EndsOn), HouseholdID: item.HouseholdID,
		FromAccount: l.account(item.PaidFromAccountID), BudgetMonthOffset: item.BudgetMonthOffset,
		Confidence: string(item.Confidence), Notes: item.Notes,
	}
	if item.CategoryID != nil {
		result.Category = l.categories[*item.CategoryID]
	}
	return result
}

func (l labels) occurrence(cost appcash.PlannedCost, item appcash.Occurrence, today appcash.Date) api.Occurrence {
	date, amount, account := item.DueOn, cost.AmountCents, cost.PaidFromAccountID
	if item.MovedTo != "" {
		date = item.MovedTo
	}
	if item.AmountCents != nil {
		amount = *item.AmountCents
	}
	if item.PaidFromAccountID != nil {
		account = item.PaidFromAccountID
	}
	return api.Occurrence{
		Cost: cost.Name, DueOn: string(item.DueOn), Date: string(date), Amount: money(amount), Status: string(item.Status),
		Overdue: item.Status == appcash.Expected && date < today,
		PaidOn:  string(item.PaidOn), PaidAt: item.PaidAt, FromAccount: l.account(account), TransactionID: item.TransactionID,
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
func (h *Handler) findOccurrence(ctx context.Context, userID int64, cost appcash.PlannedCost, dueOn appcash.Date) (appcash.Occurrence, error) {
	to := min(max(dueOn, h.today()).AddDays(400), h.today().AddDays(maxAheadDays))
	items, err := h.service.ListOccurrences(ctx, userID, appcash.Ref{ID: cost.ID}, to)
	if err != nil {
		return appcash.Occurrence{}, err
	}
	for _, item := range items {
		if item.DueOn == dueOn {
			return item, nil
		}
	}
	for _, item := range items {
		if item.MovedTo == dueOn {
			return item, apperrors.Validation(fmt.Sprintf("%s was moved to %s; use its original due date %s", cost.Name, dueOn, item.DueOn))
		}
	}
	// The last date before and the two after are the likely intentions.
	i, _ := slices.BinarySearchFunc(items, dueOn, func(o appcash.Occurrence, d appcash.Date) int { return strings.Compare(string(o.DueOn), string(d)) })
	near := []string{}
	for _, item := range items[max(i-1, 0):min(i+2, len(items))] {
		near = append(near, string(item.DueOn))
	}
	message := fmt.Sprintf("%s is not due on %s", cost.Name, dueOn)
	if len(near) > 0 {
		message += "; nearby due dates: " + strings.Join(near, ", ")
	}
	return appcash.Occurrence{}, apperrors.Validation(message)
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
	return names.occurrence(cost, after, h.today()), err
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
			result = append(result, names.cost(item))
		}
	}
	h.reply(w, request, http.StatusOK, result, err)
}

// costByID reads a cost back after a write.
func (h *Handler) costByID(ctx context.Context, userID, id int64) (api.PlannedCost, error) {
	items, err := h.service.ListPlannedCosts(ctx, userID)
	if err != nil {
		return api.PlannedCost{}, err
	}
	i := slices.IndexFunc(items, func(item appcash.PlannedCost) bool { return item.ID == id })
	if i < 0 {
		return api.PlannedCost{}, apperrors.Internal(fmt.Errorf("cost missing after write"))
	}
	names, err := h.labels(ctx, userID)
	return names.cost(items[i]), err
}

func (h *Handler) addCost(w http.ResponseWriter, request *http.Request) {
	var body api.CreatePlannedCostRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	result, err := h.createCost(request.Context(), body)
	h.reply(w, request, http.StatusCreated, result, err)
}

func (h *Handler) createCost(ctx context.Context, body api.CreatePlannedCostRequest) (api.PlannedCost, error) {
	input := appcash.PlannedCostInput{
		Name: body.Name, EveryMonths: body.EveryMonths, CategoryCode: body.Category, HouseholdID: body.HouseholdID,
		BudgetMonthOffset: body.BudgetMonthOffset, Confidence: appcash.Confidence(body.Confidence), Notes: body.Notes,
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
	if body.FromAccount != "" {
		input.PaidFrom = &appcash.Ref{Name: body.FromAccount}
	}
	created, err := h.service.AddPlannedCost(ctx, body.UserID, input)
	if err != nil {
		if body.FromAccount != "" {
			err = h.unknownAccount(ctx, body.UserID, err, body.FromAccount)
		}
		return api.PlannedCost{}, err
	}
	return h.costByID(ctx, body.UserID, created.ID)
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
	if edit.EveryMonths, err = field(body.EveryMonths, body.ClearEveryMonths, "everyMonths"); err != nil {
		return edit, err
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
	if body.Confidence != nil {
		edit.Confidence = patch.Set(appcash.Confidence(*body.Confidence))
	}
	if body.Notes != nil {
		edit.Notes = patch.Set(*body.Notes)
	}
	return edit, nil
}

func (h *Handler) editCost(ctx context.Context, body api.UpdatePlannedCostRequest) (api.PlannedCost, error) {
	unchanged := api.UpdatePlannedCostRequest{UserID: body.UserID, Cost: body.Cost}
	if body == unchanged {
		return api.PlannedCost{}, apperrors.Validation("give at least one thing to change")
	}
	edit, err := h.costPatch(ctx, body)
	if err != nil {
		return api.PlannedCost{}, err
	}
	cost, err := h.resolveCost(ctx, body.UserID, body.Cost)
	if err != nil {
		return api.PlannedCost{}, err
	}
	if err := h.service.EditPlannedCost(ctx, body.UserID, appcash.Ref{ID: cost.ID}, edit); err != nil {
		if body.FromAccount != nil {
			err = h.unknownAccount(ctx, body.UserID, err, *body.FromAccount)
		}
		return api.PlannedCost{}, err
	}
	return h.costByID(ctx, body.UserID, cost.ID)
}

func (h *Handler) endCost(w http.ResponseWriter, request *http.Request) {
	var body api.EndPlannedCostRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	ctx := request.Context()
	var result api.PlannedCost
	var cost appcash.PlannedCost
	last, err := requiredDate("lastOn", body.LastOn)
	if err == nil {
		cost, err = h.resolveCost(ctx, body.UserID, body.Cost)
	}
	if err == nil {
		err = h.service.EndPlannedCost(ctx, body.UserID, appcash.Ref{ID: cost.ID}, last)
	}
	if err == nil {
		result, err = h.costByID(ctx, body.UserID, cost.ID)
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
	costs, err := h.service.ListPlannedCosts(ctx, userID)
	if err != nil {
		return nil, err
	}
	names, err := h.labels(ctx, userID)
	if err != nil {
		return nil, err
	}
	result := []api.Occurrence{}
	for _, cost := range costs {
		items, err := h.service.ListOccurrences(ctx, userID, appcash.Ref{ID: cost.ID}, to)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			mapped := names.occurrence(cost, item, h.today())
			if item.Status == appcash.Expected && mapped.Date <= string(to) {
				result = append(result, mapped)
			}
		}
	}
	slices.SortStableFunc(result, func(a, b api.Occurrence) int { return strings.Compare(a.Date, b.Date) })
	return result, nil
}

func (h *Handler) payCost(w http.ResponseWriter, request *http.Request) {
	var body api.PayOccurrenceRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	ctx := request.Context()
	var result api.Occurrence
	payment := appcash.Payment{TransactionID: body.TransactionID}
	var err error
	payment.When, err = when(body.On, body.At)
	if err == nil && body.Amount != nil {
		var cents int64
		cents, err = parseMoney("amount", *body.Amount)
		payment.AmountCents = &cents
	}
	if body.FromAccount != "" {
		payment.Account = &appcash.Ref{Name: body.FromAccount}
	}
	if err == nil {
		result, err = h.markCost(ctx, body.UserID, body.Cost, body.DueOn, func(ref appcash.Ref, dueOn appcash.Date) error {
			err := h.service.PayOccurrence(ctx, body.UserID, ref, dueOn, payment)
			if err != nil && body.FromAccount != "" {
				err = h.unknownAccount(ctx, body.UserID, err, body.FromAccount)
			}
			return err
		})
	}
	h.reply(w, request, http.StatusOK, result, err)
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
	if body.TransactionID < 1 {
		h.support.Fail(w, request, apperrors.Validation("transactionId is required"))
		return
	}
	ctx := request.Context()
	result, err := h.markCost(ctx, body.UserID, body.Cost, body.DueOn, func(ref appcash.Ref, dueOn appcash.Date) error {
		return h.service.LinkTransaction(ctx, body.UserID, ref, dueOn, body.TransactionID)
	})
	h.reply(w, request, http.StatusOK, result, err)
}
