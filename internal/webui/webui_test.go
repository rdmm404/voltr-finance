package webui

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	appbudgets "rdmm404/voltr-finance/internal/app/budgets"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	apphouseholds "rdmm404/voltr-finance/internal/app/households"
	appusers "rdmm404/voltr-finance/internal/app/users"
)

type budgetStub struct {
	reports map[bool]appbudgets.DetailedReport
	errs    map[bool]error
	calls   int
}

func (s *budgetStub) DetailedMonthlyReport(_ context.Context, input appbudgets.MonthlyInput) (appbudgets.DetailedReport, error) {
	s.calls++
	household := input.Owner.HouseholdID != nil
	return s.reports[household], s.errs[household]
}

type userStub struct {
	users []appusers.User
	err   error
}

func (s userStub) List(context.Context) ([]appusers.User, error) { return s.users, s.err }
func (s userStub) Get(_ context.Context, id int64) (appusers.User, error) {
	for _, item := range s.users {
		if item.ID == id {
			return item, nil
		}
	}
	return appusers.User{}, apperrors.NotFound("user_not_found", "user not found", nil)
}

type householdStub struct {
	items   []apphouseholds.Household
	members map[int64][]apphouseholds.User
	err     error
}

func (s householdStub) ListUsers(_ context.Context, id int64) ([]apphouseholds.User, error) {
	return s.members[id], s.err
}

func (s householdStub) List(context.Context) ([]apphouseholds.Household, error) {
	return s.items, s.err
}
func (s householdStub) Get(_ context.Context, id int64) (apphouseholds.Household, error) {
	for _, item := range s.items {
		if item.ID == id {
			return item, nil
		}
	}
	return apphouseholds.Household{}, apperrors.NotFound("household_not_found", "household not found", nil)
}

func TestParseRequestStateCanonicalAndOverrides(t *testing.T) {
	original := time.Local
	location, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Fatal(err)
	}
	time.Local = location
	t.Cleanup(func() { time.Local = original })
	config := Config{DefaultUserID: 1, DefaultHouseholdID: 2}
	state, redirect, err := ParseRequestState(url.Values{}, config, time.Date(2026, 8, 1, 2, 0, 0, 0, time.UTC))
	if err != nil || !redirect || state.Month.Format("2006-01") != "2026-07" {
		t.Fatalf("state=%+v redirect=%v error=%v", state, redirect, err)
	}
	state, redirect, err = ParseRequestState(url.Values{"month": {"2026-02"}, "userId": {"3"}, "householdId": {"4"}}, config, time.Now())
	if err != nil || redirect || state.UserID != 3 || state.HouseholdID != 4 || !strings.Contains(StateURL(state), "month=2026-02") {
		t.Fatalf("state=%+v redirect=%v error=%v", state, redirect, err)
	}
	for _, values := range []url.Values{{"month": {"2026-2"}}, {"month": {"2026-13"}}, {"month": {"2026-02"}, "userId": {"0"}}, {"month": {"2026-02"}, "householdId": {"nope"}}} {
		if _, _, err := ParseRequestState(values, config, time.Now()); err == nil {
			t.Fatalf("expected validation error for %v", values)
		}
	}
}

func TestMapScopeCurrencyAndCombinedTotals(t *testing.T) {
	report := appbudgets.DetailedReport{Totals: appbudgets.ReportTotals{AllocationAmount: "1000.00", ActualAmount: "700.00", UnmappedActualAmount: "50.25"}, Lines: []appbudgets.DetailedReportLine{{ReportLine: appbudgets.ReportLine{Line: appbudgets.Line{Name: "Food", AllocationAmount: "100.00"}, ActualAmount: "90", RemainingAmount: "10"}}}}
	scope, err := mapScope(report, "Personal", "Alex")
	if err != nil {
		t.Fatal(err)
	}
	if scope.Summary.Spent != "$750.25" || scope.Summary.Remaining != "$249.75" || scope.Summary.Progress != "75" || scope.Summary.State != StateNormal {
		t.Fatalf("summary=%+v", scope.Summary)
	}
	combined := combineScopes(scope, ScopeView{Summary: SummaryView{Allocation: "$100.00", Spent: "$125.00", Remaining: "-$25.00", Unmapped: "$5.00", State: StateDanger}})
	if combined.Allocation != "$1,100.00" || combined.Spent != "$875.25" || combined.Remaining != "$224.75" {
		t.Fatalf("combined=%+v", combined)
	}
}

func TestSummaryMetricsUsesSummaryState(t *testing.T) {
	var output strings.Builder
	summary := SummaryView{
		Allocation: "$100.00",
		Spent:      "$125.00",
		Remaining:  "-$25.00",
		State:      StateDanger,
	}
	if err := SummaryMetrics(summary).Render(context.Background(), &output); err != nil {
		t.Fatal(err)
	}
	body := output.String()
	for _, expected := range []string{`data-state="danger"`, ">Spent<", ">Available<", "-$25.00"} {
		if !strings.Contains(body, expected) {
			t.Fatalf("expected %q in rendered summary: %s", expected, body)
		}
	}
	if strings.Contains(body, "Spent so far") || strings.Contains(body, "Still available") {
		t.Fatalf("rendered summary contains outdated wording: %s", body)
	}
}

func TestBudgetLineNamesStateInWords(t *testing.T) {
	for state, expected := range map[SemanticState]string{StateWarning: "Near limit", StateDanger: "Over budget"} {
		var output strings.Builder
		if err := BudgetLine(LineView{Name: "Food", State: state}).Render(context.Background(), &output); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(output.String(), `<span class="sr-only">`+expected+`</span>`) {
			t.Fatalf("expected screen-reader text %q for state %q: %s", expected, state, output.String())
		}
		if strings.Contains(output.String(), `class="badge"`) {
			t.Fatalf("expected no visible badge for state %q: %s", state, output.String())
		}
	}
}

func TestHandlerRedirectRenderAssetsAndErrors(t *testing.T) {
	userID, householdID := int64(1), int64(2)
	report := appbudgets.DetailedReport{Budget: appbudgets.BudgetSummary{ID: 10}, Totals: appbudgets.ReportTotals{AllocationAmount: "100", ActualAmount: "25", UnmappedActualAmount: "5", UncategorizedActualAmount: "5"}, Lines: []appbudgets.DetailedReportLine{}, UnmappedTransactions: []appbudgets.DetailedTransaction{}}
	budgets := &budgetStub{reports: map[bool]appbudgets.DetailedReport{false: report, true: report}, errs: map[bool]error{}}
	handler, err := New(Config{DefaultUserID: userID, DefaultHouseholdID: householdID}, Services{Budgets: budgets, Users: userStub{users: []appusers.User{{ID: userID, Name: "Alex"}}}, Households: householdStub{items: []apphouseholds.Household{{ID: householdID, Name: "Home"}}}}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	handler.now = func() time.Time { return time.Date(2026, 7, 14, 12, 0, 0, 0, time.Local) }
	mux := http.NewServeMux()
	handler.Register(mux)

	request := httptest.NewRequest(http.MethodGet, "/", nil)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusSeeOther || !strings.Contains(response.Header().Get("Location"), "month=2026-07") {
		t.Fatalf("status=%d location=%s", response.Code, response.Header().Get("Location"))
	}
	request = httptest.NewRequest(http.MethodGet, "/?month=2026-07", nil)
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	body := response.Body.String()
	if response.Code != http.StatusOK || !strings.Contains(body, "Combined monthly summary") || !strings.Contains(body, "&lt;") && strings.Contains(body, "<script") || budgets.calls != 2 {
		t.Fatalf("status=%d calls=%d body=%s", response.Code, budgets.calls, body)
	}
	request = httptest.NewRequest(http.MethodGet, "/assets/app.css", nil)
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Header().Get("Content-Type"), "text/css") || response.Header().Get("Cache-Control") == "" {
		t.Fatalf("asset status=%d headers=%v", response.Code, response.Header())
	}
	request = httptest.NewRequest(http.MethodGet, "/assets/fonts/jetbrains-mono-latin-wght-normal.woff2", nil)
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "font/woff2" || response.Header().Get("Cache-Control") == "" {
		t.Fatalf("font status=%d headers=%v", response.Code, response.Header())
	}
	request = httptest.NewRequest(http.MethodGet, "/?month=bad", nil)
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("validation status=%d", response.Code)
	}
	budgets.errs[false] = errors.New("database unavailable")
	request = httptest.NewRequest(http.MethodGet, "/?month=2026-07", nil)
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusInternalServerError || strings.Contains(response.Body.String(), "database unavailable") {
		t.Fatalf("internal response=%d %s", response.Code, response.Body.String())
	}
}

func TestMissingBudgetsRenderSuccessfulEmptyState(t *testing.T) {
	notFound := apperrors.NotFound(apperrors.CodeBudgetNotFound, "budget not found", nil)
	budgets := &budgetStub{reports: map[bool]appbudgets.DetailedReport{}, errs: map[bool]error{false: notFound, true: notFound}}
	handler, err := New(Config{DefaultUserID: 1, DefaultHouseholdID: 2}, Services{Budgets: budgets, Users: userStub{users: []appusers.User{{ID: 1, Name: "Alex"}}}, Households: householdStub{items: []apphouseholds.Household{{ID: 2, Name: "Home"}}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	handler.Register(mux)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/?month=2026-07", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "No budgets this month") {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestDashboardRendersRecurringBillsUnderCategoriesAndSplitsTotals(t *testing.T) {
	pets := &appbudgets.Category{ID: 10, Code: "pets", Name: "Pets"}
	rent := &appbudgets.Category{ID: 11, Code: "rent", Name: "Rent"}
	paidOn := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	petValu := "Pet Valu"
	jamesonDesc := "JAMESON QUEEN VET"
	rentDesc := "Rent e-transfer"

	householdReport := appbudgets.DetailedReport{
		Budget: appbudgets.BudgetSummary{ID: 20},
		Lines: []appbudgets.DetailedReportLine{{
			ReportLine: appbudgets.ReportLine{
				Line:            appbudgets.Line{ID: 1, Name: "Pets", AllocationAmount: "100.00", Categories: []appbudgets.Category{*pets}},
				ActualAmount:    "40.00",
				RemainingAmount: "60.00",
			},
			Transactions: []appbudgets.DetailedTransaction{{
				ID: 1, TransactionDate: paidOn, Amount: "40.00", Description: &petValu, Category: pets, Author: appbudgets.Author{ID: 1, Name: "Alex"},
			}},
			Bills: []appbudgets.DetailedReportBill{{
				ReportBill: appbudgets.ReportBill{
					PlannedCostID: 10, Name: "Jameson Queen", Kind: "bill", Category: pets,
					DueOn: paidOn, Date: paidOn, ExpectedAmount: "198.56", ActualAmount: "198.56", RemainingAmount: "0.00",
					Status: "paid", PaidOn: &paidOn,
				},
				Transactions: []appbudgets.DetailedTransaction{{
					ID: 2, TransactionDate: paidOn, Amount: "198.56", Description: &jamesonDesc, Category: pets, Author: appbudgets.Author{ID: 1, Name: "Alex"},
				}},
			}},
		}},
		BillCategories: []appbudgets.DetailedReportBillCategory{{
			Category: rent, ExpectedAmount: "2000.00", ActualAmount: "2000.00", RemainingAmount: "0.00",
			Bills: []appbudgets.DetailedReportBill{{
				ReportBill: appbudgets.ReportBill{
					PlannedCostID: 11, Name: "Rent", Kind: "bill", Category: rent,
					DueOn: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), Date: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
					ExpectedAmount: "2000.00", ActualAmount: "2000.00", RemainingAmount: "0.00",
					Status: "paid", PaidOn: &paidOn,
				},
				Transactions: []appbudgets.DetailedTransaction{{
					ID: 3, TransactionDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), Amount: "2000.00", Description: &rentDesc, Category: rent, Author: appbudgets.Author{ID: 1, Name: "Alex"},
				}},
			}},
		}},
		Totals: appbudgets.ReportTotals{
			AllocationAmount: "100.00", ActualAmount: "40.00", RemainingAmount: "60.00",
			UnmappedActualAmount: "0.00", UncategorizedActualAmount: "0.00",
			BillsExpectedAmount: "2198.56", BillsActualAmount: "2198.56", BillsRemainingAmount: "0.00",
			CombinedAllocationAmount: "2298.56", CombinedActualAmount: "2238.56", CombinedRemainingAmount: "60.00",
		},
	}
	personalReport := appbudgets.DetailedReport{
		Budget: appbudgets.BudgetSummary{ID: 10},
		Totals: appbudgets.ReportTotals{AllocationAmount: "200.00", ActualAmount: "50.00", RemainingAmount: "150.00", UnmappedActualAmount: "0.00", UncategorizedActualAmount: "0.00"},
	}

	budgets := &budgetStub{reports: map[bool]appbudgets.DetailedReport{false: personalReport, true: householdReport}, errs: map[bool]error{}}
	handler, err := New(Config{DefaultUserID: 1, DefaultHouseholdID: 2}, Services{
		Budgets: budgets, Users: userStub{users: []appusers.User{{ID: 1, Name: "Alex"}}}, Households: householdStub{items: []apphouseholds.Household{{ID: 2, Name: "Home"}}},
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	handler.Register(mux)

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/?month=2026-12", nil))
	body := response.Body.String()
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, body)
	}
	// Pets line stays at $40.00 of $100.00 (40%), Jameson Queen appears under Pets,
	// Rent appears under its own Recurring category group, and split totals are shown.
	for _, want := range []string{
		"$40.00", "$100.00", "40%",
		"Jameson Queen", "JAMESON QUEEN VET", "$198.56",
		"Recurring bills under Pets",
		"Recurring bills in Rent", "Rent e-transfer", "$2,000.00",
		"Recurring bills:", "$2,198.56",
		// Combined total across Personal ($200 manual, $50 spent) + Household ($100 manual + $2198.56 bills):
		"$2,498.56", "$2,288.56", "$210.00",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in rendered dashboard", want)
		}
	}

	// Past month with no bills renders cleanly with no Recurring bills split.
	budgets.reports[true] = personalReport
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/?month=2025-06", nil))
	if strings.Contains(response.Body.String(), "Recurring bills:") {
		t.Fatalf("unexpected Recurring bills split for past month without bills")
	}
}
