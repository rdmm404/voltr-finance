package cash

import (
	"context"
	"net/http"
	"slices"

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
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	var body api.CreatePaySourceRequest
	if !h.support.Decode(w, request, &body) {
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
		item, err = h.service.AddIncomeSource(request.Context(), userID, appcash.IncomeSourceInput{
			Name: body.Name, Frequency: appcash.Frequency(body.Frequency), AnchorOn: anchor,
			SecondDay: body.SecondDay, SalaryCents: salary, FixedNetCents: net,
		})
	}
	h.reply(w, request, http.StatusCreated, h.paySource(item), err)
}

func (h *Handler) updatePaySource(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	id, ok := h.pathID(w, request)
	if !ok {
		return
	}
	var body api.UpdatePaySourceRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	item, err := h.editSource(request.Context(), userID, id, body)
	h.reply(w, request, http.StatusOK, h.paySource(item), err)
}

func (h *Handler) editSource(ctx context.Context, userID, id int64, body api.UpdatePaySourceRequest) (appcash.IncomeSource, error) {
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
	if err := h.service.EditIncomeSource(ctx, userID, appcash.Ref{ID: id}, edit); err != nil {
		return appcash.IncomeSource{}, err
	}
	return h.sourceByID(ctx, userID, id)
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
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	id, ok := h.pathID(w, request)
	if !ok {
		return
	}
	var body api.EndPaySourceRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	ctx := request.Context()
	var item appcash.IncomeSource
	last, err := requiredDate("lastPayOn", body.LastPayOn)
	if err == nil {
		err = h.service.EndIncomeSource(ctx, userID, appcash.Ref{ID: id}, last)
	}
	if err == nil {
		item, err = h.sourceByID(ctx, userID, id)
	}
	h.reply(w, request, http.StatusOK, h.paySource(item), err)
}
