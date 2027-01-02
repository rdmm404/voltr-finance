package transactions

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"rdmm404/voltr-finance/internal/api"
	appcash "rdmm404/voltr-finance/internal/app/cash"
	apptransactions "rdmm404/voltr-finance/internal/app/transactions"
	"rdmm404/voltr-finance/internal/httpapi"
)

type transactionServiceStub struct {
	create  func(context.Context, apptransactions.CreateInput) (apptransactions.Transaction, error)
	get     func(context.Context, int64, bool) (apptransactions.Transaction, error)
	list    func(context.Context, apptransactions.ListFilter) ([]apptransactions.Transaction, error)
	getMany func(context.Context, []int64, bool) ([]apptransactions.Transaction, error)
	update  func(context.Context, apptransactions.UpdateInput) (apptransactions.Transaction, error)
}

func (s transactionServiceStub) Create(ctx context.Context, input apptransactions.CreateInput) (apptransactions.Transaction, error) {
	return s.create(ctx, input)
}
func (s transactionServiceStub) Get(ctx context.Context, id int64, includeDeleted bool) (apptransactions.Transaction, error) {
	if s.get != nil {
		return s.get(ctx, id, includeDeleted)
	}
	return apptransactions.Transaction{ID: 1}, nil
}
func (s transactionServiceStub) List(ctx context.Context, filter apptransactions.ListFilter) ([]apptransactions.Transaction, error) {
	if s.list != nil {
		return s.list(ctx, filter)
	}
	return []apptransactions.Transaction{}, nil
}
func (s transactionServiceStub) GetMany(ctx context.Context, ids []int64, includeDeleted bool) ([]apptransactions.Transaction, error) {
	if s.getMany != nil {
		return s.getMany(ctx, ids, includeDeleted)
	}
	return []apptransactions.Transaction{}, nil
}
func (s transactionServiceStub) Update(ctx context.Context, input apptransactions.UpdateInput) (apptransactions.Transaction, error) {
	if s.update != nil {
		return s.update(ctx, input)
	}
	return apptransactions.Transaction{ID: input.ID}, nil
}
func (transactionServiceStub) CreateBatch(context.Context, []apptransactions.CreateInput) apptransactions.BulkResult {
	return apptransactions.BulkResult{Succeeded: []apptransactions.Succeeded{{Index: 0, ID: 1}}}
}
func (transactionServiceStub) UpdateBatch(context.Context, []apptransactions.UpdateInput) apptransactions.BulkResult {
	return apptransactions.BulkResult{Succeeded: []apptransactions.Succeeded{{Index: 0, ID: 1}}}
}
func (transactionServiceStub) DeleteBatch(context.Context, []int64, int64, *string) apptransactions.BulkResult {
	return apptransactions.BulkResult{Succeeded: []apptransactions.Succeeded{{Index: 0, ID: 1}}}
}
func (transactionServiceStub) RestoreBatch(context.Context, []int64, int64) apptransactions.BulkResult {
	return apptransactions.BulkResult{Succeeded: []apptransactions.Succeeded{{Index: 0, ID: 1}}}
}

func TestCreateRoute(t *testing.T) {
	stub := transactionServiceStub{create: func(_ context.Context, input apptransactions.CreateInput) (apptransactions.Transaction, error) {
		if input.Amount != "19.99" || input.On != "2026-07-13" || input.At != nil || input.Author.UserID == nil || *input.Author.UserID != 7 {
			t.Fatalf("unexpected input: %#v", input)
		}
		return apptransactions.Transaction{ID: 9, AmountCents: 1999, TransactionDate: appcash.Noon("2026-07-13"), AuthorID: 7}, nil
	}}
	router := httpapi.NewRouter()
	New(stub).Register(router)
	request := httptest.NewRequest(http.MethodPost, "/v1/transactions", strings.NewReader(`{"amount":"19.99","on":"2026-07-13","author":{"userId":7}}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"id":9`) || !strings.Contains(response.Body.String(), `"amount":"19.99"`) {
		t.Fatalf("response = %d %s", response.Code, response.Body.String())
	}
}

func TestCreateRouteNegativeRefundAndAt(t *testing.T) {
	stub := transactionServiceStub{create: func(_ context.Context, input apptransactions.CreateInput) (apptransactions.Transaction, error) {
		if input.Amount != "-9.77" || input.On != "" || input.At == nil || input.At.Format(time.RFC3339) != "2026-07-13T14:30:00-04:00" {
			t.Fatalf("unexpected input: %#v", input)
		}
		return apptransactions.Transaction{ID: 10, AmountCents: -977, TransactionDate: *input.At, AuthorID: 7}, nil
	}}
	router := httpapi.NewRouter()
	New(stub).Register(router)
	request := httptest.NewRequest(http.MethodPost, "/v1/transactions", strings.NewReader(`{"amount":"-9.77","at":"2026-07-13T14:30:00-04:00","author":{"userId":7}}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"amount":"-9.77"`) {
		t.Fatalf("response = %d %s", response.Code, response.Body.String())
	}
}

func TestLifecycleRoutes(t *testing.T) {
	stub := transactionServiceStub{create: func(context.Context, apptransactions.CreateInput) (apptransactions.Transaction, error) {
		return apptransactions.Transaction{ID: 1}, nil
	}}
	router := httpapi.NewRouter()
	New(stub).Register(router)
	tests := []struct{ method, path, body string }{
		{http.MethodGet, "/v1/transactions/1", ""},
		{http.MethodGet, "/v1/transactions?limit=10&sort=id&sortOrder=asc", ""},
		{http.MethodPatch, "/v1/transactions/1", `{}`},
		{http.MethodPost, "/v1/transactions/bulk", `{"transactions":[]}`},
		{http.MethodPatch, "/v1/transactions/bulk", `{"transactions":[]}`},
		{http.MethodDelete, "/v1/transactions", `{"ids":[1],"deletedByUserId":2}`},
		{http.MethodPost, "/v1/transactions/restore", `{"ids":[1],"restoredByUserId":2}`},
	}
	for _, test := range tests {
		request := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
		if test.body != "" {
			request.Header.Set("Content-Type", "application/json")
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Errorf("%s %s = %d: %s", test.method, test.path, response.Code, response.Body.String())
		}
	}
}

func TestQueryModelsMapToTransactionInputs(t *testing.T) {
	called := map[string]bool{}
	stub := transactionServiceStub{
		get: func(_ context.Context, id int64, includeDeleted bool) (apptransactions.Transaction, error) {
			called["get"] = true
			if id != 4 || !includeDeleted {
				t.Fatalf("get input = %d, %v", id, includeDeleted)
			}
			return apptransactions.Transaction{ID: id}, nil
		},
		list: func(_ context.Context, filter apptransactions.ListFilter) ([]apptransactions.Transaction, error) {
			called["list"] = true
			if filter.AuthorID == nil || *filter.AuthorID != 8 || filter.Search == nil || *filter.Search != "food" || filter.Sort != "amount" || filter.SortOrder != "asc" || filter.Limit != 25 || filter.Offset != 3 || !filter.OnlyDeleted {
				t.Fatalf("list filter = %#v", filter)
			}
			return []apptransactions.Transaction{}, nil
		},
		getMany: func(_ context.Context, ids []int64, includeDeleted bool) ([]apptransactions.Transaction, error) {
			called["many"] = true
			if len(ids) != 2 || ids[0] != 1 || ids[1] != 2 || !includeDeleted {
				t.Fatalf("get many input = %v, %v", ids, includeDeleted)
			}
			return []apptransactions.Transaction{}, nil
		},
	}
	router := httpapi.NewRouter()
	New(stub).Register(router)
	for _, path := range []string{
		"/v1/transactions/4?includeDeleted=true",
		"/v1/transactions?authorId=8&search=food&sort=amount&sortOrder=asc&limit=25&offset=3&onlyDeleted=true",
		"/v1/transactions?ids=1&ids=2&includeDeleted=true",
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusOK {
			t.Fatalf("GET %s = %d: %s", path, response.Code, response.Body.String())
		}
	}
	for _, operation := range []string{"get", "list", "many"} {
		if !called[operation] {
			t.Errorf("%s was not called", operation)
		}
	}
}

func TestListDateQueryAcceptsDateOnlyAndRFC3339(t *testing.T) {
	var got apptransactions.ListFilter
	stub := transactionServiceStub{
		list: func(_ context.Context, filter apptransactions.ListFilter) ([]apptransactions.Transaction, error) {
			got = filter
			return []apptransactions.Transaction{}, nil
		},
	}
	router := httpapi.NewRouter()
	New(stub).Register(router)

	// Date-only bounds expand to Toronto start/end of day.
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/v1/transactions?fromDate=2027-01-01&toDate=2027-01-31", nil))
	if resp.Code != http.StatusOK {
		t.Fatalf("date-only GET = %d %s", resp.Code, resp.Body.String())
	}
	if got.FromDate == nil || !got.FromDate.Equal(appcash.StartOfDay("2027-01-01")) {
		t.Fatalf("fromDate = %v, want %v", got.FromDate, appcash.StartOfDay("2027-01-01"))
	}
	if got.ToDate == nil || !got.ToDate.Equal(appcash.EndOfDay("2027-01-31")) {
		t.Fatalf("toDate = %v, want %v", got.ToDate, appcash.EndOfDay("2027-01-31"))
	}
	// Jan 31 late evening must be <= toDate, Feb 1 midnight must be > toDate.
	jan31Late, _ := time.Parse(time.RFC3339, "2027-01-31T23:59:59-05:00")
	feb1Start, _ := time.Parse(time.RFC3339, "2027-02-01T00:00:00-05:00")
	if jan31Late.After(*got.ToDate) || !feb1Start.After(*got.ToDate) {
		t.Fatalf("toDate boundary wrong: toDate=%s", got.ToDate.Format(time.RFC3339Nano))
	}

	// RFC3339 bounds are preserved verbatim.
	resp = httptest.NewRecorder()
	router.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/v1/transactions?fromDate=2027-01-01T10:00:00Z&toDate=2027-01-31T15:30:00Z", nil))
	if resp.Code != http.StatusOK {
		t.Fatalf("RFC3339 GET = %d %s", resp.Code, resp.Body.String())
	}
	if got.FromDate.Format(time.RFC3339) != "2027-01-01T10:00:00Z" || got.ToDate.Format(time.RFC3339) != "2027-01-31T15:30:00Z" {
		t.Fatalf("RFC3339 bounds = %v .. %v", got.FromDate, got.ToDate)
	}

	// Invalid date fails with 400.
	resp = httptest.NewRecorder()
	router.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/v1/transactions?fromDate=not-a-date", nil))
	if resp.Code != http.StatusBadRequest {
		t.Fatalf("invalid fromDate = %d %s", resp.Code, resp.Body.String())
	}
}

func TestUpdateExplicitJSONNullClearsAndOmittedLeavesUnchanged(t *testing.T) {
	var captured apptransactions.UpdateInput
	stub := transactionServiceStub{
		update: func(_ context.Context, input apptransactions.UpdateInput) (apptransactions.Transaction, error) {
			captured = input
			return apptransactions.Transaction{ID: input.ID, AmountCents: 1000}, nil
		},
	}
	router := httpapi.NewRouter()
	New(stub).Register(router)

	body := `{"description":null,"notes":"kept","categoryCode":null,"householdId":null,"account":null,"budgetMonth":null}`
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, httptest.NewRequest(http.MethodPatch, "/v1/transactions/1", strings.NewReader(body)))
	if resp.Code != http.StatusOK {
		t.Fatalf("PATCH = %d %s", resp.Code, resp.Body.String())
	}
	if !captured.Description.Present() || captured.Description.Value() != nil {
		t.Errorf("description = %+v, want clear", captured.Description)
	}
	if !captured.Notes.Present() || captured.Notes.Value() == nil || *captured.Notes.Value() != "kept" {
		t.Errorf("notes = %+v, want set 'kept'", captured.Notes)
	}
	if !captured.Category.Present() || captured.Category.Value() != nil {
		t.Errorf("category = %+v, want clear", captured.Category)
	}
	if !captured.HouseholdID.Present() || captured.HouseholdID.Value() != nil {
		t.Errorf("householdId = %+v, want clear", captured.HouseholdID)
	}
	if !captured.Account.Present() || captured.Account.Value() != nil {
		t.Errorf("account = %+v, want clear", captured.Account)
	}
	if !captured.BudgetMonth.Present() || captured.BudgetMonth.Value() != nil {
		t.Errorf("budgetMonth = %+v, want clear", captured.BudgetMonth)
	}

	// Omitted fields stay untouched.
	resp = httptest.NewRecorder()
	router.ServeHTTP(resp, httptest.NewRequest(http.MethodPatch, "/v1/transactions/1", strings.NewReader(`{"notes":null}`)))
	if resp.Code != http.StatusOK {
		t.Fatalf("PATCH notes null = %d %s", resp.Code, resp.Body.String())
	}
	if !captured.Notes.Present() || captured.Notes.Value() != nil {
		t.Errorf("notes = %+v, want clear", captured.Notes)
	}
	if captured.Description.Present() || captured.Category.Present() || captured.HouseholdID.Present() || captured.Account.Present() || captured.BudgetMonth.Present() {
		t.Errorf("omitted fields should not be present: %+v", captured)
	}
}

func TestUpdateRejectsContradictoryAndLegacyClearFields(t *testing.T) {
	router := httpapi.NewRouter()
	New(transactionServiceStub{}).Register(router)
	for _, body := range []string{
		`{"clearDescription":true}`,
		`{"clearNotes":true}`,
		`{"clearCategoryId":true}`,
		`{"clearHouseholdId":true}`,
		`{"clearAccount":true}`,
		`{"clearBudgetMonth":true}`,
		`{"categoryId":1,"categoryCode":null}`,
		`{"categoryId":null,"categoryCode":"groceries"}`,
		`{"accountId":1,"account":null}`,
		`{"accountId":null,"account":"visa"}`,
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPatch, "/v1/transactions/1", strings.NewReader(body)))
		if response.Code != http.StatusBadRequest {
			t.Errorf("body %s = %d: %s", body, response.Code, response.Body.String())
		}
	}
}

func TestCreateRejectsUnknownFields(t *testing.T) {
	router := httpapi.NewRouter()
	New(transactionServiceStub{}).Register(router)
	request := httptest.NewRequest(http.MethodPost, "/v1/transactions", strings.NewReader(`{"unexpected":true}`))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("response = %d %s", response.Code, response.Body.String())
	}
}

func TestBudgetMonthTravelsAsAMonth(t *testing.T) {
	stub := transactionServiceStub{create: func(_ context.Context, input apptransactions.CreateInput) (apptransactions.Transaction, error) {
		if input.BudgetMonth == nil || *input.BudgetMonth != "2027-01" {
			t.Fatalf("input=%+v", input)
		}
		return apptransactions.Transaction{ID: 1, AmountCents: 300, BudgetMonth: "2027-01-01"}, nil
	}}
	router := httpapi.NewRouter()
	New(stub).Register(router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/v1/transactions", strings.NewReader(`{"amount":"3.00","at":"2026-12-26T18:00:00Z","budgetMonth":"2027-01","author":{"userId":7}}`)))
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"budgetMonth":"2027-01"`) {
		t.Fatalf("%d %s", response.Code, response.Body)
	}
	if input, err := updateInput(1, api.UpdateTransactionRequest{BudgetMonth: api.Null[string]()}); err != nil || !input.BudgetMonth.Present() || input.BudgetMonth.Value() != nil {
		t.Fatalf("%+v %v", input, err)
	}
}
