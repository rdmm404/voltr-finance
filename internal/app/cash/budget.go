package cash

import (
	"slices"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
)

// BudgetSync asks for the budgets of a month and those after it to follow the
// bills and subscriptions. Earlier months never change.
type BudgetSync struct {
	From   Date
	Reason string
	// AlreadyIn is a payment the hand-set part of its line already held, so the
	// total stays and the hand-set part shrinks.
	AlreadyIn int64
}

// LineChange is a budget line that followed a changed payment.
type LineChange struct {
	HouseholdID    *int64 `json:"householdId,omitempty"`
	Budget         string `json:"budget"`
	Month          Date   `json:"month"`
	Line           string `json:"line"`
	BeforeCents    int64  `json:"beforeCents"`
	AfterCents     int64  `json:"afterCents"`
	RecurringCents int64  `json:"recurringCents"`
}

// FollowPayments sets the recurring part of each line of a month's budget from
// the payments due in it. costs are only those of the budget's owner. The part
// set by hand stays as it is, except in the lines of keepTotal, whose total was
// just given, and in the one holding alreadyIn.
func FollowPayments(month Date, lines []BudgetLine, costs []PlannedCost, keepTotal []int64, alreadyIn int64) ([]BudgetLine, error) {
	out := slices.Clone(lines)
	for i := range out {
		l := &out[i]
		hand := l.AllocationCents - l.RecurringCents
		var recurring, inside int64
		for _, cost := range costs {
			if cost.CategoryID == nil || !slices.Contains(l.CategoryIDs, *cost.CategoryID) {
				continue
			}
			cents, _ := DueIn(cost, month)
			recurring += cents
			if cost.ID == alreadyIn {
				inside = cents
			}
		}
		if slices.Contains(keepTotal, l.ID) {
			hand = l.AllocationCents - recurring
			if hand < 0 {
				return nil, apperrors.Validation(l.Name + " cannot be less than " + money(recurring) + ", the bills and subscriptions due in " + string(month[:7]))
			}
		}
		if inside > hand {
			return nil, apperrors.Validation("only " + money(hand) + " of " + l.Name + " is set by hand in " + string(month[:7]) + ", so " + money(inside) + " cannot already be in it")
		}
		l.RecurringCents, l.AllocationCents = recurring, hand-inside+recurring
	}
	return out, nil
}

// BudgetMonths is the month in which each payment of a cost is budgeted, by
// transaction. It finds payments the way the position does, for the costs of any
// number of people.
func BudgetMonths(costs []PlannedCost, transactions []Transaction, until Date) map[int64]Date {
	out := map[int64]Date{}
	var users []int64
	for _, cost := range costs {
		if !slices.Contains(users, cost.UserID) {
			users = append(users, cost.UserID)
		}
	}
	for _, user := range users {
		in := Snapshot{UserID: user, Transactions: transactions}
		for id := range out {
			in.PaidElsewhere = append(in.PaidElsewhere, id)
		}
		for _, cost := range costs {
			if cost.UserID == user {
				in.Costs = append(in.Costs, cost)
				continue
			}
			for _, o := range cost.Occurrences {
				in.PaidElsewhere = append(in.PaidElsewhere, o.Payments...)
			}
		}
		c := newCalculation(in, until.Time())
		c.until = until
		c.match()
		for _, t := range transactions {
			if month := c.costMonth(t.ID); month != "" {
				out[t.ID] = month
			}
		}
	}
	return out
}
