package plan

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"rdmm404/voltr-finance/internal/api"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
	appplan "rdmm404/voltr-finance/internal/app/plan"
)

// sentence says what a forecast warning means.
func sentence(w forecast.Warning, labels map[string]appplan.Label) string {
	goal, cost := labels[w.Goal].Name, labels[w.OneOff].Name
	// Private amounts are zeroed by the service; leave them out of the words too.
	sum := func(before string) string {
		if w.Amount == 0 {
			return ""
		}
		return before + money(w.Amount)
	}
	switch w.Code {
	case forecast.WarnChequingNegative:
		return fmt.Sprintf("chequing goes below zero%s in %s", sum(" to "), w.Month)
	case forecast.WarnChequingBelowFloor:
		return fmt.Sprintf("chequing dips below the floor%s in %s", sum(" to "), w.Month)
	case forecast.WarnGoalNeverFunded:
		return fmt.Sprintf("%s is never funded in this forecast", goal)
	case forecast.WarnGoalSpentShort:
		return fmt.Sprintf("%s is bought in %s short%s, paid from chequing", goal, w.Month, sum(" by "))
	case forecast.WarnGoalShortAtDate:
		return fmt.Sprintf("%s is short%s at its date, %s", goal, sum(" by "), w.Month)
	case forecast.WarnGoalDateBeyondHorizon:
		return fmt.Sprintf("%s is due %s, after this forecast ends", goal, w.Month)
	case forecast.WarnRoomExceeded:
		return "deposits go over the registered room" + sum(" by ")
	case forecast.WarnOneOffAfterGoal:
		return fmt.Sprintf("%s falls in %s, not before %s", cost, w.Month, goal)
	case forecast.WarnOneOffBeyondHorizon:
		return fmt.Sprintf("%s falls in %s, after this forecast ends", cost, w.Month)
	case forecast.WarnBorrowed:
		if len(w.Months) == 0 {
			return fmt.Sprintf("money is borrowed from %s", goal)
		}
		return fmt.Sprintf("money is borrowed from %s%s from %s", goal, sum(", "), w.Months[0])
	case forecast.WarnAdvanceShort:
		return fmt.Sprintf("the early payment for %s in %s is short%s", goal, w.Month, sum(" by "))
	case forecast.WarnGoalBelowTarget:
		return fmt.Sprintf("%s ends below its target%s", goal, sum(" at "))
	}
	return strings.ReplaceAll(string(w.Code), "_", " ")
}

func request(body api.PlanForecastRequest) (appplan.Request, error) {
	out := appplan.Request{
		Scenario: body.Scenario, Months: body.Months, Corrections: appplan.Corrections(body.Corrections), HidePrivate: body.HidePrivate,
	}
	if body.From != "" {
		if err := out.Start.UnmarshalText([]byte(body.From)); err != nil {
			return out, apperrors.Validation("from must be a month like 2027-03")
		}
	}
	var err error
	out.Changes, err = changeList(body.Changes)
	return out, err
}

func changeList(data json.RawMessage) ([]forecast.Change, error) {
	if len(data) == 0 || string(data) == "null" {
		return nil, nil
	}
	var changes []forecast.Change
	if err := unwire(data, &changes); err != nil {
		return nil, apperrors.Validation("changes: " + apperrors.MessageOf(err))
	}
	return changes, nil
}

// named lists the saved scenarios when one asked for is not there.
func (h *Handler) checkScenarios(ctx context.Context, user appplan.User, names ...string) error {
	names = slices.DeleteFunc(slices.Clone(names), func(n string) bool { return n == "" })
	if len(names) == 0 {
		return nil
	}
	saved, err := h.service.Scenarios(ctx, user)
	if err != nil {
		return err
	}
	var known []string
	for _, s := range saved {
		known = append(known, s.Name)
	}
	for _, name := range names {
		if !slices.ContainsFunc(known, func(k string) bool { return strings.EqualFold(k, strings.TrimSpace(name)) }) {
			return apperrors.NotFound(appplan.CodeNotFound,
				fmt.Sprintf("there is no scenario %q; saved scenarios: %s", name, or(strings.Join(known, ", "), "none")), nil)
		}
	}
	return nil
}

// shape is the short form of a projection.
func shape(f appplan.Forecast, req appplan.Request, monthly bool) api.PlanForecast {
	r := f.Result
	out := api.PlanForecast{
		Scenario: f.Name, Status: string(f.Status), Reasons: append([]string{}, f.Reasons...), Cautions: append([]string{}, f.Cautions...),
		Goals: []api.PlanGoalOutcome{}, Warnings: []api.PlanWarning{}, Notes: append([]string{}, f.Notes...),
		FreePerMonth:   money(r.Summary.FreeCash),
		LowestChequing: api.PlanAmountAt{Amount: money(r.Summary.LowestChequing), Month: r.Summary.LowestChequingMonth.String()},
		InvestedAtEnd:  money(r.Summary.InvestedEnd),
		Months:         len(r.Months),
		Assumptions:    []api.PlanBasis{},
	}
	for _, a := range f.Assumptions {
		out.Assumptions = append(out.Assumptions, api.PlanBasis{What: a.What, Value: a.Value, Confidence: string(a.Confidence), Note: a.Note})
	}
	if f.FreeWithheld {
		out.FreePerMonth = appplan.Withheld
	}
	if v := r.Summary.FreeAfterPurchases; v != nil {
		out.FreeAfterPurchases = amount(*v)
	}
	if v := r.Summary.TightestAfterPurchases; v != nil {
		out.TightestAfterPurchases = amount(*v)
	}
	if len(r.Months) > 0 {
		out.From = r.Months[0].Month.String()
	}
	label := func(key string) appplan.Label {
		if l, ok := f.Labels[key]; ok {
			return l
		}
		return appplan.Label{Name: key}
	}
	hidden := func(key string) bool { return req.HidePrivate && label(key).Private }
	for _, g := range r.Goals {
		item := api.PlanGoalOutcome{
			Name: label(g.Key).Name, Private: label(g.Key).Private,
			FundedMonth: optional(g.FundedMonth), SpentMonth: optional(g.SpentMonth),
		}
		if !hidden(g.Key) {
			item.Target = amount(g.Target)
			if !g.SpentMonth.IsZero() {
				item.Shortfall = amount(g.Shortfall)
			}
		}
		out.Goals = append(out.Goals, item)
	}
	for _, w := range r.Warnings {
		out.Warnings = append(out.Warnings, api.PlanWarning{Severity: string(w.Severity), Code: string(w.Code), Message: sentence(w, f.Labels)})
	}
	if d := f.Delta; d != nil {
		difference := api.PlanDifference{
			FreePerMonth: money(d.FreeCash), LowestChequing: money(d.LowestChequing), InvestedAtEnd: money(d.InvestedEnd),
			Goals: []api.PlanGoalShift{},
		}
		if f.FreeWithheld {
			difference.FreePerMonth = appplan.Withheld
		}
		for _, g := range d.Goals {
			shift := api.PlanGoalShift{Name: label(g.Key).Name, PlanMonthShift: monthShift(g)}
			if !hidden(g.Key) {
				shift.Shortfall = amount(g.Shortfall)
			}
			difference.Goals = append(difference.Goals, shift)
		}
		out.Difference = &difference
	}
	if monthly {
		for _, m := range r.Months {
			row := api.PlanMonth{
				Month: m.Month.String(), Income: money(m.Income), Spending: money(m.Spend), Chequing: money(m.Chequing),
				Invested: money(m.InvestedBalance), Goals: map[string]string{},
			}
			if f.SpendingWithheld {
				row.Spending = appplan.Withheld
			}
			for i, g := range m.Goals {
				if hidden(g.Key) {
					continue
				}
				name := label(g.Key).Name
				if _, taken := row.Goals[name]; taken {
					name += " " + strconv.Itoa(i+1)
				}
				row.Goals[name] = money(g.Balance)
			}
			out.Monthly = append(out.Monthly, row)
		}
	}
	return out
}

func (h *Handler) forecast(ctx context.Context, user appplan.User, body api.PlanForecastRequest) (any, error) {
	req, err := request(body)
	if err != nil {
		return nil, err
	}
	if err := h.checkScenarios(ctx, user, req.Scenario); err != nil {
		return nil, err
	}
	result, err := h.service.Forecast(ctx, user, req)
	if err != nil {
		return nil, err
	}
	return shape(result, req, body.Monthly), nil
}

func (h *Handler) compare(ctx context.Context, user appplan.User, body api.PlanCompareRequest) (any, error) {
	req, err := request(body.PlanForecastRequest)
	if err != nil {
		return nil, err
	}
	if len(body.Scenarios) == 0 {
		return nil, apperrors.Validation("name at least one saved scenario to compare")
	}
	if err := h.checkScenarios(ctx, user, body.Scenarios...); err != nil {
		return nil, err
	}
	result, err := h.service.Compare(ctx, user, req, body.Scenarios)
	if err != nil {
		return nil, err
	}
	out := api.PlanComparison{Plan: shape(result.Baseline, req, false), Scenarios: []api.PlanForecast{}}
	for _, v := range result.Variants {
		out.Scenarios = append(out.Scenarios, shape(v, req, false))
	}
	for _, b := range result.Broken {
		out.Broken = append(out.Broken, api.PlanScenario{Name: b.Name, Note: b.Note, Broken: b.Broken})
	}
	return out, nil
}

// monthShift leaves out the engine's bound when a month never comes.
func monthShift(d forecast.GoalDelta) api.PlanMonthShift {
	sooner := func(months int, before, after forecast.Month) *int {
		if before.IsZero() || after.IsZero() {
			return nil
		}
		return &months
	}
	return api.PlanMonthShift{
		FundedSooner: sooner(d.FundedSooner, d.BaseFunded, d.Funded), PlanFundedMonth: optional(d.BaseFunded), FundedMonth: optional(d.Funded),
		SpentSooner: sooner(d.SpentSooner, d.BaseSpent, d.Spent), PlanSpentMonth: optional(d.BaseSpent), SpentMonth: optional(d.Spent),
	}
}

func abs(v int) int {
	return max(v, -v)
}

// sensitivity turns effects per change into effects per goal.
func (h *Handler) sensitivity(ctx context.Context, user appplan.User, body api.PlanForecastRequest) (any, error) {
	req, err := request(body)
	if err != nil {
		return nil, err
	}
	if err := h.checkScenarios(ctx, user, req.Scenario); err != nil {
		return nil, err
	}
	// The plan itself names the goals and says which are private.
	plan, err := h.service.Forecast(ctx, user, req)
	if err != nil {
		return nil, err
	}
	effects, err := h.service.Sensitivity(ctx, user, req, nil)
	if err != nil {
		return nil, err
	}
	out := []api.PlanSensitivity{}
	for _, g := range plan.Result.Goals {
		label := plan.Labels[g.Key]
		item := api.PlanSensitivity{Goal: label.Name, Private: label.Private, Months: len(plan.Result.Months), Effects: []api.PlanEffect{}}
		type ranked struct {
			effect api.PlanEffect
			delta  forecast.GoalDelta // ranks by the bound where there is no figure
		}
		var moved []ranked
		for _, e := range effects {
			for _, d := range e.Delta.Goals {
				if d.Key != g.Key || (d.FundedSooner == 0 && d.SpentSooner == 0 && d.Shortfall == 0) {
					continue
				}
				effect := api.PlanEffect{Change: e.Name, Notes: e.Notes, PlanMonthShift: monthShift(d)}
				if !(req.HidePrivate && label.Private) {
					effect.Shortfall = amount(d.Shortfall)
				}
				moved = append(moved, ranked{effect, d})
			}
		}
		slices.SortStableFunc(moved, func(a, b ranked) int {
			return cmp.Or(
				cmp.Compare(abs(b.delta.SpentSooner), abs(a.delta.SpentSooner)),
				cmp.Compare(abs(b.delta.FundedSooner), abs(a.delta.FundedSooner)),
				cmp.Compare(max(b.delta.Shortfall, -b.delta.Shortfall), max(a.delta.Shortfall, -a.delta.Shortfall)))
		})
		for _, m := range moved {
			item.Effects = append(item.Effects, m.effect)
		}
		out = append(out, item)
	}
	return out, nil
}
