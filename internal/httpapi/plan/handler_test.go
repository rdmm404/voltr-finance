package plan

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
	appplan "rdmm404/voltr-finance/internal/app/plan"
	"rdmm404/voltr-finance/internal/httpapi"
)

func TestDocumentSurvivesTheWire(t *testing.T) {
	cushion, monthly, no := int64(150000), forecast.Cents(2500), false
	amount := forecast.Cents(-5)
	doc := appplan.Document{
		CushionCents: &cushion,
		Goals: []appplan.GoalSpec{{
			Name: "Trip", Parts: []appplan.Part{{Amount: 300000, Sureness: appplan.Sureness{Confidence: "rough"}}},
			SpendOn: forecast.Month{Year: 2028, Month: 3}, MonthlyCost: &monthly, PaysShortfall: &no, Before: &[]string{},
		}},
		// An empty order stops borrowing, so it must not be dropped.
		Scenarios: []appplan.ScenarioSpec{{Name: "s", Changes: []forecast.Change{
			{Op: forecast.OpBorrowFrom, Order: []string{}}, {Op: forecast.OpCostAdd, Key: "x", Amount: &amount},
		}}},
	}
	data, err := json.Marshal(wire(doc))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"cushion":"1500.00"`, `"amount":"3000.00"`, `"monthlyCost":"25.00"`, `"spendOn":"2028-03"`, `"order":[]`, `"amount":"-0.05"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("wire is missing %s: %s", want, data)
		}
	}
	var back appplan.Document
	if err := unwire(data, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, doc) {
		t.Fatalf("back = %+v", back)
	}
}

func TestUnwireSaysWhatIsWrong(t *testing.T) {
	for input, want := range map[string]string{
		`{"goals":[{"name":"a","parts":[{"amount":10}]}]}`:    "goals[0].parts[0].amount must be money in quotes",
		`{"goals":[{"name":"a","parts":[{"amount":"$10"}]}]}`: "without $ or commas",
		`{"goals":[{"name":"a","target":"10.00"}]}`:           `there is no field "target" in goals[0]`,
		`{"cushionCents":1}`:                                  `there is no field "cushionCents"`,
	} {
		var doc appplan.Document
		if err := unwire([]byte(input), &doc); err == nil || !strings.Contains(apperrors.MessageOf(err), want) {
			t.Errorf("unwire(%s) = %v, want %s", input, err, want)
		}
	}
}

type fakeService struct {
	Service
	seen *appplan.Request
}

func (f fakeService) Goals(context.Context, appplan.User, bool) ([]appplan.Progress, []string, error) {
	return []appplan.Progress{{Goal: appplan.Goal{Name: "Bike", Status: appplan.Active}}, {Goal: appplan.Goal{Name: "Course", Private: true, Status: appplan.Active}}}, nil, nil
}

func (f fakeService) Forecast(_ context.Context, _ appplan.User, req appplan.Request) (appplan.Forecast, error) {
	*f.seen = req
	return appplan.Forecast{
		Result: forecast.Result{
			Months:   []forecast.MonthResult{{Month: forecast.Month{Year: 2026, Month: 12}}},
			Goals:    []forecast.GoalSummary{{Key: "goal:1", Target: 100}, {Key: "goal:2", SpentMonth: forecast.Month{Year: 2027, Month: 5}}},
			Warnings: []forecast.Warning{{Code: forecast.WarnGoalNeverFunded, Severity: forecast.SeverityProblem, Goal: "goal:1"}},
		},
		Labels: map[string]appplan.Label{"goal:1": {Name: "Bike"}, "goal:2": {Name: "private goal", Private: true}},
		Delta: &forecast.Delta{FreeCash: 12000, Goals: []forecast.GoalDelta{{Key: "goal:2", SpentSooner: -2, Shortfall: 500,
			BaseSpent: forecast.Month{Year: 2027, Month: 3}, Spent: forecast.Month{Year: 2027, Month: 5}}}},
	}, nil
}

func (f fakeService) DeleteGoal(context.Context, appplan.User, string) error {
	return apperrors.Conflict(appplan.CodeConflict, "that conflicts with what is already recorded", nil)
}

func serve(service Service, method, path, body string) *httptest.ResponseRecorder {
	router := httpapi.NewRouter()
	New(service, nil).Register(router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(method, path, strings.NewReader(body)))
	return response
}

func TestForecastIsShortAndKeepsPrivateAmountsOut(t *testing.T) {
	var seen appplan.Request
	response := serve(fakeService{seen: &seen}, http.MethodPost, "/v1/plan/forecast",
		`{"userId":1,"from":"2027-01","hidePrivate":true,"changes":[{"op":"goal.target","key":"Bike","amount":"30000"}]}`)
	body := response.Body.String()
	for _, want := range []string{
		`"name":"Bike"`, `"message":"Bike is never funded in this forecast"`, `"difference":{"freePerMonth":"120.00"`,
		`{"name":"private goal","private":true,"target":null,"fundedMonth":null,"spentMonth":"2027-05","shortfall":null}`,
		`{"name":"private goal","fundedSooner":null,"planFundedMonth":null,"fundedMonth":null,"spentSooner":-2,"planSpentMonth":"2027-03","spentMonth":"2027-05","shortfall":null}`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("response is missing %s: %s", want, body)
		}
	}
	if strings.Contains(body, "monthly") || seen.Start.String() != "2027-01" || !seen.HidePrivate || len(seen.Changes) != 1 || *seen.Changes[0].Amount != 3_000_000 {
		t.Fatalf("request = %+v, response = %s", seen, body)
	}
}

func TestUnknownGoalListsGoalsWithoutPrivateNames(t *testing.T) {
	var seen appplan.Request
	response := serve(fakeService{seen: &seen}, http.MethodPost, "/v1/plan/goals/status", `{"userId":1,"goal":"Laptop","status":"paused"}`)
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), `goals: Bike (and 1 private)`) {
		t.Fatalf("response = %d %s", response.Code, response.Body)
	}
}

func TestDeleteSaysToFinishAGoalWithHistory(t *testing.T) {
	var seen appplan.Request
	response := serve(fakeService{seen: &seen}, http.MethodPost, "/v1/plan/goals/delete", `{"userId":1,"goal":"bike"}`)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "use goals finish") {
		t.Fatalf("response = %d %s", response.Code, response.Body)
	}
}

func TestAMonthThatNeverComesHasNoSoonerFigure(t *testing.T) {
	month := forecast.Month{Year: 2028, Month: 12}
	// The engine's figures are bounds here, counted to the end of the horizon.
	got := monthShift(forecast.GoalDelta{FundedSooner: 29, SpentSooner: -12, Funded: month, BaseSpent: month})
	if got.FundedSooner != nil || got.SpentSooner != nil || got.PlanFundedMonth != nil || *got.PlanSpentMonth != "2028-12" || *got.FundedMonth != "2028-12" {
		t.Errorf("shift = %+v", got)
	}
}
