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

// The fakes hold one user's data, as the adapters would return it. Every figure
// is invented. A method no test needs is left to the nil interface.

type fakeState struct {
	Data       Data
	Baselines  []Baseline
	Accounts   []cash.Account
	Readings   []cash.Reading
	Checkpoint []cash.Checkpoint
	Sources    []cash.IncomeSource
	Costs      []cash.PlannedCost
	Settings   cash.Settings
	Budgets    []cash.Budget
	NextID     int64
}

type fakeCash struct {
	cash.Repository
	f *fake
}

type fake struct {
	state  fakeState
	cash   fakeCash
	tables map[int]forecast.TaxTable
	spent  []cash.Transaction
	// failBaseline fails SaveBaseline with its first rows already written.
	failBaseline bool
	// budgetsByMonth, when set, replaces the state's budgets by month.
	budgetsByMonth map[string][]cash.Budget
}

func newFake() *fake {
	f := &fake{state: fakeState{Settings: cash.DefaultSettings(), NextID: 100}, tables: map[int]forecast.TaxTable{2026: testTable(), 2027: testTable()}}
	f.cash = fakeCash{f: f}
	return f
}

func testTable() forecast.TaxTable {
	flat := forecast.Jurisdiction{Brackets: []forecast.Bracket{{Rate: 0.1}}, BasicPersonal: 1_000_000}
	return forecast.TaxTable{
		CPPRate: 0.05, CPPBaseRate: 0.04, CPPMaximum: 400_000, YMPE: 7_000_000, CPP2Rate: 0.04, CPP2Maximum: 40_000, YAMPE: 8_000_000,
		EIRate: 0.016, EIMaximum: 110_000, EIInsurable: 6_800_000, EmploymentAmount: 150_000, Federal: flat, Provincial: flat,
	}
}

func (f *fake) id() int64 { f.state.NextID++; return f.state.NextID }

func clone(s fakeState) fakeState {
	data, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	var out fakeState
	if err := json.Unmarshal(data, &out); err != nil {
		panic(err)
	}
	return out
}

func (f *fake) Atomically(_ context.Context, fn func(Repository, cash.Repository) error) error {
	before := clone(f.state)
	inputs := map[int64]forecast.Input{}
	for _, b := range f.state.Baselines {
		inputs[b.ID] = b.Inputs
	}
	err := fn(f, f.cash)
	if err != nil {
		f.state = before
		for i, b := range f.state.Baselines {
			f.state.Baselines[i].Inputs = inputs[b.ID]
		}
	}
	return err
}
func (f *fake) Cash() cash.Repository { return f.cash }

func (f *fake) Load(context.Context, int64, []int64) (Data, error) { return clone(f.state).Data, nil }

func (f *fake) SaveGoal(_ context.Context, userID int64, g Goal) (int64, error) {
	g.UserID = userID
	if i := slices.IndexFunc(f.state.Data.Goals, func(x Goal) bool { return x.ID == g.ID }); i >= 0 {
		f.state.Data.Goals[i] = g
		return g.ID, nil
	}
	g.ID = f.id()
	f.state.Data.Goals = append(f.state.Data.Goals, g)
	return g.ID, nil
}
func (f *fake) InsertEarmark(_ context.Context, e Earmark) error {
	e.ID = f.id()
	f.state.Data.Earmarks = append(f.state.Data.Earmarks, e)
	return nil
}
func (f *fake) SaveFollowCost(_ context.Context, _ int64, c FollowCost) (int64, error) {
	if i := slices.IndexFunc(f.state.Data.FollowCosts, func(x FollowCost) bool { return x.ID == c.ID }); i >= 0 {
		f.state.Data.FollowCosts[i] = c
		return c.ID, nil
	}
	c.ID = f.id()
	f.state.Data.FollowCosts = append(f.state.Data.FollowCosts, c)
	return c.ID, nil
}
func (f *fake) SetPrerequisites(_ context.Context, goalID int64, costs []int64) error {
	f.state.Data.Prerequisites = slices.DeleteFunc(f.state.Data.Prerequisites, func(p Prerequisite) bool { return p.GoalID == goalID })
	for _, id := range costs {
		f.state.Data.Prerequisites = append(f.state.Data.Prerequisites, Prerequisite{GoalID: goalID, PlannedCostID: id})
	}
	return nil
}
func (f *fake) SavePayroll(_ context.Context, p Payroll) error {
	source := f.state.Sources[slices.IndexFunc(f.state.Sources, func(s cash.IncomeSource) bool { return s.ID == p.IncomeSourceID })]
	row := SourcePayroll{Payroll: p, Source: PaySource{Name: source.Name, Frequency: source.Frequency, AnchorOn: source.AnchorOn, SecondDay: source.SecondDay, EndsOn: source.EndsOn}}
	if i := slices.IndexFunc(f.state.Data.Payrolls, func(x SourcePayroll) bool { return x.IncomeSourceID == p.IncomeSourceID }); i >= 0 {
		f.state.Data.Payrolls[i] = row
		return nil
	}
	f.state.Data.Payrolls = append(f.state.Data.Payrolls, row)
	return nil
}
func (f *fake) SaveFacts(_ context.Context, _ int64, facts Facts) error {
	for i := range facts.Refunds {
		if facts.Refunds[i].ID == 0 {
			facts.Refunds[i].ID = f.id()
		}
	}
	f.state.Data.Facts = facts
	return nil
}
func (f *fake) SaveScenario(_ context.Context, _ int64, s Scenario) (int64, error) {
	if i := slices.IndexFunc(f.state.Data.Scenarios, func(x Scenario) bool { return x.ID == s.ID }); i >= 0 {
		f.state.Data.Scenarios[i] = s
		return s.ID, nil
	}
	s.ID = f.id()
	f.state.Data.Scenarios = append(f.state.Data.Scenarios, s)
	return s.ID, nil
}
func (f *fake) HasBaseline(_ context.Context, _ int64, origin Origin, since cash.Date) (bool, error) {
	return slices.ContainsFunc(f.state.Baselines, func(b Baseline) bool { return b.Origin == origin && b.TakenOn >= since }), nil
}
func (f *fake) Users(context.Context) ([]User, error) { return []User{testUser}, nil }
func (f *fake) SaveBaseline(_ context.Context, _ int64, b Baseline) (int64, error) {
	b.ID = f.id()
	f.state.Baselines = append([]Baseline{b}, f.state.Baselines...)
	if f.failBaseline {
		return 0, apperrors.Internal(context.Canceled)
	}
	return b.ID, nil
}
func (f *fake) ListBaselines(context.Context, int64) ([]Baseline, error) {
	out := clone(f.state).Baselines
	// Inputs is never sent out, so copying drops it; the database keeps it.
	for i := range out {
		out[i].Inputs = f.state.Baselines[i].Inputs.Clone()
	}
	return out, nil
}
func (f *fake) DeleteGoal(context.Context, int64, int64) error { return nil }
func (f *fake) LockGoal(context.Context, int64, int64) error   { return nil }
func (f *fake) DeleteFollowCost(_ context.Context, _, id int64) error {
	f.state.Data.FollowCosts = slices.DeleteFunc(f.state.Data.FollowCosts, func(c FollowCost) bool { return c.ID == id })
	return nil
}
func (f *fake) DeleteScenario(context.Context, int64, int64) error { return nil }
func (f *fake) CategoryCodes(context.Context) (map[int64]string, error) {
	return map[int64]string{7: "home"}, nil
}
func (f *fake) TaxTables(context.Context) (map[int]forecast.TaxTable, error) {
	return f.tables, nil
}
func (f *fake) Transactions(_ context.Context, _ int64, _ []int64, since, before time.Time) ([]cash.Transaction, error) {
	var out []cash.Transaction
	for _, t := range f.spent {
		if !t.At.Before(since) && t.At.Before(before) {
			out = append(out, t)
		}
	}
	return out, nil
}

func (c fakeCash) Atomically(_ context.Context, fn func(cash.Repository) error) error { return fn(c) }

func (c fakeCash) Load(_ context.Context, userID int64, _ []int64, now time.Time) (cash.Snapshot, error) {
	s := clone(c.f.state)
	out := cash.Snapshot{UserID: userID, Sources: s.Sources, Costs: s.Costs, Settings: s.Settings, Budgets: s.Budgets}
	if c.f.budgetsByMonth != nil {
		out.Budgets = slices.Clone(c.f.budgetsByMonth[string(cash.DateOf(now))[:7]])
	}
	if len(s.Checkpoint) > 0 {
		out.CompleteThrough = s.Checkpoint[0].CompleteThrough
	}
	for _, a := range s.Accounts {
		state := cash.AccountState{Account: a}
		for _, r := range s.Readings {
			if r.AccountID == a.ID && !r.AsOf.After(now) {
				state.Readings = append(state.Readings, r)
			}
		}
		out.Accounts = append(out.Accounts, state)
	}
	return out, nil
}
func (c fakeCash) ListAccounts(context.Context, int64) ([]cash.Account, error) {
	return clone(c.f.state).Accounts, nil
}
func (c fakeCash) InsertAccount(_ context.Context, _ int64, a cash.Account) (cash.Account, error) {
	a.ID = c.f.id()
	c.f.state.Accounts = append(c.f.state.Accounts, a)
	return a, nil
}
func (c fakeCash) Lock(context.Context, int64, cash.Rows) error { return nil }
func (c fakeCash) InsertReading(_ context.Context, _ int64, r cash.Reading) error {
	r.ID = c.f.id()
	c.f.state.Readings = append(c.f.state.Readings, r)
	return nil
}
func (c fakeCash) ListReadings(context.Context, int64) ([]cash.Reading, error) {
	return clone(c.f.state).Readings, nil
}
func (c fakeCash) SyncBudgets(context.Context, int64, cash.BudgetSync) ([]cash.LineChange, error) {
	return nil, nil
}
func (c fakeCash) InsertCheckpoint(_ context.Context, _ int64, through cash.Date) error {
	c.f.state.Checkpoint = []cash.Checkpoint{{CompleteThrough: through}}
	return nil
}
func (c fakeCash) ListCheckpoints(context.Context, int64) ([]cash.Checkpoint, error) {
	return c.f.state.Checkpoint, nil
}
func (c fakeCash) ListIncomeSources(context.Context, int64) ([]cash.IncomeSource, error) {
	return clone(c.f.state).Sources, nil
}
func (c fakeCash) InsertIncomeSource(_ context.Context, _ int64, s cash.IncomeSource) (cash.IncomeSource, error) {
	s.ID = c.f.id()
	c.f.state.Sources = append(c.f.state.Sources, s)
	return s, nil
}
func (c fakeCash) UpdateIncomeSource(_ context.Context, _ int64, s cash.IncomeSource) error {
	i := slices.IndexFunc(c.f.state.Sources, func(x cash.IncomeSource) bool { return x.ID == s.ID })
	c.f.state.Sources[i] = s
	return nil
}
func (c fakeCash) ListPlannedCosts(context.Context, int64) ([]cash.PlannedCost, error) {
	return clone(c.f.state).Costs, nil
}
func (c fakeCash) InsertPlannedCost(_ context.Context, _ int64, p cash.PlannedCost) (cash.PlannedCost, error) {
	p.ID = c.f.id()
	c.f.state.Costs = append(c.f.state.Costs, p)
	return p, nil
}
func (c fakeCash) UpdatePlannedCost(_ context.Context, _ int64, p cash.PlannedCost) error {
	i := slices.IndexFunc(c.f.state.Costs, func(x cash.PlannedCost) bool { return x.ID == p.ID })
	c.f.state.Costs[i] = p
	return nil
}
func (c fakeCash) ResolveCategory(_ context.Context, id *int64, code string) (int64, error) {
	if id != nil {
		return *id, nil
	}
	if code != "home" {
		return 0, apperrors.Validation("unknown category")
	}
	return 7, nil
}
func (c fakeCash) IsHouseholdMember(context.Context, int64, int64) (bool, error) { return true, nil }
func (c fakeCash) GetSettings(context.Context, int64) (cash.Settings, error) {
	return c.f.state.Settings, nil
}
func (c fakeCash) SaveSettings(_ context.Context, _ int64, s cash.Settings) error {
	c.f.state.Settings = s
	return nil
}

// ---- shared set-up ----

var testUser = User{ID: 1, HouseholdIDs: []int64{9}}

type rig struct {
	t    *testing.T
	fake *fake
	now  time.Time
	*Service
}

func (r *rig) apply(doc Document) []string {
	r.t.Helper()
	done, err := r.ApplyPlan(context.Background(), testUser, doc, false)
	if err != nil {
		r.t.Fatal(err)
	}
	return done
}

func (r *rig) forecast(req Request) Forecast {
	r.t.Helper()
	out, err := r.Forecast(context.Background(), testUser, req)
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

func (r *rig) built() built {
	r.t.Helper()
	f, err := load(context.Background(), r.fake, testUser, r.now)
	if err != nil {
		r.t.Fatal(err)
	}
	b, err := build(f, forecast.Month{}, 0, StoredCorrections, false)
	if err != nil {
		r.t.Fatal(err)
	}
	return b
}

func mentions(notes []string, parts ...string) bool {
	return slices.ContainsFunc(notes, func(n string) bool {
		return !slices.ContainsFunc(parts, func(p string) bool { return !strings.Contains(n, p) })
	})
}

func pointer[T any](v T) *T { return &v }

func month(year int, m time.Month) forecast.Month { return forecast.Month{Year: year, Month: m} }

// sample is a small invented plan, applied on 10 December 2026.
func sample() Document {
	return Document{
		CushionCents: pointer(int64(100_000)), CompleteThrough: "2026-12-10",
		Accounts: []AccountSpec{
			{Name: "Chequing", Kind: cash.Chequing, BalanceCents: pointer(int64(900_000))},
			{Name: "Pot", Kind: cash.Savings, BalanceCents: pointer(int64(500_000))},
		},
		IncomeSources: []SourceSpec{{
			Name: "Job", Frequency: cash.Biweekly, AnchorOn: "2026-12-04", AmountCents: 250_000,
			Payroll: &Payroll{Salary: []SalaryRate{{EffectiveOn: "2026-01-01", Annual: 9_000_000}}},
		}},
		PlannedCosts: []CostSpec{
			{Name: "Dentist", AmountCents: 30_000, FirstDueOn: "2026-12-22"},
			{Name: "Exam", AmountCents: 40_000, FirstDueOn: "2027-03-01"},
		},
		Goals: []GoalSpec{
			{Name: "Bike", Kind: Buy, Spend: WhenFunded, Parts: []Part{{Name: "price", Amount: 2_000_000}}, MonthlyCost: pointer(forecast.Cents(20_000)),
				Account: pointer("Pot"), Before: &[]string{"Exam"}, FollowCosts: []FollowSpec{{Name: "Servicing", Amount: 50_000, MonthsAfter: 2}}},
			{Name: "Course", Kind: Buy, Spend: InMonth, SpendOn: month(2028, 6), Parts: []Part{{Amount: 777_700}}, Private: pointer(true)},
		},
		Facts: &FactsSpec{
			Assumptions: []Assumption{{Name: FlexibleMonthly, Value: 300, Sureness: Sureness{Confidence: Rough, Note: "a guess"}}},
			Rises:       &[]RiseSpec{{CategoryCode: "home", AnniversaryMonth: 3, FirstYear: 2027, Rates: []RiseRate{{FromYear: 2027, Percent: 3}}}},
			Refunds:     &[]Refund{{Name: "Spring", Month: 4, Amount: 100_000}},
		},
		Scenarios: []ScenarioSpec{
			{Name: "Bigger bike", Changes: []forecast.Change{{Op: forecast.OpGoalAddTarget, Key: "bike", Amount: pointer(forecast.Cents(100_000))}}},
		},
	}
}

func newRig(t *testing.T) *rig {
	f := newFake()
	f.state.Budgets = []cash.Budget{{HouseholdID: pointer(int64(9)), Name: "Home", Lines: []cash.BudgetLine{{ID: 1, Name: "Rent", AllocationCents: 170_000, CategoryIDs: []int64{7}}}}}
	r := &rig{t: t, fake: f, now: time.Date(2026, 12, 10, 17, 0, 0, 0, time.UTC)}
	r.Service = NewService(f, func() time.Time { return r.now })
	r.apply(sample())
	return r
}
