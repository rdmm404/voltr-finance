package cash

import (
	"context"
	"math"
	"slices"
	"strings"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/payroll"
)

// Payroll is what a job pays and holds back. With a salary in it, each pay's
// take-home is worked out from the gross.
type Payroll struct {
	Salaries          []SalaryRate // oldest first
	RetirementPercent float64      // of gross, into retirement savings
	RetirementFrom    Date         // the first of a month; empty is always
	TaxAtSource       bool         // income tax is lowered by those savings on each pay
	WithholdingScale  float64      // matches income tax to real payslips; 1 is as calculated
	Note              string
	Match             []payroll.MatchTier // ascending
	Deductions        []PayDeduction
}

// SalaryRate is a yearly gross salary from a day on. A raise is another one.
type SalaryRate struct {
	EffectiveOn Date
	AnnualCents int64
	Note        string
}

// PayDeduction is a fixed amount taken after tax from every pay.
type PayDeduction struct {
	Name        string
	PerPayCents int64
	Note        string
}

var paysPerYear = map[Frequency]int{Weekly: 52, Biweekly: 26, Semimonthly: 24, Monthly: 12}

// Payday is one pay, stored or derived, with what it is expected to come to.
type Payday struct {
	Paycheque
	// NetCents is the amount given for this pay, else what is left of its gross,
	// else the source's fixed amount.
	NetCents int64
	// Worked is how the net was worked out; nil without a salary.
	Worked *payroll.Pay
	// beforeAnchor dates came before the pay this source started with.
	beforeAnchor bool
	// extra is a received pay on no date of the pattern, such as a bonus.
	extra bool
}

// pays are a source's pays around a range, sorted, with their expected amounts.
func pays(source IncomeSource, from, to Date) []Payday {
	start := from.MonthStart().AddMonths(-1)
	since := start
	if len(source.Payroll.Salaries) > 0 {
		// CPP and EI depend on what was paid since January.
		since = min(since, Date(start[:4]+"-01-01"))
	}
	days := paydays(source, since, to)
	worked := map[Date]*payroll.Pay{}
	if len(source.Payroll.Salaries) > 0 {
		worked = work(source, days)
	}
	out := days[:0]
	for _, day := range days {
		if day.ID == 0 && day.PayOn < start {
			continue
		}
		day.Worked = worked[day.PayOn]
		switch {
		case day.ExpectedCents != nil:
			day.NetCents = *day.ExpectedCents
		case day.Worked != nil:
			day.NetCents = max(day.Worked.Net, 0)
		case source.FixedNetCents != nil:
			day.NetCents = *source.FixedNetCents
		}
		out = append(out, day)
	}
	return out
}

func work(source IncomeSource, days []Payday) map[Date]*payroll.Pay {
	p := source.Payroll
	terms := payroll.Terms{
		PaysPerYear: paysPerYear[source.Frequency], RetirementPercent: p.RetirementPercent, RetirementFrom: string(p.RetirementFrom),
		TaxAtSource: p.TaxAtSource, WithholdingScale: p.WithholdingScale, Match: p.Match,
	}
	for _, s := range p.Salaries {
		terms.Salaries = append(terms.Salaries, payroll.Salary{EffectiveOn: string(s.EffectiveOn), AnnualCents: s.AnnualCents})
	}
	for _, d := range p.Deductions {
		terms.DeductionCents += d.PerPayCents
	}
	dates := make([]payroll.Date, 0, len(days))
	for _, day := range days {
		gross := day.GrossCents
		if gross == nil && day.extra {
			gross = day.ReceivedCents // at least that
		}
		dates = append(dates, payroll.Date{On: string(day.PayOn), GrossCents: gross})
	}
	out := map[Date]*payroll.Pay{}
	for _, pay := range payroll.Run(terms, dates) {
		out[Date(pay.On)] = &pay
	}
	return out
}

// SalaryOn is the yearly salary of a day; zero without one.
func (p Payroll) SalaryOn(on Date) int64 {
	var rates []payroll.Salary
	for _, s := range p.Salaries {
		rates = append(rates, payroll.Salary{EffectiveOn: string(s.EffectiveOn), AnnualCents: s.AnnualCents})
	}
	return payroll.AnnualOn(rates, string(on))
}

func (p Payroll) valid() error {
	if p.RetirementPercent < 0 || p.RetirementPercent > 100 {
		return apperrors.Validation("the retirement percent is from 0 to 100")
	}
	if math.Round(p.WithholdingScale*1e6) <= 0 || p.WithholdingScale >= 10 {
		return apperrors.Validation("the withholding scale is a positive number near 1")
	}
	if p.RetirementFrom != "" && !p.RetirementFrom.Valid() {
		return apperrors.Validation("give the month retirement savings start")
	}
	for i, s := range p.Salaries {
		if !s.EffectiveOn.Valid() || s.AnnualCents <= 0 {
			return apperrors.Validation("a salary needs a positive yearly amount and the day it starts")
		}
		if i > 0 && s.EffectiveOn == p.Salaries[i-1].EffectiveOn {
			return apperrors.Validation("there are two salaries from " + string(s.EffectiveOn))
		}
	}
	for _, d := range p.Deductions {
		if d.Name == "" || d.PerPayCents < 0 {
			return apperrors.Validation("a deduction needs a name and an amount that is not negative")
		}
	}
	floor := 0.0
	for _, m := range p.Match {
		if math.Round(m.UpToPercent*100) <= math.Round(floor*100) || m.UpToPercent > 100 || m.Rate < 0 || m.Rate >= 100 {
			return apperrors.Validation("match tiers go up in percent, each with a rate that is not negative")
		}
		floor = m.UpToPercent
	}
	return nil
}

// PayrollPatch changes what it holds. A salary replaces the one from the same
// day, a deduction the one of the same name, and Match all the tiers.
type PayrollPatch struct {
	RetirementPercent *float64
	RetirementFrom    *Date // empty is always
	TaxAtSource       *bool
	WithholdingScale  *float64
	Note              *string
	Salaries          []SalaryRate
	RemoveSalaries    []Date
	Deductions        []PayDeduction
	RemoveDeductions  []string
	Match             *[]payroll.MatchTier
}

func (e PayrollPatch) to(p Payroll) (Payroll, error) {
	set := func(target *float64, value *float64) {
		if value != nil {
			*target = *value
		}
	}
	set(&p.RetirementPercent, e.RetirementPercent)
	set(&p.WithholdingScale, e.WithholdingScale)
	if p.WithholdingScale == 0 && e.WithholdingScale == nil {
		p.WithholdingScale = 1
	}
	if e.RetirementFrom != nil {
		p.RetirementFrom = *e.RetirementFrom
		if p.RetirementFrom.Valid() {
			p.RetirementFrom = p.RetirementFrom.MonthStart()
		}
	}
	if e.TaxAtSource != nil {
		p.TaxAtSource = *e.TaxAtSource
	}
	if e.Note != nil {
		p.Note = strings.TrimSpace(*e.Note)
	}
	if e.Match != nil {
		p.Match = *e.Match
	}

	p.Salaries, p.Deductions = slices.Clone(p.Salaries), slices.Clone(p.Deductions)
	for _, on := range e.RemoveSalaries {
		i := slices.IndexFunc(p.Salaries, func(s SalaryRate) bool { return s.EffectiveOn == on })
		if i < 0 {
			return p, notFound("salary from " + string(on))
		}
		p.Salaries = slices.Delete(p.Salaries, i, i+1)
	}
	for _, s := range e.Salaries {
		s.Note = strings.TrimSpace(s.Note)
		p.Salaries = append(slices.DeleteFunc(p.Salaries, func(x SalaryRate) bool { return x.EffectiveOn == s.EffectiveOn }), s)
	}
	slices.SortFunc(p.Salaries, func(a, b SalaryRate) int { return compareDates(a.EffectiveOn, b.EffectiveOn) })
	named := func(name string) func(PayDeduction) bool {
		return func(d PayDeduction) bool { return strings.EqualFold(d.Name, strings.TrimSpace(name)) }
	}
	for _, name := range e.RemoveDeductions {
		i := slices.IndexFunc(p.Deductions, named(name))
		if i < 0 {
			return p, notFound("deduction " + strings.TrimSpace(name))
		}
		p.Deductions = slices.Delete(p.Deductions, i, i+1)
	}
	for _, d := range e.Deductions {
		d.Name, d.Note = strings.TrimSpace(d.Name), strings.TrimSpace(d.Note)
		p.Deductions = append(slices.DeleteFunc(p.Deductions, named(d.Name)), d)
	}
	return p, p.valid()
}

// EditPayroll changes a source's salary, deductions and retirement savings.
func (s *Service) EditPayroll(ctx context.Context, userID int64, ref Ref, edit PayrollPatch) error {
	return s.changing(ctx, userID, IncomeSourceRows, func(repo Repository) error {
		source, err := findSource(ctx, repo, userID, ref)
		if err != nil {
			return err
		}
		if source.Payroll, err = edit.to(source.Payroll); err != nil {
			return err
		}
		if err := validSource(source); err != nil {
			return err
		}
		return repo.SavePayroll(ctx, source.ID, source.Payroll)
	})
}

// NextPay is a source's next pay from today on; nil when there is none.
func (s *Service) NextPay(source IncomeSource) *Payday {
	today := s.today()
	for _, day := range pays(source, today, today.AddMonths(2)) {
		if day.PayOn >= today && day.ReceivedAt == nil && !day.beforeAnchor {
			return &day
		}
	}
	return nil
}
