package forecast_test

import (
	"reflect"
	"testing"
	"time"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
)

func month(year int, m time.Month) forecast.Month { return forecast.Month{Year: year, Month: m} }

func day(year int, m time.Month, d int) time.Time {
	return time.Date(year, m, d, 0, 0, 0, 0, time.UTC)
}

// flatTable taxes everything at 10% and has no payroll contributions.
func flatTable(rate float64) forecast.TaxTable {
	return forecast.TaxTable{Federal: forecast.Jurisdiction{Brackets: []forecast.Bracket{{Rate: rate}}}}
}

func amount(c forecast.Cents) *forecast.Cents { return &c }

// savingsOnly has no income: 1,000.00 opens in chequing and is swept in the
// first month.
func savingsOnly(goals ...forecast.Goal) forecast.Input {
	return forecast.Input{Start: month(2031, time.March), Months: 6, OpeningChequing: 100_000, Goals: goals}
}

func run(t *testing.T, in forecast.Input) forecast.Result {
	t.Helper()
	r, err := forecast.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestPlanChangeReordersAndRetargets(t *testing.T) {
	in := forecast.Input{
		Start: month(2031, time.March), Months: 4,
		Salary: &forecast.Salary{
			Annual: 1_200_000, PaysPerYear: 12,
			Calendar: forecast.PayCalendar{Dates: []time.Time{day(2031, 6, 1), day(2031, 3, 1), day(2031, 4, 1), day(2031, 5, 1)}},
		},
		TaxTables: map[int]forecast.TaxTable{2030: flatTable(0)},
		Goals: []forecast.Goal{
			{Key: "a", Target: 1_000_000},
			{Key: "b", Target: 50_000},
		},
		PlanChanges: []forecast.PlanChange{
			{From: month(2031, time.May), Order: []string{"b", "a"}},
			{From: month(2031, time.June), Targets: map[string]forecast.Cents{"b": 120_000}},
		},
	}
	r := run(t, in)
	var got [][2]forecast.Cents
	for _, m := range r.Months {
		got = append(got, [2]forecast.Cents{m.Goals[0].Contribution, m.Goals[1].Contribution})
	}
	want := [][2]forecast.Cents{{100_000, 0}, {100_000, 0}, {50_000, 50_000}, {30_000, 70_000}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("contributions = %v, want %v", got, want)
	}
	if b := r.Goals[1]; b.Target != 120_000 || b.FundedMonth != month(2031, time.June) {
		t.Fatalf("goal b = %+v", b)
	}
	if r.Months[2].Goals[1].Target != 50_000 || r.Months[3].Goals[1].Target != 120_000 {
		t.Fatalf("monthly targets = %v, %v", r.Months[2].Goals[1].Target, r.Months[3].Goals[1].Target)
	}
}

func TestPlanChangeBeforeStartAppliesFromTheFirstMonth(t *testing.T) {
	in := savingsOnly(forecast.Goal{Key: "a", Target: 500_000}, forecast.Goal{Key: "b", Target: 500_000})
	in.PlanChanges = []forecast.PlanChange{{From: month(2030, time.January), Order: []string{"b", "a"}}}
	if got := run(t, in).Months[0].Goals[1].Contribution; got != 100_000 {
		t.Fatalf("b contribution = %d", got)
	}
}

func TestPayCalendarAnchorMayFollowTheStart(t *testing.T) {
	in := forecast.Input{
		Start: month(2031, time.March), Months: 1,
		Salary: &forecast.Salary{
			Annual: 2_600_000, PaysPerYear: 26,
			Calendar: forecast.PayCalendar{Anchor: day(2032, 1, 9), EveryDays: 14},
		},
		TaxTables: map[int]forecast.TaxTable{2031: flatTable(.1)},
	}
	r := run(t, in)
	if len(r.Paycheques) != 2 || r.Paycheques[0].Date != day(2031, 3, 7) || r.Paycheques[0].Net != 90_000 {
		t.Fatalf("paycheques = %+v", r.Paycheques)
	}
}

func TestTaxTablesFallBackToTheLatestEarlierYear(t *testing.T) {
	in := forecast.Input{
		Start: month(2031, time.December), Months: 14,
		Salary: &forecast.Salary{
			Annual: 1_200_000, PaysPerYear: 12,
			Calendar: forecast.PayCalendar{Dates: []time.Time{day(2031, 12, 1), day(2032, 1, 1), day(2033, 1, 1)}},
		},
		TaxTables: map[int]forecast.TaxTable{2032: flatTable(.2), 2030: flatTable(.1)},
	}
	var got []forecast.Cents
	for _, p := range run(t, in).Paycheques {
		got = append(got, p.Tax)
	}
	if want := []forecast.Cents{10_000, 20_000, 20_000}; !reflect.DeepEqual(got, want) {
		t.Fatalf("tax = %v, want %v", got, want)
	}
}

func TestRunningCostsOptionReducesFreeCash(t *testing.T) {
	in := savingsOnly(forecast.Goal{Key: "a", Target: 100_000, Spend: forecast.WhenFunded, MonthlyCost: 1_200})
	in.SavingsTarget = &forecast.SavingsTarget{}
	off := run(t, in)
	in.Options.RunningCostsAreSpending = true
	on := run(t, in)
	// Five of the six months carry the cost.
	if off.Summary.FreeCash-on.Summary.FreeCash != 1_000 || on.Months[1].Target.Planned != 1_200 {
		t.Fatalf("free cash %d -> %d", off.Summary.FreeCash, on.Summary.FreeCash)
	}
}

func TestCompareLeavesTheBaselineAlone(t *testing.T) {
	in := savingsOnly(forecast.Goal{Key: "a", Target: 60_000}, forecast.Goal{Key: "b", Target: 60_000, Spend: forecast.WhenFunded})
	in.PlanChanges = []forecast.PlanChange{{From: month(2031, time.April), Targets: map[string]forecast.Cents{"a": 60_000}}}
	before := in.Clone()
	got, err := forecast.Compare(in, []forecast.Scenario{{Name: "b first", Changes: []forecast.Change{
		{Op: forecast.OpSwapGoals, Order: []string{"a", "b"}},
		{Op: forecast.OpGoalAddTarget, Key: "a", Amount: amount(-1)},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, before) {
		t.Fatal("baseline input was modified")
	}
	// Goals are matched by key, not position.
	d := got.Variants[0].Delta.Goals
	if d[1].Key != "b" || d[1].SpentSooner != 6 || d[1].EndBalance != -40_000 {
		t.Fatalf("delta = %+v", d)
	}
}

func TestRunRejectsBadInput(t *testing.T) {
	base := func() forecast.Input { return savingsOnly(forecast.Goal{Key: "a"}, forecast.Goal{Key: "b"}) }
	for name, edit := range map[string]func(*forecast.Input){
		"no horizon":           func(in *forecast.Input) { in.Months = 0 },
		"negative one-off":     func(in *forecast.Input) { in.OneOffs = []forecast.OneOff{{Amount: -1}} },
		"refund without month": func(in *forecast.Input) { in.Refunds = []forecast.Refund{{Amount: 1}} },
		"duplicate goal":       func(in *forecast.Input) { in.Goals[1].Key = "a" },
		"reserved goal key":    func(in *forecast.Input) { in.Goals[1].Key = forecast.Overflow },
		"missing goal month":   func(in *forecast.Input) { in.Goals[0].Spend = forecast.InMonth },
		"unknown borrow goal":  func(in *forecast.Input) { in.Rules.BorrowFrom = []string{"z"} },
		"partial order": func(in *forecast.Input) {
			in.PlanChanges = []forecast.PlanChange{{Order: []string{"a"}}}
		},
		"repeated order": func(in *forecast.Input) {
			in.PlanChanges = []forecast.PlanChange{{Order: []string{"a", "a"}}}
		},
		"unknown target": func(in *forecast.Input) {
			in.PlanChanges = []forecast.PlanChange{{Targets: map[string]forecast.Cents{"z": 1}}}
		},
		"salary without tables": func(in *forecast.Input) {
			in.Salary = &forecast.Salary{PaysPerYear: 26, Calendar: forecast.PayCalendar{Anchor: day(2031, 1, 1), EveryDays: 14}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			in := base()
			edit(&in)
			if _, err := forecast.Run(in); !apperrors.IsKind(err, apperrors.KindValidation) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}
