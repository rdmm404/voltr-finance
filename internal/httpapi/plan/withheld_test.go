package plan

import (
	"testing"

	"rdmm404/voltr-finance/internal/app/forecast"
	appplan "rdmm404/voltr-finance/internal/app/plan"
)

func TestWithheldFiguresAreSaidNotZero(t *testing.T) {
	f := appplan.Forecast{SpendingWithheld: true, FreeWithheld: true, Delta: &forecast.Delta{}}
	f.Result.Months = []forecast.MonthResult{{Month: forecast.Month{Year: 2027, Month: 1}}}
	got := shape(f, appplan.Request{HidePrivate: true}, true)
	for name, value := range map[string]string{
		"free": got.FreePerMonth, "difference": got.Difference.FreePerMonth, "spending": got.Monthly[0].Spending,
	} {
		if value != appplan.Withheld {
			t.Errorf("%s = %q", name, value)
		}
	}
}
