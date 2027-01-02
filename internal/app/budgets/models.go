package budgets

import "time"

type Owner struct {
	HouseholdID *int64
	UserID      *int64
}

type MonthlyInput struct {
	Owner Owner
	Year  int
	Month int
}

type Budget struct {
	ID             int64
	Owner          Owner
	PeriodStart    time.Time
	PeriodEnd      time.Time
	SourceBudgetID *int64
	Lines          []Line
}

type Line struct {
	ID               int64
	BudgetID         int64
	Name             string
	AllocationAmount string
	SortOrder        int32
	Categories       []Category
}

type Category struct {
	ID   int64
	Code string
	Name string
}

type CreateMonthlyFromTemplateInput struct {
	Owner       Owner
	PeriodStart time.Time
	PeriodEnd   time.Time
}

type CreateLineInput struct {
	BudgetID         int64
	Name             string
	AllocationAmount string
	CategoryIDs      []int64
	CategoryCodes    []string
	SortOrder        *int32
	By               Attribution // recorded in the budget history
}

type UpdateLineInput struct {
	LineID           int64
	Name             *string
	AllocationAmount *string
	CategoryIDs      *[]int64
	CategoryCodes    *[]string
	SortOrder        *int32
	By               Attribution // recorded in the budget history
}

type ReportLineData struct {
	Line
	ActualAmount string
}

type ReportBillData struct {
	PlannedCostID  int64
	Name           string
	Kind           string // "bill" or "subscription"
	Category       *Category
	DueOn          time.Time
	Date           time.Time
	ExpectedAmount string
	ActualAmount   string
	Status         string // "expected", "partly_paid", or "paid"
	PaidOn         *time.Time
	Rough          bool
	Matched        bool
	TransactionIDs []int64
}

type DetailedReportBillData struct {
	ReportBillData
	Transactions []DetailedTransaction
}

type UnmappedTransaction struct {
	ID              int64
	TransactionDate time.Time
	Description     *string
	Amount          string
	Category        *Category
}

// DetailedTransaction contains the exact application-owned values needed to
// explain spending without loading a separate transaction resource.
type DetailedTransaction struct {
	ID              int64
	TransactionDate time.Time
	Amount          string
	Description     *string
	Notes           *string
	Category        *Category
	Author          Author
}

type Author struct {
	ID   int64
	Name string
}

type DetailedReportLineData struct {
	ReportLineData
	Transactions []DetailedTransaction
}

type DetailedReportSnapshot struct {
	Budget               Budget
	Lines                []DetailedReportLineData
	Bills                []DetailedReportBillData
	UnmappedTransactions []DetailedTransaction
	UncategorizedAmount  string
}

type ReportSnapshot struct {
	Budget               Budget
	Lines                []ReportLineData
	Bills                []ReportBillData
	UnmappedTransactions []UnmappedTransaction
	UncategorizedAmount  string
}

type Report struct {
	Budget               BudgetSummary
	Lines                []ReportLine
	BillCategories       []ReportBillCategory
	UnmappedTransactions []UnmappedTransaction
	Totals               ReportTotals
}

type BudgetSummary struct {
	ID             int64
	Owner          Owner
	PeriodStart    time.Time
	PeriodEnd      time.Time
	SourceBudgetID *int64
}

type ReportBill struct {
	PlannedCostID   int64
	Name            string
	Kind            string
	Category        *Category
	DueOn           time.Time
	Date            time.Time
	ExpectedAmount  string
	ActualAmount    string
	RemainingAmount string
	Status          string
	PaidOn          *time.Time
	Rough           bool
	Matched         bool
	TransactionIDs  []int64
}

type DetailedReportBill struct {
	ReportBill
	Transactions []DetailedTransaction
}

type ReportBillCategory struct {
	Category        *Category
	ExpectedAmount  string
	ActualAmount    string
	RemainingAmount string
	Bills           []ReportBill
}

type DetailedReportBillCategory struct {
	Category        *Category
	ExpectedAmount  string
	ActualAmount    string
	RemainingAmount string
	Bills           []DetailedReportBill
}

type ReportLine struct {
	Line
	ActualAmount    string
	RemainingAmount string
	Bills           []ReportBill
}

type ReportTotals struct {
	AllocationAmount          string
	ActualAmount              string
	RemainingAmount           string
	UnmappedActualAmount      string
	UncategorizedActualAmount string
	BillsExpectedAmount       string
	BillsActualAmount         string
	BillsRemainingAmount      string
	CombinedAllocationAmount  string
	CombinedActualAmount      string
	CombinedRemainingAmount   string
}

type DetailedReport struct {
	Budget               BudgetSummary
	Lines                []DetailedReportLine
	BillCategories       []DetailedReportBillCategory
	UnmappedTransactions []DetailedTransaction
	Totals               ReportTotals
}

type DetailedReportLine struct {
	ReportLine
	Transactions []DetailedTransaction
	Bills        []DetailedReportBill
}

type EnsureResult struct {
	Budget  Budget
	Created bool
}
