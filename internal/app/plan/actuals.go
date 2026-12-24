package plan

import (
	"context"
	"slices"
	"strings"
	"time"

	"rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
)

// balanceSlack is how many days from a month's end a balance still speaks for it.
const (
	balanceSlack = 3
	hour         = time.Hour
)

// budgetsOf are the budgets of the month holding a day, with this month's
// standing in for one that was never made.
func (s *Service) budgetsOf(ctx context.Context, user User, f facts, day cash.Date) ([]cash.Budget, error) {
	then, err := s.repo.Cash().Load(ctx, user.ID, user.HouseholdIDs, cash.Noon(day))
	if err != nil {
		return nil, err
	}
	out := slices.Clone(f.snapshot.Budgets)
	for i, b := range out {
		j := slices.IndexFunc(then.Budgets, func(x cash.Budget) bool { return !x.Missing && sameID(x.HouseholdID, b.HouseholdID) })
		if j >= 0 {
			out[i] = then.Budgets[j]
		}
	}
	return out, nil
}

// planCovers reports whether a transaction is spending the plan speaks of:
// anything the user entered themself, which the budget, flexible spending and
// planned costs stand for, and what others spent only within a budget line of
// the household.
func planCovers(t cash.Transaction, userID int64, budgets []cash.Budget) bool {
	if t.AuthorID == userID {
		return true
	}
	if t.HouseholdID == nil || t.CategoryID == nil {
		return false
	}
	return covered(cash.PlannedCost{HouseholdID: t.HouseholdID, CategoryID: t.CategoryID}, budgets)
}

// SaveBaseline keeps today's plan to compare reality with later.
func (s *Service) SaveBaseline(ctx context.Context, user User, name string, req Request) (Baseline, error) {
	session, err := s.open(ctx, user, req)
	if err != nil {
		return Baseline{}, err
	}
	changes, _, err := session.changes(req.Scenario, req.Changes)
	if err != nil {
		return Baseline{}, err
	}
	in := session.base.input
	if len(changes) > 0 {
		if in, err = forecast.Apply(in, changes); err != nil {
			return Baseline{}, err
		}
	}
	result, err := forecast.Run(in)
	if err != nil {
		return Baseline{}, err
	}
	out := Baseline{Name: name, TakenOn: cash.DateOf(s.now()), Inputs: in.Clone()}
	for _, m := range result.Months {
		month := BaselineMonth{
			Month: m.Month, TakeHome: m.RegularPay + m.ExtraPay, Spending: m.Spend, Chequing: m.Chequing,
			Saved: m.Invested + m.Overflow - m.Borrowed, Goals: map[int64]forecast.Cents{},
		}
		for _, g := range m.Goals {
			month.Saved += g.Contribution
			if id, ok := idIn(g.Key, goalPrefix); ok {
				month.Goals[id] = g.Balance
			}
		}
		if in.SavingsTarget != nil {
			target := in.SavingsTarget.Monthly
			month.SavingsTarget = &target
		}
		out.Months = append(out.Months, month)
	}
	// What is stored must not hold another user's salary.
	if other := out.Inputs.SecondIncome; other != nil && session.base.othersIncome {
		other.AnnualGross, other.Changes = 0, nil
		if len(result.Months) > 1 {
			other.NetMonthly = result.Months[1].SecondIncome
		}
	}
	// It is many rows: a part of one would pass for the latest baseline.
	err = s.repo.Atomically(ctx, func(repo Repository, _ cash.Repository) error {
		out.ID, err = repo.SaveBaseline(ctx, user.ID, out)
		return err
	})
	if req.HidePrivate {
		hidePrivateBalances(&out, session.facts.data.Goals)
	}
	return out, apperrors.Normalize(err)
}

func hidePrivateBalances(b *Baseline, goals []Goal) {
	for _, g := range goals {
		for _, m := range b.Months {
			if g.Private {
				delete(m.Goals, g.ID)
			}
		}
	}
}

// Baselines lists the saved ones, newest first.
func (s *Service) Baselines(ctx context.Context, user User, hidePrivate bool) ([]Baseline, error) {
	out, err := s.repo.ListBaselines(ctx, user.ID)
	if err != nil {
		return nil, apperrors.Normalize(err)
	}
	if hidePrivate {
		data, err := s.repo.Load(ctx, user.ID, nil)
		if err != nil {
			return nil, apperrors.Normalize(err)
		}
		for i := range out {
			hidePrivateBalances(&out[i], data.Goals)
		}
	}
	return out, nil
}

// Figure compares one planned amount with what happened. Actual is nil, and
// Missing says why, when the records cannot answer.
type Figure struct {
	// Planned is nil when it is withheld.
	Planned *forecast.Cents `json:"planned"`
	Actual  *forecast.Cents `json:"actual"`
	Missing string          `json:"missing,omitempty"`
}

type GoalActual struct {
	GoalID  int64  `json:"goalId"`
	Name    string `json:"name"`
	Private bool   `json:"private,omitempty"`
	Figure
}

type MonthActual struct {
	Month    forecast.Month `json:"month"`
	TakeHome Figure         `json:"takeHome"`
	Spending Figure         `json:"spending"`
	Chequing Figure         `json:"chequing"` // at month end
	// Saved is take-home less spending, against the savings target (or the
	// planned amount saved when there is none).
	Saved Figure       `json:"saved"`
	Goals []GoalActual `json:"goals"`
}

func have(planned, actual forecast.Cents) Figure {
	return Figure{Planned: &planned, Actual: &actual}
}

func lacking(planned forecast.Cents, why string) Figure {
	return Figure{Planned: &planned, Missing: why}
}

// Actuals compares a baseline (the latest when id is zero) with the records, up
// to and including the month through.
func (s *Service) Actuals(ctx context.Context, user User, baselineID int64, through forecast.Month, hidePrivate bool) ([]MonthActual, error) {
	baselines, err := s.repo.ListBaselines(ctx, user.ID)
	if err != nil {
		return nil, apperrors.Normalize(err)
	}
	i := slices.IndexFunc(baselines, func(b Baseline) bool { return baselineID == 0 || b.ID == baselineID })
	if i < 0 {
		return nil, apperrors.NotFound(CodeNotFound, "no saved baseline was found", nil)
	}
	f, err := load(ctx, s.repo, user, s.now())
	if err != nil {
		return nil, apperrors.Normalize(err)
	}
	repo := s.repo.Cash()
	balances := map[int64][]cash.Balance{}
	for _, a := range f.snapshot.Accounts {
		if balances[a.ID], err = repo.ListBalances(ctx, user.ID, a.ID); err != nil {
			return nil, apperrors.Normalize(err)
		}
	}
	// at is the balance nearest a day, within the slack.
	at := func(account int64, day cash.Date) (forecast.Cents, bool) {
		var best *cash.Balance
		distance := balanceSlack + 1
		for i, b := range balances[account] {
			gap := int(cash.DateOf(b.AsOf).Time().Sub(day.Time()).Hours() / 24)
			gap = max(gap, -gap)
			if gap < distance || (gap == distance && best != nil && b.AsOf.After(best.AsOf)) {
				best, distance = &balances[account][i], gap
			}
		}
		if best == nil {
			return 0, false
		}
		return forecast.Cents(best.AmountCents), true
	}
	sharing := map[int64]int{}
	for _, g := range activeGoals(f.data.Goals) {
		if g.AccountID != nil {
			sharing[*g.AccountID]++
		}
	}

	today := cash.DateOf(s.now())
	var out []MonthActual
	for _, planned := range baselines[i].Months {
		if through.Before(planned.Month) {
			break
		}
		first := cash.Date(planned.Month.String() + "-01")
		last := monthEnd(planned.Month)
		over := last < today
		row := MonthActual{Month: planned.Month, Goals: []GoalActual{}}

		var received forecast.Cents
		pays, unmarked := 0, []string{}
		for _, source := range f.snapshot.Sources {
			for _, p := range cash.DuePays(source, first, last) {
				pays++
				if p.ReceivedOn == "" {
					unmarked = append(unmarked, source.Name+" on "+string(p.PayOn))
					continue
				}
				amount := source.AmountCents
				if p.ReceivedCents != nil {
					amount = *p.ReceivedCents
				}
				received += forecast.Cents(amount)
			}
		}
		switch {
		case !over:
			row.TakeHome = lacking(planned.TakeHome, "the month is not over")
		case pays == 0:
			row.TakeHome = lacking(planned.TakeHome, "no pay was due")
		case len(unmarked) > 0:
			row.TakeHome = lacking(planned.TakeHome, "not marked received: "+strings.Join(unmarked, ", "))
		default:
			row.TakeHome = have(planned.TakeHome, received)
		}

		switch {
		case !over:
			row.Spending = lacking(planned.Spending, "the month is not over")
		case f.snapshot.CompleteThrough < last:
			row.Spending = lacking(planned.Spending, "transactions are not complete through the month")
		default:
			transactions, err := s.repo.Transactions(ctx, user.ID, user.HouseholdIDs, cash.Noon(first).Add(-12*hour), cash.Noon(last).Add(12*hour))
			if err != nil {
				return nil, apperrors.Normalize(err)
			}
			budgets, err := s.budgetsOf(ctx, user, f, last)
			if err != nil {
				return nil, apperrors.Normalize(err)
			}
			var spent forecast.Cents
			for _, t := range transactions {
				if planCovers(t, user.ID, budgets) {
					spent += forecast.Cents(t.AmountCents)
				}
			}
			row.Spending = have(planned.Spending, spent)
		}

		row.Chequing = lacking(planned.Chequing, "no balance was recorded near the month's end")
		for _, a := range f.snapshot.Accounts {
			if amount, ok := at(a.ID, last); ok && over && a.Kind == cash.Chequing {
				row.Chequing = have(planned.Chequing, amount)
			}
		}

		target := planned.Saved
		if planned.SavingsTarget != nil {
			target = *planned.SavingsTarget
		}
		row.Saved = lacking(target, "needs both take-home and spending")
		if row.TakeHome.Actual != nil && row.Spending.Actual != nil {
			row.Saved = have(target, *row.TakeHome.Actual-*row.Spending.Actual)
		}
		// The plan's saving counts that income; take-home does not, and spending
		// on shared lines cannot be told apart.
		if baselines[i].Inputs.SecondIncome != nil {
			row.Saved = lacking(target, "the plan counts a second income and spending is shared")
		}

		for _, g := range activeAndDone(f.data.Goals) {
			balance, ok := planned.Goals[g.ID]
			if !ok {
				continue
			}
			item := GoalActual{GoalID: g.ID, Name: g.Name, Private: g.Private, Figure: lacking(balance, "no balance for it near the month's end")}
			switch {
			case !over:
				item.Missing = "the month is not over"
			case g.AccountID == nil:
				item.Missing = "it has no account"
			case sharing[*g.AccountID] > 1:
				var total forecast.Cents
				marks := 0
				for _, e := range f.data.Earmarks {
					if e.GoalID == g.ID && e.On <= last {
						total, marks = total+e.Amount, marks+1
					}
				}
				if marks > 0 {
					item.Figure = have(balance, max(0, total))
				}
			default:
				if amount, ok := at(*g.AccountID, last); ok {
					item.Figure = have(balance, amount)
				}
			}
			if hidePrivate && g.Private {
				item.Name, item.Figure = privateName, Figure{Missing: item.Missing}
			}
			row.Goals = append(row.Goals, item)
		}
		if hidePrivate {
			private := func(key string) bool {
				id, ok := idIn(key, goalPrefix)
				goal, found := findGoal(f.data.Goals, id)
				return ok && found && goal.Private
			}
			if spending, _ := privateCosts(baselines[i].Inputs, private); spending {
				row.Spending = Figure{Missing: Withheld}
			}
		}
		// The baseline holds only what was still to come when it was taken.
		if planned.Month == monthOf(baselines[i].TakenOn) {
			row.withhold(partway)
		}
		out = append(out, row)
	}
	return out, nil
}

const partway = "the baseline was taken partway through"

// withhold leaves every figure of a month uncompared, saying why.
func (m *MonthActual) withhold(why string) {
	for _, f := range []*Figure{&m.TakeHome, &m.Spending, &m.Chequing, &m.Saved} {
		f.Actual = nil
		if f.Planned != nil {
			f.Missing = why
		}
	}
	for i := range m.Goals {
		m.Goals[i].Actual, m.Goals[i].Missing = nil, why
	}
}

func activeAndDone(goals []Goal) []Goal {
	out := slices.Clone(goals)
	slices.SortStableFunc(out, func(a, b Goal) int { return a.Priority - b.Priority })
	return out
}
