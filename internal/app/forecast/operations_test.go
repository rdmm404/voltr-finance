package forecast_test

import (
	"testing"

	"rdmm404/voltr-finance/internal/app/forecast"
)

func TestOperationsAreACopyInDeclarationOrder(t *testing.T) {
	got := forecast.Operations()
	if got[0].Op != forecast.OpOpeningChequing || got[len(got)-1].Op != forecast.OpOption {
		t.Fatalf("order = %v", got)
	}
	got[0].Required[0] = "changed"
	if forecast.Operations()[0].Required[0] != "amount" {
		t.Error("callers can change the table")
	}
}
