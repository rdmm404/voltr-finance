package budgets

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
)

type Service struct{ repo Repository }

func NewService(repo Repository) *Service { return &Service{repo: repo} }

func (s *Service) GetMonthly(ctx context.Context, input MonthlyInput) (Budget, error) {
	start, end, err := validateMonthly(input)
	if err != nil {
		return Budget{}, err
	}
	budget, err := s.repo.FindMonthly(ctx, input.Owner, start, end)
	if err != nil {
		return Budget{}, apperrors.WrapInternal("get monthly budget", err)
	}
	return normalizeBudget(budget), nil
}

func (s *Service) EnsureMonthly(ctx context.Context, input MonthlyInput) (EnsureResult, error) {
	start, end, err := validateMonthly(input)
	if err != nil {
		return EnsureResult{}, err
	}
	existing, err := s.repo.FindMonthly(ctx, input.Owner, start, end)
	if err == nil {
		return EnsureResult{Budget: normalizeBudget(existing)}, nil
	}
	if !apperrors.IsKind(err, apperrors.KindNotFound) {
		return EnsureResult{}, apperrors.WrapInternal("find monthly budget", err)
	}

	created, err := s.repo.CreateMonthlyFromTemplate(ctx, CreateMonthlyFromTemplateInput{Owner: input.Owner, PeriodStart: start, PeriodEnd: end})
	if err != nil {
		if apperrors.IsKind(err, apperrors.KindConflict) {
			concurrent, findErr := s.repo.FindMonthly(ctx, input.Owner, start, end)
			if findErr == nil {
				return EnsureResult{Budget: normalizeBudget(concurrent)}, nil
			}
		}
		return EnsureResult{}, apperrors.WrapInternal("ensure monthly budget", err)
	}
	return EnsureResult{Budget: normalizeBudget(created), Created: true}, nil
}

func (s *Service) CreateLine(ctx context.Context, input CreateLineInput) (Line, error) {
	if input.BudgetID == 0 {
		return Line{}, apperrors.Validation("budget id is required")
	}
	name, err := lineName(input.Name)
	if err != nil {
		return Line{}, err
	}
	amount, err := amountString(input.AllocationAmount)
	if err != nil {
		return Line{}, err
	}
	input.Name, input.AllocationAmount, input.By = name, amount, input.By.trimmed()
	line, err := s.repo.CreateLineWithCategories(ctx, input)
	if err != nil {
		return Line{}, apperrors.WrapInternal("create budget line", err)
	}
	line.Categories = nonNilCategories(line.Categories)
	return line, nil
}

func (s *Service) UpdateLine(ctx context.Context, input UpdateLineInput) (Line, error) {
	if input.LineID == 0 {
		return Line{}, apperrors.Validation("budget line id is required")
	}
	if input.Name != nil {
		name, err := lineName(*input.Name)
		if err != nil {
			return Line{}, err
		}
		input.Name = &name
	}
	if input.AllocationAmount != nil {
		amount, err := amountString(*input.AllocationAmount)
		if err != nil {
			return Line{}, err
		}
		input.AllocationAmount = &amount
	}
	input.By = input.By.trimmed()
	line, err := s.repo.UpdateLineWithCategories(ctx, input)
	if err != nil {
		return Line{}, apperrors.WrapInternal("update budget line", err)
	}
	line.Categories = nonNilCategories(line.Categories)
	return line, nil
}

// DeleteLine removes a line and records who did it and why.
func (s *Service) DeleteLine(ctx context.Context, id int64, by Attribution) error {
	if id == 0 {
		return apperrors.Validation("budget line id is required")
	}
	return apperrors.WrapInternal("delete budget line", s.repo.DeleteLine(ctx, id, by.trimmed()))
}

func (s *Service) Report(ctx context.Context, budgetID int64) (Report, error) {
	if budgetID == 0 {
		return Report{}, apperrors.Validation("budget id is required")
	}
	snapshot, err := s.repo.LoadReportSnapshot(ctx, budgetID)
	if err != nil {
		return Report{}, apperrors.WrapInternal("load budget report snapshot", err)
	}

	lines := make([]ReportLine, 0, len(snapshot.Lines))
	lineByCategory := make(map[int64]int)
	totalAllocation, totalActual := int64(0), int64(0)
	for _, row := range snapshot.Lines {
		allocation, err := cents(row.AllocationAmount)
		if err != nil {
			return Report{}, apperrors.WrapInternal("calculate budget report", fmt.Errorf("invalid allocation amount: %w", err))
		}
		actual, err := cents(row.ActualAmount)
		if err != nil {
			return Report{}, apperrors.WrapInternal("calculate budget report", fmt.Errorf("invalid actual amount: %w", err))
		}
		totalAllocation += allocation
		totalActual += actual
		row.Line.Categories = nonNilCategories(row.Line.Categories)
		idx := len(lines)
		for _, category := range row.Line.Categories {
			lineByCategory[category.ID] = idx
		}
		lines = append(lines, ReportLine{
			Line:            row.Line,
			ActualAmount:    formatCents(actual),
			RemainingAmount: formatCents(allocation - actual),
			Bills:           []ReportBill{},
		})
	}

	type categoryGroup struct {
		category *Category
		expected int64
		actual   int64
		bills    []ReportBill
	}
	groups := map[int64]*categoryGroup{}
	billsExpected, billsActual := int64(0), int64(0)
	for _, raw := range snapshot.Bills {
		bill, expected, actual, err := buildReportBill(raw)
		if err != nil {
			return Report{}, apperrors.WrapInternal("calculate budget report", err)
		}
		billsExpected += expected
		billsActual += actual
		if bill.Category != nil {
			if lineIdx, ok := lineByCategory[bill.Category.ID]; ok {
				lines[lineIdx].Bills = append(lines[lineIdx].Bills, bill)
				continue
			}
		}
		key := int64(0)
		if bill.Category != nil {
			key = bill.Category.ID
		}
		group := groups[key]
		if group == nil {
			group = &categoryGroup{category: bill.Category}
			groups[key] = group
		}
		group.expected += expected
		group.actual += actual
		group.bills = append(group.bills, bill)
	}
	billCategories := make([]ReportBillCategory, 0, len(groups))
	for _, group := range groups {
		billCategories = append(billCategories, ReportBillCategory{
			Category:        group.category,
			ExpectedAmount:  formatCents(group.expected),
			ActualAmount:    formatCents(group.actual),
			RemainingAmount: formatCents(group.expected - group.actual),
			Bills:           group.bills,
		})
	}
	slices.SortFunc(billCategories, func(a, b ReportBillCategory) int {
		return compareOptionalCategories(a.Category, b.Category)
	})

	unmapped := nonNilUnmapped(snapshot.UnmappedTransactions)
	unmappedTotal := int64(0)
	for i := range unmapped {
		value, err := cents(unmapped[i].Amount)
		if err != nil {
			return Report{}, apperrors.WrapInternal("calculate budget report", fmt.Errorf("invalid unmapped amount: %w", err))
		}
		unmapped[i].Amount = formatCents(value)
		unmappedTotal += value
	}
	uncategorized, err := cents(snapshot.UncategorizedAmount)
	if err != nil {
		return Report{}, apperrors.WrapInternal("calculate budget report", fmt.Errorf("invalid uncategorized amount: %w", err))
	}
	budget := snapshot.Budget
	return Report{
		Budget:               BudgetSummary{ID: budget.ID, Owner: budget.Owner, PeriodStart: budget.PeriodStart, PeriodEnd: budget.PeriodEnd, SourceBudgetID: budget.SourceBudgetID},
		Lines:                lines,
		BillCategories:       billCategories,
		UnmappedTransactions: unmapped,
		Totals:               buildReportTotals(totalAllocation, totalActual, unmappedTotal, uncategorized, billsExpected, billsActual),
	}, nil
}

func (s *Service) DetailedMonthlyReport(ctx context.Context, input MonthlyInput) (DetailedReport, error) {
	start, end, err := validateMonthly(input)
	if err != nil {
		return DetailedReport{}, err
	}
	snapshot, err := s.repo.LoadDetailedMonthlySnapshot(ctx, input.Owner, start, end)
	if err != nil {
		return DetailedReport{}, apperrors.WrapInternal("load detailed monthly budget report snapshot", err)
	}

	lines := make([]DetailedReportLine, 0, len(snapshot.Lines))
	lineByCategory := make(map[int64]int)
	totalAllocation, totalActual := int64(0), int64(0)
	for _, row := range snapshot.Lines {
		allocation, err := cents(row.AllocationAmount)
		if err != nil {
			return DetailedReport{}, apperrors.WrapInternal("calculate detailed budget report", fmt.Errorf("invalid allocation amount: %w", err))
		}
		actual, err := cents(row.ActualAmount)
		if err != nil {
			return DetailedReport{}, apperrors.WrapInternal("calculate detailed budget report", fmt.Errorf("invalid actual amount: %w", err))
		}
		transactions, err := normalizeDetailedTransactions(row.Transactions)
		if err != nil {
			return DetailedReport{}, apperrors.WrapInternal("calculate detailed budget report", err)
		}
		totalAllocation += allocation
		totalActual += actual
		row.Line.Categories = nonNilCategories(row.Line.Categories)
		idx := len(lines)
		for _, category := range row.Line.Categories {
			lineByCategory[category.ID] = idx
		}
		lines = append(lines, DetailedReportLine{
			ReportLine:   ReportLine{Line: row.Line, ActualAmount: formatCents(actual), RemainingAmount: formatCents(allocation - actual), Bills: []ReportBill{}},
			Transactions: transactions,
			Bills:        []DetailedReportBill{},
		})
	}

	type detailedCategoryGroup struct {
		category *Category
		expected int64
		actual   int64
		bills    []DetailedReportBill
	}
	groups := map[int64]*detailedCategoryGroup{}
	billsExpected, billsActual := int64(0), int64(0)
	for _, raw := range snapshot.Bills {
		bill, expected, actual, err := buildReportBill(raw.ReportBillData)
		if err != nil {
			return DetailedReport{}, apperrors.WrapInternal("calculate detailed budget report", err)
		}
		transactions, err := normalizeDetailedTransactions(raw.Transactions)
		if err != nil {
			return DetailedReport{}, apperrors.WrapInternal("calculate detailed budget report", err)
		}
		detailedBill := DetailedReportBill{ReportBill: bill, Transactions: transactions}
		billsExpected += expected
		billsActual += actual
		if bill.Category != nil {
			if lineIdx, ok := lineByCategory[bill.Category.ID]; ok {
				lines[lineIdx].ReportLine.Bills = append(lines[lineIdx].ReportLine.Bills, bill)
				lines[lineIdx].Bills = append(lines[lineIdx].Bills, detailedBill)
				continue
			}
		}
		key := int64(0)
		if bill.Category != nil {
			key = bill.Category.ID
		}
		group := groups[key]
		if group == nil {
			group = &detailedCategoryGroup{category: bill.Category}
			groups[key] = group
		}
		group.expected += expected
		group.actual += actual
		group.bills = append(group.bills, detailedBill)
	}
	billCategories := make([]DetailedReportBillCategory, 0, len(groups))
	for _, group := range groups {
		billCategories = append(billCategories, DetailedReportBillCategory{
			Category:        group.category,
			ExpectedAmount:  formatCents(group.expected),
			ActualAmount:    formatCents(group.actual),
			RemainingAmount: formatCents(group.expected - group.actual),
			Bills:           group.bills,
		})
	}
	slices.SortFunc(billCategories, func(a, b DetailedReportBillCategory) int {
		return compareOptionalCategories(a.Category, b.Category)
	})

	unmapped, err := normalizeDetailedTransactions(snapshot.UnmappedTransactions)
	if err != nil {
		return DetailedReport{}, apperrors.WrapInternal("calculate detailed budget report", err)
	}
	unmappedTotal := int64(0)
	for _, transaction := range unmapped {
		value, _ := cents(transaction.Amount)
		unmappedTotal += value
	}
	uncategorized, err := cents(snapshot.UncategorizedAmount)
	if err != nil {
		return DetailedReport{}, apperrors.WrapInternal("calculate detailed budget report", fmt.Errorf("invalid uncategorized amount: %w", err))
	}
	budget := snapshot.Budget
	return DetailedReport{
		Budget:               BudgetSummary{ID: budget.ID, Owner: budget.Owner, PeriodStart: budget.PeriodStart, PeriodEnd: budget.PeriodEnd, SourceBudgetID: budget.SourceBudgetID},
		Lines:                lines,
		BillCategories:       billCategories,
		UnmappedTransactions: unmapped,
		Totals:               buildReportTotals(totalAllocation, totalActual, unmappedTotal, uncategorized, billsExpected, billsActual),
	}, nil
}

func buildReportBill(raw ReportBillData) (ReportBill, int64, int64, error) {
	expected, err := cents(raw.ExpectedAmount)
	if err != nil {
		return ReportBill{}, 0, 0, fmt.Errorf("invalid bill expected amount: %w", err)
	}
	actual, err := cents(raw.ActualAmount)
	if err != nil {
		return ReportBill{}, 0, 0, fmt.Errorf("invalid bill actual amount: %w", err)
	}
	return ReportBill{
		PlannedCostID:   raw.PlannedCostID,
		Name:            raw.Name,
		Kind:            raw.Kind,
		Category:        raw.Category,
		DueOn:           raw.DueOn,
		Date:            raw.Date,
		ExpectedAmount:  formatCents(expected),
		ActualAmount:    formatCents(actual),
		RemainingAmount: formatCents(expected - actual),
		Status:          raw.Status,
		PaidOn:          raw.PaidOn,
		Rough:           raw.Rough,
		Matched:         raw.Matched,
		TransactionIDs:  raw.TransactionIDs,
	}, expected, actual, nil
}

func buildReportTotals(totalAllocation, totalActual, unmappedTotal, uncategorized, billsExpected, billsActual int64) ReportTotals {
	combinedAllocation := totalAllocation + billsExpected
	combinedActual := totalActual + unmappedTotal + billsActual
	return ReportTotals{
		AllocationAmount:          formatCents(totalAllocation),
		ActualAmount:              formatCents(totalActual),
		RemainingAmount:           formatCents(totalAllocation - totalActual),
		UnmappedActualAmount:      formatCents(unmappedTotal),
		UncategorizedActualAmount: formatCents(uncategorized),
		BillsExpectedAmount:       formatCents(billsExpected),
		BillsActualAmount:         formatCents(billsActual),
		BillsRemainingAmount:      formatCents(billsExpected - billsActual),
		CombinedAllocationAmount:  formatCents(combinedAllocation),
		CombinedActualAmount:      formatCents(combinedActual),
		CombinedRemainingAmount:   formatCents(combinedAllocation - combinedActual),
	}
}

func compareOptionalCategories(a, b *Category) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}
	if cmp := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); cmp != 0 {
		return cmp
	}
	if a.ID < b.ID {
		return -1
	}
	if a.ID > b.ID {
		return 1
	}
	return 0
}

func normalizeDetailedTransactions(items []DetailedTransaction) ([]DetailedTransaction, error) {
	if items == nil {
		return []DetailedTransaction{}, nil
	}
	for i := range items {
		value, err := cents(items[i].Amount)
		if err != nil {
			return nil, fmt.Errorf("invalid transaction amount: %w", err)
		}
		items[i].Amount = formatCents(value)
	}
	return items, nil
}

func validateMonthly(input MonthlyInput) (time.Time, time.Time, error) {
	if (input.Owner.HouseholdID == nil) == (input.Owner.UserID == nil) {
		return time.Time{}, time.Time{}, apperrors.Validation("exactly one budget owner is required")
	}
	if input.Year < 1 {
		return time.Time{}, time.Time{}, apperrors.Validation("year must be greater than 0")
	}
	if input.Month < 1 || input.Month > 12 {
		return time.Time{}, time.Time{}, apperrors.Validation("month must be between 1 and 12")
	}
	start := time.Date(input.Year, time.Month(input.Month), 1, 0, 0, 0, 0, time.UTC)
	return start, start.AddDate(0, 1, -1), nil
}

func normalizeBudget(budget Budget) Budget {
	budget.Lines = nonNilLines(budget.Lines)
	for i := range budget.Lines {
		budget.Lines[i].Categories = nonNilCategories(budget.Lines[i].Categories)
	}
	return budget
}

func lineName(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", apperrors.Validation("budget line name is required")
	}
	return value, nil
}

func amountString(value string) (string, error) {
	parsed, err := cents(value)
	if err != nil || parsed < 0 {
		return "", apperrors.Validation("allocation amount must be a non-negative number with at most two decimal places")
	}
	return formatCents(parsed), nil
}

func cents(value string) (int64, error) {
	ratio, ok := new(big.Rat).SetString(strings.TrimSpace(value))
	if !ok {
		return 0, errors.New("invalid decimal")
	}
	ratio.Mul(ratio, big.NewRat(100, 1))
	if !ratio.IsInt() || !ratio.Num().IsInt64() {
		return 0, errors.New("amount has more than two decimal places or is out of range")
	}
	return ratio.Num().Int64(), nil
}

func formatCents(value int64) string {
	sign := ""
	if value < 0 {
		sign = "-"
		value = -value
	}
	return fmt.Sprintf("%s%d.%02d", sign, value/100, value%100)
}

func nonNilCategories(items []Category) []Category {
	if items == nil {
		return []Category{}
	}
	return items
}
func nonNilLines(items []Line) []Line {
	if items == nil {
		return []Line{}
	}
	return items
}
func nonNilUnmapped(items []UnmappedTransaction) []UnmappedTransaction {
	if items == nil {
		return []UnmappedTransaction{}
	}
	return items
}
