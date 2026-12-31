package cli

import (
	"os"
	"testing"

	"rdmm404/voltr-finance/internal/api"
	"strings"
	"time"
)

// Regenerate with: go test ./internal/cli/ -run Golden -update
func TestForecastTextGolden(t *testing.T) {
	text := func(s string) *string { return &s }
	plain := api.PlanForecast{
		From: "2027-01", Months: 36,
		Goals: []api.PlanGoalOutcome{
			{Name: "Buffer", Target: text("5000.00"), FundedMonth: text("2027-04")},
			{Name: "Trip", Target: text("3000.00"), FundedMonth: text("2027-09"), SpentMonth: text("2027-10"), Shortfall: text("0.00")},
			{Name: "Course", Private: true, SpentMonth: text("2028-02")},
			{Name: "Bike", Target: text("2000.00"), SpentMonth: text("2028-06"), Shortfall: text("200.00")},
			{Name: "Laptop", Target: text("2000.00")},
		},
		FreePerMonth: "900.00", FreeAfterPurchases: text("650.00"), TightestAfterPurchases: text("-120.00"), LowestChequing: api.PlanAmountAt{Amount: "1000.00", Month: "2027-02"}, InvestedAtEnd: "20000.00",
		Warnings:    []api.PlanWarning{{Severity: "problem", Code: "goal_never_funded", Message: "Laptop is never funded in this forecast"}},
		Assumptions: []api.PlanBasis{{What: "Flexible spending a month", Value: "$500.00", Confidence: "rough", Note: "a guess"}},
		Notes:       []string{"Payroll totals so far this year are estimated"},
	}
	changed := plain
	changed.Difference = &api.PlanDifference{
		FreePerMonth: "200.00", LowestChequing: "0.00", InvestedAtEnd: "-1000.00",
		Goals: []api.PlanGoalShift{
			{Name: "Buffer", PlanMonthShift: shift("", "", "2027-01", "2027-01")},
			{Name: "Trip", PlanMonthShift: shift("", "", "2027-03", "2027-02")},
			{Name: "Course", PlanMonthShift: shift("2027-04", "2027-05", "", "")},
			{Name: "Bike", PlanMonthShift: shift("2027-08", "2027-05", "", "")},
		},
	}
	for name, got := range map[string]string{
		"forecast.txt":            forecastText(plain, false),
		"forecast_difference.txt": forecastText(changed, true),
	} {
		path := "testdata/" + name
		if *update {
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Errorf("%s:\n%s", name, got)
		}
	}
}

// shift is a goal's months: bought before and after, then funded before and
// after. Empty is never.
func shift(planSpent, spent, planFunded, funded string) api.PlanMonthShift {
	month := func(v string) *string {
		if v == "" {
			return nil
		}
		return &v
	}
	by := func(before, after string) *int {
		if before == "" || after == "" {
			return nil
		}
		a, _ := time.Parse("2006-01", before)
		b, _ := time.Parse("2006-01", after)
		n := (a.Year()-b.Year())*12 + int(a.Month()-b.Month())
		return &n
	}
	return api.PlanMonthShift{
		FundedSooner: by(planFunded, funded), PlanFundedMonth: month(planFunded), FundedMonth: month(funded),
		SpentSooner: by(planSpent, spent), PlanSpentMonth: month(planSpent), SpentMonth: month(spent),
	}
}

func TestShiftsNeverCountNeverAsAMonth(t *testing.T) {
	for _, c := range []struct {
		shift api.PlanMonthShift
		want  string
	}{
		{shift("", "2028-12", "", "2028-10"), "bought Dec 2028, not in the current plan's 36 months"},
		{shift("2028-12", "", "2028-10", ""), "no longer bought within 36 months (plan: Dec 2028)"},
		{shift("2028-12", "2028-10", "", ""), "bought 2 months sooner"},
		{shift("", "", "", "2028-12"), "funded Dec 2028, not in the current plan's 36 months"},
		{shift("", "", "2028-12", ""), "no longer funded within 36 months (plan: Dec 2028)"},
		{shift("", "", "", ""), ""},
	} {
		if got := shifted(c.shift, 36, "current plan"); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
	got := sensitivityText([]api.PlanSensitivity{{Goal: "Bike", Months: 36, Effects: []api.PlanEffect{
		{Change: "Save more", PlanMonthShift: shift("", "2028-12", "", "")},
		{Change: "Spend more", PlanMonthShift: shift("2028-12", "", "", "")},
		{Change: "Raise the target", PlanMonthShift: shift("", "", "", ""), Shortfall: ptr("5.00")},
	}}}, "scenario")
	for _, want := range []string{
		"Save more: bought Dec 2028, not in the scenario's 36 months",
		"Spend more: no longer bought within 36 months (scenario: Dec 2028)",
		"Raise the target: shortfall +5.00",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
}

func ptr(v string) *string { return &v }
