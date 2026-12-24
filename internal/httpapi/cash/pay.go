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

func paySource(item appcash.IncomeSource) api.PaySource {
	return api.PaySource{
		ID: item.ID, Name: item.Name, Frequency: string(item.Frequency), AnchorOn: string(item.AnchorOn),
		SecondDay: item.SecondDay, Amount: money(item.AmountCents), EndsOn: string(item.EndsOn),
	}
}

func payRule(source string, item appcash.SetAsideRule) api.PayRule {
	result := api.PayRule{
		ID: item.ID, Source: source, PayOfMonth: item.PayOfMonth, WholePay: item.AmountCents == nil,
		StartsOn: string(item.StartsOn), EndsOn: string(item.EndsOn),
	}
	if item.AmountCents != nil {
		amount := money(*item.AmountCents)
		result.Amount = &amount
	}
	return result
}

// resolveSource finds a source by name, or the only current one when no name is
// given. An open source wins over an ended one of the same name.
func (h *Handler) resolveSource(ctx context.Context, userID int64, name string) (appcash.IncomeSource, error) {
	items, err := h.service.ListIncomeSources(ctx, userID)
	if err != nil {
		return appcash.IncomeSource{}, err
	}
	name = strings.TrimSpace(name)
	var current, named []appcash.IncomeSource
	known := []string{}
	for _, item := range items {
		open := item.EndsOn == "" || item.EndsOn >= h.today()
		if open {
			current = append(current, item)
			known = append(known, item.Name)
		}
		if strings.EqualFold(item.Name, name) {
			if item.EndsOn == "" {
				return item, nil
			}
			named = append(named, item)
		}
	}
	switch {
	case name != "" && len(named) > 0:
		return named[len(named)-1], nil
	case name != "":
		return appcash.IncomeSource{}, notFoundAmong("pay source", name, known)
	case len(current) == 1:
		return current[0], nil
	case len(current) == 0:
		return appcash.IncomeSource{}, apperrors.Validation("there is no pay source yet, add one first")
	default:
		return appcash.IncomeSource{}, apperrors.Validation("there is more than one pay source, name one of: " + strings.Join(known, ", "))
	}
}

func (h *Handler) listPaySources(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	items, err := h.service.ListIncomeSources(request.Context(), userID)
	result := make([]api.PaySource, 0, len(items))
	for _, item := range items {
		result = append(result, paySource(item))
	}
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) addPaySource(w http.ResponseWriter, request *http.Request) {
	var body api.CreatePaySourceRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	var item appcash.IncomeSource
	amount, err := parseMoney("amount", body.Amount)
	anchor, dateErr := requiredDate("anchorOn", body.AnchorOn)
	if err == nil {
		err = dateErr
	}
	if err == nil {
		item, err = h.service.AddIncomeSource(request.Context(), body.UserID, appcash.IncomeSourceInput{
			Name: body.Name, Frequency: appcash.Frequency(body.Frequency), AnchorOn: anchor,
			SecondDay: body.SecondDay, AmountCents: amount,
		})
	}
	h.reply(w, request, http.StatusCreated, paySource(item), err)
}

func (h *Handler) updatePaySource(w http.ResponseWriter, request *http.Request) {
	var body api.UpdatePaySourceRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	item, err := h.editSource(request.Context(), body)
	h.reply(w, request, http.StatusOK, paySource(item), err)
}

func (h *Handler) editSource(ctx context.Context, body api.UpdatePaySourceRequest) (appcash.IncomeSource, error) {
	var edit appcash.IncomeSourcePatch
	if body.Name == nil && body.Frequency == nil && body.AnchorOn == nil && body.SecondDay == nil && body.Amount == nil {
		return appcash.IncomeSource{}, apperrors.Validation("give at least one thing to change")
	}
	if body.Name != nil {
		edit.Name = patch.Set(*body.Name)
	}
	if body.Frequency != nil {
		frequency := appcash.Frequency(*body.Frequency)
		edit.Frequency = patch.Set(frequency)
		// Only semimonthly pay has a second day.
		if frequency != appcash.Semimonthly && body.SecondDay == nil {
			edit.SecondDay = patch.Clear[int]()
		}
	}
	if body.AnchorOn != nil {
		anchor, err := requiredDate("anchorOn", *body.AnchorOn)
		if err != nil {
			return appcash.IncomeSource{}, err
		}
		edit.AnchorOn = patch.Set(anchor)
	}
	if body.SecondDay != nil {
		edit.SecondDay = patch.Set(*body.SecondDay)
	}
	if body.Amount != nil {
		amount, err := parseMoney("amount", *body.Amount)
		if err != nil {
			return appcash.IncomeSource{}, err
		}
		edit.AmountCents = patch.Set(amount)
	}
	source, err := h.resolveSource(ctx, body.UserID, body.Source)
	if err != nil {
		return source, err
	}
	if err := h.service.EditIncomeSource(ctx, body.UserID, appcash.Ref{ID: source.ID}, edit); err != nil {
		return source, err
	}
	return h.sourceByID(ctx, body.UserID, source.ID)
}

func (h *Handler) sourceByID(ctx context.Context, userID, id int64) (appcash.IncomeSource, error) {
	items, err := h.service.ListIncomeSources(ctx, userID)
	if err != nil {
		return appcash.IncomeSource{}, err
	}
	i := slices.IndexFunc(items, func(item appcash.IncomeSource) bool { return item.ID == id })
	if i < 0 {
		return appcash.IncomeSource{}, apperrors.NotFound(appcash.CodeNotFound, "income source was not found", nil)
	}
	return items[i], nil
}

func (h *Handler) endPaySource(w http.ResponseWriter, request *http.Request) {
	var body api.EndPaySourceRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	ctx := request.Context()
	var item appcash.IncomeSource
	last, err := requiredDate("lastPayOn", body.LastPayOn)
	if err == nil {
		item, err = h.resolveSource(ctx, body.UserID, body.Source)
	}
	if err == nil {
		err = h.service.EndIncomeSource(ctx, body.UserID, appcash.Ref{ID: item.ID}, last)
		item.EndsOn = last
	}
	h.reply(w, request, http.StatusOK, paySource(item), err)
}

func (h *Handler) listPayRules(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	ctx := request.Context()
	source, err := h.resolveSource(ctx, userID, request.URL.Query().Get("source"))
	if err != nil {
		h.support.Fail(w, request, err)
		return
	}
	items, err := h.service.ListSetAsideRules(ctx, userID, appcash.Ref{ID: source.ID})
	result := make([]api.PayRule, 0, len(items))
	for _, item := range items {
		result = append(result, payRule(source.Name, item))
	}
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) addPayRule(w http.ResponseWriter, request *http.Request) {
	var body api.CreatePayRuleRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	item, err := h.createRule(request.Context(), body)
	h.reply(w, request, http.StatusCreated, item, err)
}

func (h *Handler) createRule(ctx context.Context, body api.CreatePayRuleRequest) (api.PayRule, error) {
	// An absent amount means the whole pay, so that has to be said.
	if (body.Amount != nil) == body.WholePay {
		return api.PayRule{}, apperrors.Validation("give either amount or wholePay")
	}
	rule := appcash.SetAsideRule{PayOfMonth: body.PayOfMonth}
	if body.Amount != nil {
		amount, err := parseMoney("amount", *body.Amount)
		if err != nil {
			return api.PayRule{}, err
		}
		rule.AmountCents = &amount
	}
	var err error
	if rule.StartsOn, err = date("startsOn", body.StartsOn); err != nil {
		return api.PayRule{}, err
	}
	if rule.EndsOn, err = date("endsOn", body.EndsOn); err != nil {
		return api.PayRule{}, err
	}
	source, err := h.resolveSource(ctx, body.UserID, body.Source)
	if err != nil {
		return api.PayRule{}, err
	}
	created, err := h.service.AddSetAsideRule(ctx, body.UserID, appcash.Ref{ID: source.ID}, rule)
	return payRule(source.Name, created), err
}

func (h *Handler) endPayRule(w http.ResponseWriter, request *http.Request) {
	var body api.EndPayRuleRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	ends, err := requiredDate("endsOn", body.EndsOn)
	if err == nil && body.RuleID < 1 {
		err = apperrors.Validation("ruleId is required")
	}
	if err == nil {
		err = h.service.EndSetAsideRule(request.Context(), body.UserID, body.RuleID, ends)
		if apperrors.CodeOf(err) == appcash.CodeNotFound {
			err = apperrors.NotFound(appcash.CodeNotFound, fmt.Sprintf("there is no set-aside rule with id %d; list the pay rules for the ids", body.RuleID), nil)
		}
	}
	h.reply(w, request, http.StatusOK, api.EndedPayRule{RuleID: body.RuleID, EndsOn: string(ends)}, err)
}
