package plan

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
)

// roughUntil is the day of the month by which the monthly baseline is taken even
// if the cash position still needs an update.
const roughUntil = 7

func outcomes(f facts, result forecast.Result) []Outcome {
	out := []Outcome{}
	for _, g := range result.Goals {
		id, _ := idIn(g.Key, goalPrefix)
		goal, ok := findGoal(f.data.Goals, id)
		if !ok {
			continue
		}
		out = append(out, Outcome{
			GoalID: id, Name: goal.Name, Private: goal.Private, Target: g.Target,
			FundedMonth: g.FundedMonth, SpentMonth: g.SpentMonth, Shortfall: g.Shortfall,
		})
	}
	return out
}

func (o Outcome) redacted() Outcome {
	return Outcome{GoalID: o.GoalID, Name: privateName, Private: true, FundedMonth: o.FundedMonth, SpentMonth: o.SpentMonth}
}

// keepBefore saves the plan as it was before a change, once a day. A plan with
// no goals, or one that cannot be forecast, leaves nothing worth keeping.
func keepBefore(ctx context.Context, repo Repository, f facts) error {
	_, err := keep(ctx, repo, f, BeforeChange, cash.DateOf(f.now), false)
	return err
}

func keep(ctx context.Context, repo Repository, f facts, origin Origin, since cash.Date, skipRough bool) (bool, error) {
	if len(activeGoals(f.data.Goals)) == 0 {
		return false, nil
	}
	if has, err := repo.HasBaseline(ctx, f.userID, origin, since); err != nil || has {
		return false, err
	}
	b, err := build(f, forecast.Month{}, 0, StoredCorrections, false)
	if err != nil {
		return false, nil //nolint:nilerr // the change may be what repairs the plan
	}
	saved, err := baseline(f, b)
	if err != nil || (saved.Rough && skipRough) {
		return false, nil //nolint:nilerr // as above
	}
	saved.Origin = origin
	id, err := repo.SaveBaseline(ctx, f.userID, saved)
	return id != 0, err
}

// SaveMonthly saves this month's baseline of everyone who has none yet, and says
// how many it saved. One that would be rough waits a week for better balances.
func (s *Service) SaveMonthly(ctx context.Context) (int, error) {
	users, err := s.repo.Users(ctx)
	if err != nil {
		return 0, apperrors.Normalize(err)
	}
	saved := 0
	for _, user := range users {
		err := s.repo.Atomically(ctx, func(repo Repository, _ cash.Repository) error {
			today := cash.DateOf(s.now())
			if has, err := repo.HasBaseline(ctx, user.ID, EachMonth, today.MonthStart()); err != nil || has {
				return err
			}
			f, err := load(ctx, repo, user, s.now())
			if err != nil {
				return err
			}
			done, err := keep(ctx, repo, f, EachMonth, today.MonthStart(), today.Time().Day() < roughUntil)
			if done {
				saved++
			}
			return err
		})
		if err != nil {
			return saved, apperrors.Normalize(err)
		}
	}
	return saved, nil
}

// PlanChange is one thing that differs between a baseline and the plan today.
type PlanChange struct {
	What string `json:"what"`
	Then string `json:"then,omitempty"`
	Now  string `json:"now,omitempty"`
}

// GoalDrift is one goal then and now. Either is nil when the goal was not in
// that forecast.
type GoalDrift struct {
	GoalID  int64    `json:"goalId"`
	Name    string   `json:"name"`
	Private bool     `json:"private,omitempty"`
	Then    *Outcome `json:"then"`
	Now     *Outcome `json:"now"`
	// MonthsLater is how much later it is funded now; negative is sooner, and nil
	// means one of the two has no month.
	MonthsLater *int `json:"monthsLater"`
}

// Drift is a baseline beside today's forecast.
type Drift struct {
	Baseline Baseline     `json:"baseline"`
	Goals    []GoalDrift  `json:"goals"`
	Changes  []PlanChange `json:"changes"`
	// Status is of today's cash position, and Reasons why it needs an update.
	Status  cash.Status `json:"status"`
	Reasons []string    `json:"reasons,omitempty"`
}

// SinceBaseline compares a baseline (the latest when id is zero) with today's
// forecast: when each goal is reached then and now, and what changed in between.
func (s *Service) SinceBaseline(ctx context.Context, user User, id int64, hide bool) (Drift, error) {
	all, err := s.repo.ListBaselines(ctx, user.ID)
	if err != nil {
		return Drift{}, apperrors.Normalize(err)
	}
	i := slices.IndexFunc(all, func(b Baseline) bool { return id == 0 || b.ID == id })
	if i < 0 {
		return Drift{}, apperrors.NotFound(CodeNotFound, "no saved baseline was found", nil)
	}
	then := all[i]
	f, err := load(ctx, s.repo, user, s.now())
	if err != nil {
		return Drift{}, apperrors.Normalize(err)
	}
	// Look at least as far ahead as the baseline did, or a goal near its end
	// would seem to have been lost.
	last := then.Inputs.Start.Add(then.Inputs.Months)
	months := min(600, max(defaultMonths, last.Sub(monthOf(cash.DateOf(f.now)))))
	now, err := build(f, forecast.Month{}, months, StoredCorrections, false)
	if err != nil {
		return Drift{}, err
	}
	result, err := forecast.Run(now.input)
	if err != nil {
		return Drift{}, err
	}

	out := Drift{Goals: []GoalDrift{}, Status: now.status, Reasons: now.reasons}
	private := map[int64]bool{}
	names := labels(catalog{data: f.data, costs: f.snapshot.Costs, input: now.input}, hide)
	at := func(o Outcome) *GoalDrift {
		private[o.GoalID] = private[o.GoalID] || o.Private
		j := slices.IndexFunc(out.Goals, func(g GoalDrift) bool { return g.GoalID == o.GoalID })
		if j < 0 {
			j = len(out.Goals)
			out.Goals = append(out.Goals, GoalDrift{GoalID: o.GoalID, Name: o.Name})
		}
		return &out.Goals[j]
	}
	for _, o := range outcomes(f, result) {
		at(o).Now = &o
	}
	for _, o := range then.Goals {
		at(o).Then = &o
		if _, ok := names[goalKey(o.GoalID)]; !ok {
			names[goalKey(o.GoalID)] = Label{Name: o.Name, Private: o.Private}
		}
	}
	for j := range out.Goals {
		g := &out.Goals[j]
		if goal, ok := findGoal(f.data.Goals, g.GoalID); ok {
			private[g.GoalID] = private[g.GoalID] || goal.Private
		}
		g.Private = private[g.GoalID]
		if g.Then != nil && g.Now != nil && !g.Then.FundedMonth.IsZero() && !g.Now.FundedMonth.IsZero() {
			later := g.Now.FundedMonth.Sub(g.Then.FundedMonth)
			g.MonthsLater = &later
		}
		if hide && g.Private {
			g.Name = privateName
			for _, o := range []*Outcome{g.Then, g.Now} {
				if o != nil {
					*o = o.redacted()
				}
			}
			names[goalKey(g.GoalID)] = Label{Name: privateName, Private: true}
		}
	}
	d := differ{names: names, hide: hide, othersIncome: now.othersIncome}
	d.compare(then.Inputs, now.input)
	out.Changes = d.out
	if out.Changes == nil {
		out.Changes = []PlanChange{}
	}
	if hide {
		hideGoals(&then, f.data.Goals)
	}
	then.Months = nil // the comparison is of outcomes; the list has the months
	out.Baseline = then
	return out, nil
}

// differ lists what a person changed between two forecast inputs. Money held is
// left out: that moves by itself.
type differ struct {
	names        map[string]Label
	hide         bool
	othersIncome bool
	secret       bool // something private changed and was said once
	out          []PlanChange
}

func (d *differ) add(what, then, now string) {
	if then != now {
		d.out = append(d.out, PlanChange{What: what, Then: then, Now: now})
	}
}

// about adds a change to a named thing, or, for a private one that is hidden,
// only that something changed.
func (d *differ) about(key, what, then, now string) {
	if then == now {
		return
	}
	label, ok := d.names[key]
	switch {
	case !ok && strings.HasPrefix(key, linePrefix):
		label.Name = strings.TrimPrefix(key, linePrefix)
	case !ok:
		label.Name = "something since deleted"
	}
	if label.Private && d.hide {
		if !d.secret {
			d.out = append(d.out, PlanChange{What: "a private goal or its costs"})
		}
		d.secret = true
		return
	}
	d.add(strings.TrimSpace(label.Name+" "+what), then, now)
}

const absent = "not there"

func (d *differ) compare(then, now forecast.Input) {
	d.add("cushion", display(then.ChequingFloor), display(now.ChequingFloor))
	d.salary(then, now)
	d.costs(then, now)
	d.oneOffs(then, now)
	d.goals(then, now)

	refund := func(in forecast.Input, key string) string {
		for _, r := range in.Refunds {
			if r.Key == key {
				return display(r.Amount) + " each " + r.Month.String()
			}
		}
		return absent
	}
	for _, key := range keys(then.Refunds, now.Refunds, func(r forecast.Refund) string { return r.Key }) {
		d.about(key, "", refund(then, key), refund(now, key))
	}
	d.add("saved off the top", percent(then.Rules.OffTheTopPercent), percent(now.Rules.OffTheTopPercent))
	target := func(in forecast.Input) string {
		if in.SavingsTarget == nil {
			return "none"
		}
		return display(in.SavingsTarget.Monthly) + " a month"
	}
	d.add("savings target", target(then), target(now))
	inflation := func(in forecast.Input) string {
		if len(in.Inflation) == 0 {
			return percent(0)
		}
		return percent(in.Inflation[len(in.Inflation)-1].Percent)
	}
	d.add("inflation", inflation(then), inflation(now))
	if then.Options != now.Options {
		d.out = append(d.out, PlanChange{What: "which corrections are on"})
	}
}

// keys are the keys in either list, today's first.
func keys[T any](then, now []T, of func(T) string) []string {
	var out []string
	for _, item := range slices.Concat(now, then) {
		if key := of(item); !slices.Contains(out, key) {
			out = append(out, key)
		}
	}
	return out
}

// salaryOn is the yearly pay in force in a month.
func salaryOn(s *forecast.Salary, month forecast.Month) string {
	if s == nil {
		return "none"
	}
	annual := s.Annual
	for _, c := range s.Changes {
		if !month.Before(c.From) {
			annual = c.Annual
		}
	}
	return display(annual) + " a year"
}

func (d *differ) salary(then, now forecast.Input) {
	d.add("salary", salaryOn(then.Salary, now.Start), salaryOn(now.Salary, now.Start))
	later := now.Start.Add(12)
	if a, b := salaryOn(then.Salary, later), salaryOn(now.Salary, later); a != b && b != salaryOn(now.Salary, now.Start) {
		d.add("salary by "+later.String(), a, b)
	}
	retirement := func(s *forecast.Salary) string {
		if s == nil {
			return percent(0)
		}
		return percent(s.Retirement.Percent) + " of pay"
	}
	d.add("retirement contribution", retirement(then.Salary), retirement(now.Salary))
	// Another person's salary is theirs: only whether it is counted is said.
	counted := func(in forecast.Input) string {
		if in.SecondIncome == nil {
			return "not counted"
		}
		return "counted"
	}
	d.add("second income", counted(then), counted(now))
	if !d.othersIncome && then.SecondIncome != nil && now.SecondIncome != nil {
		d.add("second income", display(then.SecondIncome.AnnualGross), display(now.SecondIncome.AnnualGross))
	}
}

func (d *differ) costs(then, now forecast.Input) {
	find := func(in forecast.Input, key string) (forecast.RecurringCost, bool) {
		i := slices.IndexFunc(in.Costs, func(c forecast.RecurringCost) bool { return strings.EqualFold(c.Key, key) })
		if i < 0 {
			return forecast.RecurringCost{}, false
		}
		return in.Costs[i], true
	}
	// The same twelve months of both, so that time passing is not a change.
	first, last := now.Start.Add(1), now.Start.Add(12)
	bills := func(c forecast.RecurringCost) (total forecast.Cents) {
		for _, x := range c.Due {
			if !x.Month.Before(first) && !last.Before(x.Month) {
				total += x.Amount
			}
		}
		return total
	}
	whole := !then.Start.Add(then.Months-1).Before(last) && !now.Start.Add(now.Months-1).Before(last)
	for _, key := range keys(then.Costs, now.Costs, func(c forecast.RecurringCost) string { return strings.ToLower(c.Key) }) {
		a, was := find(then, key)
		b, is := find(now, key)
		key := a.Key
		if is {
			key = b.Key
		}
		text := func(c forecast.RecurringCost, ok bool) string {
			if !ok {
				return absent
			}
			return display(c.Monthly) + " a month"
		}
		if a.Monthly != 0 || b.Monthly != 0 {
			d.about(key, "", text(a, was), text(b, is))
		}
		if whole {
			d.about(key, "bills and subscriptions over a year", display(bills(a)), display(bills(b)))
		}
		if was && is {
			d.about(key, "yearly rise", rates(a.Rise, now.Start), rates(b.Rise, now.Start))
		}
	}
}

// rates are the yearly rises over the three years after a month.
func rates(r *forecast.Rise, from forecast.Month) string {
	if r == nil {
		return "none"
	}
	var out []string
	for at := r.First; at.Before(from.Add(37)); at = at.Add(12) {
		if from.Before(at) {
			rate := 0.0
			for _, p := range r.Percent {
				if p.FromYear <= at.Year {
					rate = p.Percent
				}
			}
			out = append(out, percent(rate))
		}
	}
	return strings.Join(slices.Compact(out), ", then ")
}

func (d *differ) oneOffs(then, now forecast.Input) {
	list := func(in forecast.Input, key string) string {
		var parts []string
		for _, o := range in.OneOffs {
			switch {
			case o.Key != key:
			case o.After != nil:
				parts = append(parts, fmt.Sprintf("%s, %d months after its goal", display(o.Amount), o.After.Months))
			case now.Start.Before(o.Month) && !then.Start.Add(then.Months-1).Before(o.Month) && !now.Start.Add(now.Months-1).Before(o.Month):
				parts = append(parts, display(o.Amount)+" in "+o.Month.String())
			}
		}
		if len(parts) == 0 {
			return absent
		}
		if len(parts) > 3 {
			parts = append(parts[:3], "and so on")
		}
		return strings.Join(parts, "; ")
	}
	for _, key := range keys(then.OneOffs, now.OneOffs, func(o forecast.OneOff) string { return o.Key }) {
		d.about(key, "", list(then, key), list(now, key))
	}
}

func (d *differ) goals(then, now forecast.Input) {
	text := func(in forecast.Input, key string) string {
		i := slices.IndexFunc(in.Goals, func(g forecast.Goal) bool { return g.Key == key })
		if i < 0 {
			return absent
		}
		g := in.Goals[i]
		out := display(g.Target)
		if g.Spend == forecast.InMonth {
			out += " in " + g.Month.String()
		}
		if g.MonthlyCost > 0 {
			out += ", then " + display(g.MonthlyCost) + " a month"
		}
		if g.Paused {
			out += ", paused"
		}
		return out
	}
	of := func(g forecast.Goal) string { return g.Key }
	for _, key := range keys(then.Goals, now.Goals, of) {
		d.about(key, "goal", text(then, key), text(now, key))
	}
	order := func(in, other forecast.Input) string {
		var out []string
		for _, g := range in.Goals {
			if slices.ContainsFunc(other.Goals, func(o forecast.Goal) bool { return o.Key == g.Key }) {
				out = append(out, d.names[g.Key].Name)
			}
		}
		return strings.Join(out, ", ")
	}
	d.add("goal order", order(then, now), order(now, then))
}
