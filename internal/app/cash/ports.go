package cash

import (
	"context"
	"time"
)

// Rows names what Repository.Lock holds.
type Rows int

const (
	AccountRows Rows = iota
	IncomeSourceRows
	PlannedCostRows
	SettingsRows
)

// Repository is scoped by user in every call: an id belonging to someone else is
// not found.
type Repository interface {
	// Atomically runs writes and the reads that validate them as one unit.
	Atomically(context.Context, func(Repository) error) error
	// Lock holds the user's rows of one kind until Atomically ends. Every write
	// that reads a row and saves it back locks first, or two of them overlap and
	// one is silently lost.
	Lock(ctx context.Context, userID int64, rows Rows) error
	// Load returns one consistent snapshot as it stood at now. It never writes.
	Load(ctx context.Context, userID int64, householdIDs []int64, now time.Time) (Snapshot, error)

	ListAccounts(ctx context.Context, userID int64) ([]Account, error)
	InsertAccount(ctx context.Context, userID int64, account Account) (Account, error)
	UpdateAccount(ctx context.Context, userID int64, account Account) error
	// InsertReading adds an opening, check or value. Readings are never changed.
	InsertReading(ctx context.Context, userID int64, reading Reading) error
	// ListReadings returns every account's, oldest first.
	ListReadings(ctx context.Context, userID int64) ([]Reading, error)
	// SaveAdjustment replaces the accepted difference of a check; zero removes it.
	SaveAdjustment(ctx context.Context, userID, readingID, cents int64, reason string) error

	InsertTransfer(ctx context.Context, userID int64, transfer Transfer) (Transfer, error)
	ListTransfers(ctx context.Context, userID int64) ([]Transfer, error) // newest first
	DeleteTransfer(ctx context.Context, userID, id int64) error

	InsertCheckpoint(ctx context.Context, userID int64, completeThrough Date) error
	ListCheckpoints(ctx context.Context, userID int64) ([]Checkpoint, error)

	// ListIncomeSources includes every stored paycheque.
	ListIncomeSources(ctx context.Context, userID int64) ([]IncomeSource, error)
	InsertIncomeSource(ctx context.Context, userID int64, source IncomeSource) (IncomeSource, error)
	UpdateIncomeSource(ctx context.Context, userID int64, source IncomeSource) error
	// SavePayroll replaces the payroll of one of the user's sources.
	SavePayroll(ctx context.Context, sourceID int64, payroll Payroll) error
	// SavePaycheque inserts or replaces the row for (source, PayOn).
	SavePaycheque(ctx context.Context, userID, sourceID int64, pay Paycheque) error
	DeletePaycheque(ctx context.Context, userID, sourceID int64, payOn Date) error

	// ListPlannedCosts includes every touched occurrence.
	ListPlannedCosts(ctx context.Context, userID int64) ([]PlannedCost, error)
	InsertPlannedCost(ctx context.Context, userID int64, cost PlannedCost) (PlannedCost, error)
	// UpdatePlannedCost replaces the cost with its names and prices.
	UpdatePlannedCost(ctx context.Context, userID int64, cost PlannedCost) error
	// SaveOccurrence replaces the due date with the payments linked to it.
	SaveOccurrence(ctx context.Context, userID, costID int64, occurrence Occurrence) error
	DeleteOccurrence(ctx context.Context, userID, costID int64, dueOn Date) error
	// SetUnlinked records that a transaction does not pay a cost, or forgets it.
	SetUnlinked(ctx context.Context, userID, costID, transactionID int64, unlinked bool) error

	// SyncBudgets brings budgets in line with the bills and subscriptions due in
	// their months, and records what changed.
	SyncBudgets(ctx context.Context, userID int64, sync BudgetSync) ([]LineChange, error)

	// ListSpending returns the user's own live transactions since a day.
	ListSpending(ctx context.Context, userID int64, since Date) ([]Transaction, error)
	// FindTransaction returns a live transaction the user wrote or shares through a household.
	FindTransaction(ctx context.Context, userID, transactionID int64) (Transaction, error)
	ResolveCategory(ctx context.Context, id *int64, code string) (int64, error)
	IsHouseholdMember(ctx context.Context, userID, householdID int64) (bool, error)

	GetSettings(ctx context.Context, userID int64) (Settings, error)
	SaveSettings(ctx context.Context, userID int64, settings Settings) error
}
