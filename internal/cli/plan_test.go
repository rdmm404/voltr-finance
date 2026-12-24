package cli

import (
	"encoding/json"
	"testing"

	"rdmm404/voltr-finance/internal/api"
)

func TestParseChange(t *testing.T) {
	for input, want := range map[string]string{
		"salary.raise percent=10 from=2027-03":  `{"from":"2027-03","op":"salary.raise","percent":10}`,
		"goal.target key=Big Trip amount=30000": `{"amount":"30000","key":"Big Trip","op":"goal.target"}`,
		"goals.order order=Big Trip, Bike":      `{"op":"goals.order","order":["Big Trip","Bike"]}`,
		"savings.borrow_from order=":            `{"op":"savings.borrow_from","order":[]}`,
		"option.set key=a enabled=false":        `{"enabled":false,"key":"a","op":"option.set"}`,
		"salary.clear_changes":                  `{"op":"salary.clear_changes"}`,
	} {
		change, err := parseChange(input)
		if err != nil {
			t.Fatalf("%s: %v", input, err)
		}
		if got, _ := json.Marshal(change); string(got) != want {
			t.Errorf("%s = %s, want %s", input, got, want)
		}
	}
	for _, bad := range []string{"", "percent=10", "salary.raise 10", "salary.raise percent=ten"} {
		if _, err := parseChange(bad); err == nil {
			t.Errorf("parseChange(%q) must fail", bad)
		}
	}
}

func TestOperationExampleParses(t *testing.T) {
	got := example(api.PlanOperation{Op: "goal.advance", Required: []string{"key", "amount", "month"}})
	if got != "goal.advance key=Bike amount=30000 month=2027-09" {
		t.Fatalf("example = %s", got)
	}
}

func TestForecastSendsChangesAndHouseholds(t *testing.T) {
	code, calls, stderr := runCash(t, `{}`, "", Defaults{UserID: 3, HouseholdIDs: []int64{2}},
		"forecast", "--change", "cost.add key=Food, drink amount=50", "--hide-private")
	want := sent{"POST", "/v1/plan/forecast", `{"userId":3,"householdIds":[2],"changes":[{"amount":"50","key":"Food, drink","op":"cost.add"}],"hidePrivate":true}`}
	if code != 0 || len(calls) != 1 || calls[0] != want {
		t.Fatalf("code=%d calls=%+v stderr=%s", code, calls, stderr)
	}
}

func TestGoalAddDefaultsToBuyingWhenFunded(t *testing.T) {
	code, calls, stderr := runCash(t, `{}`, "", Defaults{UserID: 3}, "goals", "add", "Bike", "--kind", "buy", "--target", "30000")
	want := sent{"POST", "/v1/plan/goals", `{"userId":3,"goal":{"kind":"buy","name":"Bike","parts":[{"amount":"30000"}],"spend":"funded"}}`}
	if code != 0 || len(calls) != 1 || calls[0] != want {
		t.Fatalf("code=%d calls=%+v stderr=%s", code, calls, stderr)
	}
}

func TestGoalAddCanLeaveShortfallUnpaid(t *testing.T) {
	code, calls, stderr := runCash(t, `{}`, "", Defaults{UserID: 3}, "goals", "add", "Bike", "--kind", "keep", "--target", "900", "--pays-shortfall=false")
	want := sent{"POST", "/v1/plan/goals", `{"userId":3,"goal":{"kind":"keep","name":"Bike","parts":[{"amount":"900"}],"paysShortfall":false}}`}
	if code != 0 || len(calls) != 1 || calls[0] != want {
		t.Fatalf("code=%d calls=%+v stderr=%s", code, calls, stderr)
	}
}
