package cash

import (
	"context"
	"net/http"

	"rdmm404/voltr-finance/internal/api"
	appcash "rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/payroll"
)

func (h *Handler) payroll(source appcash.IncomeSource) api.Payroll {
	p := source.Payroll
	out := api.Payroll{
		PaySourceID: source.ID, Source: source.Name, Salaries: []api.SalaryRate{}, Match: []api.MatchTier{}, Deductions: []api.PayDeduction{},
		RetirementPercent: p.RetirementPercent, TaxAtSource: p.TaxAtSource, WithholdingScale: p.WithholdingScale, Note: p.Note,
	}
	if out.WithholdingScale == 0 {
		out.WithholdingScale = 1
	}
	if p.RetirementFrom != "" {
		out.RetirementFrom = string(p.RetirementFrom[:7])
	}
	for _, s := range p.Salaries {
		out.Salaries = append(out.Salaries, api.SalaryRate{EffectiveOn: string(s.EffectiveOn), Annual: money(s.AnnualCents), Note: s.Note})
	}
	for _, t := range p.Match {
		out.Match = append(out.Match, api.MatchTier{UpToPercent: t.UpToPercent, Rate: t.Rate})
	}
	for _, d := range p.Deductions {
		out.Deductions = append(out.Deductions, api.PayDeduction{Name: d.Name, PerPay: money(d.PerPayCents), Note: d.Note})
	}
	if next := h.service.NextPay(source); next != nil && next.Worked != nil {
		w := next.Worked
		out.NextPay = &api.WorkedPay{
			PayOn: string(next.PayOn), Gross: money(w.Gross), IncomeTax: money(w.Tax), CPP: money(w.CPP), EI: money(w.EI),
			Retirement: money(w.Retirement), Deductions: money(w.Deductions), Net: money(w.Net), EmployerMatch: money(w.Match),
		}
	}
	return out
}

func (h *Handler) getPayroll(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	id, ok := h.pathID(w, request)
	if !ok {
		return
	}
	source, err := h.sourceByID(request.Context(), userID, id)
	h.reply(w, request, http.StatusOK, h.payroll(source), err)
}

func (h *Handler) updatePayroll(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	id, ok := h.pathID(w, request)
	if !ok {
		return
	}
	var body api.UpdatePayrollRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	source, err := h.editPayroll(request.Context(), userID, id, body)
	h.reply(w, request, http.StatusOK, h.payroll(source), err)
}

func (h *Handler) editPayroll(ctx context.Context, userID, id int64, body api.UpdatePayrollRequest) (appcash.IncomeSource, error) {
	var none appcash.IncomeSource
	edit := appcash.PayrollPatch{
		RetirementPercent: body.RetirementPercent, TaxAtSource: body.TaxAtSource, WithholdingScale: body.WithholdingScale,
		Note: body.Note, RemoveDeductions: body.RemoveDeductions,
	}
	if body.RetirementPercent == nil && body.RetirementFrom == nil && body.TaxAtSource == nil && body.WithholdingScale == nil && body.Note == nil &&
		body.Match == nil && len(body.Salaries)+len(body.RemoveSalaries)+len(body.Deductions)+len(body.RemoveDeductions) == 0 {
		return none, apperrors.Validation("give at least one thing to change")
	}
	if body.RetirementFrom != nil {
		var from appcash.Date
		if *body.RetirementFrom != "" {
			if from = appcash.Date(*body.RetirementFrom + "-01"); !from.Valid() {
				return none, apperrors.Validation("retirementFrom must be a month like 2026-01")
			}
		}
		edit.RetirementFrom = &from
	}
	for _, s := range body.Salaries {
		on, err := requiredDate("effectiveOn", s.EffectiveOn)
		if err != nil {
			return none, err
		}
		annual, err := parseMoney("annual", s.Annual)
		if err != nil {
			return none, err
		}
		edit.Salaries = append(edit.Salaries, appcash.SalaryRate{EffectiveOn: on, AnnualCents: annual, Note: s.Note})
	}
	for _, day := range body.RemoveSalaries {
		on, err := requiredDate("removeSalaries", day)
		if err != nil {
			return none, err
		}
		edit.RemoveSalaries = append(edit.RemoveSalaries, on)
	}
	for _, d := range body.Deductions {
		perPay, err := parseMoney("perPay", d.PerPay)
		if err != nil {
			return none, err
		}
		edit.Deductions = append(edit.Deductions, appcash.PayDeduction{Name: d.Name, PerPayCents: perPay, Note: d.Note})
	}
	if body.Match != nil {
		tiers := []payroll.MatchTier{}
		for _, t := range *body.Match {
			tiers = append(tiers, payroll.MatchTier{UpToPercent: t.UpToPercent, Rate: t.Rate})
		}
		edit.Match = &tiers
	}
	if err := h.service.EditPayroll(ctx, userID, appcash.Ref{ID: id}, edit); err != nil {
		return none, err
	}
	return h.sourceByID(ctx, userID, id)
}
