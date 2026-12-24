package plan

import (
	"strings"

	"rdmm404/voltr-finance/internal/app/cash"
	"rdmm404/voltr-finance/internal/app/forecast"
)

const privateName = "private goal"

// Withheld stands where a figure would give away a private goal's cost.
const Withheld = "left out: includes a private goal"

// privateCosts says whether a private goal's costs are part of an input's
// spending, and so also of its free cash.
func privateCosts(in forecast.Input, private func(goalKey string) bool) (spending, free bool) {
	for _, g := range in.Goals {
		if private(g.Key) && g.MonthlyCost > 0 {
			spending, free = true, free || in.Options.RunningCostsAreSpending
		}
	}
	for _, o := range in.OneOffs {
		if o.After != nil && private(o.After.Goal) {
			spending = true
		}
	}
	return spending, free
}

// withholdSpending removes every figure a private cost is part of. Chequing
// still moves with it.
func (f *Forecast) withholdSpending() {
	f.SpendingWithheld = true
	for i := range f.Result.Months {
		m := &f.Result.Months[i]
		m.Spend, m.RunningCosts, m.OneOffs, m.ChequingChange, m.Target = 0, 0, 0, 0, nil
	}
	f.Result.Summary.AverageSpend = 0
	f.Notes = append(f.Notes, "Monthly spending, running costs and one-offs are "+Withheld)
}

// Label names a key that appears in a result.
type Label struct {
	Name    string `json:"name"`
	Private bool   `json:"private,omitempty"`
}

// Levers are what a what-if can set.
type Levers struct {
	Flexible *forecast.Cents           `json:"flexible,omitempty"` // a month
	Targets  map[string]forecast.Cents `json:"targets"`            // by goal key
	Order    []string                  `json:"order"`
}

func levers(in forecast.Input, names map[string]Label, hidePrivate bool) Levers {
	out := Levers{Targets: map[string]forecast.Cents{}, Order: []string{}}
	for _, c := range in.Costs {
		if c.Key == FlexibleKey {
			monthly := c.Monthly
			out.Flexible = &monthly
		}
	}
	for _, g := range in.Goals {
		out.Order = append(out.Order, g.Key)
		if !hidePrivate || !names[g.Key].Private {
			out.Targets[g.Key] = g.Target
		}
	}
	return out
}

// Forecast is a projection as one user may see it.
type Forecast struct {
	Name string `json:"name,omitempty"`
	// Status is needs_update when the opening balance rests on old or missing
	// records, for the Reasons given. Cautions are doubts about it either way.
	Status   cash.Status      `json:"status"`
	Reasons  []string         `json:"reasons,omitempty"`
	Cautions []string         `json:"cautions,omitempty"`
	Result   forecast.Result  `json:"result"`
	Labels   map[string]Label `json:"labels"`
	Notes    []string         `json:"notes,omitempty"`
	// Assumptions are the assumed or rough figures this answer rests on.
	Assumptions []Basis `json:"assumptions,omitempty"`
	// Levers are the settings this forecast ran with, for a form to start from.
	Levers Levers `json:"levers"`
	// Delta is against the plan without changes; nil when there are none.
	Delta *forecast.Delta `json:"delta,omitempty"`
	// The withheld figures are zero: show Withheld in their place.
	SpendingWithheld bool `json:"spendingWithheld,omitempty"`
	FreeWithheld     bool `json:"freeWithheld,omitempty"`
}

func labels(c catalog, hide bool) map[string]Label {
	out := map[string]Label{forecast.Overflow: {Name: "over the registered room"}, FlexibleKey: {Name: "flexible spending"}}
	private := map[int64]bool{}
	for _, g := range c.data.Goals {
		l := Label{Name: g.Name, Private: g.Private}
		if g.Private {
			private[g.ID] = true
			if hide {
				l.Name = privateName
			}
		}
		out[goalKey(g.ID)] = l
	}
	for _, cost := range c.costs {
		out[costKey(cost.ID)] = Label{Name: cost.Name}
	}
	for _, p := range c.data.Prerequisites {
		if l, ok := out[costKey(p.PlannedCostID)]; ok && private[p.GoalID] {
			l.Private = true
			if hide {
				l.Name = "cost of a private goal"
			}
			out[costKey(p.PlannedCostID)] = l
		}
	}
	for _, f := range c.data.FollowCosts {
		l := Label{Name: f.Name, Private: private[f.GoalID]}
		if l.Private && hide {
			l.Name = "cost of a private goal"
		}
		out[followKey(f.ID)] = l
	}
	for _, r := range c.data.Facts.Refunds {
		out[refundKey(r.ID)] = Label{Name: r.Name}
	}
	for _, cost := range c.input.Costs {
		if name, ok := strings.CutPrefix(cost.Key, linePrefix); ok {
			out[cost.Key] = Label{Name: name}
		}
	}
	return out
}

// named replaces bracketed goal and cost keys in notes with their names.
func named(notes []string, names map[string]Label) []string {
	var pairs []string
	for key, l := range names {
		if strings.HasPrefix(key, goalPrefix) || strings.HasPrefix(key, costPrefix) || strings.HasPrefix(key, followPrefix) {
			// The bracket keeps goal:1 from matching inside goal:12.
			pairs = append(pairs, "("+key+")", l.Name)
		}
	}
	replacer := strings.NewReplacer(pairs...)
	out := []string{}
	for _, n := range notes {
		out = append(out, replacer.Replace(n))
	}
	return out
}

// redact removes the amounts of private goals and, if the second income is
// someone else's, its gross.
func redact(r *forecast.Result, names map[string]Label, hidePrivate, hideGross bool) {
	if hideGross {
		for i := range r.Years {
			r.Years[i].SecondGross = 0
		}
	}
	if !hidePrivate {
		return
	}
	private := func(key string) bool { return names[key].Private }
	for i := range r.Months {
		for j, g := range r.Months[i].Goals {
			if private(g.Key) {
				r.Months[i].Goals[j] = forecast.GoalMonth{Key: g.Key}
			}
		}
	}
	for i, g := range r.Goals {
		if private(g.Key) {
			r.Goals[i] = forecast.GoalSummary{Key: g.Key, FundedMonth: g.FundedMonth, SpentMonth: g.SpentMonth}
		}
	}
	for i, o := range r.OneOffs {
		if private(o.Key) {
			r.OneOffs[i].Amount = 0
		}
	}
	for i, w := range r.Warnings {
		if private(w.Goal) || private(w.OneOff) {
			r.Warnings[i].Amount = 0
		}
	}
}

func redactDelta(d *forecast.Delta, names map[string]Label) {
	for i, g := range d.Goals {
		if names[g.Key].Private {
			d.Goals[i].Shortfall, d.Goals[i].EndBalance = 0, 0
		}
	}
}
