package forecast

import (
	"math"
	"slices"
)

// TaxTable holds one year's income tax and payroll contribution rules.
type TaxTable struct {
	CPPRate float64
	// CPPBaseRate is the part of CPPRate that earns a tax credit; the rest is
	// the enhancement, which is deductible.
	CPPBaseRate   float64
	CPPExemption  Cents
	CPPMaximum    Cents
	YMPE          Cents
	CPP2Rate      float64
	CPP2Maximum   Cents
	YAMPE         Cents
	EIRate        float64
	EIMaximum     Cents
	EIInsurable   Cents
	Federal       Jurisdiction
	Provincial    Jurisdiction
	Surtax        []Bracket // Threshold is provincial tax; rates add up
	HealthPremium []PremiumBand
	// EmploymentAmount is the federal Canada employment amount.
	EmploymentAmount Cents
	// Scale calibrates computed tax against real withholding. Zero means 1.
	Scale float64
}

// Jurisdiction is a progressive schedule with a basic personal amount.
type Jurisdiction struct {
	Brackets      []Bracket // ascending; Threshold is where the rate starts
	BasicPersonal Cents
}

// Bracket applies Rate above Threshold.
type Bracket struct {
	Threshold Cents
	Rate      float64
	// Frozen thresholds are not indexed.
	Frozen bool
}

// PremiumBand charges Base plus Rate on income above Over, up to Maximum.
type PremiumBand struct {
	Over    Cents
	Base    Cents
	Rate    float64
	Maximum Cents
}

func progressive(income float64, brackets []Bracket) float64 {
	total := 0.0
	for i, b := range brackets {
		low := b.Threshold.dollars()
		if income <= low {
			break
		}
		high := income
		if i+1 < len(brackets) {
			high = math.Min(income, brackets[i+1].Threshold.dollars())
		}
		total += (high - low) * b.Rate
	}
	return total
}

func (t TaxTable) cpp(income float64) float64 {
	return math.Min(t.CPPMaximum.dollars(), t.CPPRate*math.Max(0, math.Min(income, t.YMPE.dollars())-t.CPPExemption.dollars()))
}

func (t TaxTable) ei(income float64) float64 {
	return math.Min(t.EIMaximum.dollars(), t.EIRate*math.Min(income, t.EIInsurable.dollars()))
}

func (t TaxTable) healthPremium(income float64) float64 {
	for i := len(t.HealthPremium) - 1; i >= 0; i-- {
		band := t.HealthPremium[i]
		if income > band.Over.dollars() {
			return math.Min(band.Maximum.dollars(), band.Base.dollars()+(income-band.Over.dollars())*band.Rate)
		}
	}
	return 0
}

func (t TaxTable) cpp2(income float64) float64 {
	ympe := t.YMPE.dollars()
	if income <= ympe {
		return 0
	}
	return math.Min(t.CPP2Maximum.dollars(), t.CPP2Rate*(math.Min(income, t.YAMPE.dollars())-ympe))
}

// incomeTax is the annual tax on a salary less deductions from taxable income.
func (t TaxTable) incomeTax(salary, deductions float64, options Options) float64 {
	income := math.Max(0, salary-deductions)
	taxable := income
	contributions := t.cpp(income) + t.ei(income)
	if options.DeductEnhancedCPP && t.CPPRate > 0 {
		// Contributions follow earnings, which retirement savings do not lower.
		cpp := t.cpp(salary)
		base := cpp * t.CPPBaseRate / t.CPPRate
		taxable = math.Max(0, income-(cpp-base)-t.cpp2(salary))
		contributions = base + t.ei(salary)
	}
	net := func(j Jurisdiction, extraCredit float64) float64 {
		credit := (j.BasicPersonal.dollars() + extraCredit + contributions) * j.lowestRate()
		return math.Max(0, progressive(taxable, j.Brackets)-credit)
	}
	employment := 0.0
	if options.ClaimEmploymentAmount {
		employment = math.Min(salary, t.EmploymentAmount.dollars())
	}
	federal, provincial := net(t.Federal, employment), net(t.Provincial, 0)
	surtax := 0.0
	for _, s := range t.Surtax {
		surtax += s.Rate * math.Max(0, provincial-s.Threshold.dollars())
	}
	scale := t.Scale
	if scale == 0 {
		scale = 1
	}
	return (federal + provincial + surtax + t.healthPremium(taxable)) * scale
}

func (j Jurisdiction) lowestRate() float64 {
	if len(j.Brackets) == 0 {
		return 0
	}
	return j.Brackets[0].Rate
}

// netAnnual is take-home on a salary with no other deductions.
func (t TaxTable) netAnnual(salary float64, options Options) float64 {
	return salary - t.incomeTax(salary, 0, options) - t.cpp(salary) - t.cpp2(salary) - t.ei(salary)
}

// indexed raises the amounts that follow inflation. Rates, the CPP exemption,
// frozen thresholds and the health premium stay.
func (t TaxTable) indexed(factor float64) TaxTable {
	up := func(c Cents) Cents { return toCents(c.dollars() * factor) }
	brackets := func(in []Bracket) []Bracket {
		out := slices.Clone(in)
		for i := range out {
			if !out[i].Frozen {
				out[i].Threshold = up(out[i].Threshold)
			}
		}
		return out
	}
	t.YMPE, t.YAMPE, t.EIInsurable, t.EmploymentAmount = up(t.YMPE), up(t.YAMPE), up(t.EIInsurable), up(t.EmploymentAmount)
	t.CPPMaximum = toCents(t.CPPRate * (t.YMPE - t.CPPExemption).dollars())
	t.CPP2Maximum = toCents(t.CPP2Rate * (t.YAMPE - t.YMPE).dollars())
	t.EIMaximum = toCents(t.EIRate * t.EIInsurable.dollars())
	t.Federal.Brackets, t.Federal.BasicPersonal = brackets(t.Federal.Brackets), up(t.Federal.BasicPersonal)
	t.Provincial.Brackets, t.Provincial.BasicPersonal = brackets(t.Provincial.Brackets), up(t.Provincial.BasicPersonal)
	t.Surtax = brackets(t.Surtax)
	return t
}

// tableFor picks the table for a year.
func tableFor(in Input, year int) TaxTable {
	best, earliest := 0, 0
	for y := range in.TaxTables {
		if y <= year && y > best {
			best = y
		}
		if earliest == 0 || y < earliest {
			earliest = y
		}
	}
	if best == 0 {
		return in.TaxTables[earliest]
	}
	table := in.TaxTables[best]
	if in.Options.IndexTaxTables && best < year {
		factor := 1.0
		for y := best + 1; y <= year; y++ {
			factor *= 1 + percentFor(in.Inflation, y)/100
		}
		return table.indexed(factor)
	}
	return table
}

// percentFor is the latest entry at or before year, or else the earliest.
func percentFor(percents []YearPercent, year int) float64 {
	if len(percents) == 0 {
		return 0
	}
	best := percents[0]
	for _, p := range percents[1:] {
		if (p.FromYear <= year && (p.FromYear > best.FromYear || best.FromYear > year)) || (best.FromYear > year && p.FromYear < best.FromYear) {
			best = p
		}
	}
	return best.Percent
}
