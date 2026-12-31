package postgres_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	appcash "rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
	appplan "rdmm404/voltr-finance/internal/app/plan"
	postgrescash "rdmm404/voltr-finance/internal/postgres/cash"
	postgresplan "rdmm404/voltr-finance/internal/postgres/plan"
)

// Every figure here is invented. Everything happens in one transaction that is
// rolled back.
func TestPlanEndToEnd(t *testing.T) {
	if os.Getenv("VOLTR_INTEGRATION_TEST") == "" {
		t.Skip("set VOLTR_INTEGRATION_TEST=1 to run against PostgreSQL")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	insert := func(sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := tx.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(ctx, sql, args...)
		ok(err)
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	me := appplan.User{ID: insert(`INSERT INTO users(name) VALUES($1) RETURNING id`, "Plan "+suffix)}
	partner := appplan.User{ID: insert(`INSERT INTO users(name) VALUES($1) RETURNING id`, "Partner "+suffix)}
	household := insert(`INSERT INTO household(name,guild_id) VALUES($1,$2) RETURNING id`, "Plan "+suffix, "plan-"+suffix)
	me.HouseholdIDs, partner.HouseholdIDs = []int64{household}, []int64{household}
	exec(`INSERT INTO household_user(household_id,user_id) VALUES($1,$2),($1,$3)`, household, me.ID, partner.ID)
	code := "plan-rent-" + suffix
	rent := insert(`INSERT INTO category(code,name) VALUES($1,$1) RETURNING id`, code)
	budget := insert(`INSERT INTO budget(household_id,period_start,period_end) VALUES($1,'2026-12-01','2026-12-31') RETURNING id`, household)
	line := insert(`INSERT INTO budget_line(budget_id,name,allocation_amount,sort_order) VALUES($1,'Rent',1700,1) RETURNING id`, budget)
	exec(`INSERT INTO budget_line_category(budget_id,budget_line_id,category_id) VALUES($1,$2,$3)`, budget, line, rent)

	now := time.Date(2026, 12, 10, 17, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	plans := appplan.NewService(postgresplan.NewRepository(tx), clock)
	money := func(v int64) *int64 { return &v }
	amount := func(v forecast.Cents) *forecast.Cents { return &v }
	text := func(v string) *string { return &v }
	yes, monthly := true, &appcash.Every{Count: 1, Unit: appcash.Months}

	document := appplan.Document{
		CushionCents: money(100_000), CompleteThrough: "2026-12-10",
		Accounts: []appplan.AccountSpec{
			{Name: "Chequing", Kind: appcash.Chequing, BalanceCents: money(900_000)},
			{Name: "Card", Kind: appcash.Card, BalanceCents: money(20_000)},
			{Name: "Pot", Kind: appcash.Savings, BalanceCents: money(500_000)},
			{Name: "Savings", Kind: appcash.Savings, BalanceCents: money(600_000)},
		},
		IncomeSources: []appplan.SourceSpec{{
			Name: "Job", Frequency: appcash.Biweekly, AnchorOn: "2026-12-18", AmountCents: 250_000,
			Payroll: &appplan.Payroll{
				Salary:            []appplan.SalaryRate{{EffectiveOn: "2026-01-01", Annual: 9_000_000}},
				RetirementPercent: 4, RefundMonth: 4, Match: []appplan.MatchTier{{UpToPercent: 4, Rate: 0.5}},
				Deductions: []appplan.Deduction{{Name: "benefits", PerPay: 2_000}},
			},
		}},
		PlannedCosts: []appplan.CostSpec{
			{Name: "Dentist", AmountCents: 30_000, FirstDueOn: "2026-12-22"},
			{Name: "Lease fee", AmountCents: 10_000, FirstDueOn: "2026-12-28", Every: monthly, CategoryCode: code, HouseholdID: &household},
			{Name: "Storage", AmountCents: 5_000, FirstDueOn: "2026-12-29", Every: monthly},
			{Name: "Exam", AmountCents: 40_000, FirstDueOn: "2027-03-01"},
		},
		Goals: []appplan.GoalSpec{
			{Name: "Buffer", Kind: appplan.Keep, Parts: []appplan.Part{{Amount: 1_000_000}}, Account: text("Savings"), Registered: &yes},
			{Name: "Bike", Kind: appplan.Buy, Spend: appplan.WhenFunded, Parts: []appplan.Part{{Name: "price", Amount: 2_000_000}, {Name: "tax", Amount: 260_000}},
				MonthlyCost: amount(20_000), Account: text("Pot"), Before: &[]string{"Exam"},
				FollowCosts: []appplan.FollowSpec{{Name: "Servicing", Amount: 50_000, MonthsAfter: 2}}},
			{Name: "Course", Kind: appplan.Buy, Spend: appplan.InMonth, SpendOn: forecast.Month{Year: 2028, Month: 6},
				Parts: []appplan.Part{{Amount: 777_700}}, Account: text("Pot"), Private: &yes},
		},
		Facts: &appplan.FactsSpec{
			Assumptions: []appplan.Assumption{
				{Name: appplan.FlexibleMonthly, Value: 300}, {Name: appplan.InflationPercent, Value: 2},
				{Name: appplan.SavingsTarget, Value: 500},
			},
			Rises:  &[]appplan.RiseSpec{{CategoryCode: code, AnniversaryMonth: 3, FirstYear: 2027, Rates: []appplan.RiseRate{{FromYear: 2027, Percent: 3}}}},
			Rooms:  &[]appplan.Room{{AsOf: "2026-12-01", Amount: 500_000}},
			Limits: &[]appplan.YearLimit{{Year: 2026, Amount: 700_000}},
		},
		Scenarios: []appplan.ScenarioSpec{
			{Name: "Bigger bike", Changes: []forecast.Change{{Op: forecast.OpGoalAddTarget, Key: "bike", Amount: amount(100_000)}}},
			{Name: "Rent", Changes: []forecast.Change{{Op: forecast.OpCostSet, Key: "Rent", Amount: amount(180_000)}}},
			{Name: "Order", Changes: []forecast.Change{{Op: forecast.OpGoalOrder, Order: []string{"Course", "Bike", "Buffer"}}}},
		},
	}

	planned, err := plans.ApplyPlan(ctx, me, document, true)
	ok(err)
	if left, _ := plans.Scenarios(ctx, me); len(planned) == 0 || len(left) != 0 {
		t.Fatalf("dry run listed %v and kept %v", planned, left)
	}
	done, err := plans.ApplyPlan(ctx, me, document, false)
	ok(err)
	if !slices.Equal(done, planned) {
		t.Errorf("applied %v, dry run said %v", done, planned)
	}
	again, err := plans.ApplyPlan(ctx, me, document, false)
	ok(err)
	if len(again) != 0 {
		t.Errorf("a second apply changed %v", again)
	}

	exported, err := plans.Export(ctx, me)
	ok(err)
	unchanged, err := plans.ApplyPlan(ctx, me, exported, false)
	ok(err)
	if len(unchanged) != 0 {
		t.Errorf("applying an export changed %v", unchanged)
	}

	// A document that fails part way changes nothing.
	bad := appplan.Document{Goals: []appplan.GoalSpec{
		{Name: "Extra", Kind: appplan.Keep, Parts: []appplan.Part{{Amount: 1}}},
		{Name: "Bike", Registered: &yes},
	}}
	if _, err := plans.ApplyPlan(ctx, me, bad, false); !apperrors.IsKind(err, apperrors.KindValidation) {
		t.Fatalf("goals disagreeing about an account: %v", err)
	}
	goals, _, err := plans.Goals(ctx, me, false)
	ok(err)
	if len(goals) != 3 {
		t.Fatalf("goals after a refused document = %d", len(goals))
	}

	// Shared accounts split by earmarks; a goal alone takes the balance.
	// Bike kept the whole balance when Course joined the account.
	ok(plans.Earmark(ctx, me, "Bike", -100_000, "", ""))
	ok(plans.Earmark(ctx, me, "Course", 200_000, "", ""))
	goals, warnings, err := plans.Goals(ctx, me, false)
	ok(err)
	saved := map[string]forecast.Cents{}
	for _, g := range goals {
		saved[g.Goal.Name] = *g.Saved
	}
	if saved["Buffer"] != 600_000 || saved["Bike"] != 400_000 || len(warnings) != 1 {
		t.Errorf("progress = %v, warnings %v", saved, warnings)
	}

	searchForecastPage(t, plans, me, "Course", "777700", "7,777")

	// The first month agrees with the cash position.
	position, err := appcash.NewService(postgrescash.NewRepository(tx), clock).Position(ctx, me.ID, me.HouseholdIDs, now)
	ok(err)
	if position.Status != appcash.StatusOK {
		t.Fatalf("cash position: %+v", position.Reasons)
	}
	base, err := plans.Forecast(ctx, me, appplan.Request{})
	ok(err)
	month := base.Result.Months[0]
	left := month.Chequing + month.Invested + month.Overflow
	for _, g := range month.Goals {
		left += g.Contribution
	}
	// Less the flexible spending of the 22 days left, which the cash side has
	// no record of.
	if want := forecast.Cents(position.Limit.MonthCents + position.Totals.CushionCents - 30_000*22/31); left < want-1 || left > want+1 {
		t.Errorf("forecast has %d at month end before saving, cash says %d (totals %+v)", left, want, position.Totals)
	}
	// Exam in March is the only one-off before the bike. The lease fee is in the
	// Rent line, and Storage, in no line, is spending of its own.
	if months := base.Result.Months; months[1].OneOffs != 0 || months[3].OneOffs != 40_000 {
		t.Errorf("one-offs = %d in January, %d in March", months[1].OneOffs, months[3].OneOffs)
	}
	recurring := map[string]forecast.Cents{}
	for _, cost := range base.Result.Months[1].Costs {
		recurring[base.Labels[cost.Key].Name] = cost.Amount
	}
	if recurring["Rent"] != 180_000 || recurring["Storage"] != 5_000 {
		t.Errorf("January costs = %v", recurring)
	}

	// Corrections are tried without being stored.
	for _, c := range []appplan.Corrections{appplan.AllCorrections, appplan.NoCorrections} {
		_, err := plans.Forecast(ctx, me, appplan.Request{Corrections: c})
		ok(err)
	}
	facts, _, err := plans.Facts(ctx, me)
	ok(err)
	if len(facts.CorrectionsOff) != 0 {
		t.Errorf("stored corrections = %v", facts.CorrectionsOff)
	}
	ok(plans.SetCorrections(ctx, me, false))

	facts, _, err = plans.Facts(ctx, me)
	ok(err)
	if len(facts.CorrectionsOff) != 9 {
		t.Errorf("all off = %v", facts.CorrectionsOff)
	}
	ok(plans.SetCorrections(ctx, me, true))

	// Private goals.
	hidden, err := plans.Forecast(ctx, me, appplan.Request{HidePrivate: true})
	ok(err)
	out, err := json.Marshal(hidden)
	ok(err)
	if strings.Contains(string(out), "Course") || strings.Contains(string(out), "777700") {
		t.Error("a private goal's name or target is in the hidden forecast")
	}
	effects, err := plans.Sensitivity(ctx, me, appplan.Request{HidePrivate: true}, nil)
	ok(err)
	out, err = json.Marshal(effects)
	ok(err)
	if len(effects) == 0 || strings.Contains(string(out), "Course") {
		t.Errorf("sensitivity = %s", out)
	}

	// Another person's salary.
	_, err = plans.ApplyPlan(ctx, partner, appplan.Document{IncomeSources: []appplan.SourceSpec{{
		Name: "Theirs", Frequency: appcash.Monthly, AnchorOn: "2026-12-01", AmountCents: 300_000,
		Payroll: &appplan.Payroll{Salary: []appplan.SalaryRate{{EffectiveOn: "2026-01-01", Annual: 5_432_100}}, SharedHouseholdID: &household},
	}}}, false)
	ok(err)
	shared, err := plans.Forecast(ctx, me, appplan.Request{})
	ok(err)
	_, payrolls, err := plans.Facts(ctx, me)
	ok(err)
	baseline, err := plans.SaveBaseline(ctx, me, "start", appplan.Request{})
	ok(err)
	out, err = json.Marshal([]any{shared, payrolls, baseline})
	ok(err)
	var stored string
	ok(tx.QueryRow(ctx, `SELECT inputs::text FROM plan_snapshot WHERE id = $1`, baseline.ID).Scan(&stored))
	if shared.Result.Months[1].SecondIncome <= 0 || strings.Contains(string(out)+stored, "5432100") {
		t.Error("the shared salary is missing from take-home, or visible")
	}
	for _, y := range shared.Result.Years {
		if y.SecondGross != 0 {
			t.Errorf("second gross = %d", y.SecondGross)
		}
	}

	listed, err := plans.Baselines(ctx, me, true)
	ok(err)
	listed = slices.DeleteFunc(listed, func(b appplan.Baseline) bool { return b.Origin != appplan.Manual })
	if len(listed) != 1 || len(listed[0].Months[0].Goals) != 2 {
		t.Errorf("baselines with private goals hidden = %+v", listed)
	}
	_, err = plans.SaveGoal(ctx, me, appplan.GoalSpec{Name: "Bike", MonthlyCost: amount(20_000)})
	ok(err)
	_, err = plans.SetPayroll(ctx, me, "Nothing", appplan.Payroll{Salary: []appplan.SalaryRate{{EffectiveOn: "2026-01-01", Annual: 1}}})
	if !apperrors.IsKind(err, apperrors.KindValidation) {
		t.Errorf("payroll for an unknown source: %v", err)
	}

	// Scenarios survive edits: each breaks alone, with its reason.
	compared, err := plans.Compare(ctx, me, appplan.Request{}, []string{"Bigger bike", "Rent", "Order"})
	ok(err)
	if len(compared.Variants) != 3 || len(compared.Broken) != 0 {
		t.Fatalf("compare = %d variants, broken %+v", len(compared.Variants), compared.Broken)
	}
	exec(`UPDATE budget_line SET name = 'Home' WHERE id = $1`, line)
	_, err = plans.ApplyPlan(ctx, me, appplan.Document{Goals: []appplan.GoalSpec{
		{Name: "New", Kind: appplan.Keep, Parts: []appplan.Part{{Amount: 1_000}}},
	}}, false)
	ok(err)
	ok(plans.SetStatus(ctx, me, "Bike", appplan.Done))
	list, err := plans.Scenarios(ctx, me)
	ok(err)
	broken := map[string]string{}
	for _, s := range list {
		broken[s.Name] = s.Broken
	}
	if !strings.Contains(broken["Bigger bike"], "finished") || !strings.Contains(broken["Rent"], `"Rent"`) || broken["Order"] != "" {
		t.Errorf("broken = %v", broken)
	}
	if _, err := plans.Forecast(ctx, me, appplan.Request{Scenario: "Rent"}); !apperrors.IsKind(err, apperrors.KindValidation) || !strings.Contains(apperrors.MessageOf(err), "no longer has a line") {
		t.Errorf("forecasting a broken scenario: %v", err)
	}
	_, err = plans.Forecast(ctx, me, appplan.Request{Scenario: "Order"})
	ok(err)

	// Reality against the baseline, once December is over.
	now = time.Date(2027, 2, 3, 17, 0, 0, 0, time.UTC)
	cashService := appcash.NewService(postgrescash.NewRepository(tx), clock)
	ok(cashService.ReceivePay(ctx, me.ID, appcash.Ref{Name: "Job"}, "2026-12-18", 251_000, appcash.When{On: "2026-12-18"}))
	ok(cashService.ReceivePay(ctx, me.ID, appcash.Ref{Name: "Job"}, "2026-12-04", 249_000, appcash.When{On: "2026-12-04"}))
	_, err = cashService.CheckAccounts(ctx, me.ID, []appcash.ReadingInput{{Account: appcash.Ref{Name: "Chequing"}, AmountCents: 812_300}},
		appcash.When{On: "2026-12-31"}, "manual")
	ok(err)
	_, err = cashService.AcceptDifference(ctx, me.ID, appcash.Ref{Name: "Chequing"}, "", false)
	ok(err)
	ok(cashService.SetCheckpoint(ctx, me.ID, "2026-12-31"))
	// The month a baseline is taken in is not compared.
	exec(`UPDATE plan_snapshot SET taken_on = '2026-11-30' WHERE id = $1`, baseline.ID)
	actuals, err := plans.Actuals(ctx, me, baseline.ID, forecast.Month{Year: 2027, Month: 1}, false)
	ok(err)
	december, january := actuals[0], actuals[1]
	if december.TakeHome.Actual == nil || *december.TakeHome.Actual != 500_000 || december.Spending.Actual == nil ||
		december.Chequing.Actual == nil || *december.Chequing.Actual != 812_300 {
		t.Errorf("December = %+v: take-home %v, spending %v, chequing %v", december, *december.TakeHome.Actual, *december.Spending.Actual, *december.Chequing.Actual)
	}
	if january.TakeHome.Actual != nil || january.Spending.Missing == "" || january.Chequing.Missing == "" {
		t.Errorf("January = %+v", january)
	}
}
