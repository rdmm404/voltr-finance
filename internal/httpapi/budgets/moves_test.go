package budgets

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	appbudgets "rdmm404/voltr-finance/internal/app/budgets"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/httpapi"
)

type movingService struct {
	budgetServiceStub
	seen    *[]appbudgets.Attribution
	moveErr error
}

func (s movingService) Move(_ context.Context, input appbudgets.MoveInput) (appbudgets.Change, error) {
	*s.seen = append(*s.seen, appbudgets.Attribution{Actor: input.Actor, Reason: input.Reason})
	line := func(id int64, name, amount string) appbudgets.LineState {
		return appbudgets.LineState{ID: id, Name: name, AllocationAmount: amount}
	}
	return appbudgets.Change{
		ID: 9, BudgetID: input.BudgetID, Kind: appbudgets.ChangeMove, Reason: input.Reason, Actor: input.Actor,
		Before: []appbudgets.LineState{line(1, "Fun", "300.00"), line(2, "Food", "600.00")},
		After:  []appbudgets.LineState{line(1, "Fun", "260.00"), line(2, "Food", "640.00")},
	}, s.moveErr
}
func (movingService) Report(context.Context, int64) (appbudgets.Report, error) {
	line := func(id int64, name, actual string) appbudgets.ReportLine {
		return appbudgets.ReportLine{Line: appbudgets.Line{ID: id, Name: name}, ActualAmount: actual}
	}
	return appbudgets.Report{Lines: []appbudgets.ReportLine{line(1, "Fun", "100.10"), line(2, "Food", "650.00")}}, nil
}
func (s movingService) UpdateLine(_ context.Context, input appbudgets.UpdateLineInput) (appbudgets.Line, error) {
	*s.seen = append(*s.seen, input.By)
	return appbudgets.Line{}, nil
}
func (s movingService) DeleteLine(_ context.Context, _ int64, by appbudgets.Attribution) error {
	*s.seen = append(*s.seen, by)
	return nil
}

func serve(service Service, method, path, body string) *httptest.ResponseRecorder {
	router := httpapi.NewRouter()
	New(service).Register(router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(method, path, strings.NewReader(body)))
	return response
}

func TestMoveShowsBothLinesBeforeAndAfter(t *testing.T) {
	seen := []appbudgets.Attribution{}
	response := serve(movingService{seen: &seen}, http.MethodPost, "/v1/budgets/5/moves", `{"from":{"name":"fun"},"to":{"id":2},"amount":"40","reason":"dinner"}`)
	want := `"amount":"40.00","reason":"dinner","by":"api","changedAt":"0001-01-01T00:00:00Z",` +
		`"from":{"id":1,"name":"Fun","spent":"100.10","allocationBefore":"300.00","remainingBefore":"199.90","allocationAfter":"260.00","remainingAfter":"159.90"},` +
		`"to":{"id":2,"name":"Food","spent":"650.00","allocationBefore":"600.00","remainingBefore":"-50.00","allocationAfter":"640.00","remainingAfter":"-10.00"}`
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), want) {
		t.Fatalf("response = %d %s", response.Code, response.Body)
	}
}

func TestMoveErrorsSayWhatWouldWork(t *testing.T) {
	seen := []appbudgets.Attribution{}
	for err, want := range map[error]string{
		apperrors.NotFound(apperrors.CodeBudgetLineNotFound, "no such line in this budget", nil):   "its lines are: Fun (id 1), Food (id 2)",
		apperrors.Conflict(apperrors.CodeBudgetConflict, "only 5.00 can be moved out of Fun", nil): "only 5.00 can be moved out of Fun",
	} {
		response := serve(movingService{seen: &seen, moveErr: err}, http.MethodPost, "/v1/budgets/5/moves", `{}`)
		if !strings.Contains(response.Body.String(), want) {
			t.Errorf("response = %d %s, want %s", response.Code, response.Body, want)
		}
	}
}

func TestLineChangesRecordWhoAndWhy(t *testing.T) {
	seen := []appbudgets.Attribution{}
	service := movingService{seen: &seen}
	serve(service, http.MethodPatch, "/v1/budget-lines/1", `{"name":"x"}`)
	serve(service, http.MethodPatch, "/v1/budget-lines/1", `{"name":"x","by":"cli","reason":"tidy"}`)
	serve(service, http.MethodDelete, "/v1/budget-lines/1", "")
	serve(service, http.MethodDelete, "/v1/budget-lines/1?by=voltio&reason=gone", "")
	want := []appbudgets.Attribution{{Actor: "api"}, {Actor: "cli", Reason: "tidy"}, {Actor: "api"}, {Actor: "voltio", Reason: "gone"}}
	if len(seen) != len(want) {
		t.Fatalf("seen = %+v", seen)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Errorf("attribution %d = %+v, want %+v", i, seen[i], want[i])
		}
	}
}
