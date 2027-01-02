package api

import "time"

type MonthlyBudgetQuery struct {
	HouseholdID *int64 `query:"householdId"`
	UserID      *int64 `query:"userId"`
	Year        int    `query:"year"`
	Month       int    `query:"month"`
}

type EnsureMonthlyBudgetRequest struct {
	HouseholdID *int64 `json:"householdId,omitempty"`
	UserID      *int64 `json:"userId,omitempty"`
	Year        int    `json:"year"`
	Month       int    `json:"month"`
}

type Budget struct {
	ID             int64        `json:"id"`
	HouseholdID    *int64       `json:"householdId,omitempty"`
	UserID         *int64       `json:"userId,omitempty"`
	PeriodStart    time.Time    `json:"periodStart"`
	PeriodEnd      time.Time    `json:"periodEnd"`
	SourceBudgetID *int64       `json:"sourceBudgetId,omitempty"`
	Lines          []BudgetLine `json:"lines"`
}

type BudgetLine struct {
	ID               int64         `json:"id"`
	BudgetID         int64         `json:"budgetId"`
	Name             string        `json:"name"`
	AllocationAmount string        `json:"allocationAmount"`
	SortOrder        int32         `json:"sortOrder"`
	Categories       []CategoryRef `json:"categories"`
}

type CreateBudgetLineRequest struct {
	Name             string   `json:"name"`
	AllocationAmount string   `json:"allocationAmount"`
	CategoryIDs      []int64  `json:"categoryIds,omitempty"`
	CategoryCodes    []string `json:"categoryCodes,omitempty"`
	SortOrder        *int32   `json:"sortOrder,omitempty"`
	// Who changed the budget and why, recorded in its history. By defaults to "api".
	Reason string `json:"reason,omitempty"`
	By     string `json:"by,omitempty"`
}

type UpdateBudgetLineRequest struct {
	Name             *string   `json:"name,omitempty"`
	AllocationAmount *string   `json:"allocationAmount,omitempty"`
	CategoryIDs      *[]int64  `json:"categoryIds,omitempty"`
	CategoryCodes    *[]string `json:"categoryCodes,omitempty"`
	SortOrder        *int32    `json:"sortOrder,omitempty"`
	// Who changed the budget and why, recorded in its history. By defaults to "api".
	Reason string `json:"reason,omitempty"`
	By     string `json:"by,omitempty"`
}

type BudgetReport struct {
	Budget               BudgetSummary               `json:"budget"`
	Lines                []BudgetReportLine          `json:"lines"`
	BillCategories       []BudgetReportBillCategory  `json:"billCategories"`
	UnmappedTransactions []BudgetUnmappedTransaction `json:"unmappedTransactions"`
	Totals               BudgetReportTotals          `json:"totals"`
}

type BudgetSummary struct {
	ID             int64     `json:"id"`
	HouseholdID    *int64    `json:"householdId,omitempty"`
	UserID         *int64    `json:"userId,omitempty"`
	PeriodStart    time.Time `json:"periodStart"`
	PeriodEnd      time.Time `json:"periodEnd"`
	SourceBudgetID *int64    `json:"sourceBudgetId,omitempty"`
}

// BudgetReportBill is a recurring bill or subscription occurrence budgeted in
// this month.
type BudgetReportBill struct {
	PlannedCostID   int64        `json:"plannedCostId"`
	Name            string       `json:"name"`
	Kind            string       `json:"kind"` // bill or subscription
	Category        *CategoryRef `json:"category,omitempty"`
	DueOn           string       `json:"dueOn"` // YYYY-MM-DD
	Date            string       `json:"date"`  // YYYY-MM-DD (moved date if moved, else dueOn)
	ExpectedAmount  string       `json:"expectedAmount"`
	ActualAmount    string       `json:"actualAmount"`
	RemainingAmount string       `json:"remainingAmount"`
	Status          string       `json:"status"` // expected, partly_paid or paid
	PaidOn          string       `json:"paidOn,omitempty"`
	Rough           bool         `json:"rough,omitempty"`
	Matched         bool         `json:"matched,omitempty"`
	TransactionIDs  []int64      `json:"transactionIds,omitempty"`
}

// BudgetReportBillCategory groups recurring bills whose category is not mapped
// to any manual budget line. Category is null for uncategorized bills.
type BudgetReportBillCategory struct {
	Category        *CategoryRef       `json:"category,omitempty"`
	ExpectedAmount  string             `json:"expectedAmount"`
	ActualAmount    string             `json:"actualAmount"`
	RemainingAmount string             `json:"remainingAmount"`
	Bills           []BudgetReportBill `json:"bills"`
}

type BudgetReportLine struct {
	ID               int64              `json:"id"`
	BudgetID         int64              `json:"budgetId"`
	Name             string             `json:"name"`
	AllocationAmount string             `json:"allocationAmount"`
	ActualAmount     string             `json:"actualAmount"`
	RemainingAmount  string             `json:"remainingAmount"`
	SortOrder        int32              `json:"sortOrder"`
	Categories       []CategoryRef      `json:"categories"`
	Bills            []BudgetReportBill `json:"bills"`
}

type BudgetUnmappedTransaction struct {
	ID              int64        `json:"id"`
	TransactionDate time.Time    `json:"transactionDate"`
	Description     *string      `json:"description,omitempty"`
	Amount          string       `json:"amount"`
	Category        *CategoryRef `json:"category,omitempty"`
}

type BudgetReportTotals struct {
	AllocationAmount          string `json:"allocationAmount"`
	ActualAmount              string `json:"actualAmount"`
	RemainingAmount           string `json:"remainingAmount"`
	UnmappedActualAmount      string `json:"unmappedActualAmount"`
	UncategorizedActualAmount string `json:"uncategorizedActualAmount"`
	BillsExpectedAmount       string `json:"billsExpectedAmount"`
	BillsActualAmount         string `json:"billsActualAmount"`
	BillsRemainingAmount      string `json:"billsRemainingAmount"`
	CombinedAllocationAmount  string `json:"combinedAllocationAmount"`
	CombinedActualAmount      string `json:"combinedActualAmount"`
	CombinedRemainingAmount   string `json:"combinedRemainingAmount"`
}

// Attribution says who changed a budget and why.
type Attribution struct {
	Reason string
	By     string
}

// LineSelector names a budget line by id or, ignoring case, by name.
type LineSelector struct {
	ID   int64  `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
}

type MoveBudgetRequest struct {
	From   LineSelector `json:"from"`
	To     LineSelector `json:"to"`
	Amount string       `json:"amount"`
	Reason string       `json:"reason"`
	By     string       `json:"by,omitempty"` // "api" if absent
}

// MovedLine is one side of a move. Remaining is what is left on the line; it and
// Spent are null if they could not be read after the move was made.
type MovedLine struct {
	ID               int64   `json:"id"`
	Name             string  `json:"name"`
	Spent            *string `json:"spent"`
	AllocationBefore string  `json:"allocationBefore"`
	RemainingBefore  *string `json:"remainingBefore"`
	AllocationAfter  string  `json:"allocationAfter"`
	RemainingAfter   *string `json:"remainingAfter"`
}

type BudgetMove struct {
	ChangeID  int64     `json:"changeId"`
	BudgetID  int64     `json:"budgetId"`
	Amount    string    `json:"amount"`
	Reason    string    `json:"reason"`
	By        string    `json:"by"`
	ChangedAt time.Time `json:"changedAt"`
	From      MovedLine `json:"from"`
	To        MovedLine `json:"to"`
}

type BudgetLineState struct {
	ID               int64    `json:"id"`
	Name             string   `json:"name"`
	AllocationAmount string   `json:"allocationAmount"`
	SortOrder        int32    `json:"sortOrder"`
	Categories       []string `json:"categories"` // codes
}

// BudgetChange is one entry of a budget's history. A move lists the source line,
// then the destination.
type BudgetChange struct {
	ID        int64             `json:"id"`
	BudgetID  int64             `json:"budgetId"`
	Kind      string            `json:"kind"` // move, line_added, line_updated or line_deleted
	Before    []BudgetLineState `json:"before"`
	After     []BudgetLineState `json:"after"`
	Reason    string            `json:"reason,omitempty"`
	By        string            `json:"by,omitempty"`
	ChangedAt time.Time         `json:"changedAt"`
}
