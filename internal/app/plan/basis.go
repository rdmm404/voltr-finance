package plan

import (
	"fmt"
	"strconv"
	"strings"

	"rdmm404/voltr-finance/internal/app/cash"
	"rdmm404/voltr-finance/internal/app/forecast"
)

// Basis is one figure behind a forecast that is not confirmed.
type Basis struct {
	What       string     `json:"what"`
	Value      string     `json:"value"` // for display
	Confidence Confidence `json:"confidence"`
	Note       string     `json:"note,omitempty"`
}

var assumptionLabels = map[AssumptionName]string{
	FlexibleMonthly: "Flexible spending a month", OffTheTopPercent: "Saved off the top", SavingsTarget: "Savings target a month",
	SavingsTargetTolerance: "Savings target tolerance", InflationPercent: "Inflation a year", FrozenTaxYear: "Tax year used for every year",
	OverflowBorrowRank: "When the overflow is borrowed from",
}

// display is dollars with thousands separated.
func display(c forecast.Cents) string {
	sign := ""
	if c < 0 {
		sign, c = "-", -c
	}
	whole := strconv.FormatInt(int64(c)/100, 10)
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	return fmt.Sprintf("%s$%s.%02d", sign, whole, int64(c)%100)
}

func percent(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) + "%" }

// bases lists the assumed and rough figures of the user's own plan. Nothing of
// another user's payroll is in it.
func bases(f facts, in forecast.Input, hidePrivate bool) []Basis {
	var out []Basis
	add := func(s Sureness, what, value string) {
		if s.Confidence == Assumed || s.Confidence == Rough {
			out = append(out, Basis{What: what, Value: value, Confidence: s.Confidence, Note: s.Note})
		}
	}
	for _, p := range own(f) {
		name := p.Source.Name
		add(p.Sureness, name+" payroll", percent(p.RetirementPercent)+" to retirement")
		for _, r := range p.Salary {
			add(r.Sureness, name+" salary from "+string(r.EffectiveOn), display(r.Annual))
		}
		for _, d := range p.Deductions {
			add(d.Sureness, name+" "+d.Name+" a pay", display(d.PerPay))
		}
		for _, y := range p.YearToDate {
			add(y.Sureness, name+" pay so far through "+string(y.Through), display(y.Gross))
		}
	}
	facts := f.data.Facts
	for _, a := range facts.Assumptions {
		value := strconv.FormatFloat(a.Value, 'f', -1, 64)
		switch a.Name {
		case FlexibleMonthly, SavingsTarget, SavingsTargetTolerance:
			value = display(dollars(a.Value))
		case OffTheTopPercent, InflationPercent:
			value = percent(a.Value)
		}
		add(a.Sureness, assumptionLabels[a.Name], value)
	}
	for _, r := range facts.Rises {
		what := "Yearly rise of other spending"
		if r.CategoryID != nil {
			what = "Yearly rise"
			for _, budget := range f.snapshot.Budgets {
				for _, l := range budget.Lines {
					for _, c := range l.CategoryIDs {
						if c == *r.CategoryID {
							what = "Yearly rise of " + l.Name
						}
					}
				}
			}
		}
		for _, rate := range r.Rates {
			add(rate.Sureness, fmt.Sprintf("%s from %d", what, rate.FromYear), percent(rate.Percent))
		}
	}
	if len(facts.Rooms) > 0 {
		add(facts.Rooms[0].Sureness, "Registered room on "+string(facts.Rooms[0].AsOf), display(facts.Rooms[0].Amount))
	}
	for _, l := range facts.Limits {
		add(l.Sureness, fmt.Sprintf("Registered limit for %d", l.Year), display(l.Amount))
	}
	for _, r := range facts.Refunds {
		add(r.Sureness, r.Name, display(r.Amount))
	}
	for _, g := range activeGoals(f.data.Goals) {
		before := len(out)
		add(g.Sureness, g.Name, display(g.Target()))
		for _, p := range g.Parts {
			add(p.Sureness, strings.TrimSpace(g.Name+" "+p.Name), display(p.Amount))
		}
		for _, c := range f.data.FollowCosts {
			if c.GoalID == g.ID {
				add(c.Sureness, c.Name, display(c.Amount))
			}
		}
		// One line says a private goal rests on a guess, and no more.
		if hidePrivate && g.Private && len(out) > before {
			out = append(out[:before], Basis{What: privateName, Confidence: out[before].Confidence})
		}
	}
	counted := map[string]bool{}
	for _, o := range in.OneOffs {
		counted[o.Key] = true
	}
	for _, c := range in.Costs {
		counted[c.Key] = true
	}
	for _, c := range f.snapshot.Costs {
		if counted[costKey(c.ID)] {
			what, value, note := c.Name, display(forecast.Cents(c.PriceOn(cash.DateOf(f.now)))), c.Notes
			for _, p := range f.data.Prerequisites {
				if goal, ok := findGoal(f.data.Goals, p.GoalID); ok && p.PlannedCostID == c.ID && goal.Private && hidePrivate {
					what, value, note = "cost of a private goal", "", ""
				}
			}
			sureness := Sureness{Confidence: Confirmed, Note: note}
			if c.Varies {
				sureness.Confidence = Rough
			}
			add(sureness, what, value)
		}
	}
	return out
}
