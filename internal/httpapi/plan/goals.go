package plan

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"rdmm404/voltr-finance/internal/api"
	appcash "rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
	appplan "rdmm404/voltr-finance/internal/app/plan"
)

func goalKey(id int64) string { return fmt.Sprintf("goal:%d", id) }

func optional(m forecast.Month) *string {
	if m.IsZero() {
		return nil
	}
	s := m.String()
	return &s
}

func amount[T ~int64](v T) *string {
	s := money(v)
	return &s
}

func (h *Handler) listGoals(ctx context.Context, user appplan.User, hide bool) (api.PlanGoals, []appplan.Progress, error) {
	out := api.PlanGoals{Goals: []api.PlanGoal{}, Warnings: []string{}}
	progress, warnings, err := h.service.Goals(ctx, user, hide)
	if err != nil {
		return out, nil, err
	}
	out.Warnings = append(out.Warnings, warnings...)
	var projected appplan.Forecast
	if len(progress) > 0 {
		// The list still answers if the plan cannot be projected.
		projected, err = h.service.Forecast(ctx, user, appplan.Request{HidePrivate: hide})
		if err != nil {
			out.Warnings = append(out.Warnings, "no funded or spent months: "+apperrors.MessageOf(err))
		}
	}
	slices.SortStableFunc(progress, func(a, b appplan.Progress) int {
		if done := boolInt(a.Goal.Status == appplan.Done) - boolInt(b.Goal.Status == appplan.Done); done != 0 {
			return done
		}
		return a.Goal.Priority - b.Goal.Priority
	})
	for _, p := range progress {
		g := p.Goal
		item := api.PlanGoal{Name: g.Name, Private: g.Private, Kind: string(g.Kind), Status: string(g.Status), Priority: g.Priority, SavedAsOf: string(p.AsOf)}
		if !(hide && g.Private) {
			item.Target = amount(p.Target)
			if p.Saved != nil {
				item.Saved = amount(*p.Saved)
				if p.Target > 0 {
					percent := int(int64(*p.Saved) * 100 / int64(p.Target))
					item.Percent = &percent
				}
			}
		}
		key := goalKey(g.ID)
		for _, s := range projected.Result.Goals {
			if s.Key == key {
				item.FundedMonth, item.SpentMonth = optional(s.FundedMonth), optional(s.SpentMonth)
				if !(hide && g.Private) && !s.SpentMonth.IsZero() {
					item.Shortfall = amount(s.Shortfall)
				}
			}
		}
		for _, w := range projected.Result.Warnings {
			if w.Goal == key && w.Severity != forecast.SeverityNote {
				item.Warnings = append(item.Warnings, sentence(w, projected.Labels))
			}
		}
		out.Goals = append(out.Goals, item)
	}
	return out, progress, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (h *Handler) goals(ctx context.Context, q query) (any, error) {
	out, _, err := h.listGoals(ctx, q.user, q.hidePrivate)
	return out, err
}

func (h *Handler) goal(ctx context.Context, q query) (any, error) {
	name := q.values("goal")
	list, progress, err := h.listGoals(ctx, q.user, q.hidePrivate)
	if err != nil {
		return nil, err
	}
	// Both lists are in the same order.
	for i, p := range progress {
		if !strings.EqualFold(p.Goal.Name, strings.TrimSpace(name)) {
			continue
		}
		item := list.Goals[i]
		if !(q.hidePrivate && p.Goal.Private) {
			if item.Detail, err = h.detail(ctx, q.user, p.Goal); err != nil {
				return nil, err
			}
		}
		return item, nil
	}
	return nil, noGoal(name, progress)
}

// noGoal lists the goals there are, without naming private ones.
func noGoal(name string, progress []appplan.Progress) error {
	var names []string
	private := 0
	for _, p := range progress {
		switch {
		case p.Goal.Private:
			private++
		case p.Goal.Status != appplan.Done:
			names = append(names, p.Goal.Name)
		}
	}
	list := or(strings.Join(names, ", "), "none")
	if private > 0 {
		list += fmt.Sprintf(" (and %d private)", private)
	}
	return apperrors.NotFound(appplan.CodeNotFound, fmt.Sprintf("there is no goal %q; goals: %s", name, list), nil)
}

// find returns the stored names' own spelling of an unfinished goal.
func (h *Handler) find(ctx context.Context, user appplan.User, name string) (string, []appplan.Progress, error) {
	progress, _, err := h.service.Goals(ctx, user, false)
	if err != nil {
		return "", nil, err
	}
	found := ""
	for _, p := range progress {
		if strings.EqualFold(p.Goal.Name, strings.TrimSpace(name)) && (found == "" || p.Goal.Status != appplan.Done) {
			found = p.Goal.Name
		}
	}
	return found, progress, nil
}

func (h *Handler) existing(ctx context.Context, user appplan.User, name string) (string, error) {
	found, progress, err := h.find(ctx, user, name)
	if err == nil && found == "" {
		err = noGoal(name, progress)
	}
	return found, err
}

func goalSpec(data json.RawMessage) (appplan.GoalSpec, error) {
	var spec appplan.GoalSpec
	if len(data) == 0 {
		return spec, apperrors.Validation("goal is required")
	}
	err := unwire(data, &spec)
	if err == nil && strings.TrimSpace(spec.Name) == "" {
		err = apperrors.Validation("a goal needs a name")
	}
	return spec, err
}

func changed(items []string) api.PlanChanged {
	return api.PlanChanged{Changes: append([]string{}, items...)}
}

func (h *Handler) addGoal(ctx context.Context, user appplan.User, body api.PlanGoalRequest) (any, error) {
	spec, err := goalSpec(body.Goal)
	if err != nil {
		return nil, err
	}
	_, progress, err := h.find(ctx, user, spec.Name)
	if err != nil {
		return nil, err
	}
	for _, p := range progress {
		if p.Goal.Status != appplan.Done && strings.EqualFold(p.Goal.Name, strings.TrimSpace(spec.Name)) {
			return nil, apperrors.Conflict(appplan.CodeConflict, fmt.Sprintf("there is already a goal %q; use goals edit", p.Goal.Name), nil)
		}
	}
	items, err := h.service.SaveGoal(ctx, user, spec)
	return changed(items), err
}

func (h *Handler) editGoal(ctx context.Context, user appplan.User, body api.PlanGoalRequest) (any, error) {
	spec, err := goalSpec(body.Goal)
	if err != nil {
		return nil, err
	}
	if spec.Name, err = h.existing(ctx, user, spec.Name); err != nil {
		return nil, err
	}
	items, err := h.service.SaveGoal(ctx, user, spec)
	return changed(items), err
}

func (h *Handler) goalStatus(ctx context.Context, user appplan.User, body api.PlanGoalNameRequest) (any, error) {
	name, err := h.existing(ctx, user, body.Goal)
	if err != nil {
		return nil, err
	}
	if err := h.service.SetStatus(ctx, user, name, appplan.GoalStatus(body.Status)); err != nil {
		return nil, err
	}
	return changed([]string{fmt.Sprintf("%s is now %s", name, body.Status)}), nil
}

func (h *Handler) orderGoals(ctx context.Context, user appplan.User, body api.PlanOrderRequest) (any, error) {
	for i, name := range body.Goals {
		found, err := h.existing(ctx, user, name)
		if err != nil {
			return nil, err
		}
		body.Goals[i] = found
	}
	if len(body.Goals) == 0 {
		return nil, apperrors.Validation("name the goals in their new order")
	}
	if err := h.service.Reorder(ctx, user, body.Goals); err != nil {
		return nil, err
	}
	return changed([]string{"goal order starts with " + strings.Join(body.Goals, ", ")}), nil
}

func (h *Handler) earmark(ctx context.Context, user appplan.User, body api.PlanGoalNameRequest) (any, error) {
	name, err := h.existing(ctx, user, body.Goal)
	if err != nil {
		return nil, err
	}
	cents, err := parseMoney("amount", body.Amount)
	if err != nil {
		return nil, err
	}
	if err := h.service.Earmark(ctx, user, name, forecast.Cents(cents), appcash.Date(body.On), body.Note); err != nil {
		return nil, err
	}
	return changed([]string{fmt.Sprintf("earmarked %s for %s", money(cents), name)}), nil
}

func (h *Handler) deleteGoal(ctx context.Context, user appplan.User, body api.PlanGoalNameRequest) (any, error) {
	name, err := h.existing(ctx, user, body.Goal)
	if err != nil {
		return nil, err
	}
	if err := h.service.DeleteGoal(ctx, user, name); err != nil {
		if apperrors.IsKind(err, apperrors.KindConflict) {
			err = apperrors.Conflict(appplan.CodeConflict,
				fmt.Sprintf("%s has history (earmarks or a saved baseline) and cannot be deleted; use goals finish", name), err)
		}
		return nil, err
	}
	return changed([]string{"deleted goal " + name}), nil
}

// detail is the goal as a document would write it, with what follows it. A
// finished goal is not in a document and is given as stored.
func (h *Handler) detail(ctx context.Context, user appplan.User, goal appplan.Goal) (json.RawMessage, error) {
	doc, err := h.service.Export(ctx, user)
	if err != nil {
		return nil, err
	}
	for _, spec := range doc.Goals {
		if goal.Status != appplan.Done && strings.EqualFold(spec.Name, goal.Name) {
			return raw(spec)
		}
	}
	return raw(goal)
}
