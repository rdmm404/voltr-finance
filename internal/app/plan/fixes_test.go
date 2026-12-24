package plan

import (
	"context"
	"strings"
	"testing"
	"time"

	"rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
)

// The budget's unspent money does not hold spending outside the budget, so the
// first month adds flexible spending for the days still to come.
func TestFirstMonthKeepsFlexibleSpendingForTheDaysLeft(t *testing.T) {
	r := newRig(t)
	for day, want := range map[int]int64{1: 30_000, 10: 30_000 * 22 / 31, 31: 968} {
		r.now = time.Date(2026, 12, day, 17, 0, 0, 0, time.UTC)
		first := r.forecast(Request{Months: 2}).Result.Months[0]
		got := int64(first.RecurringSpend) - 170_000
		if got < want-1 || got > want+1 {
			t.Errorf("day %d: flexible in the first month = %d, want %d", day, got, want)
		}
	}
}

// actualsAfter takes a baseline on 10 December and compares through a later month.
func actualsAfter(r *rig, through forecast.Month) []MonthActual {
	r.t.Helper()
	r.now = time.Date(2027, 2, 5, 17, 0, 0, 0, time.UTC)
	out, err := r.Actuals(context.Background(), testUser, 0, through, false)
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

func baseline(r *rig) {
	r.t.Helper()
	if _, err := r.SaveBaseline(context.Background(), testUser, "b", Request{}); err != nil {
		r.t.Fatal(err)
	}
}

func received(r *rig, days ...cash.Date) {
	for _, day := range days {
		r.fake.state.Sources[0].Paycheques = append(r.fake.state.Sources[0].Paycheques,
			cash.Paycheque{PayOn: day, ReceivedOn: day, Origin: cash.OriginManual})
	}
}

func TestBaselineMonthIsNotCompared(t *testing.T) {
	r := newRig(t)
	baseline(r)
	received(r, "2026-12-04", "2026-12-18")
	r.fake.state.Checkpoint = []cash.Checkpoint{{CompleteThrough: "2027-01-31"}}
	row := actualsAfter(r, month(2026, 12))[0]
	figures := []Figure{row.TakeHome, row.Spending, row.Chequing, row.Saved}
	for _, g := range row.Goals {
		figures = append(figures, g.Figure)
	}
	for i, f := range figures {
		if f.Actual != nil || !strings.Contains(f.Missing, "partway") {
			t.Errorf("figure %d of the baseline's month = %+v", i, f)
		}
	}
}

func TestSavedIsNotComparedBesideASecondIncome(t *testing.T) {
	r := newRig(t)
	r.fake.state.Data.Payrolls = append(r.fake.state.Data.Payrolls, SourcePayroll{
		Payroll: Payroll{IncomeSourceID: 900, UserID: 2, Salary: []SalaryRate{{EffectiveOn: "2026-01-01", Annual: 5_000_000}}},
		Source:  PaySource{Name: "Theirs", Frequency: cash.Biweekly, AnchorOn: "2026-12-04"},
	})
	baseline(r)
	received(r, "2027-01-01", "2027-01-15", "2027-01-29")
	r.fake.state.Checkpoint = []cash.Checkpoint{{CompleteThrough: "2027-01-31"}}
	row := actualsAfter(r, month(2027, 1))[1]
	if row.Saved.Actual != nil || !strings.Contains(row.Saved.Missing, "second income") {
		t.Errorf("saved = %+v", row.Saved)
	}
	if row.TakeHome.Actual == nil || row.Spending.Actual == nil {
		t.Errorf("take-home %+v and spending %+v can still be compared", row.TakeHome, row.Spending)
	}
}

func TestTakeHomeNeedsEveryDuePayMarked(t *testing.T) {
	r := newRig(t)
	baseline(r)
	received(r, "2027-01-01")
	r.fake.state.Checkpoint = []cash.Checkpoint{{CompleteThrough: "2027-01-31"}}
	row := actualsAfter(r, month(2027, 1))[1]
	if row.TakeHome.Actual != nil || row.Saved.Actual != nil ||
		!strings.Contains(row.TakeHome.Missing, "Job on 2027-01-15, Job on 2027-01-29") {
		t.Errorf("take-home %+v, saved %+v", row.TakeHome, row.Saved)
	}
	received(r, "2027-01-15", "2027-01-29")
	row = actualsAfter(r, month(2027, 1))[1]
	if row.TakeHome.Actual == nil || *row.TakeHome.Actual != 750_000 {
		t.Errorf("take-home with every pay marked = %+v", row.TakeHome)
	}
}

// A private goal's running and following costs are part of spending, so with
// private goals hidden no figure that holds them is given.
func TestPrivateCostsCannotBeReadOffSpending(t *testing.T) {
	r := newRig(t)
	r.apply(Document{
		Goals: []GoalSpec{{Name: "Course", Spend: InMonth, SpendOn: month(2027, 2), MonthlyCost: pointer(forecast.Cents(55_555)),
			FollowCosts: []FollowSpec{{Name: "Kit", Amount: 123_456, MonthsAfter: 2}}}},
		Facts: &FactsSpec{Corrections: &[]string{"running_costs_are_spending"}},
	})
	open := r.forecast(Request{}).Result
	got := r.forecast(Request{HidePrivate: true}).Result
	for i, m := range got.Months {
		if m.Spend != 0 || m.RunningCosts != 0 || m.OneOffs != 0 || m.ChequingChange != 0 || m.Target != nil {
			t.Fatalf("month %d still shows spending: %+v", i, m)
		}
		if m.Chequing != open.Months[i].Chequing {
			t.Fatalf("month %d chequing changed", i)
		}
	}
	if got.Summary.AverageSpend != 0 || got.Summary.FreeCash != 0 {
		t.Errorf("summary = %+v", got.Summary)
	}

	if _, err := r.SaveBaseline(context.Background(), testUser, "b", Request{}); err != nil {
		t.Fatal(err)
	}
	r.fake.state.Baselines[0].TakenOn = "2026-11-30"
	r.now = time.Date(2027, 4, 5, 17, 0, 0, 0, time.UTC)
	rows, err := r.Actuals(context.Background(), testUser, 0, month(2027, 3), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if !strings.Contains(row.Spending.Missing, "includes a private goal") {
			t.Errorf("%s spending = %+v", row.Month, row.Spending)
		}
	}
}

func TestAGoalNeverHoldsLessThanNothingOnAnyDate(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.apply(Document{Goals: []GoalSpec{{Name: "Course", Account: pointer("Pot")}}})
	if err := r.Earmark(ctx, testUser, "Course", 10_000, "2027-01-10", ""); err != nil {
		t.Fatal(err)
	}
	if err := r.Earmark(ctx, testUser, "Course", -5_000, "2026-12-10", ""); err == nil {
		t.Error("took back money a month before it was there")
	}
	// A row that got in anyway must not break anything.
	course := r.fake.state.Data.Goals[1].ID
	r.fake.state.Data.Earmarks = append(r.fake.state.Data.Earmarks, Earmark{GoalID: course, Amount: -5_000, On: "2026-12-10"})
	got, err := r.Forecast(ctx, testUser, Request{})
	if err != nil {
		t.Fatal(err)
	}
	if !mentions(got.Notes, "Pot", "nothing") {
		t.Errorf("notes = %v", got.Notes)
	}
}

func TestABaselineIsSavedWholeOrNotAtAll(t *testing.T) {
	r := newRig(t)
	r.fake.failBaseline = true
	if _, err := r.SaveBaseline(context.Background(), testUser, "b", Request{}); err == nil {
		t.Fatal("the failure was swallowed")
	}
	if n := len(r.fake.state.Baselines); n != 0 {
		t.Errorf("%d half-written baselines left behind", n)
	}
}

// Counting back months from the 31st lands in the month after the one meant.
func TestAMissingBudgetIsLookedForInEveryEarlierMonth(t *testing.T) {
	r := newRig(t)
	rent := func(amount int64) []cash.Budget {
		return []cash.Budget{{HouseholdID: pointer(int64(9)), Name: "Home", Lines: []cash.BudgetLine{{ID: 1, Name: "Rent", AllocationCents: amount}}}}
	}
	none := []cash.Budget{{HouseholdID: pointer(int64(9)), Name: "Home", Missing: true}}
	r.fake.budgetsByMonth = map[string][]cash.Budget{"2027-01": rent(111_100), "2027-02": rent(222_200), "2027-03": none}
	for _, day := range []int{28, 31} {
		f, err := load(context.Background(), r.fake, testUser, time.Date(2027, 3, day, 17, 0, 0, 0, time.UTC))
		if err != nil {
			t.Fatal(err)
		}
		if got := f.snapshot.Budgets[0].Lines; len(got) != 1 || got[0].AllocationCents != 222_200 {
			t.Errorf("March %d uses %+v", day, got)
		}
	}
}

func TestForecastSaysWhenItStartsFromOldOrMissingBalances(t *testing.T) {
	r := newRig(t)
	if got := r.forecast(Request{}); got.Status != cash.StatusOK || len(got.Reasons) != 0 {
		t.Errorf("fresh balances: %q %v", got.Status, got.Reasons)
	}
	r.fake.state.Balances = nil
	got := r.forecast(Request{Months: 2})
	if got.Status != cash.StatusNeedsUpdate || !mentions(got.Reasons, "Chequing") {
		t.Errorf("no balances: %q %v", got.Status, got.Reasons)
	}
	if len(got.Result.Months) != 2 {
		t.Error("the forecast is still shown")
	}
	if mentions(got.Notes, "needs an update") {
		t.Errorf("said twice: %v", got.Notes)
	}
}

func TestForecastCarriesTheCashCautions(t *testing.T) {
	p := cash.Position{Today: "2026-12-10", Warnings: []cash.Notice{
		{Code: cash.CodeSameDay, Message: "entered that day"},
		{Code: cash.CodeSetAsideUnsure, Message: "a set-aside is unsure"},
	}}
	got := cautions(p)
	if len(got) != 2 || got[0] != "May be low: entered that day" || got[1] != "a set-aside is unsure" {
		t.Errorf("cautions = %q", got)
	}
}

func TestAFollowingCostCanBeRemoved(t *testing.T) {
	r := newRig(t)
	remove := Document{Goals: []GoalSpec{{Name: "Bike", FollowCosts: []FollowSpec{{Name: "servicing", Remove: true}}}}}
	done := r.apply(remove)
	if len(r.fake.state.Data.FollowCosts) != 0 || !mentions(done, "removed", "Servicing") {
		t.Errorf("kept %+v, changes %v", r.fake.state.Data.FollowCosts, done)
	}
	if again := r.apply(remove); len(again) != 0 {
		t.Errorf("a second apply changed %v", again)
	}
}

func TestAFailedOneOffChangeSaysHowToAddASalary(t *testing.T) {
	r := newRig(t)
	r.fake.state.Data.Payrolls = nil
	_, err := r.Forecast(context.Background(), testUser, Request{Changes: []forecast.Change{
		{Op: forecast.OpRaise, Percent: pointer(3.0), From: month(2027, 3)},
	}})
	got := apperrors.MessageOf(err)
	if !strings.HasPrefix(got, "change 1 (salary.raise): there is no salary") || !strings.Contains(got, "plan apply") {
		t.Errorf("message = %q", got)
	}
}
