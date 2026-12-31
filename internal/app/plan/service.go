package plan

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
)

// budgetLookback is how far back a missing budget is looked for.
const budgetLookback = 3

type Service struct {
	repo Repository
	now  func() time.Time
}

func NewService(repo Repository, now func() time.Time) *Service {
	return &Service{repo: repo, now: now}
}

// User is who is asking, and the households they belong to.
type User struct {
	ID           int64
	HouseholdIDs []int64
}

func load(ctx context.Context, repo Repository, user User, now time.Time) (facts, error) {
	f := facts{userID: user.ID, now: now}
	if user.ID <= 0 {
		return f, apperrors.Validation("user is required")
	}
	var err error
	if f.data, err = repo.Load(ctx, user.ID, user.HouseholdIDs); err != nil {
		return f, err
	}
	if f.snapshot, err = repo.Cash().Load(ctx, user.ID, user.HouseholdIDs, now); err != nil {
		return f, err
	}
	for back := 1; back <= budgetLookback && slices.ContainsFunc(f.snapshot.Budgets, missing); back++ {
		// From the first of the month: March 31 less a month would be March 3.
		day := cash.Noon(cash.DateOf(now).MonthStart()).AddDate(0, -back, 0)
		earlier, err := repo.Cash().Load(ctx, user.ID, user.HouseholdIDs, day)
		if err != nil {
			return f, err
		}
		for i, b := range f.snapshot.Budgets {
			j := slices.IndexFunc(earlier.Budgets, func(e cash.Budget) bool { return !e.Missing && sameID(e.HouseholdID, b.HouseholdID) })
			if b.Missing && j >= 0 {
				f.snapshot.Budgets[i] = earlier.Budgets[j]
			}
		}
	}
	cash.Settle(&f.snapshot, now)
	f.tables, err = repo.TaxTables(ctx)
	return f, err
}

func missing(b cash.Budget) bool { return b.Missing }

// Request says which forecast is wanted.
type Request struct {
	// Scenario names a saved one; Changes apply after it.
	Scenario    string
	Changes     []forecast.Change
	Start       forecast.Month // zero is this month
	Months      int            // zero is 36
	Corrections Corrections
	// SkipAhead starts the projection at Start from today's balance, ignoring
	// the months between, as the original page does. Without it a later Start
	// runs from today and reports from there.
	SkipAhead bool
	// HidePrivate leaves out the names and amounts of private goals.
	HidePrivate bool
}

// longMonths is how far the figures about life after the purchases look, however
// many months were asked for.
const longMonths = 600

// session is one loaded plan that several variants are run against.
type session struct {
	facts facts
	base  built
	cat   catalog
	req   Request
	// long is the same plan built for longMonths.
	long func() (built, error)
}

func (s *Service) open(ctx context.Context, user User, req Request) (session, error) {
	switch req.Corrections {
	case StoredCorrections, AllCorrections, NoCorrections:
	default:
		return session{}, apperrors.Validation("corrections is all, none or left out")
	}
	f, err := load(ctx, s.repo, user, s.now())
	if err != nil {
		return session{}, apperrors.Normalize(err)
	}
	base, err := build(f, req.Start, req.Months, req.Corrections, req.SkipAhead)
	if err != nil {
		return session{}, err
	}
	long := sync.OnceValues(func() (built, error) {
		return build(f, req.Start, longMonths, req.Corrections, req.SkipAhead)
	})
	return session{facts: f, base: base, cat: catalog{data: f.data, costs: f.snapshot.Costs, input: base.input}, req: req, long: long}, nil
}

func findScenario(items []Scenario, name string) (Scenario, error) {
	for _, item := range items {
		if strings.EqualFold(item.Name, strings.TrimSpace(name)) {
			return item, nil
		}
	}
	return Scenario{}, apperrors.NotFound(CodeNotFound, "scenario was not found", nil)
}

// check says why stored changes cannot be applied; empty if they can.
func (c catalog) check(s Scenario) (changes []forecast.Change, notes []string, broken string) {
	if s.Broken != "" {
		return nil, nil, s.Broken
	}
	changes, notes, broken = c.prepare(s.Changes)
	if broken != "" {
		return nil, nil, broken
	}
	if _, err := forecast.Apply(c.input, changes); err != nil {
		return nil, nil, apperrors.MessageOf(err)
	}
	return changes, notes, ""
}

// changes are those of a saved scenario followed by the extra ones.
func (s session) changes(scenario string, extra []forecast.Change) (out []forecast.Change, notes []string, err error) {
	if scenario != "" {
		saved, err := findScenario(s.facts.data.Scenarios, scenario)
		if err != nil {
			return nil, nil, err
		}
		changes, dropped, reason := s.cat.check(saved)
		if reason != "" {
			return nil, nil, apperrors.Validation("scenario " + saved.Name + " no longer fits the plan: " + reason)
		}
		out, notes = changes, dropped
	}
	resolved, err := s.cat.resolve(extra)
	if err != nil {
		return nil, nil, err
	}
	resolved, dropped, reason := s.cat.prepare(resolved)
	if reason != "" {
		return nil, nil, apperrors.Validation(reason)
	}
	return append(out, resolved...), append(notes, dropped...), nil
}

// run is one variant, compared with the unchanged plan when there are changes.
func (s session) run(name string, changes []forecast.Change, notes []string) (Forecast, error) {
	out := Forecast{Name: name, Labels: labels(s.cat, s.req.HidePrivate), Status: s.base.status, Reasons: s.base.reasons, Cautions: s.base.cautions}
	out.Assumptions = bases(s.facts, s.base.input, s.req.HidePrivate)
	out.Notes = named(append(slices.Clone(s.base.notes), notes...), out.Labels)
	// A salary the user types into a change is theirs to see.
	hideGross := s.base.othersIncome && !slices.ContainsFunc(changes, func(c forecast.Change) bool { return c.Op == forecast.OpSecondIncome })
	if len(changes) == 0 {
		result, err := forecast.Run(s.base.input)
		if err != nil {
			return out, err
		}
		out.Result = result
	} else {
		comparison, err := forecast.Compare(s.base.input, []forecast.Scenario{{Name: name, Changes: changes}})
		if err != nil {
			return out, err
		}
		variant := comparison.Variants[0]
		out.Result, out.Delta = variant.Result, &variant.Delta
		if s.req.HidePrivate {
			redactDelta(out.Delta, out.Labels)
		}
	}
	redact(&out.Result, out.Labels, s.req.HidePrivate, hideGross)
	in := s.base.input
	if len(changes) > 0 {
		var err error
		if in, err = forecast.Apply(in, changes); err != nil {
			return out, err
		}
	}
	out.Levers = levers(in, out.Labels, s.req.HidePrivate)
	if s.req.HidePrivate {
		private := func(key string) bool { return out.Labels[key].Private }
		spending, free := privateCosts(in, private)
		if spending {
			out.withholdSpending()
		}
		if free {
			out.FreeWithheld, out.Result.Summary.FreeCash = true, 0
		}
		// The difference holds the plan's figure as much as the variant's.
		if _, inPlan := privateCosts(s.base.input, private); out.Delta != nil && (free || inPlan) {
			out.FreeWithheld, out.Delta.FreeCash = true, 0
		}
	}
	if err := s.afterPurchases(&out.Result.Summary, in, changes); err != nil {
		return out, err
	}
	// Beside free cash, this figure would give away a private running cost.
	if s.req.HidePrivate && s.privateRunningCost(changes) {
		out.Result.Summary.FreeAfterPurchases, out.Result.Summary.TightestAfterPurchases = nil, nil
		out.Notes = append(out.Notes, privateRunningNote)
	}
	return out, nil
}

// afterPurchases takes the figures about life after the purchases from a long
// run, so that they do not depend on how many months are shown.
func (s session) afterPurchases(into *forecast.Summary, in forecast.Input, changes []forecast.Change) error {
	into.FreeAfterPurchases, into.TightestAfterPurchases = nil, nil
	if !slices.ContainsFunc(in.Goals, func(g forecast.Goal) bool { return g.MonthlyCost > 0 }) {
		return nil
	}
	long, err := s.long()
	if err != nil {
		return err
	}
	if len(changes) > 0 {
		if long.input, err = forecast.Apply(long.input, changes); err != nil {
			return err
		}
	}
	result, err := forecast.Run(long.input)
	if err != nil {
		return err
	}
	into.FreeAfterPurchases, into.TightestAfterPurchases = result.Summary.FreeAfterPurchases, result.Summary.TightestAfterPurchases
	return nil
}

const privateRunningNote = "Free per month after purchases is left out: a private goal has a running cost"

func (s session) privateRunningCost(changes []forecast.Change) bool {
	return slices.ContainsFunc(s.facts.data.Goals, func(g Goal) bool {
		if !g.Private || g.Status == Done {
			return false
		}
		return g.MonthlyCost > 0 || slices.ContainsFunc(changes, func(c forecast.Change) bool {
			return c.Key == goalKey(g.ID) && (c.Op == forecast.OpGoalRunningCost || c.Op == forecast.OpGoalAddRunningCost)
		})
	})
}

// Forecast projects the plan, optionally changed.
func (s *Service) Forecast(ctx context.Context, user User, req Request) (Forecast, error) {
	session, err := s.open(ctx, user, req)
	if err != nil {
		return Forecast{}, err
	}
	changes, notes, err := session.changes(req.Scenario, req.Changes)
	if err != nil {
		return Forecast{}, err
	}
	return session.run(req.Scenario, changes, notes)
}

// Comparison is the plan and saved scenarios side by side. A broken scenario is
// listed with its reason.
type Comparison struct {
	Baseline Forecast   `json:"baseline"`
	Variants []Forecast `json:"variants"`
	Broken   []Scenario `json:"broken,omitempty"`
}

func (s *Service) Compare(ctx context.Context, user User, req Request, scenarios []string) (Comparison, error) {
	session, err := s.open(ctx, user, req)
	if err != nil {
		return Comparison{}, err
	}
	var out Comparison
	if out.Baseline, err = session.run("", nil, nil); err != nil {
		return out, err
	}
	for _, name := range scenarios {
		saved, err := findScenario(session.facts.data.Scenarios, name)
		if err != nil {
			return out, err
		}
		changes, notes, reason := session.cat.check(saved)
		if reason != "" {
			saved.Broken = reason
			out.Broken = append(out.Broken, saved)
			continue
		}
		variant, err := session.run(saved.Name, changes, notes)
		if err != nil {
			return out, err
		}
		if variant.Delta == nil {
			variant.Delta = &forecast.Delta{}
		}
		out.Variants = append(out.Variants, variant)
	}
	return out, nil
}

// Effect is what one set of changes does.
type Effect struct {
	Name  string         `json:"name"`
	Delta forecast.Delta `json:"delta"`
	Notes []string       `json:"notes,omitempty"`
}

// Sensitivity measures each set of changes on its own, against the plan or the
// request's scenario. With none given it uses a list drawn from the plan.
func (s *Service) Sensitivity(ctx context.Context, user User, req Request, cases []forecast.Scenario) ([]Effect, error) {
	session, err := s.open(ctx, user, req)
	if err != nil {
		return nil, err
	}
	under, underNotes, err := session.changes(req.Scenario, req.Changes)
	if err != nil {
		return nil, err
	}
	names := labels(session.cat, req.HidePrivate)
	if len(under) > 0 {
		if session.base.input, err = forecast.Apply(session.base.input, under); err != nil {
			return nil, err
		}
		session.cat.input = session.base.input
	}
	if len(cases) == 0 {
		cases = defaultCases(session.base.input, names)
	}
	var out []Effect
	for _, item := range cases {
		changes, notes, err := session.changes("", item.Changes)
		if err != nil {
			return nil, err
		}
		comparison, err := forecast.Compare(session.base.input, []forecast.Scenario{{Name: item.Name, Changes: changes}})
		if err != nil {
			return nil, err
		}
		delta := comparison.Variants[0].Delta
		if req.HidePrivate {
			redactDelta(&delta, names)
			changed, err := forecast.Apply(session.base.input, changes)
			if err != nil {
				return nil, err
			}
			private := func(key string) bool { return names[key].Private }
			_, before := privateCosts(session.base.input, private)
			if _, after := privateCosts(changed, private); before || after {
				delta.FreeCash = 0
			}
		}
		out = append(out, Effect{Name: item.Name, Delta: delta, Notes: named(append(slices.Clone(underNotes), notes...), names)})
	}
	return out, nil
}

func defaultCases(in forecast.Input, names map[string]Label) []forecast.Scenario {
	var out []forecast.Scenario
	add := func(name string, change forecast.Change) {
		out = append(out, forecast.Scenario{Name: name, Changes: []forecast.Change{change}})
	}
	cents := func(v forecast.Cents) *forecast.Cents { return &v }
	percent := func(v float64) *float64 { return &v }
	for i, g := range in.Goals {
		name := names[g.Key].Name
		add(name+" costs 10% more", forecast.Change{Op: forecast.OpGoalAddTarget, Key: g.Key, Amount: cents(g.Target / 10)})
		if g.MonthlyCost > 0 {
			add(name+" costs $100 more a month to run", forecast.Change{Op: forecast.OpGoalAddRunningCost, Key: g.Key, Amount: cents(10_000)})
		}
		if i > 0 {
			above := in.Goals[i-1].Key
			add(name+" before "+names[above].Name, forecast.Change{Op: forecast.OpSwapGoals, Order: []string{above, g.Key}})
		}
	}
	if in.Salary != nil {
		next := forecast.Month{Year: in.Start.Year + 1, Month: 1}
		add("A 3% raise next January", forecast.Change{Op: forecast.OpRaise, Percent: percent(3), From: next})
	}
	add("$200 more flexible spending a month", forecast.Change{Op: forecast.OpCostAdd, Key: FlexibleKey, Amount: cents(20_000)})
	biggest := -1
	for i, c := range in.Costs {
		if c.Rise != nil && c.Key != FlexibleKey && (biggest < 0 || c.Monthly > in.Costs[biggest].Monthly) {
			biggest = i
		}
	}
	if biggest >= 0 {
		key := in.Costs[biggest].Key
		add(names[key].Name+" rises 4% a year", forecast.Change{Op: forecast.OpCostRise, Key: key, Percent: percent(4)})
	}
	add("10% more saved off the top", forecast.Change{Op: forecast.OpOffTheTop, Percent: percent(min(100, in.Rules.OffTheTopPercent+10))})
	return out
}

// ---- goals ----

// Goals lists every goal with the money held for it.
func (s *Service) Goals(ctx context.Context, user User, hidePrivate bool) ([]Progress, []string, error) {
	f, err := load(ctx, s.repo, user, s.now())
	if err != nil {
		return nil, nil, apperrors.Normalize(err)
	}
	held := progress(f)
	out := []Progress{}
	for _, g := range f.data.Goals {
		p := held[g.ID]
		if hidePrivate && g.Private {
			p = Progress{Goal: Goal{ID: g.ID, Kind: g.Kind, Name: privateName, Private: true, Status: g.Status, Priority: g.Priority}, Source: p.Source}
		}
		out = append(out, p)
	}
	return out, overEarmarked(f, held), nil
}

// SaveGoal adds a goal, or changes the fields given on the one of that name.
func (s *Service) SaveGoal(ctx context.Context, user User, goal GoalSpec) ([]string, error) {
	return s.ApplyPlan(ctx, user, Document{Goals: []GoalSpec{goal}}, false)
}

// edit runs fn on one goal of the user's, by name.
func (s *Service) edit(ctx context.Context, user User, name string, fn func(context.Context, Repository, facts, Goal) error) error {
	return apperrors.Normalize(s.repo.Atomically(ctx, func(repo Repository, _ cash.Repository) error {
		f, err := load(ctx, repo, user, s.now())
		if err != nil {
			return err
		}
		id, ok := catalog{data: f.data}.goalID(name)
		goal, found := findGoal(f.data.Goals, id)
		if !ok || !found {
			return apperrors.NotFound(CodeNotFound, "goal was not found", nil)
		}
		return fn(ctx, repo, f, goal)
	}))
}

// Earmark moves part of a shared account to a goal; negative takes it back.
func (s *Service) Earmark(ctx context.Context, user User, goal string, amount forecast.Cents, on cash.Date, note string) error {
	if on == "" {
		on = cash.DateOf(s.now())
	}
	if amount == 0 || !on.Valid() {
		return apperrors.Validation("an amount and a date are required")
	}
	return s.edit(ctx, user, goal, func(ctx context.Context, repo Repository, f facts, g Goal) error {
		if g.AccountID == nil {
			return apperrors.Validation("say which account the goal is saved in first")
		}
		if err := repo.LockGoal(ctx, user.ID, g.ID); err != nil {
			return err
		}
		// Read again: another withdrawal may have finished while this one waited.
		data, err := repo.Load(ctx, user.ID, user.HouseholdIDs)
		if err != nil {
			return err
		}
		if overdrawn(append(data.Earmarks, Earmark{GoalID: g.ID, Amount: amount, On: on}), g.ID) {
			return apperrors.Validation("a goal cannot hold less than nothing, on that date or any after it")
		}
		return repo.InsertEarmark(ctx, Earmark{GoalID: g.ID, Amount: amount, On: on, Note: note})
	})
}

// SetStatus pauses, resumes or finishes a goal.
func (s *Service) SetStatus(ctx context.Context, user User, goal string, status GoalStatus) error {
	if status != Active && status != Paused && status != Done {
		return apperrors.Validation("status is active, paused or done")
	}
	return s.edit(ctx, user, goal, func(ctx context.Context, repo Repository, f facts, g Goal) error {
		before := g
		if g.Status != status {
			if err := keepBefore(ctx, repo, f); err != nil {
				return err
			}
		}
		g.Status = status
		if _, err := repo.SaveGoal(ctx, user.ID, g); err != nil {
			return err
		}
		if joins(before, g) {
			_, _, err := keepHeld(ctx, repo, f, g)
			return err
		}
		return nil
	})
}

// DeleteGoal removes a goal that has no history. Finish one that has.
func (s *Service) DeleteGoal(ctx context.Context, user User, goal string) error {
	return s.edit(ctx, user, goal, func(ctx context.Context, repo Repository, f facts, g Goal) error {
		if err := keepBefore(ctx, repo, f); err != nil {
			return err
		}
		return repo.DeleteGoal(ctx, user.ID, g.ID)
	})
}

// Reorder gives the named goals the first places, in order.
func (s *Service) Reorder(ctx context.Context, user User, names []string) error {
	return apperrors.Normalize(s.repo.Atomically(ctx, func(repo Repository, _ cash.Repository) error {
		f, err := load(ctx, repo, user, s.now())
		if err != nil {
			return err
		}
		var first []int64
		for _, name := range names {
			id, ok := catalog{data: f.data}.goalID(name)
			if _, found := findGoal(f.data.Goals, id); !ok || !found || slices.Contains(first, id) {
				return apperrors.Validation("name each goal once: " + name)
			}
			first = append(first, id)
		}
		goals := activeGoals(f.data.Goals)
		place := func(g Goal) int {
			if i := slices.Index(first, g.ID); i >= 0 {
				return i
			}
			return len(first)
		}
		was := slices.Clone(goals)
		slices.SortStableFunc(goals, func(a, b Goal) int { return place(a) - place(b) })
		if !slices.EqualFunc(was, goals, func(a, b Goal) bool { return a.ID == b.ID }) {
			if err := keepBefore(ctx, repo, f); err != nil {
				return err
			}
		}
		for i, g := range goals {
			g.Priority = i + 1
			if _, err := repo.SaveGoal(ctx, user.ID, g); err != nil {
				return err
			}
		}
		return nil
	}))
}

// ---- facts and scenarios ----

// Facts returns the stored assumptions and the user's own payrolls. Another
// user's payroll is never returned, shared or not.
func (s *Service) Facts(ctx context.Context, user User) (Facts, []SourcePayroll, error) {
	data, err := s.repo.Load(ctx, user.ID, nil)
	if err != nil {
		return Facts{}, nil, apperrors.Normalize(err)
	}
	mine := slices.DeleteFunc(data.Payrolls, func(p SourcePayroll) bool { return p.UserID != user.ID })
	return data.Facts, mine, nil
}

// SetFacts sets the groups given and leaves the rest.
func (s *Service) SetFacts(ctx context.Context, user User, facts FactsSpec) ([]string, error) {
	return s.ApplyPlan(ctx, user, Document{Facts: &facts}, false)
}

// SetPayroll replaces the payroll of one of the user's income sources. Setting
// SharedHouseholdID is the owner's choice to let others count the income: they
// are not shown the salary, but may be able to work it out from the totals.
func (s *Service) SetPayroll(ctx context.Context, user User, source string, payroll Payroll) ([]string, error) {
	return s.ApplyPlan(ctx, user, Document{IncomeSources: []SourceSpec{{Name: source, Payroll: &payroll}}}, false)
}

// SaveScenario adds a scenario or replaces the one of that name.
func (s *Service) SaveScenario(ctx context.Context, user User, scenario ScenarioSpec) ([]string, error) {
	return s.ApplyPlan(ctx, user, Document{Scenarios: []ScenarioSpec{scenario}}, false)
}

// SetCorrections switches every correction on or off.
func (s *Service) SetCorrections(ctx context.Context, user User, on bool) error {
	off := []string{}
	if !on {
		off = correctionNames
	}
	_, err := s.SetFacts(ctx, user, FactsSpec{CorrectionsOff: &off})
	return err
}

// Scenarios lists the saved ones, each marked if the plan no longer fits it.
func (s *Service) Scenarios(ctx context.Context, user User) ([]Scenario, error) {
	session, err := s.open(ctx, user, Request{})
	if err != nil {
		return nil, err
	}
	out := []Scenario{}
	for _, item := range session.facts.data.Scenarios {
		_, _, item.Broken = session.cat.check(item)
		out = append(out, item)
	}
	return out, nil
}

func (s *Service) scenario(ctx context.Context, user User, name string, fn func(context.Context, Repository, facts, Scenario) error) error {
	return apperrors.Normalize(s.repo.Atomically(ctx, func(repo Repository, _ cash.Repository) error {
		f, err := load(ctx, repo, user, s.now())
		if err != nil {
			return err
		}
		item, err := findScenario(f.data.Scenarios, name)
		if err != nil {
			return err
		}
		return fn(ctx, repo, f, item)
	}))
}

func (s *Service) RenameScenario(ctx context.Context, user User, name, to string) error {
	if to = strings.TrimSpace(to); to == "" {
		return apperrors.Validation("a name is required")
	}
	return s.scenario(ctx, user, name, func(ctx context.Context, repo Repository, _ facts, item Scenario) error {
		item.Name = to
		_, err := repo.SaveScenario(ctx, user.ID, item)
		return err
	})
}

func (s *Service) DeleteScenario(ctx context.Context, user User, name string) error {
	return s.scenario(ctx, user, name, func(ctx context.Context, repo Repository, _ facts, item Scenario) error {
		return repo.DeleteScenario(ctx, user.ID, item.ID)
	})
}
