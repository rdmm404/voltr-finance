package plan

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"rdmm404/voltr-finance/internal/api"
	appcash "rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
	appplan "rdmm404/voltr-finance/internal/app/plan"
	"rdmm404/voltr-finance/internal/httpapi"
)

// scenarios lists the saved ones with goal and cost names in place of ids.
func (h *Handler) scenarios(ctx context.Context, q query) (any, error) {
	saved, err := h.service.Scenarios(ctx, q.user)
	if err != nil {
		return nil, err
	}
	out := []api.PlanScenario{}
	if len(saved) == 0 {
		return out, nil
	}
	plan, err := h.service.Forecast(ctx, q.user, appplan.Request{HidePrivate: q.hidePrivate})
	if err != nil {
		return nil, err
	}
	name := func(key string) string {
		if l, ok := plan.Labels[key]; ok {
			return l.Name
		}
		return strings.TrimPrefix(key, "line:")
	}
	for _, s := range saved {
		changes := slices.Clone(s.Changes)
		for i := range changes {
			c := &changes[i]
			if q.hidePrivate && plan.Labels[c.Key].Private {
				c.Amount, c.Month = nil, forecast.Month{}
			}
			if c.Key != "" && c.Op != forecast.OpOption && c.Key != appplan.FlexibleKey {
				c.Key = name(c.Key)
			}
			c.Order = slices.Clone(c.Order)
			for j, key := range c.Order {
				c.Order[j] = name(key)
			}
		}
		data, err := raw(changes)
		if err != nil {
			return nil, err
		}
		out = append(out, api.PlanScenario{Name: s.Name, Note: s.Note, Changes: data, Broken: s.Broken})
	}
	return out, nil
}

func (h *Handler) saveScenario(ctx context.Context, user appplan.User, body api.PlanScenarioRequest) (any, error) {
	changes, err := changeList(body.Changes)
	if err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return nil, apperrors.Validation("a scenario needs at least one change")
	}
	items, err := h.service.SaveScenario(ctx, user, appplan.ScenarioSpec{Name: body.Name, Note: body.Note, Changes: changes})
	return changed(items), err
}

func (h *Handler) renameScenario(ctx context.Context, user appplan.User, body api.PlanScenarioRequest) (any, error) {
	if err := h.checkScenarios(ctx, user, or(body.Name, "?")); err != nil {
		return nil, err
	}
	if err := h.service.RenameScenario(ctx, user, body.Name, body.RenameTo); err != nil {
		return nil, err
	}
	return changed([]string{"renamed scenario " + body.Name + " to " + body.RenameTo}), nil
}

func (h *Handler) deleteScenario(ctx context.Context, user appplan.User, body api.PlanScenarioRequest) (any, error) {
	if err := h.checkScenarios(ctx, user, or(body.Name, "?")); err != nil {
		return nil, err
	}
	if err := h.service.DeleteScenario(ctx, user, body.Name); err != nil {
		return nil, err
	}
	return changed([]string{"deleted scenario " + body.Name}), nil
}

func (h *Handler) facts(ctx context.Context, q query) (any, error) {
	facts, payrolls, err := h.service.Facts(ctx, q.user)
	if err != nil {
		return nil, err
	}
	var out api.PlanFacts
	if out.Facts, err = raw(facts); err != nil {
		return nil, err
	}
	list := []any{}
	for _, p := range payrolls {
		item := wire(p.Payroll).(map[string]any)
		item["source"] = p.Source.Name
		list = append(list, item)
	}
	if out.Payrolls, err = json.Marshal(list); err != nil {
		return nil, apperrors.Internal(err)
	}
	return out, nil
}

func (h *Handler) corrections(ctx context.Context, user appplan.User, body api.PlanCorrectionsRequest) (any, error) {
	if err := h.service.SetCorrections(ctx, user, body.On); err != nil {
		return nil, err
	}
	state := "off"
	if body.On {
		state = "on"
	}
	return changed([]string{"all corrections are " + state}), nil
}

func (h *Handler) apply(ctx context.Context, user appplan.User, body api.PlanApplyRequest) (any, error) {
	if len(body.Document) == 0 {
		return nil, apperrors.Validation("document is required")
	}
	var doc appplan.Document
	if err := unwire(body.Document, &doc); err != nil {
		return nil, err
	}
	items, err := h.service.ApplyPlan(ctx, user, doc, body.DryRun)
	out := changed(items)
	out.DryRun = body.DryRun
	return out, err
}

func (h *Handler) saveBaseline(ctx context.Context, user appplan.User, body api.PlanBaselineRequest) (any, error) {
	req, err := request(body.PlanForecastRequest)
	if err != nil {
		return nil, err
	}
	if err := h.checkScenarios(ctx, user, req.Scenario); err != nil {
		return nil, err
	}
	saved, err := h.service.SaveBaseline(ctx, user, body.Name, req)
	if err != nil {
		return nil, err
	}
	return baseline(saved), nil
}

// baseline leaves the months out: actuals is where they are read.
func baseline(b appplan.Baseline) map[string]any {
	out := map[string]any{"id": b.ID, "name": b.Name, "origin": b.Origin, "rough": b.Rough, "takenOn": b.TakenOn, "months": len(b.Months)}
	if len(b.Months) > 0 {
		out["from"], out["to"] = b.Months[0].Month.String(), b.Months[len(b.Months)-1].Month.String()
	}
	return out
}

func (h *Handler) baselines(ctx context.Context, q query) (any, error) {
	items, err := h.service.Baselines(ctx, q.user, q.hidePrivate)
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for _, b := range items {
		out = append(out, baseline(b))
	}
	return out, nil
}

// baselineID is the one asked for; zero is the latest.
func baselineID(q query) (int64, error) {
	text := q.values("baseline")
	if text == "" {
		return 0, nil
	}
	id, err := strconv.ParseInt(text, 10, 64)
	if err != nil || id < 1 {
		return 0, apperrors.Validation("baseline must be an id from plan baseline list")
	}
	return id, nil
}

func (h *Handler) sinceBaseline(ctx context.Context, q query) (any, error) {
	id, err := baselineID(q)
	if err != nil {
		return nil, err
	}
	drift, err := h.service.SinceBaseline(ctx, q.user, id, q.hidePrivate)
	if err != nil {
		return nil, err
	}
	b := drift.Baseline
	out := api.PlanSince{
		Baseline: api.PlanBaselineRef{ID: b.ID, Name: b.Name, Origin: string(b.Origin), Rough: b.Rough, TakenOn: string(b.TakenOn)},
		Status:   string(drift.Status), Reasons: append([]string{}, drift.Reasons...),
		Goals: []api.PlanGoalDrift{}, Changes: []api.PlanDocumentChange{},
	}
	at := func(o *appplan.Outcome, private bool) *api.PlanGoalAt {
		if o == nil {
			return nil
		}
		item := &api.PlanGoalAt{FundedMonth: optional(o.FundedMonth), SpentMonth: optional(o.SpentMonth)}
		if !(q.hidePrivate && private) {
			item.Target = amount(o.Target)
			if !o.SpentMonth.IsZero() {
				item.Shortfall = amount(o.Shortfall)
			}
		}
		return item
	}
	for _, g := range drift.Goals {
		out.Goals = append(out.Goals, api.PlanGoalDrift{
			Name: g.Name, Private: g.Private, Then: at(g.Then, g.Private), Now: at(g.Now, g.Private), MonthsLater: g.MonthsLater,
		})
	}
	for _, c := range drift.Changes {
		out.Changes = append(out.Changes, api.PlanDocumentChange{What: c.What, Then: c.Then, Now: c.Now})
	}
	return out, nil
}

func (h *Handler) actuals(ctx context.Context, q query) (any, error) {
	id, err := baselineID(q)
	if err != nil {
		return nil, err
	}
	through := forecast.MonthOf(appcash.DateOf(time.Now()).Time())
	if text := q.values("through"); text != "" {
		if err := through.UnmarshalText([]byte(text)); err != nil {
			return nil, apperrors.Validation("through must be a month like 2027-03")
		}
	}
	rows, err := h.service.Actuals(ctx, q.user, id, through, q.hidePrivate)
	if err != nil {
		return nil, err
	}
	return wire(rows), nil
}

// document is the plan in the form apply takes. Hiding private goals leaves
// out them and every scenario that names one, so it no longer holds everything.
func (h *Handler) document(ctx context.Context, q query) (any, error) {
	doc, err := h.service.Export(ctx, q.user)
	if err != nil {
		return nil, err
	}
	if q.hidePrivate {
		private := map[string]bool{}
		doc.Goals = slices.DeleteFunc(doc.Goals, func(g appplan.GoalSpec) bool {
			if g.Private != nil && *g.Private {
				private[strings.ToLower(g.Name)] = true
				return true
			}
			return false
		})
		names := func(c forecast.Change) bool {
			return private[strings.ToLower(c.Key)] || slices.ContainsFunc(c.Order, func(n string) bool { return private[strings.ToLower(n)] })
		}
		doc.Scenarios = slices.DeleteFunc(doc.Scenarios, func(s appplan.ScenarioSpec) bool { return slices.ContainsFunc(s.Changes, names) })
	}
	return raw(doc)
}

func (h *Handler) operations(w http.ResponseWriter, _ *http.Request) {
	out := []api.PlanOperation{}
	for _, o := range forecast.Operations() {
		out = append(out, api.PlanOperation{Op: string(o.Op), Required: httpapi.NonNilSlice(o.Required), Optional: o.Optional})
	}
	httpapi.WriteJSON(w, http.StatusOK, out)
}
