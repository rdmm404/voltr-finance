// Package payroll works out take-home pay from a salary: income tax, CPP, EI,
// retirement savings and other deductions, for an employee in Ontario.
//
// It follows the CRA's payroll deduction formulas (T4127). What a real payslip
// withholds differs a little, which WithholdingScale corrects.
package payroll

import (
	"cmp"
	"math"
	"slices"
	"time"
)

// Salary is a yearly gross salary from a day on, YYYY-MM-DD.
type Salary struct {
	EffectiveOn string
	AnnualCents int64
}

// MatchTier is what an employer adds, as a share of what is contributed, up to a
// percent of gross pay and from where the tier below it ends.
type MatchTier struct {
	UpToPercent float64
	Rate        float64
}

// Terms is what one job pays and holds back.
type Terms struct {
	PaysPerYear int
	Salaries    []Salary // at least one, in any order
	// RetirementPercent of gross goes to retirement savings from RetirementFrom on.
	RetirementPercent float64
	RetirementFrom    string // empty is always
	TaxAtSource       bool   // withholding is lowered by those savings
	WithholdingScale  float64
	Match             []MatchTier // ascending
	DeductionCents    int64       // every pay, after tax
}

// Date is one payday. GrossCents is nil when the salary says what it was.
type Date struct {
	On         string
	GrossCents *int64
}

// Pay is one paycheque in cents: Net is Gross less everything held back.
type Pay struct {
	On         string
	Gross      int64
	Tax        int64
	CPP        int64 // with the second contribution
	EI         int64
	Retirement int64
	Deductions int64
	Net        int64
	Match      int64 // the employer's, on top of gross and never in Net
}

// AnnualOn is the yearly salary of a day. The earliest one also covers the time
// before it.
func AnnualOn(salaries []Salary, on string) int64 {
	var found Salary
	for i, s := range salaries {
		switch {
		case i == 0,
			s.EffectiveOn <= on && (found.EffectiveOn > on || s.EffectiveOn > found.EffectiveOn),
			s.EffectiveOn > on && found.EffectiveOn > on && s.EffectiveOn < found.EffectiveOn:
			found = s
		}
	}
	return found.AnnualCents
}

// Run works out every pay. CPP and EI stop for the year once their maximum is
// paid, so the dates should reach back to January of the first year asked about.
func Run(t Terms, dates []Date) []Pay {
	dates = slices.Clone(dates)
	slices.SortStableFunc(dates, func(a, b Date) int { return cmp.Compare(a.On, b.On) })
	periods := float64(t.PaysPerYear)
	scale := t.WithholdingScale
	if scale == 0 {
		scale = 1
	}
	matched := matchPercent(t.RetirementPercent, t.Match) / 100

	out := make([]Pay, 0, len(dates))
	year := 0
	var earned, cppPaid, cpp2Paid, eiPaid float64
	for _, d := range dates {
		if y := yearOf(d.On); y != year {
			year, earned, cppPaid, cpp2Paid, eiPaid = y, 0, 0, 0, 0
		}
		r := rulesFor(year)
		p := Pay{On: d.On, Gross: cents(dollars(AnnualOn(t.Salaries, d.On)) / periods), Deductions: t.DeductionCents}
		if d.GrossCents != nil {
			p.Gross = *d.GrossCents
		}
		gross := dollars(p.Gross)

		cpp := round(clamp(r.cppRate*(gross-r.cppExemption/periods), r.cppMaximum-cppPaid))
		above := earned + gross - math.Max(earned, r.cppCeiling)
		cpp2 := round(clamp(r.cpp2Rate*above, r.cpp2Maximum-cpp2Paid))
		ei := round(clamp(r.eiRate*gross, r.eiMaximum-eiPaid))

		contribution := 0.0
		if d.On >= t.RetirementFrom {
			contribution = round(gross * t.RetirementPercent / 100)
			p.Match = cents(gross * matched)
		}
		sheltered := 0.0
		if t.TaxAtSource {
			sheltered = contribution * periods
		}
		p.Tax = cents(r.incomeTax(gross*periods, sheltered) * scale / periods)
		p.CPP, p.EI, p.Retirement = cents(cpp+cpp2), cents(ei), cents(contribution)
		p.Net = p.Gross - p.Tax - p.CPP - p.EI - p.Retirement - p.Deductions
		out = append(out, p)

		earned, cppPaid, cpp2Paid, eiPaid = earned+gross, cppPaid+cpp, cpp2Paid+cpp2, eiPaid+ei
	}
	return out
}

func matchPercent(percent float64, tiers []MatchTier) float64 {
	total, floor := 0.0, 0.0
	for _, tier := range tiers {
		total += tier.Rate * math.Max(0, math.Min(percent, tier.UpToPercent)-floor)
		floor = tier.UpToPercent
	}
	return total
}

func clamp(amount, most float64) float64 { return math.Max(0, math.Min(amount, most)) }
func dollars(c int64) float64            { return float64(c) / 100 }
func cents(d float64) int64              { return int64(math.Round(d * 100)) }
func round(d float64) float64            { return dollars(cents(d)) }

func yearOf(on string) int {
	date, err := time.Parse(time.DateOnly, on)
	if err != nil {
		return 0
	}
	return date.Year()
}
