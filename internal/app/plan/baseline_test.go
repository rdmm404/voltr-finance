package plan

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"rdmm404/voltr-finance/internal/app/cash"
	"rdmm404/voltr-finance/internal/app/forecast"
)

func (r *rig) origins() []Origin {
	var out []Origin
	for _, b := range r.fake.state.Baselines {
		out = append(out, b.Origin)
	}
	return out
}

func (r *rig) since(id int64, hide bool) Drift {
	r.t.Helper()
	out, err := r.SinceBaseline(context.Background(), testUser, id, hide)
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

func moreExpensiveBike() Document {
	return Document{Goals: []GoalSpec{{Name: "Bike", Parts: []Part{{Name: "price", Amount: 3_000_000}}}}}
}

func TestAPlanChangeKeepsTheForecastBeforeIt(t *testing.T) {
	r := newRig(t)
	if got := r.origins(); len(got) != 0 { // the first plan had nothing before it
		t.Fatalf("origins = %v", got)
	}
	if _, err := r.ApplyPlan(context.Background(), testUser, moreExpensiveBike(), true); err != nil || len(r.origins()) != 0 {
		t.Fatalf("a dry run saved %v (%v)", r.origins(), err)
	}
	r.apply(moreExpensiveBike())
	if err := r.SetStatus(context.Background(), testUser, "Course", Paused); err != nil {
		t.Fatal(err)
	}
	if got := r.origins(); !slices.Equal(got, []Origin{BeforeChange}) { // one a day
		t.Fatalf("origins = %v", got)
	}

	got := r.since(0, false)
	bike := got.Goals[slices.IndexFunc(got.Goals, func(g GoalDrift) bool { return g.Name == "Bike" })]
	if bike.Then.Target != 2_000_000 || bike.Now.Target != 3_000_000 || bike.MonthsLater == nil || *bike.MonthsLater <= 0 {
		t.Fatalf("bike = %+v then %+v now %+v", bike, bike.Then, bike.Now)
	}
	want := func(what, then, now string) {
		t.Helper()
		if !slices.Contains(got.Changes, PlanChange{What: what, Then: then, Now: now}) {
			t.Errorf("no %q %q %q in %+v", what, then, now, got.Changes)
		}
	}
	want("Bike goal", "$20,000.00, then $200.00 a month", "$30,000.00, then $200.00 a month")
	if !slices.ContainsFunc(got.Changes, func(c PlanChange) bool {
		return c.What == "Course goal" && strings.HasSuffix(c.Now, ", paused")
	}) {
		t.Errorf("changes = %+v", got.Changes)
	}

	// The next day another change is kept again.
	r.now = r.now.AddDate(0, 0, 1)
	r.apply(Document{CushionCents: pointer(int64(150_000))})
	if got := r.origins(); len(got) != 2 {
		t.Fatalf("origins = %v", got)
	}
}

func TestNothingChangedSinceABaseline(t *testing.T) {
	r := newRig(t)
	takeBaseline(r)
	got := r.since(0, false)
	if len(got.Changes) != 0 || got.Baseline.Origin != Manual {
		t.Fatalf("%+v", got)
	}
	for _, g := range got.Goals {
		if g.MonthsLater != nil && *g.MonthsLater != 0 {
			t.Errorf("%s moved %d months", g.Name, *g.MonthsLater)
		}
	}
	// A month going by is no change to the plan.
	r.now = time.Date(2027, 1, 12, 17, 0, 0, 0, time.UTC)
	if got := r.since(0, false); len(got.Changes) != 0 {
		t.Fatalf("a month later: %+v", got.Changes)
	}
}

func TestDriftHidesAPrivateGoal(t *testing.T) {
	r := newRig(t)
	takeBaseline(r)
	r.apply(Document{Goals: []GoalSpec{{Name: "Course", Parts: []Part{{Amount: 888_800}}}}})
	got := r.since(0, true)
	for _, g := range got.Goals {
		if g.Name == "Course" || (g.Private && (g.Then.Target != 0 || g.Now.Target != 0)) {
			t.Errorf("shows %+v", g)
		}
	}
	for _, c := range got.Changes {
		if strings.Contains(c.What+c.Then+c.Now, "Course") || strings.Contains(c.Then+c.Now, "8,888") || strings.Contains(c.Then+c.Now, "7,777") {
			t.Errorf("says %+v", c)
		}
	}
	if !slices.Contains(got.Changes, PlanChange{What: "a private goal or its costs"}) {
		t.Errorf("changes = %+v", got.Changes)
	}
}

func TestTheMonthlyBaseline(t *testing.T) {
	r := newRig(t)
	monthly := func(want int) {
		t.Helper()
		if n, err := r.SaveMonthly(context.Background()); err != nil || n != want {
			t.Fatalf("%s: saved %d, want %d (%v)", r.now.Format(time.DateOnly), n, want, err)
		}
	}
	monthly(1)
	monthly(0) // one a month
	// The new month starts with an old position: it waits up to a week for better.
	r.now = time.Date(2027, 1, 2, 17, 0, 0, 0, time.UTC)
	monthly(0)
	r.now = time.Date(2027, 1, 7, 17, 0, 0, 0, time.UTC)
	monthly(1)
	if b := r.fake.state.Baselines[0]; !b.Rough || b.Origin != EachMonth || b.TakenOn != "2027-01-07" {
		t.Fatalf("%+v", b)
	}
}

func TestActualsSkipBaselinesTakenBeforeAChange(t *testing.T) {
	r := newRig(t)
	takeBaseline(r)
	r.now = r.now.AddDate(0, 0, 1)
	r.apply(moreExpensiveBike())
	received(r, "2027-01-01", "2027-01-15", "2027-01-29")
	r.fake.state.Checkpoint = []cash.Checkpoint{{CompleteThrough: "2027-01-31"}}
	if rows := actualsAfter(r, month(2027, 1)); len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	if id := r.since(0, false).Baseline; id.Origin != BeforeChange {
		t.Fatalf("since takes the latest of any kind: %+v", id)
	}
}

// Bills fall in their own months; the rest of the line is monthly.
func TestBillsAreForecastInTheMonthsTheyFallDue(t *testing.T) {
	r := newRig(t)
	r.fake.state.Costs = append(r.fake.state.Costs, cash.PlannedCost{
		ID: 900, Name: "Insurance", Kind: cash.Bill, AmountCents: 90_000, FirstDueOn: "2027-02-10", Every: &cash.Every{Count: 6, Unit: cash.Months},
		CategoryID: pointer(int64(7)), HouseholdID: pointer(int64(9)), CreatedOn: "2026-12-01",
		Prices: []cash.Price{{StartsOn: "2027-08-01", AmountCents: 95_000}},
	})
	costs := r.built().input.Costs
	i := slices.IndexFunc(costs, func(c forecast.RecurringCost) bool { return c.Key == "line:Rent" })
	if i < 0 || costs[i].Monthly != 170_000 {
		t.Fatalf("costs = %+v", costs)
	}
	due := map[forecast.Month]forecast.Cents{}
	for _, d := range costs[i].Due {
		due[d.Month] = d.Amount
	}
	if due[month(2027, 2)] != 90_000 || due[month(2027, 8)] != 95_000 || due[month(2027, 3)] != 0 {
		t.Fatalf("due = %+v", due)
	}
}

func TestCorrectionsAreOnUntilSwitchedOff(t *testing.T) {
	r := newRig(t)
	on := r.forecast(Request{}).Result.Summary
	if all := r.forecast(Request{Corrections: AllCorrections}).Result.Summary; all.FreeCash != on.FreeCash {
		t.Fatal("the default differs from every correction on")
	}
	none := r.forecast(Request{Corrections: NoCorrections}).Result.Summary
	if none.FreeCash == on.FreeCash {
		t.Fatal("switching them off changes nothing")
	}
	if err := r.SetCorrections(context.Background(), testUser, false); err != nil {
		t.Fatal(err)
	}
	if off := r.forecast(Request{}).Result.Summary; off.FreeCash != none.FreeCash {
		t.Fatal("switched off for good is not kept")
	}
	if err := r.SetCorrections(context.Background(), testUser, true); err != nil {
		t.Fatal(err)
	}
	if again := r.forecast(Request{}).Result.Summary; again.FreeCash != on.FreeCash {
		t.Fatal("switched on again is not kept")
	}
}
