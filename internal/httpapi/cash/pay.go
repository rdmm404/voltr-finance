package cash

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"rdmm404/voltr-finance/internal/api"
	appcash "rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/patch"
)

func (h *Handler) paySource(item appcash.IncomeSource) api.PaySource {
	out := api.PaySource{
		ID: item.ID, Name: item.Name, Frequency: string(item.Frequency), AnchorOn: string(item.AnchorOn),
		SecondDay: item.SecondDay, FixedNet: optionalMoney(item.FixedNetCents), EndsOn: string(item.EndsOn),
	}
	if annual := item.Payroll.SalaryOn(h.today()); annual > 0 {
		out.Salary = optionalMoney(&annual)
	}
	return out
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
		result = append(result, h.paySource(item))
	}
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) addPaySource(w http.ResponseWriter, request *http.Request) {
	var body api.CreatePaySourceRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	var item appcash.IncomeSource
	salary, err := optionalCents("salary", body.Salary)
	net, netErr := optionalCents("fixedNet", body.FixedNet)
	if err == nil {
		err = netErr
	}
	anchor, dateErr := requiredDate("anchorOn", body.AnchorOn)
	if err == nil {
		err = dateErr
	}
	if err == nil {
		item, err = h.service.AddIncomeSource(request.Context(), body.UserID, appcash.IncomeSourceInput{
			Name: body.Name, Frequency: appcash.Frequency(body.Frequency), AnchorOn: anchor,
			SecondDay: body.SecondDay, SalaryCents: salary, FixedNetCents: net,
		})
	}
	h.reply(w, request, http.StatusCreated, h.paySource(item), err)
}

func (h *Handler) updatePaySource(w http.ResponseWriter, request *http.Request) {
	var body api.UpdatePaySourceRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	item, err := h.editSource(request.Context(), body)
	h.reply(w, request, http.StatusOK, h.paySource(item), err)
}

func (h *Handler) editSource(ctx context.Context, body api.UpdatePaySourceRequest) (appcash.IncomeSource, error) {
	var edit appcash.IncomeSourcePatch
	if body.Name == nil && body.Frequency == nil && body.AnchorOn == nil && body.SecondDay == nil && body.FixedNet == nil {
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
	if body.FixedNet != nil && *body.FixedNet == "" {
		edit.FixedNetCents = patch.Clear[int64]()
	} else if body.FixedNet != nil {
		net, err := parseMoney("fixedNet", *body.FixedNet)
		if err != nil {
			return appcash.IncomeSource{}, err
		}
		edit.FixedNetCents = patch.Set(net)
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
	h.reply(w, request, http.StatusOK, h.paySource(item), err)
}
