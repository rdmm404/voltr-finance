package forecast_test

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
)

func biweekly(annual forecast.Cents) *forecast.Salary {
	return &forecast.Salary{
		Annual:   annual,
		Calendar: forecast.PayCalendar{Anchor: day(2031, 1, 3), EveryDays: 14},
		Retirement: forecast.Retirement{
			Percent: 5, RefundMonth: time.April,
		},
	}
}

func payroll(start forecast.Month, months int, annual forecast.Cents) forecast.Input {
	return forecast.Input{
		Start: start, Months: months, Salary: biweekly(annual),
		TaxTables: map[int]forecast.TaxTable{2031: ontario2026(1)},
	}
}

// A forecast started mid-year with the right totals must pay exactly what a
// whole-year forecast pays from then on.
func TestYearToDateMatchesAWholeYear(t *testing.T) {
	for _, formula := range []bool{false, true} {
		for _, startDay := range []int{1, 13, 18, 30} {
			for _, m := range []time.Month{time.March, time.July, time.September, time.December} {
				whole := payroll(month(2031, time.January), 24, 14_000_000)
				whole.Options.CPPByPayrollFormula = formula
				full := run(t, whole)

				from := day(2031, m, startDay)
				var ytd forecast.YearToDate
				var rest []forecast.Paycheque
				for _, p := range full.Paycheques {
					if !p.Date.Before(from) {
						rest = append(rest, p)
						continue
					}
					ytd.Gross += p.Gross
					ytd.CPP += p.CPP
					ytd.CPP2 += p.CPP2
					ytd.EI += p.EI
					ytd.TaxSaved += p.TaxSaved
				}
				part := payroll(month(2031, m), 24-int(m)+1, 14_000_000)
				part.StartDay, part.YearToDate, part.Options.CPPByPayrollFormula = startDay, &ytd, formula
				got := run(t, part)

				name := from.Format(time.DateOnly)
				if len(got.Paycheques) != len(rest) {
					t.Fatalf("%s: %d pays, want %d", name, len(got.Paycheques), len(rest))
				}
				for i, p := range got.Paycheques {
					// Totals in whole cents can move a contribution by a cent or two.
					if p.Date != rest[i].Date || math.Abs(float64(p.Net-rest[i].Net)) > 40 || math.Abs(float64(p.CPPEI-rest[i].CPPEI)) > 40 {
						t.Fatalf("%s formula=%v pay %d = %+v, want %+v", name, formula, i, p, rest[i])
					}
				}
				refund, want := got.Months[16-int(m)].Refund, full.Months[15].Refund
				if math.Abs(float64(refund-want)) > 40 || want == 0 {
					t.Fatalf("%s: April refund %d, want %d", name, refund, want)
				}
			}
		}
	}
}

func TestTaxSavedSoFarIsEstimatedFromContributions(t *testing.T) {
	in := payroll(month(2031, time.December), 6, 9_000_000)
	in.Salary.Retirement.From = month(2032, time.January)
	in.YearToDate = &forecast.YearToDate{RetirementContributions: 500_000, LastYearTaxSaved: 7_000}
	r := run(t, in)
	// April of the next year refunds roughly a marginal rate on 5,000.
	if got := r.Months[4].Refund; got < 140_000 || got > 180_000 {
		t.Fatalf("refund = %d", got)
	}
	in.Start, in.Months = month(2031, time.April), 1
	if got := run(t, in).Months[0].Refund; got != 7_000 {
		t.Fatalf("last year's refund = %d", got)
	}
}

func TestPartialFirstMonthCountsOnlyWhatIsStillToCome(t *testing.T) {
	in := payroll(month(2031, time.April), 2, 2_600_000)
	in.StartDay = 16
	in.Costs = []forecast.RecurringCost{
		{Key: "spread", Monthly: 30_000},
		{Key: "paid", Monthly: 7_000, DueDay: 1},
		{Key: "due", Monthly: 900, DueDay: 28},
	}
	in.SecondIncome = &forecast.SecondIncome{NetMonthly: 60_000}
	in.Refunds = []forecast.Refund{
		{Month: time.April, Amount: 100, DueDay: 10},
		{Month: time.April, Amount: 20, DueDay: 20},
		{Month: time.April, Amount: 3},
	}
	in.SavingsTarget = &forecast.SavingsTarget{}
	r := run(t, in)
	first := r.Months[0]
	// Pays fall on April 11 and 25; 15 of the month's 30 days remain.
	if first.PayCount != 1 || first.RecurringSpend != 15_900 || first.SecondIncome != 30_000 || first.Refund != 23 || first.Target != nil {
		t.Fatalf("first month = %+v", first)
	}
	if r.Months[1].RecurringSpend != 37_900 || r.Months[1].Target == nil {
		t.Fatalf("second month = %+v", r.Months[1])
	}
	// Averages skip the partial month.
	if r.Summary.AverageSpend != 37_900 {
		t.Fatalf("average spend = %d", r.Summary.AverageSpend)
	}
}

func TestRegisteredRoomIsAsOfTheStartDate(t *testing.T) {
	for _, start := range []time.Month{time.January, time.June} {
		in := savingsOnly()
		in.Start, in.Months = month(2031, start), 13
		in.OpeningChequing = 0
		in.Registered = &forecast.RegisteredAccount{Room: 1_000, YearlyLimit: 500, WithdrawnThisYear: 40}
		r := run(t, in)
		if r.Months[0].RegisteredRoom != 1_000 || r.Months[13-int(start)+1-1].RegisteredRoom != 1_540 {
			t.Fatalf("start %v: room = %d then %d", start, r.Months[0].RegisteredRoom, r.Months[13-int(start)].RegisteredRoom)
		}
	}
}

func TestCostBoundsAndRisingRunningCosts(t *testing.T) {
	in := savingsOnly(forecast.Goal{
		Key: "a", Spend: forecast.WhenFunded, MonthlyCost: 1_000,
		MonthlyCostRise: &forecast.Rise{First: month(2031, time.May), Percent: []forecast.YearPercent{{FromYear: 2031, Percent: 10}}},
	})
	in.Costs = []forecast.RecurringCost{{Key: "lease", Monthly: 200, From: month(2031, time.April), Until: month(2031, time.May)}}
	r := run(t, in)
	var costs, running []forecast.Cents
	for _, m := range r.Months[:4] {
		costs, running = append(costs, m.RecurringSpend), append(running, m.RunningCosts)
	}
	if !reflect.DeepEqual(costs, []forecast.Cents{0, 200, 200, 0}) || !reflect.DeepEqual(running, []forecast.Cents{0, 1_000, 1_100, 1_100}) {
		t.Fatalf("costs %v running %v", costs, running)
	}
}

func TestRegularPayForEveryCalendar(t *testing.T) {
	for name, tc := range map[string]struct {
		calendar forecast.PayCalendar
		perYear  int
		regular  int
		extra    bool
	}{
		"weekly":      {calendar: forecast.PayCalendar{Anchor: day(2031, 1, 3), EveryDays: 7}, regular: 4, extra: true},
		"biweekly":    {calendar: forecast.PayCalendar{Anchor: day(2031, 1, 3), EveryDays: 14}, regular: 2, extra: true},
		"semimonthly": {calendar: forecast.PayCalendar{DaysOfMonth: []int{15, 31}}, regular: 2},
		"monthly":     {calendar: forecast.PayCalendar{DaysOfMonth: []int{31}}, regular: 1},
	} {
		t.Run(name, func(t *testing.T) {
			in := forecast.Input{
				Start: month(2031, time.January), Months: 12, TaxTables: map[int]forecast.TaxTable{2031: flatTable(0)},
				Salary: &forecast.Salary{Annual: 5_200_000, Calendar: tc.calendar},
			}
			r := run(t, in)
			gross := r.Paycheques[0].Gross
			sawExtra := false
			for _, m := range r.Months {
				if math.Abs(float64(m.RegularPay-forecast.Cents(tc.regular)*gross)) > 1 {
					t.Fatalf("%v regular = %d with %d pays of %d", m.Month, m.RegularPay, m.PayCount, gross)
				}
				sawExtra = sawExtra || m.ExtraPay > 0
			}
			if sawExtra != tc.extra {
				t.Fatalf("extra pay seen = %v", sawExtra)
			}
		})
	}
	// A pay already received still counts towards the month's regular ones.
	in := payroll(month(2031, time.January), 1, 2_600_000)
	in.StartDay = 20
	if m := run(t, in).Months[0]; m.RegularPay != 0 || m.ExtraPay == 0 || m.PayCount != 1 {
		t.Fatalf("third pay after the start = %+v", m)
	}
}

func TestPayGoalShortfalls(t *testing.T) {
	in := savingsOnly(forecast.Goal{Key: "a", Target: 150_000, Spend: forecast.InMonth, Month: month(2031, time.April),
		Advance: &forecast.Advance{Amount: 20_000, Month: month(2031, time.April)}})
	off := run(t, in)
	in.Options.PayGoalShortfalls = true
	on := run(t, in)
	if off.Months[1].Chequing != 0 || on.Months[1].Chequing != -50_000 || on.Goals[0].Shortfall != 50_000 {
		t.Fatalf("chequing %d and %d, goal %+v", off.Months[1].Chequing, on.Months[1].Chequing, on.Goals[0])
	}
}

func TestCPPByPayrollFormulaReachesBothMaximums(t *testing.T) {
	in := payroll(month(2031, time.January), 12, 14_800_000)
	total := func() (cpp, cpp2 forecast.Cents) {
		for _, p := range run(t, in).Paycheques {
			cpp, cpp2 = cpp+p.CPP, cpp2+p.CPP2
		}
		return
	}
	if _, cpp2 := total(); cpp2 >= 41_600 {
		t.Fatalf("the ported rule collected all of CPP2: %d", cpp2)
	}
	in.Options.CPPByPayrollFormula = true
	if cpp, cpp2 := total(); math.Abs(float64(cpp-423_045)) > 5 || math.Abs(float64(cpp2-41_600)) > 5 {
		t.Fatalf("cpp %d cpp2 %d", cpp, cpp2)
	}
}

// yearTax is the tax on a year of monthly pays.
func yearTax(t *testing.T, table forecast.TaxTable, annual forecast.Cents, options forecast.Options) float64 {
	in := forecast.Input{
		Start: month(2031, time.January), Months: 12, TaxTables: map[int]forecast.TaxTable{2031: table},
		Salary:  &forecast.Salary{Annual: annual, Calendar: forecast.PayCalendar{DaysOfMonth: []int{1}}},
		Options: options,
	}
	total := forecast.Cents(0)
	for _, p := range run(t, in).Paycheques {
		total += p.Tax
	}
	return float64(total) / 100
}

func TestTaxCorrections(t *testing.T) {
	table := ontario2026(1)
	plain := yearTax(t, table, 12_000_000, forecast.Options{})

	// Deducting 1,127.00 (the enhanced 1% and CPP2) saves tax at the marginal
	// rate, less the credit that amount no longer earns.
	enhanced := 4230.45*(.0595-.0495)/.0595 + 416
	want := enhanced*(.26+.1116*1.56) - (4230.45*.01/.0595)*(.14+.0505*1.56)
	if got := plain - yearTax(t, table, 12_000_000, forecast.Options{DeductEnhancedCPP: true}); math.Abs(got-want) > .1 {
		t.Fatalf("enhanced CPP saves %.2f, want %.2f", got, want)
	}
	// The employment amount is a federal credit only.
	if got := plain - yearTax(t, table, 12_000_000, forecast.Options{ClaimEmploymentAmount: true}); math.Abs(got-1501*.14) > .1 {
		t.Fatalf("employment amount saves %.2f", got)
	}
}

func TestIndexTaxTables(t *testing.T) {
	in := payroll(month(2032, time.January), 1, 40_000_000)
	in.Salary.Retirement.Percent = 0
	flat := run(t, in).Paycheques[0]
	in.Options.IndexTaxTables = true
	in.Inflation = []forecast.YearPercent{{FromYear: 2031, Percent: 3}}
	indexed := run(t, in).Paycheques[0]
	if indexed.Tax >= flat.Tax {
		t.Fatalf("indexing did not lower tax: %d, %d", indexed.Tax, flat.Tax)
	}
	// It matches a hand-indexed table: everything but the frozen thresholds,
	// the CPP exemption, the rates and the health premium.
	table := ontario2026(1)
	up := func(c *forecast.Cents) { *c = cents(float64(*c) / 100 * 1.03) }
	for _, b := range [][]forecast.Bracket{table.Federal.Brackets, table.Provincial.Brackets, table.Surtax} {
		for i := range b {
			if !b[i].Frozen {
				up(&b[i].Threshold)
			}
		}
	}
	for _, c := range []*forecast.Cents{&table.Federal.BasicPersonal, &table.Provincial.BasicPersonal, &table.YMPE, &table.YAMPE, &table.EIInsurable} {
		up(c)
	}
	table.CPPMaximum = cents(.0595 * (float64(table.YMPE)/100 - 3500))
	table.CPP2Maximum = cents(.04 * float64(table.YAMPE-table.YMPE) / 100)
	table.EIMaximum = cents(.0163 * float64(table.EIInsurable) / 100)
	in.Options.IndexTaxTables = false
	in.TaxTables = map[int]forecast.TaxTable{2032: table}
	if want := run(t, in).Paycheques[0]; indexed != want {
		t.Fatalf("indexed = %+v, want %+v", indexed, want)
	}
}

func TestInflateKeepTargetsAndRunningCosts(t *testing.T) {
	in := savingsOnly(
		forecast.Goal{Key: "spent", Spend: forecast.WhenFunded, MonthlyCost: 1_000},
		forecast.Goal{Key: "kept", Target: 50_000},
	)
	in.Months = 11
	in.Inflation = []forecast.YearPercent{{FromYear: 2031, Percent: 10}}
	in.Options = forecast.Options{InflateKeepTargets: true, InflateRunningCosts: true}
	r := run(t, in)
	// March to December, then January.
	last := r.Months[10]
	if r.Months[9].Goals[1].Target != 50_000 || last.Goals[1].Target != 55_000 || last.RunningCosts != 1_100 || r.Goals[1].Target != 55_000 {
		t.Fatalf("january = %+v", last)
	}

	// A goal full before the target rose still counts as funded back then.
	full := savingsOnly(forecast.Goal{Key: "kept", Target: 50_000})
	full.Months, full.Inflation, full.Options = 11, in.Inflation, in.Options
	if got := run(t, full).Goals[0]; got.FundedMonth != month(2031, time.March) {
		t.Fatalf("funded = %v", got.FundedMonth)
	}
}

func TestChangeErrorsNameTheChange(t *testing.T) {
	in := savingsOnly(forecast.Goal{Key: "a"}, forecast.Goal{Key: "b"})
	for body, want := range map[string]string{
		`[{"op":"goal.explode"}]`:                                         `change 1 (goal.explode): unknown operation`,
		`[{"op":"goal.target","key":"a"}]`:                                `goal.target needs amount`,
		`[{"op":"chequing.floor","amount":1,"percent":2}]`:                `chequing.floor does not take percent`,
		`[{"op":"plan.clear"},{"op":"goal.target","key":"z","amount":1}]`: `change 2 (goal.target): there is no goal "z"`,
		`[{"op":"goals.order","order":["a"]}]`:                            `order must name every goal once`,
		`[{"op":"goal.target","key":"a","amount":-1}]`:                    `goal amounts cannot be negative`,
		`[{"op":"salary.raise","percent":1,"from":"2031-04"}]`:            `there is no salary`,
		`[{"op":"goal.spend_month","key":"a","month":"April"}]`:           `is not YYYY-MM`,
		`[{"op":"plan.clear","amout":1}]`:                                 `unknown field "amout"`,
		`[{"op":"option.set","key":"nope","enabled":true}]`:               `there is no option "nope"`,
	} {
		changes, err := forecast.ParseChanges([]byte(body))
		if err == nil {
			_, err = forecast.Apply(in, changes)
		}
		if !apperrors.IsKind(err, apperrors.KindValidation) || !strings.Contains(apperrors.MessageOf(err), want) {
			t.Errorf("%s: error = %v, want %q", body, err, want)
		}
	}
}

func TestEveryOperation(t *testing.T) {
	in := payroll(month(2031, time.January), 12, 6_000_000)
	in.Costs = []forecast.RecurringCost{{Key: "c", Monthly: 100, Rise: &forecast.Rise{First: month(2032, time.January), Percent: []forecast.YearPercent{{FromYear: 2031, Percent: 1}}}}}
	in.OneOffs = []forecast.OneOff{{Key: "o", Amount: 100, Month: month(2031, time.May)}}
	in.Refunds = []forecast.Refund{{Key: "r", Month: time.April, Amount: 1}}
	in.Registered = &forecast.RegisteredAccount{}
	in.Goals = []forecast.Goal{{Key: "a", Target: 100}, {Key: "b", Target: 100}}
	in.PlanChanges = []forecast.PlanChange{{From: month(2031, time.June), Order: []string{"a", "b"}, Targets: map[string]forecast.Cents{"a": 500}}}

	body := `[
		{"op":"chequing.opening","amount":5},{"op":"chequing.floor","amount":6},
		{"op":"salary.annual","amount":7000000},{"op":"salary.annual","amount":8000000,"from":"2031-07"},
		{"op":"retirement.percent","percent":4},{"op":"retirement.from","month":"2031-02"},
		{"op":"second_income.set","amount":1200000,"from":"2031-03"},
		{"op":"cost.set","key":"c","amount":300},{"op":"cost.add","key":"c","amount":-1000},{"op":"cost.rise","key":"c","percent":3},
		{"op":"one_off.set","key":"o","amount":300},{"op":"one_off.add","key":"o","amount":1},{"op":"one_off.month","key":"o","month":"2031-08"},
		{"op":"goals.swap","order":["a","b"]},{"op":"goal.add_target","key":"a","amount":10},
		{"op":"goal.running_cost","key":"a","amount":50},{"op":"goal.add_running_cost","key":"a","amount":5},
		{"op":"goal.spend_month","key":"a","month":"2031-09"},{"op":"goal.advance","key":"a","amount":40,"month":"2031-08"},
		{"op":"goal.spend_when_funded","key":"b"},{"op":"savings.off_the_top","percent":10},
		{"op":"savings.borrow_from","order":["a","overflow"]},{"op":"savings.target","amount":70},
		{"op":"refund.set","key":"r","amount":80},{"op":"registered.room","amount":90},
		{"op":"inflation.set","percent":2},{"op":"option.set","key":"index_tax_tables","enabled":true}
	]`
	changes, err := forecast.ParseChanges([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	got, err := forecast.Apply(in, changes)
	if err != nil {
		t.Fatal(err)
	}
	a, b := got.Goals[1], got.Goals[0]
	switch {
	case got.OpeningChequing != 5, got.ChequingFloor != 6, got.Salary.Annual != 7_000_000, got.Salary.Changes[0].Annual != 8_000_000,
		got.Salary.Retirement.Percent != 4, got.Salary.Retirement.From != month(2031, time.February),
		got.SecondIncome.AnnualGross != 1_200_000, got.Costs[0].Monthly != 0, got.Costs[0].Rise.Percent[0].Percent != 3,
		got.OneOffs[0].Amount != 301, got.OneOffs[0].Month != month(2031, time.August),
		b.Key != "b", b.Spend != forecast.WhenFunded, a.Target != 110, got.PlanChanges[0].Targets["a"] != 510,
		!reflect.DeepEqual(got.PlanChanges[0].Order, []string{"b", "a"}), a.MonthlyCost != 55, a.Spend != forecast.InMonth,
		a.Advance.Amount != 40, got.Rules.OffTheTopPercent != 10, got.SavingsTarget.Monthly != 70, got.Refunds[0].Amount != 80,
		got.Registered.Room != 90, got.Inflation[0].Percent != 2, !got.Options.IndexTaxTables:
		t.Fatalf("applied = %+v", got)
	}
	run(t, got)
}

// The published 2027 figures are consistent with each other.
func TestOntario2027Table(t *testing.T) {
	table := ontario2027()
	if got := cents(table.CPPRate * float64(table.YMPE-table.CPPExemption) / 100); got != table.CPPMaximum {
		t.Fatalf("CPP maximum %d", got)
	}
	if got := cents(table.CPP2Rate * float64(table.YAMPE-table.YMPE) / 100); got != table.CPP2Maximum {
		t.Fatalf("CPP2 maximum %d", got)
	}
	if got := cents(table.EIRate * float64(table.EIInsurable) / 100); got != table.EIMaximum {
		t.Fatalf("EI maximum %d", got)
	}
}
