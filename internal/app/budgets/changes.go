package budgets

import (
	"context"
	"fmt"
	"strings"
	"time"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
)

// Attribution says who changed a budget and why. Both are free text; only a move
// requires a reason.
type Attribution struct {
	Actor  string
	Reason string
}

func (a Attribution) trimmed() Attribution {
	return Attribution{Actor: strings.TrimSpace(a.Actor), Reason: strings.TrimSpace(a.Reason)}
}

// LineRef selects a line by id, or else by name, ignoring case.
type LineRef struct {
	ID   int64
	Name string
}

type MoveInput struct {
	BudgetID int64
	From     LineRef
	To       LineRef
	Amount   string
	Reason   string
	Actor    string
}

type ChangeKind string

const (
	ChangeMove        ChangeKind = "move"
	ChangeLineAdded   ChangeKind = "line_added"
	ChangeLineUpdated ChangeKind = "line_updated"
	ChangeLineDeleted ChangeKind = "line_deleted"
	// ChangeRecurring is a line following its bills and subscriptions.
	ChangeRecurring ChangeKind = "recurring"
)

// LineState is a budget line as it stood at one moment.
type LineState struct {
	ID               int64    `json:"id"`
	Name             string   `json:"name"`
	AllocationAmount string   `json:"allocationAmount"`
	RecurringAmount  string   `json:"recurringAmount,omitempty"`
	SortOrder        int32    `json:"sortOrder"`
	Categories       []string `json:"categories"` // codes
}

// Change is one recorded change. A move lists the source line, then the destination.
type Change struct {
	ID        int64
	BudgetID  int64
	Kind      ChangeKind
	Before    []LineState
	After     []LineState
	Reason    string
	Actor     string
	ChangedAt time.Time
}

// Move is the two new allocations a move results in.
type Move struct {
	FromLineID int64
	FromAmount string
	ToLineID   int64
	ToAmount   string
}

// Move shifts allocation between two lines of one budget. The total cannot
// change, and the source cannot drop below what is already spent on it.
func (s *Service) Move(ctx context.Context, input MoveInput) (Change, error) {
	if input.BudgetID == 0 {
		return Change{}, apperrors.Validation("budget id is required")
	}
	by := Attribution{Actor: input.Actor, Reason: input.Reason}.trimmed()
	if by.Reason == "" {
		return Change{}, apperrors.Validation("a reason is required")
	}
	amount, err := cents(input.Amount)
	if err != nil || amount <= 0 {
		return Change{}, apperrors.Validation("the amount must be positive with at most two decimal places")
	}
	change, err := s.repo.MoveAllocation(ctx, input.BudgetID, by, func(lines []ReportLineData) (Move, error) {
		return planMove(lines, input.From, input.To, amount)
	})
	if err != nil {
		return Change{}, apperrors.WrapInternal("move budget allocation", err)
	}
	return change, nil
}

// planMove decides a move from the budget's lines with what is spent on each.
func planMove(lines []ReportLineData, fromRef, toRef LineRef, amount int64) (Move, error) {
	from, err := findLine(lines, fromRef)
	if err != nil {
		return Move{}, err
	}
	to, err := findLine(lines, toRef)
	if err != nil {
		return Move{}, err
	}
	if from.ID == to.ID {
		return Move{}, apperrors.Validation("the two lines are the same")
	}
	var values [4]int64
	for i, value := range []string{from.AllocationAmount, from.ActualAmount, to.AllocationAmount, orZero(from.RecurringAmount)} {
		if values[i], err = cents(value); err != nil {
			return Move{}, apperrors.Internal(fmt.Errorf("invalid stored amount: %w", err))
		}
	}
	allocation, spent, destination, recurring := values[0], values[1], values[2], values[3]
	// Bills and subscriptions keep their part of a line.
	if recurring > max(spent, 0) && allocation-amount < recurring {
		return Move{}, apperrors.Conflict(apperrors.CodeBudgetConflict, fmt.Sprintf("only %s can be moved out of %s: %s of %s is for its bills and subscriptions",
			formatCents(allocation-recurring), from.Name, formatCents(recurring), formatCents(allocation)), nil)
	}
	// Refunds can make spending negative; an allocation still cannot go below zero.
	if floor := max(spent, 0); allocation-amount < floor {
		return Move{}, apperrors.Conflict(apperrors.CodeBudgetConflict, fmt.Sprintf("only %s can be moved out of %s: %s of %s is spent",
			formatCents(max(allocation-floor, 0)), from.Name, formatCents(spent), formatCents(allocation)), nil)
	}
	return Move{FromLineID: from.ID, FromAmount: formatCents(allocation - amount), ToLineID: to.ID, ToAmount: formatCents(destination + amount)}, nil
}

func orZero(amount string) string {
	if amount == "" {
		return "0"
	}
	return amount
}

func findLine(lines []ReportLineData, ref LineRef) (ReportLineData, error) {
	var found []ReportLineData
	name := strings.TrimSpace(ref.Name)
	for _, line := range lines {
		if (ref.ID != 0 && line.ID == ref.ID) || (ref.ID == 0 && name != "" && strings.EqualFold(line.Name, name)) {
			found = append(found, line)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return ReportLineData{}, apperrors.NotFound(apperrors.CodeBudgetLineNotFound, "no such line in this budget", nil)
	}
	return ReportLineData{}, apperrors.Validation("several lines are called " + name + ": use the line id")
}

// ListChanges returns a budget's history, newest first.
func (s *Service) ListChanges(ctx context.Context, budgetID int64) ([]Change, error) {
	if budgetID == 0 {
		return nil, apperrors.Validation("budget id is required")
	}
	changes, err := s.repo.ListChanges(ctx, budgetID)
	if err != nil {
		return nil, apperrors.WrapInternal("list budget changes", err)
	}
	if changes == nil {
		changes = []Change{}
	}
	return changes, nil
}
