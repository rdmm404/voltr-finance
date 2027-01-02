package webui

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	appbudgets "rdmm404/voltr-finance/internal/app/budgets"
	appcash "rdmm404/voltr-finance/internal/app/cash"
	apphouseholds "rdmm404/voltr-finance/internal/app/households"
	appusers "rdmm404/voltr-finance/internal/app/users"
)

type cashStub struct {
	position   appcash.Position
	err        error
	userID     int64
	households []int64
	calls      int
}

func (s *cashStub) Position(_ context.Context, userID int64, households []int64, _ time.Time) (appcash.Position, error) {
	s.userID, s.households = userID, households
	s.calls++
	return s.position, s.err
}

// Every amount here is made up.
func okPosition() appcash.Position {
	at := func(day string) time.Time { return appcash.Noon(appcash.Date(day)) }
	account := func(id int64, name string, kind appcash.AccountKind, cents int64, day string) appcash.AccountState {
		return appcash.AccountState{Account: appcash.Account{ID: id, Name: name, Kind: kind},
			Balance:   &appcash.Balance{AmountCents: cents, AsOf: at("2026-07-14")},
			LastCheck: &appcash.Reading{Kind: appcash.Check, AmountCents: cents, AsOf: at(day)}}
	}
	unbudgeted, free, parent := int64(150000), int64(40000), int64(3)
	days := []appcash.DayBalance{
		{Date: "2026-07-14", BalanceCents: 180000},
		{Date: "2026-07-15", BalanceCents: 40000, Events: []appcash.DayEvent{{Label: "Blue card payment", AmountCents: -140000}}},
		{Date: "2026-07-16", BalanceCents: 250000, Events: []appcash.DayEvent{{Label: "Work pay", AmountCents: 210000}}},
	}
	return appcash.Position{
		Status: appcash.StatusOK, Today: "2026-07-14", Horizon: "2026-07-31", CompleteThrough: "2026-07-13",
		Accounts: []appcash.AccountState{
			account(1, "Chequing", appcash.Chequing, 200000, "2026-07-14"),
			account(2, "Blue card", appcash.Card, 30000, "2026-07-14"),
			account(3, "Rainy day", appcash.Savings, 500000, "2026-07-01"),
			{Account: appcash.Account{ID: 4, Name: "Trip", Kind: appcash.Pocket, ParentID: &parent, Parent: "Rainy day"}, Balance: &appcash.Balance{AmountCents: 60000}},
		},
		Pays: []appcash.PayItem{{Source: "Work", Date: "2026-07-24", AmountCents: 100000, State: appcash.PayComing}},
		Costs: []appcash.CostItem{
			{Name: "Insurance", Date: "2026-07-20", AmountCents: 60000, Status: appcash.Expected, CountedCents: 60000},
			{Name: "Dentist", Date: "2026-07-10", AmountCents: 10000, Status: appcash.Expected, Varies: true, CountedCents: 10000},
			{Name: "Skipped one", Date: "2026-07-21", AmountCents: 1, Status: appcash.Skipped},
		},
		Totals: appcash.Totals{ChequingCents: 200000, PayThisMonthCents: 100000, CardsCents: 30000, UnassignedCents: -5000,
			UnspentCents: 125000, CostsCents: 70000, SavedForBillsCents: 10000, CushionCents: 10000, SavingsCents: 500000},
		Transfers:       []appcash.SuggestedTransfer{{From: "Chequing", To: "Trip", AmountCents: 12000, Costs: []string{"Trip"}}},
		UnbudgetedCents: &unbudgeted, FreeCents: &free,
		Limit:      &appcash.Limit{By: appcash.LowestPoint, Date: "2026-07-31", MonthCents: 60000, LowestCents: 40000, LowestOn: "2026-07-31", From: "2026-07-31"},
		Projection: &appcash.Projection{Days: days, Lowest: days[1]},
		Warnings: []appcash.Notice{
			{Code: appcash.CodeMayBePaid, Message: "a logged transaction looks like Insurance: link it if it is that payment"},
			{Code: appcash.CodeOverdueCost, Message: "Dentist was due 2026-07-10 and is still marked unpaid"},
		},
	}
}

func TestMapCashSumsToTheResults(t *testing.T) {
	view := mapCash(okPosition())
	want := []SumRow{
		{Label: "Chequing", Amount: "$2,000.00"},
		{Label: "Pay still coming", Sign: "+", Amount: "$1,000.00"},
		{Label: "Blue card owed", Sign: "-", Amount: "$300.00"},
		{Label: "Spending that names no account", Sign: "+", Amount: "$50.00"},
		{Label: "Left in budget lines", Sign: "-", Amount: "$1,250.00"},
	}
	if !reflect.DeepEqual(view.Sum, want) {
		t.Fatalf("sum=%+v", view.Sum)
	}
	wantFree := []SumRow{
		{Label: "Dentist", Sublabel: "Jul 10", Sign: "-", Amount: "$100.00"},
		{Label: "Insurance", Sublabel: "Jul 20", Sign: "-", Amount: "$600.00"},
		{Label: "Saved for bills and costs", Sign: "-", Amount: "$100.00"},
		{Label: "Cushion", Sign: "-", Amount: "$100.00"},
	}
	if !reflect.DeepEqual(view.FreeRows, wantFree) {
		t.Fatalf("free=%+v, want %+v", view.FreeRows, wantFree)
	}
	total := int64(0)
	for _, row := range view.Sum {
		cents := mustMoneyCents(row.Amount)
		if row.Sign == "-" {
			cents = -cents
		}
		total += cents
	}
	if formatCAD(total) != view.Unbudgeted.Amount {
		t.Fatalf("rows add to %s, unbudgeted cash is %s", formatCAD(total), view.Unbudgeted.Amount)
	}
	if view.Chequing.Amount != "$2,000.00" || view.CardsOwed.Amount != "$300.00" || view.NetCash.Amount != "$1,700.00" {
		t.Fatalf("chequing=%+v cardsOwed=%+v netCash=%+v", view.Chequing, view.CardsOwed, view.NetCash)
	}
	if view.ThisMonth.Amount != "$600.00" || view.Lowest.Amount != "$400.00" || view.Lowest.Label != "Jul 31 chequing low" || view.Lowest.Sublabel != "less saved & cushion" || view.Limit != "Limited by Jul 31 chequing low ($600.00)" {
		t.Fatalf("limit %q, this month %+v, lowest %+v", view.Limit, view.ThisMonth, view.Lowest)
	}
	if !slices.Equal(view.Caveats, []string{"May be low: a logged transaction looks like Insurance: link it if it is that payment"}) ||
		!slices.Equal(view.Notes, []string{"Dentist was due Jul 10 and is still marked unpaid"}) {
		t.Fatalf("caveats=%v notes=%v", view.Caveats, view.Notes)
	}
	var coming []string
	for _, item := range view.Upcoming {
		coming = append(coming, item.Date+" "+item.Sign+item.Name)
	}
	if !slices.Equal(coming, []string{"Jul 10 -Dentist", "Jul 20 -Insurance", "Jul 24 +Work pay"}) || !view.Upcoming[0].Overdue || !view.Upcoming[0].Estimate {
		t.Fatalf("upcoming=%+v", view.Upcoming)
	}
	if view.AccountsFreshness != "Checked Jul 14" || view.CompleteThrough != "Spending entered through Jul 13" {
		t.Fatalf("freshness=%q complete=%q", view.AccountsFreshness, view.CompleteThrough)
	}
	if len(view.Accounts) != 2 || view.Accounts[0].Balance.Amount != "$2,000.00" || view.Accounts[1].Balance.Amount != "-$300.00" {
		t.Fatalf("accounts=%+v", view.Accounts)
	}
	if !slices.Equal(view.Moves, []string{"Move $120.00 from Chequing to Trip, for Trip"}) {
		t.Fatalf("moves=%v", view.Moves)
	}
	if view.SavingsTotal != "$5,000.00" || len(view.Savings) != 2 || !view.Savings[1].IsPocket || view.Savings[1].Name != "Trip" {
		t.Fatalf("savingsTotal=%q savings=%+v", view.SavingsTotal, view.Savings)
	}
	if view.Savings[0].Freshness != "checked Jul 1, 13 days ago" || view.Chart.LowestDate != "Jul 15" || view.Chart.BelowCushion || view.Chart.Lowest != "$400.00" {
		t.Fatalf("savings=%+v chart=%+v", view.Savings, view.Chart)
	}
	if !view.Chart.HasEvents || view.Chart.Days[1].Change != "−$1,400.00" || view.Chart.Days[1].Events[0].Label != "Blue card payment" {
		t.Fatalf("chart day 1=%+v", view.Chart.Days[1])
	}
	if !strings.Contains(view.Chart.DataJSON, "Blue card payment") || !strings.Contains(view.Chart.DataJSON, "Work pay") {
		t.Fatalf("chart json missing events: %s", view.Chart.DataJSON)
	}
}

func TestMapCashSaysWhenEachAccountWasChecked(t *testing.T) {
	position := okPosition()
	position.Accounts[1].LastCheck.AsOf, position.Accounts[1].SinceCheck = appcash.Noon("2026-07-12"), 4
	view := mapCash(position)
	if view.Accounts[0].Freshness != "checked today" || view.Accounts[1].Freshness != "checked Jul 12, 2 days ago · 4 logged since" || view.AccountsFreshness != "Oldest check Jul 12" {
		t.Fatalf("accounts=%+v header=%q", view.Accounts, view.AccountsFreshness)
	}
}

func renderDashboard(t *testing.T, cash *cashStub, rawURL string) string {
	t.Helper()
	report := appbudgets.DetailedReport{Totals: appbudgets.ReportTotals{AllocationAmount: "100", ActualAmount: "0", UnmappedActualAmount: "0", UncategorizedActualAmount: "0"}}
	handler, err := New(Config{DefaultUserID: 1, DefaultHouseholdID: 2}, Services{
		Budgets: &budgetStub{reports: map[bool]appbudgets.DetailedReport{false: report, true: report}, errs: map[bool]error{}},
		Users:   userStub{users: []appusers.User{{ID: 1, Name: "Alex"}}},
		Households: householdStub{items: []apphouseholds.Household{{ID: 2, Name: "Home"}, {ID: 3, Name: "Not mine"}},
			members: map[int64][]apphouseholds.User{2: {{ID: 1}}, 3: {{ID: 9}}}},
		Cash: cash,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	handler.now = func() time.Time { return appcash.Noon("2026-07-14") }
	mux := http.NewServeMux()
	handler.Register(mux)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, rawURL, nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	return response.Body.String()
}

func requireAll(t *testing.T, body string, present, absent []string) {
	t.Helper()
	for _, text := range present {
		if !strings.Contains(body, text) {
			t.Errorf("missing %q", text)
		}
	}
	for _, text := range absent {
		if strings.Contains(body, text) {
			t.Errorf("unexpected %q", text)
		}
	}
}

func TestDashboardRendersCashHeroAndTabs(t *testing.T) {
	cash := &cashStub{position: okPosition()}
	budgetsBody := renderDashboard(t, cash, "/?month=2026-07")
	requireAll(t, budgetsBody, []string{
		"Free to spend", "$400.00", "Chequing", "$2,000.00", "Cards owed", "$300.00", "Unbudgeted", "$1,500.00",
		"⚠ 1 note", "May be low:", "Budgets", "Cash &amp; Forecast", "3 upcoming",
		"Combined monthly summary", "Owners: Alex + Home",
	}, []string{
		"Where the money in chequing is going", "Bills and subscriptions", "Below zero", "Needs an update",
		"Free to spend breakdown", "Report owners",
	})
	if cash.userID != 1 || !slices.Equal(cash.households, []int64{2}) {
		t.Errorf("asked for user %d households %v", cash.userID, cash.households)
	}

	// Navigating to prev/next month drops tab=cash.
	cashBody := renderDashboard(t, cash, "/?month=2026-07&tab=cash")
	requireAll(t, cashBody, []string{
		"Accounts", "Net cash $1,700.00", "Savings (not counted above)", "$5,000.00",
		"Free to spend breakdown", "Dentist", "Insurance",
		"Upcoming payments", "to Jul 31", "3 items", "overdue", "est",
		"Projected chequing, 6 weeks", "Low $400.00 · Jul 15", "<canvas",
		"/assets/vendor/chart.umd.min.js", "/assets/chart.js",
		"What happened", "Blue card payment", "Work pay",
		"Worth moving", "Move $120.00 from Chequing to Trip, for Trip",
		`<input type="hidden" name="tab" value="cash">`,
	}, []string{
		"Where the money in chequing is going", "Bills and subscriptions", "Combined monthly summary",
	})
	if strings.Contains(cashBody, `month=2026-06&amp;userId=1&amp;tab=cash`) || strings.Contains(cashBody, `month=2026-08&amp;tab=cash`) {
		t.Error("expected month navigation links to drop tab=cash")
	}
	// Verify exact 4-card order: Accounts -> Free to spend breakdown -> Upcoming payments -> Projected chequing, 6 weeks.
	idx1 := strings.Index(cashBody, ">Accounts<")
	idx2 := strings.Index(cashBody, ">Free to spend breakdown<")
	idx3 := strings.Index(cashBody, ">Upcoming payments<")
	idx4 := strings.Index(cashBody, ">Projected chequing, 6 weeks<")
	if !(idx1 > 0 && idx1 < idx2 && idx2 < idx3 && idx3 < idx4) {
		t.Errorf("wrong 4-card order: accounts=%d breakdown=%d upcoming=%d chart=%d", idx1, idx2, idx3, idx4)
	}
}

func TestDashboardRendersNegativeCashHero(t *testing.T) {
	position := okPosition()
	unbudgeted, free := int64(-2550), int64(-82550)
	position.UnbudgetedCents, position.FreeCents = &unbudgeted, &free
	requireAll(t, renderDashboard(t, &cashStub{position: position}, "/?month=2026-07"),
		[]string{"-$25.50", "-$825.50", "Below zero", "text-problem"}, nil)
}

func TestDashboardWithholdsFiguresWhenCashNeedsAnUpdate(t *testing.T) {
	position := okPosition()
	position.Status, position.UnbudgetedCents, position.FreeCents, position.Projection = appcash.StatusNeedsUpdate, nil, nil, nil
	position.Reasons = []appcash.Notice{{Code: appcash.CodeMissingBudget, Message: "create the Alex budget for 2026-07"}}
	body := renderDashboard(t, &cashStub{position: position}, "/?month=2026-07&tab=cash")
	start := strings.Index(body, `aria-label="Cash position summary"`)
	panel := body[start : start+strings.Index(body[start:], "</section>")]
	requireAll(t, panel, []string{"Needs an update", "Create the Alex budget for July"}, []string{"$", "Unbudgeted", "<canvas"})
	requireAll(t, body, []string{"Combined monthly summary"}, []string{"Cash &amp; Forecast"})
}

func TestDashboardRendersCashFirstRun(t *testing.T) {
	position := appcash.Position{Status: appcash.StatusNeedsUpdate, Reasons: []appcash.Notice{{Message: "add a chequing account"}}}
	requireAll(t, renderDashboard(t, &cashStub{position: position}, "/?month=2026-07"),
		[]string{"No balances recorded yet"}, []string{"Needs an update", "Add a chequing account", "Cash &amp; Forecast"})
}

func TestDashboardSurvivesCashFailure(t *testing.T) {
	body := renderDashboard(t, &cashStub{err: errors.New("secret detail")}, "/?month=2026-07")
	requireAll(t, body, []string{"cash position couldn't be loaded", "Combined monthly summary"},
		[]string{"secret detail", "Cash &amp; Forecast"})
}

func TestDashboardLeavesCashOutOfOtherMonths(t *testing.T) {
	cash := &cashStub{position: okPosition()}
	requireAll(t, renderDashboard(t, cash, "/?month=2026-06&tab=cash"),
		[]string{"Combined monthly summary"}, []string{"Cash position summary", "Cash &amp; Forecast"})
	if cash.calls != 0 {
		t.Errorf("calls=%d", cash.calls)
	}
}

func TestNewCashWarningsSitByTheFigures(t *testing.T) {
	position := okPosition()
	position.Today = "2026-12-20"
	position.Warnings = []appcash.Notice{
		{Code: appcash.CodePayWaiting, Message: "the pay has not landed"},
		{Code: appcash.CodePartlyPaid, Message: "a part is paid and the rest is still held"},
		{Code: appcash.CodeSameDay, Message: "so free to spend may be too high"},
	}
	view := mapCash(position)
	if len(view.Caveats) != 3 || len(view.Notes) != 0 {
		t.Fatalf("caveats %q notes %q", view.Caveats, view.Notes)
	}
	if !strings.HasPrefix(view.Caveats[0], "May be high: ") || !strings.HasPrefix(view.Caveats[1], "May be low: ") {
		t.Errorf("caveats = %q", view.Caveats)
	}
	position.Today = "2026-12-31"
	if got := mapCash(position).Caveats[0]; !strings.HasPrefix(got, "May be low: ") {
		t.Errorf("on the last day: %q", got)
	}
}
