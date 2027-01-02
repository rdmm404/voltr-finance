package cash

import (
	"slices"
	"strings"
)

// MonthlyBill is one non-skipped recurring bill or subscription occurrence
// budgeted in a month, with the transactions matched or linked to it.
type MonthlyBill struct {
	PlannedCostID  int64
	Name           string
	Kind           CostKind
	CategoryID     *int64
	HouseholdID    *int64
	UserID         int64
	DueOn          Date
	Date           Date
	AmountCents    int64
	PaidCents      int64
	Status         OccurrenceStatus
	PaidOn         Date
	Varies         bool
	Matched        bool
	TransactionIDs []int64
}

// CostMatch is how transactions around a month map to planned costs.
//
// RecurringTransactionIDs are every transaction matched or linked to any
// recurring bill, so manual budget lines and unmapped spending exclude them.
// OneOffMonths maps transactions paying one-off costs with a category to their
// cost's budget month.
// Bills are the non-skipped recurring bill occurrences belonging to the
// requested owner whose budget month equals the requested month.
type CostMatch struct {
	RecurringTransactionIDs []int64
	OneOffMonths            map[int64]Date
	Bills                   []MonthlyBill
}

// MatchMonth matches transactions to costs up to until (using the exact same
// rules as Calculate) and returns recurring payment exclusions, one-off budget
// months, and the recurring bills budgeted in month for the requested owner.
func MatchMonth(costs []PlannedCost, transactions []Transaction, month, until Date, householdID, userID *int64) CostMatch {
	out := CostMatch{
		RecurringTransactionIDs: []int64{},
		OneOffMonths:            map[int64]Date{},
		Bills:                   []MonthlyBill{},
	}
	var users []int64
	for _, cost := range costs {
		if !slices.Contains(users, cost.UserID) {
			users = append(users, cost.UserID)
		}
	}
	slices.Sort(users)

	recurringSeen := map[int64]bool{}
	addRecurring := func(id int64) {
		if !recurringSeen[id] {
			recurringSeen[id] = true
			out.RecurringTransactionIDs = append(out.RecurringTransactionIDs, id)
		}
	}

	claimed := map[int64]bool{}
	for _, user := range users {
		in := Snapshot{UserID: user, Transactions: transactions}
		for id := range claimed {
			in.PaidElsewhere = append(in.PaidElsewhere, id)
		}
		for _, cost := range costs {
			if cost.UserID == user {
				in.Costs = append(in.Costs, cost)
				continue
			}
			for _, o := range cost.Occurrences {
				if o.Status != Skipped {
					in.PaidElsewhere = append(in.PaidElsewhere, o.Payments...)
				}
			}
		}
		c := newCalculation(in, until.Time())
		c.until = until
		c.match()

		for _, cost := range in.Costs {
			for _, o := range cost.Occurrences {
				if o.Status == Skipped {
					continue
				}
				for _, id := range o.Payments {
					claimed[id] = true
					if cost.Repeats() {
						addRecurring(id)
					} else if cost.CategoryID != nil {
						out.OneOffMonths[id] = o.DueOn.AddMonths(cost.BudgetMonthOffset)
					}
				}
			}
		}
		for _, d := range c.dues {
			if d.item.Status == Skipped {
				continue
			}
			for _, t := range d.payments {
				claimed[t.ID] = true
				if d.cost.Repeats() {
					addRecurring(t.ID)
				} else if d.budgetMonth != "" {
					out.OneOffMonths[t.ID] = d.budgetMonth
				}
			}
			if !d.cost.Repeats() {
				continue
			}
			if d.o.DueOn.AddMonths(d.cost.BudgetMonthOffset) != month {
				continue
			}
			if !matchesBudgetOwner(d.cost, householdID, userID) {
				continue
			}
			out.Bills = append(out.Bills, MonthlyBill{
				PlannedCostID:  d.cost.ID,
				Name:           d.cost.Name,
				Kind:           d.cost.Kind,
				CategoryID:     d.cost.CategoryID,
				HouseholdID:    d.cost.HouseholdID,
				UserID:         d.cost.UserID,
				DueOn:          d.o.DueOn,
				Date:           d.item.Date,
				AmountCents:    d.item.AmountCents,
				PaidCents:      d.item.PaidCents,
				Status:         d.item.Status,
				PaidOn:         d.item.PaidOn,
				Varies:         d.cost.Varies,
				Matched:        d.item.Matched,
				TransactionIDs: slices.Clone(d.item.TransactionIDs),
			})
		}
	}

	slices.Sort(out.RecurringTransactionIDs)
	slices.SortStableFunc(out.Bills, func(a, b MonthlyBill) int {
		if d := compareDates(a.Date, b.Date); d != 0 {
			return d
		}
		if d := compareDates(a.DueOn, b.DueOn); d != 0 {
			return d
		}
		if d := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); d != 0 {
			return d
		}
		if a.PlannedCostID < b.PlannedCostID {
			return -1
		}
		if a.PlannedCostID > b.PlannedCostID {
			return 1
		}
		return 0
	})
	return out
}

func matchesBudgetOwner(cost PlannedCost, householdID, userID *int64) bool {
	if householdID != nil {
		return cost.HouseholdID != nil && *cost.HouseholdID == *householdID
	}
	if userID != nil {
		return cost.HouseholdID == nil && cost.UserID == *userID
	}
	return false
}
