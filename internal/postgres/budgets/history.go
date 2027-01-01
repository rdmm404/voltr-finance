package budgets

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/jackc/pgx/v5"

	appbudgets "rdmm404/voltr-finance/internal/app/budgets"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/database/sqlc"
	"rdmm404/voltr-finance/internal/postgres/recurring"
)

func (r *Repository) MoveAllocation(ctx context.Context, budgetID int64, by appbudgets.Attribution, plan func([]appbudgets.ReportLineData) (appbudgets.Move, error)) (appbudgets.Change, error) {
	return withTransaction(ctx, r.pool, pgx.TxOptions{}, func(q *sqlc.Queries) (appbudgets.Change, error) {
		if _, err := q.LockBudgetForUpdate(ctx, budgetID); err != nil {
			return appbudgets.Change{}, mapBudgetError(err)
		}
		// The same actuals as the report.
		bills, err := recurring.PaymentMonths(ctx, q, budgetID)
		if err != nil {
			return appbudgets.Change{}, mapBudgetError(err)
		}
		lines, err := listReportLines(ctx, q, budgetID, bills)
		if err != nil {
			return appbudgets.Change{}, err
		}
		move, err := plan(lines)
		if err != nil {
			return appbudgets.Change{}, err
		}
		var before, after []appbudgets.LineState
		for _, target := range []struct {
			id     int64
			amount string
		}{{move.FromLineID, move.FromAmount}, {move.ToLineID, move.ToAmount}} {
			existing, err := loadLineByID(ctx, q, target.id)
			if err != nil {
				return appbudgets.Change{}, err
			}
			row, err := updateLine(ctx, q, appbudgets.UpdateLineInput{LineID: target.id, AllocationAmount: &target.amount})
			if err != nil {
				return appbudgets.Change{}, err
			}
			updated, err := loadLine(ctx, q, row)
			if err != nil {
				return appbudgets.Change{}, err
			}
			before, after = append(before, state(existing)), append(after, state(updated))
		}
		return record(ctx, q, budgetID, appbudgets.ChangeMove, before, after, by)
	})
}

func (r *Repository) ListChanges(ctx context.Context, budgetID int64) ([]appbudgets.Change, error) {
	q := sqlc.New(r.pool)
	if _, err := q.GetBudgetById(ctx, budgetID); err != nil {
		return nil, mapBudgetError(err)
	}
	rows, err := q.ListBudgetChanges(ctx, budgetID)
	if err != nil {
		return nil, mapBudgetError(err)
	}
	items := make([]appbudgets.Change, 0, len(rows))
	for _, row := range rows {
		item, err := mapChange(row)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func loadLineByID(ctx context.Context, q *sqlc.Queries, id int64) (appbudgets.Line, error) {
	row, err := q.GetBudgetLineById(ctx, id)
	if err != nil {
		return appbudgets.Line{}, mapLineError(err)
	}
	line, err := mapLine(row)
	if err != nil {
		return appbudgets.Line{}, err
	}
	return loadLine(ctx, q, line)
}

// lockLine locks the line's budget, then reads the line as it now stands.
func lockLine(ctx context.Context, q *sqlc.Queries, id int64) (appbudgets.Line, error) {
	row, err := q.GetBudgetLineById(ctx, id)
	if err != nil {
		return appbudgets.Line{}, mapLineError(err)
	}
	if _, err := q.LockBudgetForUpdate(ctx, row.BudgetID); err != nil {
		return appbudgets.Line{}, mapBudgetError(err)
	}
	return loadLineByID(ctx, q, id)
}

func state(line appbudgets.Line) appbudgets.LineState {
	codes := []string{}
	for _, category := range line.Categories {
		codes = append(codes, category.Code)
	}
	slices.Sort(codes)
	return appbudgets.LineState{ID: line.ID, Name: line.Name, AllocationAmount: line.AllocationAmount, RecurringAmount: line.RecurringAmount, SortOrder: line.SortOrder, Categories: codes}
}

func record(ctx context.Context, q *sqlc.Queries, budgetID int64, kind appbudgets.ChangeKind, before, after []appbudgets.LineState, by appbudgets.Attribution) (appbudgets.Change, error) {
	encode := func(lines []appbudgets.LineState) ([]byte, error) {
		if lines == nil {
			lines = []appbudgets.LineState{}
		}
		return json.Marshal(lines)
	}
	beforeJSON, err := encode(before)
	if err != nil {
		return appbudgets.Change{}, apperrors.Internal(err)
	}
	afterJSON, err := encode(after)
	if err != nil {
		return appbudgets.Change{}, apperrors.Internal(err)
	}
	row, err := q.InsertBudgetChange(ctx, sqlc.InsertBudgetChangeParams{
		BudgetID: budgetID, Kind: string(kind), BeforeLines: beforeJSON, AfterLines: afterJSON, Reason: by.Reason, Actor: by.Actor,
	})
	if err != nil {
		return appbudgets.Change{}, mapBudgetError(err)
	}
	return mapChange(row)
}

func mapChange(row sqlc.BudgetChange) (appbudgets.Change, error) {
	change := appbudgets.Change{
		ID: row.ID, BudgetID: row.BudgetID, Kind: appbudgets.ChangeKind(row.Kind),
		Reason: row.Reason, Actor: row.Actor, ChangedAt: row.CreatedAt.Time,
	}
	if err := json.Unmarshal(row.BeforeLines, &change.Before); err != nil {
		return change, apperrors.Internal(err)
	}
	if err := json.Unmarshal(row.AfterLines, &change.After); err != nil {
		return change, apperrors.Internal(err)
	}
	return change, nil
}
