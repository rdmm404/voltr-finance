package forecast

import (
	"fmt"
	"maps"
	"slices"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
)

// Scenario is a named list of changes to a baseline.
type Scenario struct {
	Name    string   `json:"name"`
	Changes []Change `json:"changes"`
}

// Comparison is a baseline and what each scenario does to it.
type Comparison struct {
	Baseline Result
	Variants []Variant
}

// Variant is the forecast with one scenario applied.
type Variant struct {
	Name   string
	Result Result
	Delta  Delta
}

// Delta is the variant minus the baseline, except month counts, which are
// positive when the variant gets there sooner.
type Delta struct {
	AverageTakeHome    Cents
	FreeCash           Cents
	RetirementCashCost Cents
	LowestChequing     Cents
	InvestedEnd        Cents
	OverflowEnd        Cents
	TargetMonthsMet    int
	Goals              []GoalDelta
}

// GoalDelta compares one goal. When one of a pair of months is zero (it never
// happens within the horizon), it counts as the end of the horizon, so
// FundedSooner or SpentSooner is only a bound: never show it as a number of
// months. The months themselves say what happened.
type GoalDelta struct {
	Key          string
	FundedSooner int
	SpentSooner  int
	// The baseline's months, then the variant's.
	BaseFunded, BaseSpent Month
	Funded, Spent         Month
	Shortfall             Cents
	EndBalance            Cents
}

// Compare runs the baseline and each scenario applied to it.
func Compare(baseline Input, scenarios []Scenario) (Comparison, error) {
	base, err := Run(baseline)
	if err != nil {
		return Comparison{}, err
	}
	out := Comparison{Baseline: base}
	for _, scenario := range scenarios {
		in, err := Apply(baseline, scenario.Changes)
		if err != nil {
			message := apperrors.MessageOf(err)
			// One-off changes have no name to give.
			if scenario.Name != "" {
				message = fmt.Sprintf("scenario %q: %s", scenario.Name, message)
			}
			return Comparison{}, apperrors.Validation(message)
		}
		result, err := Run(in)
		if err != nil {
			return Comparison{}, err
		}
		out.Variants = append(out.Variants, Variant{Name: scenario.Name, Result: result, Delta: difference(baseline, base, in, result)})
	}
	return out, nil
}

func difference(baseIn Input, base Result, in Input, v Result) Delta {
	a, b := base.Summary, v.Summary
	d := Delta{
		AverageTakeHome: b.AverageTakeHome - a.AverageTakeHome, FreeCash: b.FreeCash - a.FreeCash,
		RetirementCashCost: b.RetirementCashCost - a.RetirementCashCost, LowestChequing: b.LowestChequing - a.LowestChequing,
		InvestedEnd: b.InvestedEnd - a.InvestedEnd, OverflowEnd: b.OverflowEnd - a.OverflowEnd,
		TargetMonthsMet: b.TargetMonthsMet - a.TargetMonthsMet,
	}
	at := func(in Input, m Month) int {
		if m.IsZero() {
			return in.Months
		}
		return m.Sub(in.Start)
	}
	// Goals are matched by key, so a change may reorder them.
	for _, before := range base.Goals {
		i := slices.IndexFunc(v.Goals, func(g GoalSummary) bool { return g.Key == before.Key })
		if i < 0 {
			continue
		}
		after := v.Goals[i]
		d.Goals = append(d.Goals, GoalDelta{
			Key:        before.Key,
			BaseFunded: before.FundedMonth, BaseSpent: before.SpentMonth,
			Funded: after.FundedMonth, Spent: after.SpentMonth,
			FundedSooner: at(baseIn, before.FundedMonth) - at(in, after.FundedMonth),
			SpentSooner:  at(baseIn, before.SpentMonth) - at(in, after.SpentMonth),
			Shortfall:    after.Shortfall - before.Shortfall,
			EndBalance:   after.EndBalance - before.EndBalance,
		})
	}
	return d
}

// Clone returns a deep copy.
func (in Input) Clone() Input {
	out := in
	if in.Salary != nil {
		s := *in.Salary
		s.Changes = slices.Clone(s.Changes)
		s.Calendar.Dates = slices.Clone(s.Calendar.Dates)
		s.Calendar.DaysOfMonth = slices.Clone(s.Calendar.DaysOfMonth)
		s.Deductions = slices.Clone(s.Deductions)
		s.Retirement.Match = slices.Clone(s.Retirement.Match)
		out.Salary = &s
	}
	out.SecondIncome = clonePointer(in.SecondIncome)
	if out.SecondIncome != nil {
		out.SecondIncome.Changes = slices.Clone(out.SecondIncome.Changes)
	}
	out.OtherPay = slices.Clone(in.OtherPay)
	out.CurrentMonth = clonePointer(in.CurrentMonth)
	out.Registered = clonePointer(in.Registered)
	if out.Registered != nil {
		out.Registered.Limits = maps.Clone(out.Registered.Limits)
	}
	out.SavingsTarget = clonePointer(in.SavingsTarget)
	out.YearToDate = clonePointer(in.YearToDate)
	out.Inflation = slices.Clone(in.Inflation)
	out.TaxTables = maps.Clone(in.TaxTables)
	for year, t := range out.TaxTables {
		t.Federal.Brackets = slices.Clone(t.Federal.Brackets)
		t.Provincial.Brackets = slices.Clone(t.Provincial.Brackets)
		t.Surtax = slices.Clone(t.Surtax)
		t.HealthPremium = slices.Clone(t.HealthPremium)
		out.TaxTables[year] = t
	}
	out.Costs = slices.Clone(in.Costs)
	for i := range out.Costs {
		out.Costs[i].Rise = cloneRise(out.Costs[i].Rise)
		out.Costs[i].Due = slices.Clone(out.Costs[i].Due)
	}
	out.OneOffs = slices.Clone(in.OneOffs)
	for i := range out.OneOffs {
		out.OneOffs[i].After = clonePointer(out.OneOffs[i].After)
	}
	out.Goals = slices.Clone(in.Goals)
	for i := range out.Goals {
		out.Goals[i].Advance = clonePointer(out.Goals[i].Advance)
		out.Goals[i].MonthlyCostRise = cloneRise(out.Goals[i].MonthlyCostRise)
	}
	out.PlanChanges = slices.Clone(in.PlanChanges)
	for i := range out.PlanChanges {
		out.PlanChanges[i].Order = slices.Clone(out.PlanChanges[i].Order)
		out.PlanChanges[i].Targets = maps.Clone(out.PlanChanges[i].Targets)
	}
	out.Rules.BorrowFrom = slices.Clone(in.Rules.BorrowFrom)
	out.Refunds = slices.Clone(in.Refunds)
	return out
}

func cloneRise(r *Rise) *Rise {
	out := clonePointer(r)
	if out != nil {
		out.Percent = slices.Clone(out.Percent)
	}
	return out
}

func clonePointer[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
