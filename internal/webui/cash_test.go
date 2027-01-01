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
	recurring  []appcash.RecurringItem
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

func (s *cashStub) Recurring(context.Context, int64, []int64) ([]appcash.RecurringItem, error) {
	return s.recurring, s.err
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
	days := []appcash.DayBalance{{Date: "2026-07-14", BalanceCents: 180000}, {Date: "2026-07-15", BalanceCents: 40000}, {Date: "2026-07-16", BalanceCents: 250000}}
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
			UnspentCents: 125000, CostsCents: 60000, SavedForBillsCents: 10000, CushionCents: 10000, SavingsCents: 500000},
		Breakdown: []appcash.ChequingUse{
			{Kind: appcash.UseCard, Label: "Owed on Blue card", AmountCents: 30000}, {Kind: appcash.UsePay, Label: "Pay still to come this month", AmountCents: -100000},
			{Kind: appcash.UseFree, Label: "Free to spend", AmountCents: 40000},
		},
		Transfers:       []appcash.SuggestedTransfer{{From: "Chequing", To: "Trip", AmountCents: 12000, Costs: []string{"Trip"}}},
		UnbudgetedCents: &unbudgeted, FreeCents: &free,
		Limit:      &appcash.Limit{By: appcash.LowestPoint, Date: "2026-07-31", MonthCents: 70000, LowestCents: 40000, LowestOn: "2026-07-31", From: "2026-07-31"},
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
		{"Chequing", "", "$2,000.00"}, {"Pay still coming", "+", "$1,000.00"}, {"Blue card owed", "-", "$300.00"},
		{"Spending that names no account", "+", "$50.00"}, {"Left in budget lines", "-", "$1,250.00"},
	}
	if !reflect.DeepEqual(view.Sum, want) {
		t.Fatalf("sum=%+v", view.Sum)
	}
	if want := []SumRow{{"Planned costs to Jul 31", "-", "$600.00"}, {"Saved for bills and costs", "-", "$100.00"}, {"Cushion", "-", "$100.00"}}; !reflect.DeepEqual(view.FreeRows, want) {
		t.Fatalf("free=%+v", view.FreeRows)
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
	if view.ThisMonth.Amount != "$700.00" || view.Lowest.Amount != "$400.00" || !strings.HasPrefix(view.Lowest.Label, "Chequing on Jul 31") || view.Limit != "Limited by chequing's lowest point ahead, Jul 31" {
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
	if !slices.Equal(coming, []string{"Jul 10 -Dentist", "Jul 20 -Insurance", "Jul 24 +Work pay"}) || !view.Upcoming[0].Overdue || view.Upcoming[0].Note != "estimate" {
		t.Fatalf("upcoming=%+v", view.Upcoming)
	}
	if !slices.Equal(view.Fresh, []string{"Chequing: checked today", "Blue card: checked today", "Spending entered through Jul 13"}) {
		t.Fatalf("fresh=%v", view.Fresh)
	}
	if want := []SumRow{{"Owed on Blue card", "", "$300.00"}, {"Pay still to come this month", "-", "$1,000.00"}, {"Free to spend", "", "$400.00"}}; !reflect.DeepEqual(view.Uses, want) || view.Chequing.Amount != "$2,000.00" {
		t.Fatalf("uses=%+v chequing=%+v", view.Uses, view.Chequing)
	}
	if !slices.Equal(view.Moves, []string{"Move $120.00 from Chequing to Trip, for Trip"}) {
		t.Fatalf("moves=%v", view.Moves)
	}
	if len(view.Savings) != 2 || view.Savings[1] != (SavingsRow{Name: "Trip", Amount: "$600.00", Freshness: "part of Rainy day"}) {
		t.Fatalf("savings=%+v", view.Savings)
	}
	if view.Savings[0].Freshness != "checked Jul 1, 13 days ago" || view.Chart.LowestDate != "Jul 15" || view.Chart.BelowCushion || view.Chart.Lowest != "$400.00" {
		t.Fatalf("savings=%+v chart=%+v", view.Savings, view.Chart)
	}
}

func TestMapCashSaysWhenEachAccountWasChecked(t *testing.T) {
	position := okPosition()
	position.Accounts[1].LastCheck.AsOf, position.Accounts[1].SinceCheck = appcash.Noon("2026-07-12"), 4
	if got := mapCash(position).Fresh[:2]; !slices.Equal(got, []string{"Chequing: checked today", "Blue card: checked Jul 12, 2 days ago, 4 logged since"}) {
		t.Fatalf("fresh=%v", got)
	}
}

func TestRecurringPaymentsSayTheirState(t *testing.T) {
	every := func(n int, unit appcash.Unit) *appcash.Every { return &appcash.Every{Count: n, Unit: unit} }
	item := func(name string, cents, month, year int64, e *appcash.Every) appcash.RecurringItem {
		return appcash.RecurringItem{PlannedCost: appcash.PlannedCost{Name: name, Every: e}, PriceCents: cents, MonthCents: month, YearCents: year}
	}
	phone, water, insurance, gone := item("Phone", 5500, 5500, 66000, every(1, appcash.Months)), item("Water", 9000, 3000, 36000, every(3, appcash.Months)),
		item("Insurance", 60000, 10000, 120000, every(6, appcash.Months)), item("Gone", 1, 1, 12, every(1, appcash.Months))
	phone.State, phone.LastPaidOn, phone.NextDueOn = appcash.StatePaid, "2026-07-10", "2026-08-10"
	water.State, water.DueOn, water.Varies = appcash.StateLate, "2026-07-05", true
	insurance.State, insurance.NextDueOn, insurance.Saved = appcash.StateUpcoming, "2026-10-01", &appcash.SavedBill{SavedCents: 30000, HeldCents: 5000}
	gone.State = appcash.StateEnded
	view := recurring([]appcash.RecurringItem{phone, water, insurance, gone}, "2026-07-14")
	want := []RecurringRow{
		{Name: "Phone", Amount: "$55.00", Every: "every month", Note: "next Aug 10, paid Jul 10"},
		{Name: "Water", Amount: "about $90.00", Every: "every 3 months", State: "late since Jul 5", Problem: true},
		{Name: "Insurance", Amount: "$600.00", Every: "every 6 months", Note: "next Oct 1, $300.00 saved, $50.00 more this month"},
	}
	if view.Month != "$185.00" || view.Year != "$2,220.00" || !reflect.DeepEqual(view.Items, want) {
		t.Fatalf("%+v", view)
	}
	requireAll(t, renderDashboard(t, &cashStub{position: okPosition(), recurring: []appcash.RecurringItem{phone, water, insurance, gone}}, "2026-07"),
		[]string{"Bills and subscriptions", "late since Jul 5", "$185.00"}, []string{"Gone"})
}

func renderDashboard(t *testing.T, cash *cashStub, month string) string {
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
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/?month="+month, nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Combined monthly summary") {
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

func TestDashboardRendersCash(t *testing.T) {
	cash := &cashStub{position: okPosition()}
	body := renderDashboard(t, cash, "2026-07")
	requireAll(t, body, []string{"Unbudgeted cash", "$1,500.00", "Free to spend", "$700.00", "Limited by chequing", "May be low:", "Coming up to Jul 31",
		"not counted above", "Projected chequing", "<svg", "Chequing: checked today"}, []string{"Wiggle room", "Below zero", "Needs an update"})
	if strings.Index(body, "Cash position") > strings.Index(body, "Report owners") {
		t.Error("cash must come before the budgets")
	}
	if cash.userID != 1 || !slices.Equal(cash.households, []int64{2}) {
		t.Errorf("asked for user %d households %v", cash.userID, cash.households)
	}
}

func TestDashboardRendersNegativeUnbudgetedCash(t *testing.T) {
	position := okPosition()
	unbudgeted, free := int64(-2550), int64(-82550)
	position.UnbudgetedCents, position.FreeCents = &unbudgeted, &free
	requireAll(t, renderDashboard(t, &cashStub{position: position}, "2026-07"), []string{"-$25.50", "-$825.50", "Below zero", "figure-negative"}, nil)
}

func TestDashboardWithholdsFiguresWhenCashNeedsAnUpdate(t *testing.T) {
	position := okPosition()
	position.Status, position.UnbudgetedCents, position.FreeCents, position.Projection = appcash.StatusNeedsUpdate, nil, nil, nil
	position.Reasons = []appcash.Notice{{Code: appcash.CodeMissingBudget, Message: "create the Alex budget for 2026-07"}}
	body := renderDashboard(t, &cashStub{position: position}, "2026-07")
	start := strings.Index(body, `class="panel cash-panel"`)
	panel := body[start : start+strings.Index(body[start:], "</section>")]
	requireAll(t, panel, []string{"Needs an update", "Create the Alex budget for July"}, []string{"$", "Unbudgeted cash", "<svg"})
}

func TestDashboardRendersCashFirstRun(t *testing.T) {
	position := appcash.Position{Status: appcash.StatusNeedsUpdate, Reasons: []appcash.Notice{{Message: "add a chequing account"}}}
	requireAll(t, renderDashboard(t, &cashStub{position: position}, "2026-07"), []string{"No balances recorded yet"}, []string{"Needs an update", "Add a chequing account"})
}

func TestDashboardSurvivesCashFailure(t *testing.T) {
	body := renderDashboard(t, &cashStub{err: errors.New("secret detail")}, "2026-07")
	requireAll(t, body, []string{"cash position couldn't be loaded"}, []string{"secret detail", "Unbudgeted cash"})
}

func TestDashboardLeavesCashOutOfOtherMonths(t *testing.T) {
	cash := &cashStub{position: okPosition()}
	requireAll(t, renderDashboard(t, cash, "2026-06"), nil, []string{"Cash position"})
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
