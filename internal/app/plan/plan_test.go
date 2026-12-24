package plan

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
)

func TestApply(t *testing.T) {
	r := newRig(t)
	if again := r.apply(sample()); len(again) != 0 {
		t.Errorf("a second apply changed %v", again)
	}
	before := len(r.fake.state.Data.Goals)
	change := Document{Goals: []GoalSpec{{Name: "Extra", Kind: Keep, Parts: []Part{{Amount: 1}}}}}
	listed, err := r.ApplyPlan(context.Background(), testUser, change, true)
	if err != nil || len(listed) != 1 || len(r.fake.state.Data.Goals) != before {
		t.Errorf("dry run listed %v, kept %d goals, err %v", listed, len(r.fake.state.Data.Goals), err)
	}
	change.Goals = append(change.Goals, GoalSpec{Name: "Broken"})
	if _, err := r.ApplyPlan(context.Background(), testUser, change, false); !apperrors.IsKind(err, apperrors.KindValidation) {
		t.Fatalf("a goal with no kind: %v", err)
	}
	if len(r.fake.state.Data.Goals) != before {
		t.Error("a refused document was partly kept")
	}
	for name, doc := range map[string]Document{
		"unknown account":    {Goals: []GoalSpec{{Name: "Bike", Account: pointer("Nowhere")}}},
		"unknown cost":       {Goals: []GoalSpec{{Name: "Bike", Before: &[]string{"Nothing"}}}},
		"unknown correction": {Facts: &FactsSpec{Corrections: &[]string{"magic"}}},
		"unknown change":     {Scenarios: []ScenarioSpec{{Name: "x", Changes: []forecast.Change{{Op: forecast.OpCostSet, Key: "Cable", Amount: pointer(forecast.Cents(1))}}}}},
		"spent keep":         {Goals: []GoalSpec{{Name: "K", Kind: Keep, Spend: WhenFunded, Parts: []Part{{Amount: 1}}}}},
	} {
		if _, err := r.ApplyPlan(context.Background(), testUser, doc, false); !apperrors.IsKind(err, apperrors.KindValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestBuild(t *testing.T) {
	r := newRig(t)
	in := r.built().input
	bike, course := in.Goals[0], in.Goals[1]
	if bike.Target != 2_000_000 || bike.Saved != 500_000 || !bike.ShortfallFromChequing || course.Saved != 0 || course.Spend != forecast.InMonth {
		t.Errorf("goals = %+v", in.Goals)
	}
	if in.ChequingFloor != 100_000 || in.StartDay != 10 || in.CurrentMonth == nil || in.CurrentMonth.Spend != 170_000 {
		t.Errorf("first month = %+v floor %d", in.CurrentMonth, in.ChequingFloor)
	}
	if len(in.Costs) != 2 || in.Costs[0].Key != "line:Rent" || in.Costs[0].Rise == nil || in.Costs[1].Key != FlexibleKey || in.Costs[1].Monthly != 30_000 {
		t.Errorf("costs = %+v", in.Costs)
	}
	var amounts []forecast.Cents
	before, after := 0, 0
	for _, o := range in.OneOffs {
		amounts = append(amounts, o.Amount)
		if o.Before != "" {
			before++
		}
		if o.After != nil {
			after++
		}
	}
	slices.Sort(amounts)
	if !slices.Equal(amounts, []forecast.Cents{30_000, 40_000, 50_000}) || before != 1 || after != 1 {
		t.Errorf("one-offs = %+v", in.OneOffs)
	}
	if in.YearToDate == nil || in.YearToDate.Gross == 0 {
		t.Error("no year-to-date estimate for a December start")
	}
}

func TestRefs(t *testing.T) {
	r := newRig(t)
	stored := r.fake.state.Data.Scenarios[0].Changes[0]
	if !strings.HasPrefix(stored.Key, goalPrefix) {
		t.Fatalf("stored key = %q", stored.Key)
	}
	b := r.built()
	c := catalog{data: r.fake.state.Data, costs: r.fake.state.Costs, input: b.input}
	resolved, err := c.resolve([]forecast.Change{
		{Op: forecast.OpCostSet, Key: "rent", Amount: pointer(forecast.Cents(1))},
		{Op: forecast.OpOneOffSet, Key: "servicing", Amount: pointer(forecast.Cents(1))},
		{Op: forecast.OpRefund, Key: "spring", Amount: pointer(forecast.Cents(1))},
		{Op: forecast.OpGoalOrder, Order: []string{"course", "Bike"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolved[0].Key != "line:Rent" || !strings.HasPrefix(resolved[1].Key, followPrefix) || !strings.HasPrefix(resolved[2].Key, refundPrefix) ||
		!strings.HasPrefix(resolved[3].Order[0], goalPrefix) {
		t.Errorf("resolved = %+v", resolved)
	}

	// Deleted things break a scenario; a renamed line says its old name.
	for name, change := range map[string]forecast.Change{
		"goal":         {Op: forecast.OpGoalAddTarget, Key: "goal:999", Amount: pointer(forecast.Cents(1))},
		"planned cost": {Op: forecast.OpOneOffSet, Key: "cost:999", Amount: pointer(forecast.Cents(1))},
		"refund":       {Op: forecast.OpRefund, Key: "refund:999", Amount: pointer(forecast.Cents(1))},
		`"Cable"`:      {Op: forecast.OpCostSet, Key: "line:Cable", Amount: pointer(forecast.Cents(1))},
	} {
		if _, _, reason := c.check(Scenario{Changes: []forecast.Change{change}}); !strings.Contains(reason, name) {
			t.Errorf("%s: reason %q", name, reason)
		}
	}
}

func TestViewPrivacy(t *testing.T) {
	r := newRig(t)
	out, err := json.Marshal(r.forecast(Request{HidePrivate: true}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "Course") || strings.Contains(string(out), "777700") {
		t.Errorf("a private goal shows: %s", out)
	}

	// Another user's payroll, shared with the household.
	theirs := cash.IncomeSource{ID: 500, Name: "Theirs", Frequency: cash.Monthly, AnchorOn: "2026-12-01"}
	r.fake.state.Data.Payrolls = append(r.fake.state.Data.Payrolls, SourcePayroll{
		Payroll: Payroll{IncomeSourceID: theirs.ID, UserID: 2, Salary: []SalaryRate{{EffectiveOn: "2026-01-01", Annual: 5_432_100}}},
		Source:  PaySource{Name: theirs.Name, Frequency: theirs.Frequency, AnchorOn: theirs.AnchorOn},
	})
	shared := r.forecast(Request{})
	_, mine, err := r.Facts(context.Background(), testUser)
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := r.SaveBaseline(context.Background(), testUser, "start", Request{})
	if err != nil {
		t.Fatal(err)
	}
	out, err = json.Marshal([]any{shared, mine, baseline, r.fake.state.Baselines[0].Inputs})
	if err != nil {
		t.Fatal(err)
	}
	if shared.Result.Months[1].SecondIncome <= 0 || strings.Contains(string(out), "5432100") {
		t.Error("the shared salary is missing from take-home, or visible")
	}
	for _, y := range shared.Result.Years {
		if y.SecondGross != 0 {
			t.Errorf("second gross = %d", y.SecondGross)
		}
	}
}

func TestExportAppliesBackUnchanged(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	doc, err := r.Export(ctx, testUser)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var back Document
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if done := r.apply(back); len(done) != 0 {
		t.Errorf("applying an export changed %v", done)
	}
	if len(doc.Goals) != 2 || len(doc.Scenarios) != 1 || doc.Scenarios[0].Changes[0].Key != "Bike" || doc.Accounts[0].BalanceCents != nil {
		t.Errorf("export = %s", data)
	}
	// On an empty plan it rebuilds the same forecast.
	fresh := &rig{t: t, fake: newFake(), now: r.now}
	fresh.fake.state.Budgets = r.fake.state.Budgets
	fresh.Service = NewService(fresh.fake, func() time.Time { return fresh.now })
	fresh.apply(back)
	if got, want := len(fresh.fake.state.Data.Goals), 2; got != want {
		t.Errorf("goals on an empty plan = %d", got)
	}
}

func TestAssumptionsAreTheUnconfirmedFigures(t *testing.T) {
	r := newRig(t)
	got := r.forecast(Request{}).Assumptions
	if len(got) != 1 || got[0].Value != "$300.00" || got[0].Confidence != cash.Rough || got[0].Note != "a guess" {
		t.Errorf("assumptions = %+v", got)
	}
	r.apply(Document{Goals: []GoalSpec{{Name: "Course", Parts: []Part{{Amount: 777_700, Sureness: Sureness{Confidence: cash.Rough, Note: "hush"}}}}}})
	out, err := json.Marshal(r.forecast(Request{HidePrivate: true}).Assumptions)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), privateName) || strings.Contains(string(out), "hush") || strings.Contains(string(out), "7,777") {
		t.Errorf("hidden assumptions = %s", out)
	}
}

func TestEndDatesSchedulesAndSalaryDates(t *testing.T) {
	r := newRig(t)
	pays := func() map[string]forecast.Cents {
		out := map[string]forecast.Cents{}
		for _, p := range r.forecast(Request{Months: 6}).Result.Paycheques {
			out[p.Date.Format(time.DateOnly)] = p.Gross
		}
		return out
	}
	r.fake.state.Data.Payrolls[0].Salary = append(r.fake.state.Data.Payrolls[0].Salary, SalaryRate{EffectiveOn: "2027-01-20", Annual: 10_400_000})
	got := pays()
	if got["2027-01-15"] != 346_154 || got["2027-01-29"] != 400_000 {
		t.Errorf("a mid-month change starts at the first pay after it: %v", got)
	}

	r.fake.state.Sources[0].Paycheques = []cash.Paycheque{
		{PayOn: "2027-01-04", Origin: cash.OriginSchedule}, {PayOn: "2027-02-22", Origin: cash.OriginSchedule},
	}
	got = pays()
	if _, pattern := got["2027-01-15"]; pattern || got["2027-01-04"] == 0 || got["2027-02-22"] == 0 || got["2027-03-12"] == 0 {
		t.Errorf("loaded dates replace the pattern as far as they go: %v", got)
	}

	r.fake.state.Sources[0].Paycheques = nil
	r.fake.state.Data.Payrolls[0].Source.EndsOn, r.fake.state.Sources[0].EndsOn = "2027-02-12", "2027-02-12"
	out := r.forecast(Request{Months: 6})
	last := out.Result.Paycheques[len(out.Result.Paycheques)-1].Date.Format(time.DateOnly)
	if last != "2027-02-12" || out.Result.Months[3].Income != 0 {
		t.Errorf("last pay %s, April income %d", last, out.Result.Months[3].Income)
	}
}

func TestLaterStartAndPastChanges(t *testing.T) {
	r := newRig(t)
	whole := r.forecast(Request{Months: 6}).Result
	later := r.forecast(Request{Start: month(2027, 2), Months: 4}).Result
	if len(later.Months) != 4 || later.Months[0].Month != month(2027, 2) || later.Months[0].Chequing != whole.Months[2].Chequing ||
		later.Months[3].Chequing != whole.Months[5].Chequing {
		t.Errorf("a later start reports the same months: %+v", later.Months[0])
	}
	if first := later.Paycheques[0].Date; first.Month() != 2 {
		t.Errorf("first pay reported = %v", first)
	}
	skipped := r.forecast(Request{Start: month(2027, 2), Months: 4, SkipAhead: true}).Result
	if skipped.Months[0].Chequing == later.Months[0].Chequing {
		t.Error("skipping ahead should drop the months between")
	}

	raise := forecast.Change{Op: forecast.OpRaise, Percent: pointer(10.0), From: month(2026, 6)}
	out := r.forecast(Request{Months: 6, Changes: []forecast.Change{raise}})
	if !mentions(out.Notes, "salary.raise", "2026-06") || out.Delta != nil {
		t.Errorf("a past change is noted and not applied: %v %+v", out.Notes, out.Delta)
	}
}

func TestNothingIsDroppedSilently(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.apply(Document{Scenarios: []ScenarioSpec{{Name: "Dearer dentist", Changes: []forecast.Change{
		{Op: forecast.OpOneOffSet, Key: "Dentist", Amount: pointer(forecast.Cents(1))},
	}}}})
	// The dentist is paid.
	i := slices.IndexFunc(r.fake.state.Costs, func(c cash.PlannedCost) bool { return c.Name == "Dentist" })
	r.fake.state.Costs[i].Occurrences = []cash.Occurrence{{DueOn: "2026-12-22", Status: cash.Paid, PaidOn: "2026-12-10"}}
	out := r.forecast(Request{Scenario: "Dearer dentist"})
	if !mentions(out.Notes, "Dentist", "nothing is left to pay") {
		t.Errorf("notes = %v", out.Notes)
	}

	if _, err := r.SaveGoal(ctx, testUser, GoalSpec{Name: "Bike", Status: Done}); err != nil {
		t.Fatal(err)
	}
	if notes := r.forecast(Request{}).Notes; !mentions(notes, "Bike is finished", "running cost") {
		t.Errorf("notes = %v", notes)
	}
	if _, err := r.SaveGoal(ctx, testUser, GoalSpec{Name: "Bike", Status: Done, MonthlyCost: pointer(forecast.Cents(0))}); err != nil {
		t.Fatal(err)
	}
	if notes := r.forecast(Request{}).Notes; mentions(notes, "running cost") {
		t.Errorf("notes after zeroing = %v", notes)
	}
}

func TestShortfallAndSharingAreSaid(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if _, err := r.SaveGoal(ctx, testUser, GoalSpec{Name: "Course", PaysShortfall: pointer(false)}); err != nil {
		t.Fatal(err)
	}
	if r.built().input.Goals[1].ShortfallFromChequing {
		t.Error("SaveGoal did not set paysShortfall")
	}
	payroll := r.fake.state.Data.Payrolls[0].Payroll
	payroll.SharedHouseholdID = pointer(int64(9))
	done, err := r.SetPayroll(ctx, testUser, "Job", payroll)
	if err != nil || !mentions(done, "work out the salary") {
		t.Errorf("sharing: %v %v", done, err)
	}
}

func TestActualSpendingComparesLikeWithLike(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if _, err := r.SaveBaseline(ctx, testUser, "start", Request{}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 15, 17, 0, 0, 0, time.UTC)
	home, other := pointer(int64(7)), pointer(int64(8))
	spent := func(author int64, household, category *int64, amount int64) {
		r.fake.spent = append(r.fake.spent, cash.Transaction{AuthorID: author, HouseholdID: household, CategoryID: category, AmountCents: amount, At: at})
	}
	spent(1, nil, other, 100)               // mine, outside every budget
	spent(1, pointer(int64(9)), other, 200) // mine, for the household
	spent(2, pointer(int64(9)), home, 400)  // theirs, in a budget line
	spent(2, pointer(int64(9)), other, 800) // theirs, outside them
	spent(2, pointer(int64(9)), nil, 1600)  // theirs, uncategorised
	// The month a baseline is taken in is not compared.
	r.fake.state.Baselines[0].TakenOn = "2026-11-30"
	r.fake.state.Checkpoint = []cash.Checkpoint{{CompleteThrough: "2026-12-31"}}
	r.now = time.Date(2027, 1, 5, 17, 0, 0, 0, time.UTC)
	got, err := r.Actuals(ctx, testUser, 0, month(2026, 12), false)
	if err != nil {
		t.Fatal(err)
	}
	if actual := got[0].Spending.Actual; actual == nil || *actual != 700 {
		t.Errorf("spending = %+v", got[0].Spending)
	}
}

func TestASecondGoalInAnAccountKeepsWhatTheFirstHeld(t *testing.T) {
	r := newRig(t)
	join := Document{Goals: []GoalSpec{{Name: "Course", Account: pointer("Pot")}}}
	done := r.apply(join)
	if !mentions(done, "$5,000.00", "Bike") {
		t.Errorf("changes = %v", done)
	}
	in := r.built().input
	if in.Goals[0].Saved != 500_000 || in.Goals[1].Saved != 0 {
		t.Errorf("saved = %d and %d", in.Goals[0].Saved, in.Goals[1].Saved)
	}
	if again := r.apply(join); len(again) != 0 || len(r.fake.state.Data.Earmarks) != 1 {
		t.Errorf("joining twice: %v", again)
	}
	r.fake.state.Balances[len(r.fake.state.Balances)-1].AmountCents = 650_000
	if notes := r.forecast(Request{}).Notes; !mentions(notes, "$1,500.00", "belongs to no goal") {
		t.Errorf("notes = %v", notes)
	}
}

func TestASharedAccountWithoutABalanceIsUnknown(t *testing.T) {
	r := newRig(t)
	r.fake.state.Balances = nil
	r.apply(Document{Goals: []GoalSpec{{Name: "Course", Account: pointer("Pot")}}})
	held, notes, err := r.Goals(context.Background(), testUser, false)
	if err != nil {
		t.Fatal(err)
	}
	if held[0].Saved != nil || held[1].Saved != nil || !mentions(notes, "Pot", "not known") {
		t.Errorf("saved = %v and %v, notes %v", held[0].Saved, held[1].Saved, notes)
	}
}

func TestFreeAfterPurchases(t *testing.T) {
	r := newRig(t)
	want := r.forecast(Request{Months: 120}).Result.Summary
	if want.FreeAfterPurchases == nil || want.TightestAfterPurchases == nil || *want.FreeAfterPurchases >= want.FreeCash ||
		*want.TightestAfterPurchases > *want.FreeAfterPurchases {
		t.Fatalf("free %d, after %v, tightest %v", want.FreeCash, want.FreeAfterPurchases, want.TightestAfterPurchases)
	}
	// However few months are shown, even ending before or just after the purchase.
	bought := r.forecast(Request{Months: 120}).Result.Goals[0].SpentMonth.Sub(month(2026, 12))
	for _, months := range []int{2, bought + 1, bought + 3, bought + 13, 36, 600} {
		got := r.forecast(Request{Months: months}).Result.Summary
		if got.FreeAfterPurchases == nil || *got.FreeAfterPurchases != *want.FreeAfterPurchases || *got.TightestAfterPurchases != *want.TightestAfterPurchases {
			t.Errorf("%d months: %v and %v", months, got.FreeAfterPurchases, got.TightestAfterPurchases)
		}
	}
	r.apply(Document{Goals: []GoalSpec{{Name: "Bike", Private: pointer(true)}}})
	hidden := r.forecast(Request{Months: 120, HidePrivate: true})
	if hidden.Result.Summary.FreeAfterPurchases != nil || hidden.Result.Summary.TightestAfterPurchases != nil || len(hidden.Levers.Targets) != 0 || !mentions(hidden.Notes, "left out") {
		t.Errorf("private running cost shown: %v", hidden.Notes)
	}
}
