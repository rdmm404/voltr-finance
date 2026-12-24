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
			Balance: &appcash.Balance{AccountID: id, AmountCents: cents, AsOf: at(day)}}
	}
	wiggle, free := int64(150000), int64(70000)
	days := []appcash.DayBalance{{Date: "2026-07-14", BalanceCents: 180000}, {Date: "2026-07-15", BalanceCents: 40000}, {Date: "2026-07-16", BalanceCents: 250000}}
	return appcash.Position{
		Status: appcash.StatusOK, Today: "2026-07-14", Horizon: "2026-07-31", CompleteThrough: "2026-07-13",
		Accounts: []appcash.AccountState{
			account(1, "Chequing", appcash.Chequing, 200000, "2026-07-14"),
			account(2, "Blue card", appcash.Card, 30000, "2026-07-14"),
			account(3, "Rainy day", appcash.Savings, 500000, "2026-07-01"),
		},
		Pays: []appcash.PayItem{{Source: "Work", Date: "2026-07-24", AmountCents: 100000, State: appcash.PayComing}},
		Costs: []appcash.CostItem{
			{Name: "Insurance", Date: "2026-07-20", AmountCents: 60000, Status: appcash.Expected, Confidence: appcash.Confirmed, CountedCents: 60000},
			{Name: "Dentist", Date: "2026-07-10", AmountCents: 10000, Status: appcash.Expected, Confidence: appcash.Rough, CountedCents: 10000},
			{Name: "Skipped one", Date: "2026-07-21", AmountCents: 1, Status: appcash.Skipped},
		},
		Totals: appcash.Totals{ChequingCents: 200000, PayThisMonthCents: 100000, CardsCents: 30000, LoggedSinceCents: -5000,
			UnspentCents: 125000, CostsCents: 70000, CushionCents: 10000, SavingsCents: 500000},
		WiggleCents: &wiggle, FreeCents: &free,
		Projection: &appcash.Projection{Days: days, Lowest: days[1]},
		Warnings: []appcash.Notice{
			{Code: appcash.CodePossibleDuplicate, Message: "Insurance is marked paid and a logged transaction looks like it"},
			{Code: appcash.CodeOverdueCost, Message: "Dentist was due 2026-07-10 and is still marked unpaid"},
		},
	}
}

func TestMapCashSumsToTheResults(t *testing.T) {
	view := mapCash(okPosition())
	want := []SumRow{
		{"Chequing", "", "$2,000.00"}, {"Pay still coming", "+", "$1,000.00"}, {"Blue card owed", "-", "$300.00"},
		{"Spending logged since", "+", "$50.00"}, {"Unspent budget", "-", "$1,250.00"},
	}
	if !reflect.DeepEqual(view.Sum, want) {
		t.Fatalf("sum=%+v", view.Sum)
	}
	if want := []SumRow{{"Planned costs to Jul 31", "-", "$700.00"}, {"Cushion", "-", "$100.00"}}; !reflect.DeepEqual(view.FreeRows, want) {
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
	if formatCAD(total) != view.Wiggle.Amount {
		t.Fatalf("rows add to %s, wiggle room is %s", formatCAD(total), view.Wiggle.Amount)
	}
	if !slices.Equal(view.Caveats, []string{"May be low: Insurance is marked paid and a logged transaction looks like it"}) ||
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
	if !slices.Equal(view.Fresh, []string{"Balances from today", "Spending entered through Jul 13"}) {
		t.Fatalf("fresh=%v", view.Fresh)
	}
	if view.Savings[0].Freshness != "Jul 1, 13 days ago" || view.Chart.LowestDate != "Jul 15" || view.Chart.BelowCushion || view.Chart.Lowest != "$400.00" {
		t.Fatalf("savings=%+v chart=%+v", view.Savings, view.Chart)
	}
}

func TestMapCashAgesEachAccountWhenNotAllFromToday(t *testing.T) {
	position := okPosition()
	position.Accounts[1].Balance.AsOf = appcash.Noon("2026-07-12")
	if got := mapCash(position).Fresh[:2]; !slices.Equal(got, []string{"Chequing: today", "Blue card: Jul 12, 2 days ago"}) {
		t.Fatalf("fresh=%v", got)
	}
}

func TestMayBeFollowsWhichSnapshotIsLater(t *testing.T) {
	position := okPosition()
	warning := appcash.Notice{Code: appcash.CodeBalancesApart, AccountID: 2}
	for day, want := range map[appcash.Date]string{"2026-07-12": "low", "2026-07-15": "high"} {
		position.Accounts[1].Balance.AsOf = appcash.Noon(day)
		if got := position.Direction(warning); got != want {
			t.Fatalf("card balance %s: %s, want %s", day, got, want)
		}
	}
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
	requireAll(t, body, []string{"Wiggle room", "$1,500.00", "Free to spend", "$700.00", "May be low:", "Coming up to Jul 31",
		"not counted above", "Projected chequing", "<svg", "Balances from today"}, []string{"Below zero", "Needs an update"})
	if strings.Index(body, "Cash position") > strings.Index(body, "Report owners") {
		t.Error("cash must come before the budgets")
	}
	if cash.userID != 1 || !slices.Equal(cash.households, []int64{2}) {
		t.Errorf("asked for user %d households %v", cash.userID, cash.households)
	}
}

func TestDashboardRendersNegativeWiggleRoom(t *testing.T) {
	position := okPosition()
	wiggle, free := int64(-2550), int64(-82550)
	position.WiggleCents, position.FreeCents = &wiggle, &free
	requireAll(t, renderDashboard(t, &cashStub{position: position}, "2026-07"), []string{"-$25.50", "-$825.50", "Below zero", "figure-negative"}, nil)
}

func TestDashboardWithholdsFiguresWhenCashNeedsAnUpdate(t *testing.T) {
	position := okPosition()
	position.Status, position.WiggleCents, position.FreeCents, position.Projection = appcash.StatusNeedsUpdate, nil, nil, nil
	position.Reasons = []appcash.Notice{{Code: appcash.CodeMissingBudget, Message: "create the Alex budget for 2026-07"}}
	body := renderDashboard(t, &cashStub{position: position}, "2026-07")
	start := strings.Index(body, `class="panel cash-panel"`)
	panel := body[start : start+strings.Index(body[start:], "</section>")]
	requireAll(t, panel, []string{"Needs an update", "Create the Alex budget for July"}, []string{"$", "Wiggle room", "<svg"})
}

func TestDashboardRendersCashFirstRun(t *testing.T) {
	position := appcash.Position{Status: appcash.StatusNeedsUpdate, Reasons: []appcash.Notice{{Message: "add a chequing account"}}}
	requireAll(t, renderDashboard(t, &cashStub{position: position}, "2026-07"), []string{"No balances recorded yet"}, []string{"Needs an update", "Add a chequing account"})
}

func TestDashboardSurvivesCashFailure(t *testing.T) {
	body := renderDashboard(t, &cashStub{err: errors.New("secret detail")}, "2026-07")
	requireAll(t, body, []string{"cash position couldn't be loaded"}, []string{"secret detail", "Wiggle room"})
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
		{Code: appcash.CodeAssumedPayment, Message: "a purchase is taken to be the payment, so the figure may be too high"},
		{Code: appcash.CodeSetAsideUnsure, Message: "so free to spend may be too high"},
		{Code: appcash.CodeCardClosed, Message: "purchases on a closed card may not be logged, so the figure may be too high"},
	}
	view := mapCash(position)
	if len(view.Caveats) != 4 || len(view.Notes) != 0 {
		t.Fatalf("caveats %q notes %q", view.Caveats, view.Notes)
	}
	if !strings.HasPrefix(view.Caveats[0], "May be high: ") || strings.Contains(view.Caveats[3], "May be low") {
		t.Errorf("caveats = %q", view.Caveats)
	}
	position.Today = "2026-12-31"
	if got := mapCash(position).Caveats[0]; !strings.HasPrefix(got, "May be low: ") {
		t.Errorf("on the last day: %q", got)
	}
}
