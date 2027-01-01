// Package recurring keeps budget lines in step with the bills and subscriptions
// due in their month. Both the cash and the budget adapters change what it reads,
// so each calls it inside its own transaction.
package recurring

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"rdmm404/voltr-finance/internal/app/budgets"
	"rdmm404/voltr-finance/internal/app/cash"
	"rdmm404/voltr-finance/internal/database/sqlc"
	"rdmm404/voltr-finance/internal/postgres"
)

// Actor is who the budget history says made these changes.
const Actor = "voltr"

// Costs turns stored costs into whole ones, with their occurrences and prices.
func Costs(ctx context.Context, q *sqlc.Queries, rows []sqlc.PlannedCost) ([]cash.PlannedCost, error) {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	occurrences, err := q.ListOccurrences(ctx, ids)
	if err != nil {
		return nil, err
	}
	payments, err := q.ListCostPayments(ctx, ids)
	if err != nil {
		return nil, err
	}
	unlinked, err := q.ListUnlinked(ctx, ids)
	if err != nil {
		return nil, err
	}
	prices, err := q.ListPlannedCostPrices(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]cash.PlannedCost, 0, len(rows))
	var m postgres.Money
	for _, row := range rows {
		cost := cash.PlannedCost{
			ID: row.ID, UserID: row.UserID, Name: row.Name, Kind: cash.CostKind(row.Kind), Varies: row.Varies,
			FirstDueOn: postgres.Day(row.FirstDueOn), EndsOn: postgres.Day(row.EndsOn), SaveUp: row.SaveUp, SaveFrom: postgres.Day(row.SaveFrom),
			CategoryID: row.CategoryID, HouseholdID: row.HouseholdID, PaidFromAccountID: row.PaidFromAccountID, PocketID: row.PocketID,
			BudgetMonthOffset: int(row.BudgetMonthOffset), Notes: row.Notes,
			CreatedOn: cash.DateOf(row.CreatedAt.Time),
		}
		if row.EveryCount != nil && row.EveryUnit != nil {
			cost.Every = &cash.Every{Count: int(*row.EveryCount), Unit: cash.Unit(*row.EveryUnit)}
		}
		if row.StatementPattern != nil {
			cost.Statement = *row.StatementPattern
		}
		for _, u := range unlinked {
			if u.PlannedCostID == row.ID {
				cost.Unlinked = append(cost.Unlinked, u.TransactionID)
			}
		}
		for _, price := range prices {
			if price.PlannedCostID == row.ID {
				cost.Prices = append(cost.Prices, cash.Price{StartsOn: postgres.Day(price.StartsOn), AmountCents: m.Cents(price.Amount)})
			}
		}
		if len(cost.Prices) == 0 {
			return nil, fmt.Errorf("planned cost %d has no price", row.ID)
		}
		cost.AmountCents, cost.Prices = cost.Prices[0].AmountCents, cost.Prices[1:]
		for _, o := range occurrences {
			if o.PlannedCostID != row.ID {
				continue
			}
			item := cash.Occurrence{
				DueOn: postgres.Day(o.DueOn), MovedTo: postgres.Day(o.MovedTo), AmountCents: m.Optional(o.Amount), Status: cash.OccurrenceStatus(o.Status),
			}
			for _, payment := range payments {
				if payment.PlannedCostID == row.ID && payment.DueOn == o.DueOn {
					item.Payments = append(item.Payments, payment.TransactionID)
				}
			}
			cost.Occurrences = append(cost.Occurrences, item)
		}
		out = append(out, cost)
	}
	return out, m.Err
}

type Options struct {
	// KeepTotal are lines whose total was just given: the hand-set part gives way.
	KeepTotal []int64
	// AlreadyIn is a payment the hand-set part of its line already held.
	AlreadyIn int64
	// Record adds the change to the budget's history.
	Record bool
	Reason string
}

// Follow brings a budget's lines in line with the payments due in its month. The
// caller holds the budget's lock.
func Follow(ctx context.Context, q *sqlc.Queries, budget sqlc.Budget, options Options) ([]cash.LineChange, error) {
	rows, err := q.ListRepeatingCosts(ctx, sqlc.ListRepeatingCostsParams{HouseholdID: budget.HouseholdID, UserID: budget.UserID})
	if err != nil {
		return nil, err
	}
	costs, err := Costs(ctx, q, rows)
	if err != nil {
		return nil, err
	}
	stored, err := q.ListBudgetLines(ctx, budget.ID)
	if err != nil {
		return nil, err
	}
	categories, err := q.ListBudgetLineCategories(ctx, budget.ID)
	if err != nil {
		return nil, err
	}
	var m postgres.Money
	lines := make([]cash.BudgetLine, 0, len(stored))
	codes := map[int64][]string{}
	for _, row := range stored {
		line := cash.BudgetLine{ID: row.ID, Name: row.Name, AllocationCents: m.Cents(row.AllocationAmount), RecurringCents: m.Cents(row.RecurringAmount)}
		codes[row.ID] = []string{}
		for _, category := range categories {
			if category.BudgetLineID == row.ID {
				line.CategoryIDs = append(line.CategoryIDs, category.CategoryID)
				codes[row.ID] = append(codes[row.ID], category.CategoryCode)
			}
		}
		slices.Sort(codes[row.ID])
		lines = append(lines, line)
	}
	if m.Err != nil {
		return nil, m.Err
	}
	month := postgres.Day(budget.PeriodStart)
	followed, err := cash.FollowPayments(month, lines, costs, options.KeepTotal, options.AlreadyIn)
	if err != nil {
		return nil, err
	}

	name := "personal"
	if budget.HouseholdID != nil {
		household, err := q.GetHouseholdById(ctx, *budget.HouseholdID)
		if err != nil {
			return nil, err
		}
		name = household.Name
	}
	var out []cash.LineChange
	var before, after []budgets.LineState
	for i, line := range followed {
		if old := lines[i]; line.AllocationCents == old.AllocationCents && line.RecurringCents == old.RecurringCents {
			continue
		}
		err := q.SetBudgetLineAmounts(ctx, sqlc.SetBudgetLineAmountsParams{
			ID: line.ID, AllocationAmount: postgres.Numeric(&line.AllocationCents), RecurringAmount: postgres.Numeric(&line.RecurringCents),
		})
		if err != nil {
			return nil, err
		}
		out = append(out, cash.LineChange{
			HouseholdID: budget.HouseholdID, Budget: name, Month: month, Line: line.Name,
			BeforeCents: lines[i].AllocationCents, AfterCents: line.AllocationCents, RecurringCents: line.RecurringCents,
		})
		state := func(x cash.BudgetLine) budgets.LineState {
			return budgets.LineState{ID: x.ID, Name: x.Name, AllocationAmount: text(x.AllocationCents), RecurringAmount: text(x.RecurringCents),
				SortOrder: stored[i].SortOrder, Categories: codes[x.ID]}
		}
		before, after = append(before, state(lines[i])), append(after, state(line))
	}
	if !options.Record || len(out) == 0 {
		return out, nil
	}
	beforeJSON, err := json.Marshal(before)
	if err != nil {
		return nil, err
	}
	afterJSON, err := json.Marshal(after)
	if err != nil {
		return nil, err
	}
	_, err = q.InsertBudgetChange(ctx, sqlc.InsertBudgetChangeParams{
		BudgetID: budget.ID, Kind: string(budgets.ChangeRecurring), BeforeLines: beforeJSON, AfterLines: afterJSON, Reason: options.Reason, Actor: Actor,
	})
	return out, err
}

func text(cents int64) string {
	value, _ := postgres.Numeric(&cents).Value()
	amount, _ := value.(string)
	return amount
}

// Months says which transactions a budget's month gains and loses because they
// paid a bill that is budgeted in another month than that of their date.
type Months struct{ In, Out []int64 }

// PaymentMonths finds the payments of every cost that could touch a budget.
func PaymentMonths(ctx context.Context, q *sqlc.Queries, budgetID int64) (Months, error) {
	months := Months{In: []int64{}, Out: []int64{}}
	budget, err := q.GetBudgetById(ctx, budgetID)
	if err != nil {
		return months, err
	}
	rows, err := q.ListCostsAround(ctx, sqlc.ListCostsAroundParams{HouseholdID: budget.HouseholdID, UserID: budget.UserID})
	if err != nil || len(rows) == 0 {
		return months, err
	}
	costs, err := Costs(ctx, q, rows)
	if err != nil {
		return months, err
	}
	month := postgres.Day(budget.PeriodStart)
	// A bill of next month may have been paid in this one.
	until := month.AddMonths(2)
	since := month
	users, households, linked := []int64{}, []int64{}, []int64{}
	for _, cost := range costs {
		since = min(since, cost.FirstDueOn.AddMonths(-1))
		users = append(users, cost.UserID)
		if cost.HouseholdID != nil {
			households = append(households, *cost.HouseholdID)
		}
		for _, o := range cost.Occurrences {
			linked = append(linked, o.Payments...)
		}
	}
	first, last := since.Time(), until.Time()
	paid, err := q.ListPossiblePayments(ctx, sqlc.ListPossiblePaymentsParams{
		UserIds: users, HouseholdIds: households, Since: postgres.Instant(&first), Until: postgres.Instant(&last), LinkedIds: linked,
	})
	if err != nil {
		return months, err
	}
	transactions := make([]cash.Transaction, 0, len(paid))
	for _, row := range paid {
		transactions = append(transactions, Transaction(row))
	}
	for id, in := range cash.BudgetMonths(costs, transactions, until) {
		if in == month {
			months.In = append(months.In, id)
		} else {
			months.Out = append(months.Out, id)
		}
	}
	return months, nil
}

// Transaction is a stored transaction as the cash rules see it.
func Transaction(row sqlc.Transaction) cash.Transaction {
	t := cash.Transaction{
		ID: row.ID, AuthorID: row.AuthorID, HouseholdID: row.HouseholdID, CategoryID: row.CategoryID, AccountID: row.AccountID,
		// The column is a float; round to the cent as the budget report does.
		AmountCents: postgres.RoundCents(row.Amount), At: row.TransactionDate.Time, BudgetMonth: postgres.Day(row.BudgetMonth), RecordedAt: row.CreatedAt.Time,
	}
	if row.Description != nil {
		t.Description = *row.Description
	}
	return t
}
