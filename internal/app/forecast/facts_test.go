package forecast_test

import (
	"testing"
	"time"

	"rdmm404/voltr-finance/internal/app/forecast"
)

// A known current month replaces that month's pay and recurring costs only.
func TestCurrentMonthOtherPayAndRepeatedOneOffs(t *testing.T) {
	start := month(2031, time.March)
	in := forecast.Input{
		Start: start, StartDay: 20, Months: 3, OpeningChequing: 100_000,
		CurrentMonth: &forecast.CurrentMonth{Pay: 200_000, Spend: 50_000},
		OtherPay: []forecast.Payment{
			{Date: day(2031, 3, 28), Amount: 999_999}, // already inside CurrentMonth
			{Date: day(2031, 4, 10), Amount: 300_000},
		},
		Costs:   []forecast.RecurringCost{{Key: "a", Monthly: 80_000}},
		OneOffs: []forecast.OneOff{{Key: "c", Amount: 10_000, Month: start}, {Key: "c", Amount: 10_000, Month: start.Add(1)}},
	}
	got := run(t, in)
	if m := got.Months[0]; m.Income != 200_000 || m.RecurringSpend != 50_000 || m.OneOffs != 10_000 {
		t.Fatalf("first month = %+v", m)
	}
	if m := got.Months[1]; m.Income != 300_000 || m.RecurringSpend != 80_000 {
		t.Fatalf("second month = %+v", m)
	}
	amount := forecast.Cents(25_000)
	changed, err := forecast.Apply(in, []forecast.Change{{Op: forecast.OpOneOffSet, Key: "c", Amount: &amount}})
	if err != nil {
		t.Fatal(err)
	}
	if changed.OneOffs[0].Amount != amount || changed.OneOffs[1].Amount != amount || in.OneOffs[1].Amount != 10_000 {
		t.Fatalf("every payment under the key changes: %+v", changed.OneOffs)
	}
}

func TestRegisteredLimitsByYearAndEstimatedYearToDate(t *testing.T) {
	in := forecast.Input{
		Start: month(2031, time.December), Months: 26,
		Registered: &forecast.RegisteredAccount{Room: 100, YearlyLimit: 1000, Limits: map[int]forecast.Cents{2033: 5000}},
	}
	got := run(t, in)
	for i, want := range map[int]forecast.Cents{0: 100, 1: 1100, 13: 6100} {
		// Nothing is invested, so room only grows.
		if got.Months[i].RegisteredRoom != want {
			t.Errorf("month %d room = %d, want %d", i, got.Months[i].RegisteredRoom, want)
		}
	}

	p := payroll(month(2031, time.July), 6, 14_000_000)
	ytd := forecast.EstimateYearToDate(p)
	whole := run(t, payroll(month(2031, time.January), 6, 14_000_000))
	var gross, cpp forecast.Cents
	for _, pay := range whole.Paycheques {
		gross, cpp = gross+pay.Gross, cpp+pay.CPP
	}
	if ytd.Gross != gross || ytd.CPP != cpp || ytd.RetirementContributions == 0 {
		t.Errorf("year to date = %+v, want gross %d cpp %d", ytd, gross, cpp)
	}
}
