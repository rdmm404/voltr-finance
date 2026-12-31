package plan

import (
	"context"
	"slices"
	"strings"

	"rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
)

// Export is the user's plan as a document that ApplyPlan accepts and that
// changes nothing when applied back. It holds no balances, checkpoints or
// finished goals, nor records that have ended, scenarios the plan no longer
// fits or anyone else's payroll.
func (s *Service) Export(ctx context.Context, user User) (Document, error) {
	session, err := s.open(ctx, user, Request{})
	if err != nil {
		return Document{}, err
	}
	doc, err := s.export(ctx, session)
	return doc, apperrors.Normalize(err)
}

func (s *Service) export(ctx context.Context, session session) (Document, error) {
	f, userID := session.facts, session.facts.userID
	today := cash.DateOf(f.now)
	codes, err := s.repo.CategoryCodes(ctx)
	if err != nil {
		return Document{}, err
	}
	repo := s.repo.Cash()
	sources, err := repo.ListIncomeSources(ctx, userID)
	if err != nil {
		return Document{}, err
	}

	cushion := f.snapshot.Settings.CushionCents
	doc := Document{CushionCents: &cushion}
	accounts := map[int64]string{}
	for _, a := range f.snapshot.Accounts {
		accounts[a.ID] = a.Name
		doc.Accounts = append(doc.Accounts, AccountSpec{Name: a.Name, Kind: a.Kind, PaymentDay: a.PaymentDay})
	}
	for i, source := range sources {
		name := func(x cash.IncomeSource) (string, cash.Date) { return x.Name, x.EndsOn }
		if running(sources, source.Name, today, name) != i {
			continue
		}
		spec := SourceSpec{Name: source.Name, Frequency: source.Frequency, AnchorOn: source.AnchorOn, SecondDay: source.SecondDay, AmountCents: source.AmountCents}
		for _, p := range f.data.Payrolls {
			if p.UserID == userID && p.IncomeSourceID == source.ID {
				payroll := p.Payroll
				spec.Payroll = &payroll
			}
		}
		doc.IncomeSources = append(doc.IncomeSources, spec)
	}
	exported := map[int64]string{}
	for i, cost := range f.snapshot.Costs {
		name := func(x cash.PlannedCost) (string, cash.Date) { return x.Name, x.EndsOn }
		if running(f.snapshot.Costs, cost.Name, today, name) != i {
			continue
		}
		exported[cost.ID] = cost.Name
		spec := CostSpec{
			Name: cost.Name, Kind: cost.Kind, AmountCents: cost.PriceOn(max(today, cost.FirstDueOn)), Varies: cost.Varies,
			FirstDueOn: cost.FirstDueOn, Every: cost.Every, EndsOn: cost.EndsOn, HouseholdID: cost.HouseholdID, StatementNames: cost.Statement,
			SaveUp: cost.SaveUp, BudgetMonthOffset: cost.BudgetMonthOffset, Notes: cost.Notes,
		}
		if cost.PaidFromAccountID != nil {
			spec.PaidFrom = accounts[*cost.PaidFromAccountID]
		}
		if cost.CategoryID != nil {
			spec.CategoryCode = codes[*cost.CategoryID]
		}
		doc.PlannedCosts = append(doc.PlannedCosts, spec)
	}
	for _, g := range activeGoals(f.data.Goals) {
		doc.Goals = append(doc.Goals, goalSpec(f.data, g, accounts, exported))
	}
	doc.Facts = factsSpec(f.data.Facts, codes)
	for _, item := range f.data.Scenarios {
		if _, _, reason := session.cat.check(item); reason != "" {
			continue
		}
		doc.Scenarios = append(doc.Scenarios, ScenarioSpec{Name: item.Name, Note: item.Note, Changes: session.cat.names(item.Changes)})
	}
	return doc, nil
}

func goalSpec(data Data, g Goal, accounts map[int64]string, costs map[int64]string) GoalSpec {
	account := ""
	if g.AccountID != nil {
		account = accounts[*g.AccountID]
	}
	monthly, shortfall, registered, private, priority, note := g.MonthlyCost, g.PaysShortfall, g.Registered, g.Private, g.Priority, g.Note
	spec := GoalSpec{
		Name: g.Name, Kind: g.Kind, Priority: &priority, Parts: slices.Clone(g.Parts), Spend: g.Spend, SpendOn: g.SpendOn, Advance: g.Advance,
		MonthlyCost: &monthly, PaysShortfall: &shortfall, Account: &account, Registered: &registered, BorrowRank: g.BorrowRank,
		Private: &private, Status: g.Status, Confidence: g.Confidence, Note: &note,
	}
	// A list that cannot be given whole is left out, which keeps it as it is.
	var before []string
	whole := true
	for _, p := range data.Prerequisites {
		if p.GoalID == g.ID {
			name, ok := costs[p.PlannedCostID]
			before, whole = append(before, name), whole && ok
		}
	}
	if len(before) > 0 && whole {
		spec.Before = &before
	}
	for _, c := range data.FollowCosts {
		if c.GoalID == g.ID {
			spec.FollowCosts = append(spec.FollowCosts, FollowSpec{
				Name: c.Name, Amount: c.Amount, MonthsAfter: c.MonthsAfter, NotBefore: c.NotBefore, Confidence: c.Confidence, Note: c.Note,
			})
		}
	}
	return spec
}

func factsSpec(f Facts, codes map[int64]string) *FactsSpec {
	corrections := append([]string{}, f.CorrectionsOff...)
	spec := &FactsSpec{Assumptions: slices.Clone(f.Assumptions), CorrectionsOff: &corrections}
	if len(f.Rises) > 0 {
		var rises []RiseSpec
		for _, r := range f.Rises {
			rise := RiseSpec{AnniversaryMonth: r.AnniversaryMonth, FirstYear: r.FirstYear, Rates: r.Rates}
			if r.CategoryID != nil {
				rise.CategoryCode = codes[*r.CategoryID]
			}
			rises = append(rises, rise)
		}
		spec.Rises = &rises
	}
	if len(f.Rooms) > 0 {
		spec.Rooms = &f.Rooms
	}
	if len(f.Limits) > 0 {
		spec.Limits = &f.Limits
	}
	if len(f.Refunds) > 0 {
		spec.Refunds = &f.Refunds
	}
	return spec
}

// names writes stored changes with names, where the name leads back to the same
// record; otherwise the id stays.
func (c catalog) names(changes []forecast.Change) []forecast.Change {
	lookup := map[string]string{}
	for _, g := range c.data.Goals {
		lookup[goalKey(g.ID)] = g.Name
	}
	for _, x := range c.costs {
		lookup[costKey(x.ID)] = x.Name
	}
	for _, x := range c.data.FollowCosts {
		lookup[followKey(x.ID)] = x.Name
	}
	for _, x := range c.data.Facts.Refunds {
		lookup[refundKey(x.ID)] = x.Name
	}
	out := []forecast.Change{}
	for _, change := range changes {
		named := change
		if name, ok := lookup[change.Key]; ok {
			named.Key = name
		} else if change.Op != forecast.OpOption {
			named.Key = strings.TrimPrefix(change.Key, linePrefix)
		}
		if change.Order != nil {
			named.Order = []string{}
			for _, key := range change.Order {
				if name, ok := lookup[key]; ok {
					key = name
				}
				named.Order = append(named.Order, key)
			}
		}
		if back, err := c.resolve([]forecast.Change{named}); err != nil || !same(back[0], change) {
			named = change
		}
		out = append(out, named)
	}
	return out
}
