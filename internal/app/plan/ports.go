package plan

import (
	"context"
	"time"

	"rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
)

const (
	CodeNotFound apperrors.Code = "plan_not_found"
	CodeConflict apperrors.Code = "plan_conflict"
)

// PaySource is the part of a cash income source that payroll is run on.
type PaySource struct {
	Name      string
	Frequency cash.Frequency
	AnchorOn  cash.Date
	SecondDay int
	EndsOn    cash.Date
}

// SourcePayroll is a payroll with the income source it belongs to.
type SourcePayroll struct {
	Payroll
	Source PaySource
}

// Data is everything stored about one user's plan, plus the payrolls shared
// with them.
type Data struct {
	Goals         []Goal
	Earmarks      []Earmark
	FollowCosts   []FollowCost
	Prerequisites []Prerequisite
	Payrolls      []SourcePayroll
	Facts         Facts
	Scenarios     []Scenario
}

// Repository stores the plan. Every write is scoped to the user who owns the row.
type Repository interface {
	// Atomically runs fn in one database transaction that also covers the cash
	// side, so a document can change both or neither.
	Atomically(ctx context.Context, fn func(Repository, cash.Repository) error) error
	Cash() cash.Repository
	Load(ctx context.Context, userID int64, householdIDs []int64) (Data, error)

	// SaveGoal inserts when the id is zero. It replaces the goal's parts.
	SaveGoal(ctx context.Context, userID int64, goal Goal) (int64, error)
	DeleteGoal(ctx context.Context, userID, goalID int64) error
	// LockGoal holds a goal until the transaction ends, so that two writers
	// cannot both act on the same earmarks.
	LockGoal(ctx context.Context, userID, goalID int64) error
	InsertEarmark(ctx context.Context, earmark Earmark) error
	SaveFollowCost(ctx context.Context, userID int64, cost FollowCost) (int64, error)
	DeleteFollowCost(ctx context.Context, userID, id int64) error
	SetPrerequisites(ctx context.Context, goalID int64, costIDs []int64) error
	// SavePayroll replaces the payroll and its rows.
	SavePayroll(ctx context.Context, payroll Payroll) error
	// SaveFacts replaces every group.
	SaveFacts(ctx context.Context, userID int64, facts Facts) error
	SaveScenario(ctx context.Context, userID int64, scenario Scenario) (int64, error)
	DeleteScenario(ctx context.Context, userID, id int64) error

	// SaveBaseline returns zero when an automatic one is already there.
	SaveBaseline(ctx context.Context, userID int64, baseline Baseline) (int64, error)
	ListBaselines(ctx context.Context, userID int64) ([]Baseline, error)
	// HasBaseline reports one of an origin taken on a day or later.
	HasBaseline(ctx context.Context, userID int64, origin Origin, since cash.Date) (bool, error)
	// Users are those with a goal still to reach.
	Users(ctx context.Context) ([]User, error)

	// CategoryCodes maps category ids to their codes.
	CategoryCodes(ctx context.Context) (map[int64]string, error)
	TaxTables(ctx context.Context) (map[int]forecast.TaxTable, error)
	// Transactions are the user's personal ones and their households', from
	// since up to before.
	Transactions(ctx context.Context, userID int64, householdIDs []int64, since, before time.Time) ([]cash.Transaction, error)
}
