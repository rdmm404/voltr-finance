package budgets

import (
	"context"
	"fmt"
	"math/big"
	"net/http"
	"strings"

	"rdmm404/voltr-finance/internal/api"
	appbudgets "rdmm404/voltr-finance/internal/app/budgets"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/httpapi"
)

// attribution records "api" when a client does not say who it is.
func attribution(by, reason string) appbudgets.Attribution {
	if strings.TrimSpace(by) == "" {
		by = "api"
	}
	return appbudgets.Attribution{Actor: by, Reason: reason}
}

// difference subtracts decimal strings exactly.
func difference(a, b string) (string, bool) {
	x, okA := new(big.Rat).SetString(a)
	y, okB := new(big.Rat).SetString(b)
	if !okA || !okB {
		return "", false
	}
	return x.Sub(x, y).FloatString(2), true
}

func (h *Handler) move(w http.ResponseWriter, request *http.Request) {
	budgetID, err := httpapi.ParsePathID(request, "id")
	if err != nil {
		httpapi.WriteValidationError(w, err.Error())
		return
	}
	var body api.MoveBudgetRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	ctx := request.Context()
	by := attribution(body.By, body.Reason)
	change, err := h.service.Move(ctx, appbudgets.MoveInput{
		BudgetID: budgetID, From: appbudgets.LineRef{ID: body.From.ID, Name: body.From.Name},
		To: appbudgets.LineRef{ID: body.To.ID, Name: body.To.Name}, Amount: body.Amount, Reason: by.Reason, Actor: by.Actor,
	})
	if err != nil {
		h.support.Fail(w, request, h.knownLines(ctx, budgetID, err))
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, h.moved(ctx, change))
}

// knownLines adds the budget's line names to "no such line".
func (h *Handler) knownLines(ctx context.Context, budgetID int64, err error) error {
	if apperrors.CodeOf(err) != apperrors.CodeBudgetLineNotFound {
		return err
	}
	report, reportErr := h.service.Report(ctx, budgetID)
	if reportErr != nil {
		return err
	}
	lines := make([]string, 0, len(report.Lines))
	for _, line := range report.Lines {
		lines = append(lines, fmt.Sprintf("%s (id %d)", line.Name, line.ID))
	}
	return apperrors.NotFound(apperrors.CodeBudgetLineNotFound,
		fmt.Sprintf("no such line in budget %d; its lines are: %s", budgetID, strings.Join(lines, ", ")), nil)
}

// moved describes a move that has been made. It never fails: an error here would
// invite the client to move the money again.
func (h *Handler) moved(ctx context.Context, change appbudgets.Change) api.BudgetMove {
	result := api.BudgetMove{
		ChangeID: change.ID, BudgetID: change.BudgetID, Reason: change.Reason, By: change.Actor, ChangedAt: change.ChangedAt,
	}
	spent := map[int64]string{}
	report, err := h.service.Report(ctx, change.BudgetID)
	if err == nil {
		for _, line := range report.Lines {
			spent[line.ID] = line.ActualAmount
		}
	}
	side := func(i int) api.MovedLine {
		if i >= len(change.Before) || i >= len(change.After) {
			return api.MovedLine{}
		}
		before, after := change.Before[i], change.After[i]
		line := api.MovedLine{ID: before.ID, Name: before.Name, AllocationBefore: before.AllocationAmount, AllocationAfter: after.AllocationAmount}
		if actual, ok := spent[before.ID]; ok {
			line.Spent = &actual
			if left, ok := difference(before.AllocationAmount, actual); ok {
				line.RemainingBefore = &left
			}
			if left, ok := difference(after.AllocationAmount, actual); ok {
				line.RemainingAfter = &left
			}
		}
		return line
	}
	result.From, result.To = side(0), side(1)
	result.Amount, _ = difference(result.From.AllocationBefore, result.From.AllocationAfter)
	return result
}

func (h *Handler) changes(w http.ResponseWriter, request *http.Request) {
	budgetID, err := httpapi.ParsePathID(request, "id")
	if err != nil {
		httpapi.WriteValidationError(w, err.Error())
		return
	}
	ctx := request.Context()
	items, err := h.service.ListChanges(ctx, budgetID)
	// No history may also mean no such budget.
	if err == nil && len(items) == 0 {
		_, err = h.service.Report(ctx, budgetID)
	}
	if err != nil {
		h.support.Fail(w, request, err)
		return
	}
	result := make([]api.BudgetChange, 0, len(items))
	for _, item := range items {
		result = append(result, api.BudgetChange{
			ID: item.ID, BudgetID: item.BudgetID, Kind: string(item.Kind), Before: lineStates(item.Before), After: lineStates(item.After),
			Reason: item.Reason, By: item.Actor, ChangedAt: item.ChangedAt,
		})
	}
	httpapi.WriteJSON(w, http.StatusOK, result)
}

func lineStates(items []appbudgets.LineState) []api.BudgetLineState {
	result := make([]api.BudgetLineState, 0, len(items))
	for _, item := range items {
		result = append(result, api.BudgetLineState{
			ID: item.ID, Name: item.Name, AllocationAmount: item.AllocationAmount, RecurringAmount: item.RecurringAmount, SortOrder: item.SortOrder,
			Categories: httpapi.NonNilSlice(item.Categories),
		})
	}
	return result
}
