package budgets

import (
	"context"
	"time"
)

// Repository exposes use-case-level persistence operations. Implementations own
// transaction boundaries, locking, aggregate loading, and join-table mechanics.
type Repository interface {
	FindMonthly(context.Context, Owner, time.Time, time.Time) (Budget, error)
	CreateMonthlyFromTemplate(context.Context, CreateMonthlyFromTemplateInput) (Budget, error)
	CreateLineWithCategories(context.Context, CreateLineInput) (Line, error)
	UpdateLineWithCategories(context.Context, UpdateLineInput) (Line, error)
	DeleteLine(context.Context, int64, Attribution) error
	// MoveAllocation locks the budget, asks plan for the new allocations given
	// each line's spending, applies and records them in one transaction.
	MoveAllocation(ctx context.Context, budgetID int64, by Attribution, plan func([]ReportLineData) (Move, error)) (Change, error)
	ListChanges(context.Context, int64) ([]Change, error)
	LoadReportSnapshot(context.Context, int64) (ReportSnapshot, error)
	LoadDetailedMonthlySnapshot(context.Context, Owner, time.Time, time.Time) (DetailedReportSnapshot, error)
}
