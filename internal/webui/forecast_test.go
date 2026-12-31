package webui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	appcash "rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
	apphouseholds "rdmm404/voltr-finance/internal/app/households"
	"rdmm404/voltr-finance/internal/app/plan"
	appusers "rdmm404/voltr-finance/internal/app/users"
)

// planStub answers like plan.Service, and is careless with the private goal's
// name in every free text, so that the page has to keep it out itself.
type planStub struct {
	empty     bool
	err       error
	asked     []plan.Request
	forecasts plan.Forecast
	rough     bool // the opening balance rests on old records
}

const secretName = "Hidden Trip"

var secretAmount = forecast.Cents(777_700)

func cents(v forecast.Cents) *forecast.Cents { return &v }

func month(year int, m time.Month) forecast.Month { return forecast.Month{Year: year, Month: m} }

func stubForecast() plan.Forecast {
	months := []forecast.Month{month(2027, 1), month(2027, 2), month(2027, 3)}
	out := plan.Forecast{
		Result: forecast.Result{
			Goals: []forecast.GoalSummary{
				{Key: "goal:1", Target: 200_000, FundedMonth: months[1], SpentMonth: months[2]},
				{Key: "goal:2", FundedMonth: months[0], SpentMonth: months[1]},
			},
			Summary:  forecast.Summary{FreeCash: 12_345, LowestChequing: 9_900, LowestChequingMonth: months[2]},
			Warnings: []forecast.Warning{{Code: forecast.WarnGoalSpentShort, Severity: forecast.SeverityWatch, Goal: "goal:2", Month: months[1]}},
		},
		Labels: map[string]plan.Label{"goal:1": {Name: "Bike"}, "goal:2": {Name: "private goal", Private: true}},
		Notes:  []string{"Something about " + secretName},
		Levers: plan.Levers{
			Flexible: cents(30_000), Order: []string{"goal:1", "goal:2"},
			Targets: map[string]forecast.Cents{"goal:1": 200_000},
		},
		Assumptions: []plan.Basis{{What: secretName + " insurance", Value: "$1.00", Confidence: plan.Rough, Note: "for the " + strings.ToUpper(secretName)}},
	}
	for _, m := range months {
		out.Result.Months = append(out.Result.Months, forecast.MonthResult{
			Month: m, Income: 500_000, Spend: 400_000, Chequing: 9_900,
			Goals: []forecast.GoalMonth{{Key: "goal:1", Balance: 100_000}, {Key: "goal:2"}},
		})
	}
	return out
}

func (s *planStub) Forecast(_ context.Context, _ plan.User, r plan.Request) (plan.Forecast, error) {
	s.asked = append(s.asked, r)
	if r.Scenario == "Invalid" {
		return plan.Forecast{}, apperrors.Validation(secretName + " cannot be that")
	}
	out := stubForecast()
	out.Result.Summary.FreeCash += 1_000
	for _, c := range r.Changes {
		if c.Op == forecast.OpGoalOrder {
			out.Levers.Order = c.Order
		}
	}
	return out, s.err
}

func (s *planStub) Compare(_ context.Context, _ plan.User, r plan.Request, names []string) (plan.Comparison, error) {
	s.asked = append(s.asked, r)
	out := plan.Comparison{Baseline: stubForecast()}
	if s.rough {
		out.Baseline.Status, out.Baseline.Reasons = appcash.StatusNeedsUpdate, []string{"record a balance for " + secretName}
		out.Baseline.Cautions = []string{"May be high: a pay may have landed"}
	}
	for _, name := range names {
		variant := stubForecast()
		variant.Name = name
		out.Variants = append(out.Variants, variant)
	}
	return out, s.err
}

func (s *planStub) Scenarios(context.Context, plan.User) ([]plan.Scenario, error) {
	if s.empty {
		return nil, nil
	}
	return []plan.Scenario{
		{ID: 11, Name: "Cheaper bike", Changes: []forecast.Change{
			{Op: forecast.OpGoalTarget, Key: "goal:1", Amount: cents(150_000)},
			{Op: forecast.OpRaise, Percent: new(float64), From: month(2027, 3)},
			{Op: forecast.OpGoalOrder, Order: []string{"goal:2", "goal:1"}},
		}},
		{ID: 12, Name: "Longer " + secretName, Changes: []forecast.Change{{Op: forecast.OpGoalTarget, Key: "goal:1"}}},
		{ID: 13, Name: "Reordered", Changes: []forecast.Change{{Op: forecast.OpGoalTarget, Key: "goal:2"}}},
		{ID: 14, Name: "Old idea", Broken: "it changes " + secretName},
		{ID: 15, Name: "Invalid"},
	}, nil
}

func (s *planStub) Goals(context.Context, plan.User, bool) ([]plan.Progress, []string, error) {
	if s.empty {
		return nil, nil, s.err
	}
	saved := forecast.Cents(50_000)
	return []plan.Progress{
		{Goal: plan.Goal{ID: 1, Name: "Bike", Kind: plan.Buy, Priority: 1, Status: plan.Active}, Target: 200_000, Saved: &saved, Source: plan.FromBalance, AsOf: "2026-12-20"},
		{Goal: plan.Goal{ID: 2, Name: secretName, Kind: plan.Buy, Priority: 2, Status: plan.Active, Private: true}, Target: secretAmount, Saved: &secretAmount},
	}, []string{secretName + " is over-earmarked"}, s.err
}

func (s *planStub) Facts(context.Context, plan.User) (plan.Facts, []plan.SourcePayroll, error) {
	return plan.Facts{Assumptions: []plan.Assumption{{Name: plan.FlexibleMonthly, Value: 300}}}, nil, nil
}

func (s *planStub) Actuals(context.Context, plan.User, int64, forecast.Month, bool) ([]plan.MonthActual, error) {
	if s.empty {
		return nil, apperrors.NotFound("none", "none", nil)
	}
	return []plan.MonthActual{{Month: month(2026, 12), Spending: plan.Figure{Planned: cents(100), Missing: secretName}}}, nil
}

// Like the service, it hides what is private when asked to, and only then.
func (s *planStub) SinceBaseline(_ context.Context, _ plan.User, _ int64, hide bool) (plan.Drift, error) {
	if s.empty {
		return plan.Drift{}, apperrors.NotFound("none", "none", nil)
	}
	name := secretName
	if hide {
		name = "Private goal"
	}
	later := 2
	return plan.Drift{
		Baseline: plan.Baseline{ID: 3, Origin: plan.EachMonth, TakenOn: "2026-12-01", Rough: true},
		Goals: []plan.GoalDrift{
			{GoalID: 1, Name: "Bike", Then: &plan.Outcome{GoalID: 1, FundedMonth: month(2027, 1)}, Now: &plan.Outcome{GoalID: 1, FundedMonth: month(2027, 3)}, MonthsLater: &later},
			{GoalID: 2, Name: name, Private: true, Then: &plan.Outcome{GoalID: 2, FundedMonth: month(2027, 2)}},
		},
		Changes: []plan.PlanChange{{What: "cushion", Then: "$1,000.00", Now: "$1,250.00"}},
	}, nil
}

func TestForecastShowsWhatChangedSinceItWasSaved(t *testing.T) {
	_, body := forecastGet(t, &planStub{}, "/forecast")
	requireAll(t, body, []string{"Since Dec 1", "Jan 2027", "Mar 2027", "2 months later", "Cushion", "$1,250.00", "so it is rough"}, []string{secretName})
	_, body = forecastGet(t, &planStub{empty: true}, "/forecast")
	requireAll(t, body, nil, []string{"since-title"})
}

func forecastGet(t *testing.T, stub PlanReader, target string) (int, string) {
	t.Helper()
	handler, err := New(Config{DefaultUserID: 1, DefaultHouseholdID: 2}, Services{
		Budgets: &budgetStub{}, Plan: stub,
		Users: userStub{users: []appusers.User{{ID: 1, Name: "Sam"}}},
		Households: householdStub{
			items:   []apphouseholds.Household{{ID: 2, Name: "Home"}},
			members: map[int64][]apphouseholds.User{2: {{ID: 1}}},
		},
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	handler.now = func() time.Time { return time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC) }
	mux := http.NewServeMux()
	handler.Register(mux)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, target, nil))
	return response.Code, response.Body.String()
}

func TestForecastNeverShowsAPrivateGoal(t *testing.T) {
	for _, target := range []string{
		"/forecast", "/forecast?s=11", "/forecast?s=12", "/forecast?s=13", "/forecast?s=14", "/forecast?s=15",
		"/forecast?g1=2500&g2=5&order=2,1&raise=3&flex=100",
	} {
		stub := &planStub{}
		status, body := forecastGet(t, stub, target)
		if status != http.StatusOK {
			t.Fatalf("%s: %d", target, status)
		}
		lower := strings.ToLower(body)
		for _, secret := range []string{strings.ToLower(secretName), "hidden+trip", "hidden%20trip", "7,777", "777700", `"7777"`} {
			if strings.Contains(lower, secret) {
				t.Errorf("%s shows %q", target, secret)
			}
		}
		requireAll(t, body, []string{"Private goal", "Bike", "Reordered", "Scenario 2 (private)"}, []string{`name="g2"`})
		for _, r := range stub.asked {
			if !r.HidePrivate {
				t.Errorf("%s asked for private figures", target)
			}
			for _, c := range r.Changes {
				if c.Op == forecast.OpGoalTarget && c.Key == "goal:2" {
					t.Errorf("%s changed a private target", target)
				}
			}
		}
	}
}

func TestForecastAppliesWhatIfsFromTheAddress(t *testing.T) {
	stub := &planStub{}
	_, body := forecastGet(t, stub, "/forecast?g1=2500&order=2,1&raise=3&flex=100&numbers=original&months=24")
	last := stub.asked[len(stub.asked)-1]
	if len(last.Changes) != 4 || last.Months != 24 || last.Corrections != plan.NoCorrections {
		t.Fatalf("asked %+v", last)
	}
	requireAll(t, body, []string{"What-if, not saved", "+$10.00 against the plan", `value="2,1"`, `href="/forecast?months=24&amp;numbers=original"`}, nil)

	// Over a scenario, a setting that is present is explicit even when it is the
	// plan's own, and takes the scenario's changes to it away.
	stub = &planStub{}
	forecastGet(t, stub, "/forecast?s=11&g1=2000&raise=0&order=1,2")
	last = stub.asked[len(stub.asked)-1]
	if last.Scenario != "" || len(last.Changes) != 3 || last.Changes[0].Op != forecast.OpRaise || *last.Changes[0].Percent != 0 ||
		*last.Changes[1].Amount != 200_000 || last.Changes[2].Order[0] != "goal:1" {
		t.Errorf("asked %+v", last)
	}
	// One that is absent leaves the scenario as it is.
	stub = &planStub{}
	forecastGet(t, stub, "/forecast?s=11")
	if last = stub.asked[len(stub.asked)-1]; last.Scenario != "Cheaper bike" || len(last.Changes) != 0 {
		t.Errorf("asked %+v", last)
	}

	// The plan's own figures are not a what-if.
	stub = &planStub{}
	_, body = forecastGet(t, stub, "/forecast?g1=2000&order=1,2&raise=0&flex=300&s=0")
	if len(stub.asked) != 1 {
		t.Errorf("asked %+v", stub.asked)
	}
	requireAll(t, body, []string{`action="/forecast"`, "account balance on Dec 20, 2026"}, []string{"What-if, not saved", `method="post"`})
}

func TestForecastRefusesInputsOutOfBounds(t *testing.T) {
	for _, query := range []string{
		"months=11", "months=121", "months=a", "raise=-51", "raise=101", "raise=NaN", "raise=Inf", "flex=-1", "flex=20001",
		"g1=-1", "g1=2000001", "order=1,1", "order=0", "s=-1", "numbers=all", "raiseFrom=2026-01", "raiseFrom=2100-01",
		"months=12&months=24", "x=" + strings.Repeat("a", 2001),
	} {
		if status, _ := forecastGet(t, &planStub{}, "/forecast?"+query); status != http.StatusBadRequest {
			t.Errorf("%.40s: %d", query, status)
		}
	}
}

func TestForecastFirstRunAndFailure(t *testing.T) {
	status, body := forecastGet(t, &planStub{empty: true}, "/forecast")
	if status != http.StatusOK {
		t.Fatal(status)
	}
	requireAll(t, body, []string{"No plan yet"}, []string{"<script"})
	status, body = forecastGet(t, &planStub{err: errors.New("database says " + secretName)}, "/forecast")
	if status != http.StatusInternalServerError {
		t.Fatal(status)
	}
	requireAll(t, body, []string{"couldn&#39;t be worked out", `href="/"`}, []string{secretName})
	if status, _ := forecastGet(t, nil, "/assets/forecast.js"); status != http.StatusOK {
		t.Errorf("script: %d", status)
	}
}

func TestForecastFormWithoutScriptsKeepsOnlyWhatWasTouched(t *testing.T) {
	stub := &planStub{}
	status, body := forecastGet(t, stub, "/forecast?s=11&g1=1500&was_g1=1500&flex=250&was_flex=300&raise=0&was_raise=0&months=36&order=")
	if status != http.StatusSeeOther || len(stub.asked) != 0 {
		t.Fatalf("status %d %s", status, body)
	}
	requireAll(t, body, []string{`/forecast?flex=250&amp;s=11`}, []string{"was_", "g1="})
}

func TestKeyFiguresSayTheFloorAndTheTightMonth(t *testing.T) {
	f := stubForecast()
	f.Result.Summary.LowestChequing = 150_000
	f.Result.Summary.FreeAfterPurchases, f.Result.Summary.TightestAfterPurchases = cents(10_000), cents(-5_000)
	got := keyFigures(f, f, false, 150_000, true, "In a two-pay month")
	if !strings.HasSuffix(got[2].Note, "at the $1,500.00 floor") || got[1].Tight != "In a two-pay month: as low as -$50.00" || !got[1].TightBelow {
		t.Errorf("figures = %+v", got)
	}
}

func TestGoalCardsSayWhenAMonthOnlyComesOnOneSide(t *testing.T) {
	goals := planGoals{byID: map[int64]plan.Progress{1: {Goal: plan.Goal{ID: 1, Name: "Bike", Kind: plan.Buy}}}}
	with := func(spent forecast.Month) plan.Forecast {
		return plan.Forecast{Result: forecast.Result{
			Months: make([]forecast.MonthResult, 36),
			Goals:  []forecast.GoalSummary{{Key: "goal:1", SpentMonth: spent}},
		}}
	}
	december := month(2028, 12)
	for _, c := range []struct {
		before, after forecast.Month
		want          string
	}{
		{forecast.Month{}, december, "Bought Dec 2028, not in the current plan's 36 months"},
		{december, forecast.Month{}, "No longer bought within 36 months (plan: Dec 2028)"},
		{month(2029, 1), december, "Bought Dec 2028 (plan: Jan 2029)"},
		{forecast.Month{}, forecast.Month{}, "Not bought in this forecast"},
	} {
		lines := goalCards(goals, with(c.before), with(c.after), true)[0].Lines
		if lines[1] != c.want {
			t.Errorf("got %q, want %q", lines[1], c.want)
		}
	}
}

func TestRaiseSliderReplacesOnlyTheRaiseItShows(t *testing.T) {
	percent := func(v float64) *float64 { return &v }
	raise := func(p float64, year int) forecast.Change {
		return forecast.Change{Op: forecast.OpRaise, Percent: percent(p), From: month(year, time.January)}
	}
	chosen := &plan.Scenario{Changes: []forecast.Change{raise(3, 2027), raise(5, 2028)}}
	for _, asked := range []float64{3.5, 0} {
		out, kept := whatIfs(forecastQuery{Raise: percent(asked)}, planGoals{}, chosen, plan.Levers{}, month(2026, time.December))
		var got []string
		for _, c := range append(kept, out...) {
			if *c.Percent != 0 {
				got = append(got, fmt.Sprintf("%v %s", *c.Percent, c.From))
			}
		}
		slices.Sort(got)
		want := []string{"3.5 2027-01", "5 2028-01"}
		if asked == 0 {
			want = want[1:]
		}
		if !slices.Equal(got, want) || len(out) == 0 {
			t.Errorf("slider at %v: raises %v, changes %d; want %v", asked, got, len(out), want)
		}
	}
}

func TestForecastSaysOnTopWhenItIsRough(t *testing.T) {
	_, body := forecastGet(t, &planStub{rough: true}, "/forecast")
	requireAll(t, body, []string{"so treat it as rough", "record a balance for private goal", "May be high: a pay may have landed"}, []string{secretName})
	if strings.Index(body, "treat it as rough") > strings.Index(body, "Key numbers") {
		t.Error("it is not on top")
	}
}
