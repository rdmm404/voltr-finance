package webui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	appbudgets "rdmm404/voltr-finance/internal/app/budgets"
	apphouseholds "rdmm404/voltr-finance/internal/app/households"
	appusers "rdmm404/voltr-finance/internal/app/users"
)

type SemanticState string

const (
	StateNormal  SemanticState = "normal"
	StateWarning SemanticState = "warning"
	StateDanger  SemanticState = "danger"
)

type PageView struct {
	Month, MonthValue, PreviousURL, NextURL string
	UserID, HouseholdID                     int64
	Users                                   []appusers.User
	Households                              []apphouseholds.Household
	Combined                                SummaryView
	Personal, Household                     ScopeView
	AllEmpty                                bool
	Cash                                    *CashView // nil leaves the panel out
}

type SummaryView struct {
	Allocation, Spent, Remaining, Unmapped string
	Progress                               string
	State                                  SemanticState
	HasBills                               bool
	ManualAllocation, ManualSpent          string
	BillsExpected, BillsActual             string
}

type ScopeView struct {
	Label, OwnerName string
	Empty            bool
	Summary          SummaryView
	Lines            []LineView
	BillGroups       []BillGroupView
	Unmapped         []TransactionView
}

type LineView struct {
	Name, Allocation, Actual, Remaining, Progress string
	State                                         SemanticState
	Categories                                    string
	Transactions                                  []TransactionView
	Bills                                         []BillView
}

type BillGroupView struct {
	Category, Expected, Actual, Remaining, Progress string
	State                                           SemanticState
	Bills                                           []BillView
}

type BillView struct {
	Name, Kind, Category, DueLabel, Expected, Actual, Remaining string
	Status, StatusLabel                                         string
	State                                                       SemanticState
	Rough                                                       bool
	Transactions                                                []TransactionView
}

type TransactionView struct {
	ID                                                     int64
	Date, Amount, Description, Notes, Category, AuthorName string
}

func mapScope(report appbudgets.DetailedReport, label, ownerName string) (ScopeView, error) {
	allocation, err := moneyCents(report.Totals.AllocationAmount)
	if err != nil {
		return ScopeView{}, err
	}
	mapped, err := moneyCents(report.Totals.ActualAmount)
	if err != nil {
		return ScopeView{}, err
	}
	unmapped, err := moneyCents(report.Totals.UnmappedActualAmount)
	if err != nil {
		return ScopeView{}, err
	}
	billsExpected, err := optionalMoneyCents(report.Totals.BillsExpectedAmount)
	if err != nil {
		return ScopeView{}, err
	}
	billsActual, err := optionalMoneyCents(report.Totals.BillsActualAmount)
	if err != nil {
		return ScopeView{}, err
	}

	view := ScopeView{
		Label:      label,
		OwnerName:  ownerName,
		Lines:      make([]LineView, 0, len(report.Lines)),
		BillGroups: make([]BillGroupView, 0, len(report.BillCategories)),
		Unmapped:   mapTransactions(report.UnmappedTransactions),
	}

	hasBills := len(report.BillCategories) > 0 || billsExpected != 0 || billsActual != 0
	for _, line := range report.Lines {
		lineAllocation, err := moneyCents(line.AllocationAmount)
		if err != nil {
			return ScopeView{}, err
		}
		actual, err := moneyCents(line.ActualAmount)
		if err != nil {
			return ScopeView{}, err
		}
		remaining := lineAllocation - actual
		percentage := progressPercent(actual, lineAllocation)
		categories := make([]string, 0, len(line.Categories))
		for _, category := range line.Categories {
			categories = append(categories, category.Name)
		}
		bills, err := mapBills(line.Bills)
		if err != nil {
			return ScopeView{}, err
		}
		if len(bills) > 0 {
			hasBills = true
		}
		view.Lines = append(view.Lines, LineView{
			Name: line.Name, Allocation: formatCAD(lineAllocation), Actual: formatCAD(actual), Remaining: formatCAD(remaining),
			Progress: strconv.FormatInt(percentage, 10), State: varianceState(remaining, actual, lineAllocation),
			Categories: strings.Join(categories, ", "), Transactions: mapTransactions(line.Transactions),
			Bills: bills,
		})
	}

	for _, group := range report.BillCategories {
		expected, err := moneyCents(group.ExpectedAmount)
		if err != nil {
			return ScopeView{}, err
		}
		actual, err := moneyCents(group.ActualAmount)
		if err != nil {
			return ScopeView{}, err
		}
		bills, err := mapBills(group.Bills)
		if err != nil {
			return ScopeView{}, err
		}
		name := "Uncategorized"
		if group.Category != nil && strings.TrimSpace(group.Category.Name) != "" {
			name = group.Category.Name
		}
		remaining := expected - actual
		view.BillGroups = append(view.BillGroups, BillGroupView{
			Category:  name,
			Expected:  formatCAD(expected),
			Actual:    formatCAD(actual),
			Remaining: formatCAD(remaining),
			Progress:  strconv.FormatInt(progressPercent(actual, expected), 10),
			State:     billState(remaining, ""),
			Bills:     bills,
		})
	}

	manualSpent := mapped + unmapped
	totalAllocation := allocation + billsExpected
	totalSpent := manualSpent + billsActual
	totalRemaining := totalAllocation - totalSpent
	view.Summary = summaryWithBills(totalAllocation, totalSpent, totalRemaining, unmapped, hasBills, allocation, manualSpent, billsExpected, billsActual)
	return view, nil
}

func mapBills(items []appbudgets.DetailedReportBill) ([]BillView, error) {
	result := make([]BillView, 0, len(items))
	for _, item := range items {
		expected, err := moneyCents(item.ExpectedAmount)
		if err != nil {
			return nil, err
		}
		actual, err := moneyCents(item.ActualAmount)
		if err != nil {
			return nil, err
		}
		remaining := expected - actual
		category := "Uncategorized"
		if item.Category != nil && strings.TrimSpace(item.Category.Name) != "" {
			category = item.Category.Name
		}
		dueLabel := item.Date.Format("Jan 2")
		statusLabel := "Due " + dueLabel
		switch item.Status {
		case "paid":
			if item.PaidOn != nil {
				statusLabel = "Paid " + item.PaidOn.Format("Jan 2")
			} else {
				statusLabel = "Paid"
			}
		case "partly_paid":
			statusLabel = "Partly paid"
		}
		result = append(result, BillView{
			Name:         item.Name,
			Kind:         item.Kind,
			Category:     category,
			DueLabel:     dueLabel,
			Expected:     formatCAD(expected),
			Actual:       formatCAD(actual),
			Remaining:    formatCAD(remaining),
			Status:       item.Status,
			StatusLabel:  statusLabel,
			State:        billState(remaining, item.Status),
			Rough:        item.Rough,
			Transactions: mapTransactions(item.Transactions),
		})
	}
	return result, nil
}

func billState(remaining int64, status string) SemanticState {
	if remaining < 0 {
		return StateDanger
	}
	if status == "partly_paid" {
		return StateWarning
	}
	return StateNormal
}

func combineScopes(scopes ...ScopeView) SummaryView {
	var allocation, spent, remaining, unmapped int64
	var manualAllocation, manualSpent, billsExpected, billsActual int64
	hasBills := false
	for _, scope := range scopes {
		if scope.Empty {
			continue
		}
		s := scope.Summary
		alloc := mustMoneyCents(s.Allocation)
		sp := mustMoneyCents(s.Spent)
		allocation += alloc
		spent += sp
		remaining += mustMoneyCents(s.Remaining)
		unmapped += mustMoneyCents(s.Unmapped)
		if s.HasBills {
			hasBills = true
			manualAllocation += mustMoneyCents(s.ManualAllocation)
			manualSpent += mustMoneyCents(s.ManualSpent)
			billsExpected += mustMoneyCents(s.BillsExpected)
			billsActual += mustMoneyCents(s.BillsActual)
		} else {
			manualAllocation += alloc
			manualSpent += sp
		}
	}
	return summaryWithBills(allocation, spent, remaining, unmapped, hasBills, manualAllocation, manualSpent, billsExpected, billsActual)
}

func summary(allocation, spent, remaining, unmapped int64) SummaryView {
	return summaryWithBills(allocation, spent, remaining, unmapped, false, allocation, spent, 0, 0)
}

func summaryWithBills(allocation, spent, remaining, unmapped int64, hasBills bool, manualAllocation, manualSpent, billsExpected, billsActual int64) SummaryView {
	view := SummaryView{
		Allocation: formatCAD(allocation), Spent: formatCAD(spent), Remaining: formatCAD(remaining), Unmapped: formatCAD(unmapped),
		Progress: strconv.FormatInt(progressPercent(spent, allocation), 10), State: varianceState(remaining, spent, allocation),
		HasBills: hasBills,
	}
	if hasBills {
		view.ManualAllocation = formatCAD(manualAllocation)
		view.ManualSpent = formatCAD(manualSpent)
		view.BillsExpected = formatCAD(billsExpected)
		view.BillsActual = formatCAD(billsActual)
	}
	return view
}

func progressPercent(actual, total int64) int64 {
	if total <= 0 {
		return 0
	}
	percentage := actual * 100 / total
	if percentage < 0 {
		return 0
	}
	return percentage
}

func varianceState(remaining, spent, allocation int64) SemanticState {
	if remaining < 0 {
		return StateDanger
	}
	if allocation > 0 && spent*100 >= allocation*80 {
		return StateWarning
	}
	return StateNormal
}

func mapTransactions(items []appbudgets.DetailedTransaction) []TransactionView {
	result := make([]TransactionView, 0, len(items))
	for _, item := range items {
		view := TransactionView{ID: item.ID, Date: item.TransactionDate.Format("Jan 2, 2006"), Amount: formatCAD(mustMoneyCents(item.Amount)), AuthorName: item.Author.Name, Description: "No description", Category: "Uncategorized"}
		if item.Description != nil && strings.TrimSpace(*item.Description) != "" {
			view.Description = *item.Description
		}
		if item.Notes != nil {
			view.Notes = *item.Notes
		}
		if item.Category != nil {
			view.Category = item.Category.Name
		}
		result = append(result, view)
	}
	return result
}

func optionalMoneyCents(value string) (int64, error) {
	if strings.TrimSpace(value) == "" {
		return 0, nil
	}
	return moneyCents(value)
}

func moneyCents(value string) (int64, error) {
	value = strings.TrimSpace(strings.TrimSuffix(value, " CAD"))
	value = strings.ReplaceAll(value, ",", "")
	negative := strings.HasPrefix(value, "-")
	value = strings.TrimPrefix(value, "-")
	value = strings.TrimPrefix(value, "$")
	parts := strings.Split(value, ".")
	if len(parts) > 2 || len(parts) == 0 {
		return 0, fmt.Errorf("invalid money %q", value)
	}
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid money %q: %w", value, err)
	}
	fraction := int64(0)
	if len(parts) == 2 {
		if len(parts[1]) > 2 {
			return 0, fmt.Errorf("invalid money precision %q", value)
		}
		fractionText := parts[1] + strings.Repeat("0", 2-len(parts[1]))
		fraction, err = strconv.ParseInt(fractionText, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid money %q: %w", value, err)
		}
	}
	result := whole*100 + fraction
	if negative {
		result = -result
	}
	return result, nil
}

func mustMoneyCents(value string) int64 { result, _ := moneyCents(value); return result }

func formatCAD(cents int64) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	whole := strconv.FormatInt(cents/100, 10)
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	return fmt.Sprintf("%s$%s.%02d", sign, whole, cents%100)
}

var _ = time.Local
