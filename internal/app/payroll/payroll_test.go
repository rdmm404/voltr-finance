package payroll

import (
	"testing"
	"time"
)

func everyTwoWeeks(from string, count int) []Date {
	day, _ := time.Parse(time.DateOnly, from)
	var out []Date
	for n := range count {
		out = append(out, Date{On: day.AddDate(0, 0, 14*n).Format(time.DateOnly)})
	}
	return out
}

// The figures were compared with a second implementation of the same formulas.
func TestAYearOfPay(t *testing.T) {
	terms := Terms{
		PaysPerYear: 26, Salaries: []Salary{{"2026-09-01", 10_400_000}, {"2026-01-01", 9_500_000}},
		RetirementPercent: 6, RetirementFrom: "2026-06-01", TaxAtSource: true, DeductionCents: 4150,
		Match: []MatchTier{{UpToPercent: 1, Rate: 1}, {UpToPercent: 8, Rate: .5}},
	}
	got := map[string]Pay{}
	for _, p := range Run(terms, everyTwoWeeks("2026-01-02", 27)) {
		got[p.On] = p
		if p.Net != p.Gross-p.Tax-p.CPP-p.EI-p.Retirement-p.Deductions {
			t.Errorf("%s does not add up: %+v", p.On, p)
		}
	}
	for _, want := range []Pay{
		{"2026-05-22", 365385, 71216, 20939, 5956, 0, 4150, 263124, 0},
		{"2026-06-05", 365385, 64716, 20939, 5956, 21923, 4150, 247701, 12788}, // savings start
		{"2026-12-18", 400000, 74363, 0, 0, 24000, 4150, 297487, 14000},        // CPP and EI are paid up
		{"2027-01-01", 400000, 73466, 22226, 6560, 24000, 4150, 269598, 14000}, // and start again
	} {
		if got[want.On] != want {
			t.Errorf("got  %+v\nwant %+v", got[want.On], want)
		}
	}
}

func TestSalaryOfADay(t *testing.T) {
	rates := []Salary{{"2026-06-01", 3}, {"2026-01-01", 1}, {"2026-03-01", 2}}
	for on, want := range map[string]int64{"2025-01-01": 1, "2026-01-01": 1, "2026-03-01": 2, "2026-05-31": 2, "2027-01-01": 3} {
		if got := AnnualOn(rates, on); got != want {
			t.Errorf("%s: %d, want %d", on, got, want)
		}
	}
	if AnnualOn(nil, "2026-01-01") != 0 {
		t.Error("no salary is not zero")
	}
}

// Another gross on one pay moves the later ones only through CPP and EI.
func TestAnotherGross(t *testing.T) {
	bonus := int64(2_000_000)
	dates := everyTwoWeeks("2026-01-02", 26)
	plain := Run(Terms{PaysPerYear: 26, Salaries: []Salary{{"2026-01-01", 9_500_000}}}, dates)
	dates[3].GrossCents = &bonus
	after := Run(Terms{PaysPerYear: 26, Salaries: []Salary{{"2026-01-01", 9_500_000}}}, dates)
	if after[4] != plain[4] || after[3].Gross != bonus || after[14].EI >= plain[14].EI {
		t.Fatalf("%+v %+v", after[14], plain[14])
	}
}

func TestTheFederalBasicAmountShrinks(t *testing.T) {
	for income, want := range map[float64]float64{100000: 16452, 181440: 16452, 219961: 15640.5, 258482: 14829, 400000: 14829} {
		if got := years[2026].federal.personal(income); got != want {
			t.Errorf("%.0f: %.2f, want %.2f", income, got, want)
		}
	}
	if got := years[2026].provincial.personal(400000); got != 12989 {
		t.Errorf("provincial: %.2f", got)
	}
}
