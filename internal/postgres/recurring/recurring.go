// Package recurring reads stored planned costs and matches recurring bill
// payments for budget reports, using the same rules as the cash position.
package recurring

import (
	"context"
	"fmt"

	"rdmm404/voltr-finance/internal/app/cash"
	"rdmm404/voltr-finance/internal/database/sqlc"
	"rdmm404/voltr-finance/internal/postgres"
)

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

// MonthData describes how planned costs touch a budget's month.
//
// RecurringIDs are every transaction paying a recurring bill (excluded from
// manual budget lines and unmapped spending). CostIn and CostOut are
// transactions paying one-off costs whose budget month is / is not this
// budget's month. Bills are the recurring bill occurrences budgeted in this
// month for this budget's owner.
type MonthData struct {
	RecurringIDs []int64
	CostIn       []int64
	CostOut      []int64
	Bills        []cash.MonthlyBill
}

// ForBudget loads recurring bills and cost-payment exclusions for one budget.
func ForBudget(ctx context.Context, q *sqlc.Queries, budgetID int64) (MonthData, error) {
	data := MonthData{RecurringIDs: []int64{}, CostIn: []int64{}, CostOut: []int64{}, Bills: []cash.MonthlyBill{}}
	budget, err := q.GetBudgetById(ctx, budgetID)
	if err != nil {
		return data, err
	}
	rows, err := q.ListCostsAround(ctx, sqlc.ListCostsAroundParams{HouseholdID: budget.HouseholdID, UserID: budget.UserID})
	if err != nil || len(rows) == 0 {
		return data, err
	}
	costs, err := Costs(ctx, q, rows)
	if err != nil {
		return data, err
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
		return data, err
	}
	transactions := make([]cash.Transaction, 0, len(paid))
	for _, row := range paid {
		item, err := Transaction(row)
		if err != nil {
			return data, err
		}
		transactions = append(transactions, item)
	}
	matched := cash.MatchMonth(costs, transactions, month, until, budget.HouseholdID, budget.UserID)
	data.RecurringIDs = matched.RecurringTransactionIDs
	data.Bills = matched.Bills
	for id, in := range matched.OneOffMonths {
		if in == month {
			data.CostIn = append(data.CostIn, id)
		} else {
			data.CostOut = append(data.CostOut, id)
		}
	}
	return data, nil
}

// Transaction is a stored transaction as the cash rules see it.
func Transaction(row sqlc.Transaction) (cash.Transaction, error) {
	cents, err := postgres.Cents(row.Amount)
	if err != nil {
		return cash.Transaction{}, err
	}
	t := cash.Transaction{
		ID: row.ID, AuthorID: row.AuthorID, HouseholdID: row.HouseholdID, CategoryID: row.CategoryID, AccountID: row.AccountID,
		AmountCents: cents, At: row.TransactionDate.Time, BudgetMonth: postgres.Day(row.BudgetMonth), RecordedAt: row.CreatedAt.Time,
	}
	if row.Description != nil {
		t.Description = *row.Description
	}
	return t, nil
}
