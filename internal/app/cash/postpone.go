package cash

import (
	"context"
	"slices"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
)

// Postpone says how to change saving for a cost. With neither set, this month's
// share waits and next month catches up.
type Postpone struct {
	Spread bool // over the months that are left, instead of all of it next month
	Undo   bool // back to the plan
	Save   bool // else only look at what it would do
}

// Postponed is what postponing does, saved or not.
type Postponed struct {
	Cost  PlannedCost `json:"cost"`
	DueOn Date        `json:"dueOn"`
	Saved bool        `json:"saved"`
	// Before and After compare the plan with the change.
	Before PostponedSide `json:"before"`
	After  PostponedSide `json:"after"`
	Next   Date          `json:"nextMonth"` // its first day
}

// PostponedSide is how things stand one way.
type PostponedSide struct {
	TargetCents int64  `json:"targetCents"`         // to be put by this month
	HeldCents   int64  `json:"heldCents"`           // the part of it chequing holds
	NextCents   int64  `json:"nextTargetCents"`     // to be put by next month
	FreeCents   *int64 `json:"freeToSpendCents"`    // nil when the position needs an update
	LeftCents   *int64 `json:"nextMonthLeft"`       // nil without a pay next month
	ShareCents  int64  `json:"shareAfterThatCents"` // each month from the one after next
}

// PostponeSaving puts off this month's share of a cost, or shows what that would
// do. Next month's leftover says whether it can take it.
func (s *Service) PostponeSaving(ctx context.Context, userID int64, householdIDs []int64, ref Ref, change Postpone) (Postponed, error) {
	if change.Undo && change.Spread {
		return Postponed{}, apperrors.Validation("either spread it or undo it, not both")
	}
	var out Postponed
	err := s.changing(ctx, userID, PlannedCostRows, func(repo Repository) error {
		cost, err := findCost(ctx, repo, userID, ref)
		if err != nil {
			return err
		}
		snapshot, err := repo.Load(ctx, userID, householdIDs, s.now())
		if err != nil {
			return err
		}
		before := newCalculation(snapshot, s.now())
		before.run()
		month := before.today.MonthStart()
		on, o, ok := before.next(cost, before.today)
		if !ok {
			return apperrors.Validation(cost.Name + " has nothing more to pay")
		}
		start := cost.saveStart(on)
		switch {
		case !before.in.Settings.Saves(cost):
			return apperrors.Validation("no money is put by for " + cost.Name + " ahead of time, so there is nothing to postpone")
		case change.Undo && cost.Saving == (Saving{}):
			return apperrors.Validation("saving for " + cost.Name + " was not postponed")
		case !change.Undo && monthsBetween(month, on) <= 1:
			return apperrors.Validation(cost.Name + " is due " + string(on) + ": this is the last month to put money by for it, so it cannot wait")
		}
		out = Postponed{DueOn: on, Next: month.AddMonths(1)}
		cost.Saving = postponed(cost, month, start, on, amountOf(cost, o), change)
		out.Cost = cost
		out.Before = before.side(cost.ID, on)

		snapshot.Costs = slices.Clone(snapshot.Costs)
		for i := range snapshot.Costs {
			if snapshot.Costs[i].ID == cost.ID {
				snapshot.Costs[i].Saving = cost.Saving
			}
		}
		after := newCalculation(snapshot, s.now())
		after.run()
		out.After = after.side(cost.ID, on)
		if !change.Save {
			return nil
		}
		out.Saved = true
		return repo.UpdatePlannedCost(ctx, userID, cost)
	})
	return out, err
}

// postponed is the saving plan of a cost after a change made in a month.
func postponed(cost PlannedCost, month, start, on Date, cents int64, change Postpone) Saving {
	saving, next := cost.Saving, month.AddMonths(1)
	switch {
	case change.Undo:
		return Saving{}
	case change.Spread:
		return Saving{From: next, BaseCents: cost.putBy(month.AddMonths(-1), start, on, cents)}
	case saving.PausedFrom >= start && saving.PausedUntil >= month && saving.PausedFrom <= month:
		saving.PausedUntil = next // another month of the same wait
	default:
		saving.PausedFrom, saving.PausedUntil = month, next
	}
	if saving.From < start {
		saving.From, saving.BaseCents = "", 0
	}
	return saving
}

// side sums up the plan for one cost and what next month leaves.
func (c *calculation) side(costID int64, on Date) PostponedSide {
	var out PostponedSide
	next := c.today.AddMonths(1)
	target := func(bills []SavedBill) (target, held int64) {
		for _, b := range bills {
			if b.PlannedCostID == costID && b.DueOn == on {
				target, held = b.TargetCents, b.SavedCents
			}
		}
		return target, held
	}
	out.TargetCents, out.HeldCents = target(c.p.SavedForBills)
	out.NextCents, _ = target(c.putAside(next, next.MonthEnd()))
	later, _ := target(c.putAside(next.AddMonths(1), next.AddMonths(1).MonthEnd()))
	out.ShareCents = max(0, later-out.NextCents)
	out.FreeCents, out.LeftCents = c.p.FreeCents, c.leftNextMonth()
	return out
}

// leftNextMonth is next month's pay less its budgets, the costs no budget covers
// and what is to be put by, or nil when no pay is known.
func (c *calculation) leftNextMonth() *int64 {
	month := c.today.AddMonths(1)
	end := month.MonthEnd()
	var left int64
	paid := false
	for _, source := range c.in.Sources {
		for _, pay := range pays(source, month, end) {
			if pay.PayOn >= month && pay.PayOn <= end && !pay.beforeAnchor && pay.ReceivedAt == nil {
				left, paid = left+pay.NetCents, true
			}
		}
	}
	if !paid {
		return nil
	}
	lines := c.linesOf(month)
	for _, l := range lines {
		left -= l.AllocationCents
	}
	for _, cost := range c.in.Costs {
		if payer := c.account(cost.PaidFromAccountID); payer != nil && !payer.spends() {
			continue // below, as money to be put by
		}
		for _, o := range occurrences(cost, end) {
			on := o.DueOn
			if o.MovedTo != "" {
				on = o.MovedTo
			}
			if on < month || on > end || o.Status != Expected {
				continue
			}
			covered := cost.CategoryID != nil && o.DueOn.AddMonths(cost.BudgetMonthOffset) == month &&
				slices.ContainsFunc(lines, func(l *line) bool {
					return sameID(l.HouseholdID, cost.HouseholdID) && slices.Contains(l.categories, *cost.CategoryID)
				})
			if d := c.dueOn(cost, o.DueOn); !covered && (d == nil || d.item.Status == Expected) {
				left -= amountOf(cost, o)
				if d != nil {
					left += d.item.PaidCents
				}
			}
		}
	}
	// What is held now and is due then pays for it; the rest has to grow.
	for _, bill := range c.p.SavedForBills {
		if bill.AccountID != nil || bill.DueOn >= month {
			left += bill.SavedCents
		}
	}
	for _, bill := range c.putAside(month, end) {
		if bill.AccountID != nil || bill.DueOn > end {
			left -= bill.SavedCents
		}
	}
	return &left
}
