package forecast

import (
	"math"
	"slices"
	"time"
)

// pay is a paycheque in unrounded dollars.
type pay struct {
	date                                   time.Time
	regular                                bool // one of the pays its month normally has
	gross, net, tax, retirement, deduction float64
	cpp, cpp2, ei                          float64
	match, saved                           float64
	// netNoRetirement is take-home had nothing been contributed.
	netNoRetirement float64
}

func paysPerYear(s Salary) int {
	if s.PaysPerYear > 0 {
		return s.PaysPerYear
	}
	switch s.Calendar.EveryDays {
	case 7:
		return 52
	case 14:
		return 26
	case 28:
		return 13
	case 0:
		return 12 * len(s.Calendar.DaysOfMonth)
	}
	return 0
}

// payDates lists pays on or after start and before end, in order.
func payDates(calendar PayCalendar, start, end time.Time) []time.Time {
	var dates []time.Time
	add := func(date time.Time) {
		if !date.Before(start) && date.Before(end) {
			dates = append(dates, date)
		}
	}
	explicit := slices.Clone(calendar.Dates)
	slices.SortFunc(explicit, time.Time.Compare)
	// scheduled reports whether explicit dates speak for this one.
	scheduled := func(date time.Time) bool {
		return len(explicit) > 0 && !date.Before(explicit[0]) && !date.After(explicit[len(explicit)-1])
	}
	for _, date := range explicit {
		add(date)
	}
	switch {
	case calendar.EveryDays > 0:
		date := calendar.Anchor
		for date.AddDate(0, 0, -calendar.EveryDays).Compare(start) >= 0 {
			date = date.AddDate(0, 0, -calendar.EveryDays)
		}
		for ; date.Before(end); date = date.AddDate(0, 0, calendar.EveryDays) {
			if !scheduled(date) {
				add(date)
			}
		}
	case len(calendar.DaysOfMonth) > 0:
		for month := MonthOf(start); month.first().Before(end); month = month.Add(1) {
			for _, day := range calendar.DaysOfMonth {
				if date := month.first().AddDate(0, 0, min(day, month.days())-1); !scheduled(date) {
					add(date)
				}
			}
		}
	}
	slices.SortFunc(dates, time.Time.Compare)
	return dates
}

// effective is the first day a change applies.
func (c SalaryChange) effective() time.Time {
	if !c.On.IsZero() {
		return c.On
	}
	return c.From.first()
}

func salaryAt(s Salary, month Month) float64 { return salaryOn(s, month.first()) }

func salaryOn(s Salary, date time.Time) float64 {
	annual := s.Annual.dollars()
	for _, change := range sortedChanges(s.Changes) {
		if date.Before(change.effective()) {
			break
		}
		if change.Annual != 0 {
			annual = change.Annual.dollars()
		} else {
			annual *= 1 + change.RaisePercent/100
		}
	}
	return annual
}

// pays reports whether the income has not ended by a month.
func (s SecondIncome) pays(month Month) bool { return s.Until.IsZero() || !s.Until.Before(month) }

// annualAt is the second income's gross in a month.
func (s SecondIncome) annualAt(month Month) float64 {
	return salaryAt(Salary{Annual: s.AnnualGross, Changes: s.Changes}, month)
}

// EstimateYearToDate runs payroll from January up to the start date, for a
// forecast that begins mid-year with no payslip to go by.
func EstimateYearToDate(in Input) YearToDate {
	var y YearToDate
	if in.Salary == nil {
		return y
	}
	earlier := in
	earlier.Start, earlier.StartDay, earlier.YearToDate = Month{Year: in.Start.Year, Month: 1}, 0, nil
	earlier.Months = int(in.Start.Month)
	for _, p := range paycheques(earlier) {
		if !p.date.Before(in.startDate()) {
			break
		}
		y.Gross += toCents(p.gross)
		y.CPP += toCents(p.cpp)
		y.CPP2 += toCents(p.cpp2)
		y.EI += toCents(p.ei)
		y.RetirementContributions += toCents(p.retirement)
		y.TaxSaved += toCents(p.saved)
	}
	return y
}

func sortedChanges(changes []SalaryChange) []SalaryChange {
	sorted := slices.Clone(changes)
	slices.SortStableFunc(sorted, func(a, b SalaryChange) int { return a.effective().Compare(b.effective()) })
	return sorted
}

func matchPercent(percent float64, tiers []MatchTier) float64 {
	total, floor := 0.0, 0.0
	for _, tier := range tiers {
		total += tier.Rate * math.Max(0, math.Min(percent, tier.UpToPercent)-floor)
		floor = tier.UpToPercent
	}
	return total
}

// paycheques runs payroll over the horizon. Contributions start from YearToDate
// in the start year and from zero in each later one.
func paycheques(in Input) []pay {
	if in.Salary == nil {
		return nil
	}
	s := *in.Salary
	periods := float64(paysPerYear(s))
	regular := max(1, paysPerYear(s)/12)
	matched := matchPercent(s.Retirement.Percent, s.Retirement.Match) / 100
	deduction := 0.0
	for _, d := range s.Deductions {
		deduction += d.PerPay.dollars()
	}

	var out []pay
	var year, inMonth int
	var month Month
	var cppPaid, cpp2Paid, eiPaid, earned float64
	// Pays earlier in the first month still count towards its regular pays.
	for _, date := range payDates(s.Calendar, in.Start.first(), in.Start.Add(in.Months).first()) {
		if m := MonthOf(date); m != month {
			month, inMonth = m, 0
		}
		inMonth++
		if date.Before(in.startDate()) || (!s.First.IsZero() && date.Before(s.First)) || (!s.Last.IsZero() && date.After(s.Last)) {
			continue
		}
		if date.Year() != year {
			year, cppPaid, cpp2Paid, eiPaid, earned = date.Year(), 0, 0, 0, 0
			if y := in.YearToDate; y != nil && year == in.Start.Year {
				cppPaid, cpp2Paid, eiPaid, earned = y.CPP.dollars(), y.CPP2.dollars(), y.EI.dollars(), y.Gross.dollars()
			}
		}
		table := tableFor(in, year)
		annual := salaryOn(s, date)
		gross := annual / periods

		var cpp, cpp2 float64
		first := math.Max(0, math.Min(table.CPPRate*(gross-table.CPPExemption.dollars()/periods), table.CPPMaximum.dollars()-cppPaid))
		if in.Options.CPPByPayrollFormula {
			cpp = first
			above := earned + gross - math.Max(earned, table.YMPE.dollars())
			cpp2 = math.Max(0, math.Min(table.CPP2Rate*above, table.CPP2Maximum.dollars()-cpp2Paid))
		} else if earned < table.YMPE.dollars() {
			cpp = first
		} else if earned < table.YAMPE.dollars() {
			cpp2 = math.Max(0, math.Min(table.CPP2Rate*gross, table.CPP2Maximum.dollars()-cpp2Paid))
		}
		ei := math.Max(0, math.Min(table.EIRate*gross, table.EIMaximum.dollars()-eiPaid))

		contribution, match := 0.0, 0.0
		if !month.Before(s.Retirement.From) {
			contribution = gross * s.Retirement.Percent / 100
			match = gross * matched
		}
		fullTax := table.incomeTax(annual, 0, in.Options)
		reducedTax := table.incomeTax(annual, contribution*periods, in.Options)
		tax := fullTax
		if s.Retirement.TaxAtSource {
			tax = reducedTax
		}
		tax /= periods

		out = append(out, pay{
			date: date, regular: inMonth <= regular, gross: gross,
			net:             gross - cpp - cpp2 - ei - tax - deduction - contribution,
			netNoRetirement: gross - cpp - cpp2 - ei - fullTax/periods - deduction,
			tax:             tax, cpp: cpp, cpp2: cpp2, ei: ei, retirement: contribution, deduction: deduction,
			match: match, saved: (fullTax - reducedTax) / periods,
		})
		earned += gross
		cppPaid += cpp
		cpp2Paid += cpp2
		eiPaid += ei
	}
	return out
}
