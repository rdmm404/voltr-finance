package api

import "time"

// Money is a decimal string such as "1234.56", calendar days are YYYY-MM-DD and
// instants are RFC3339. Records are selected by name.

type CashSettings struct {
	Cushion     string `json:"cushion"`
	HorizonDays int    `json:"horizonDays"`
	MaxAgeDays  int    `json:"maxAgeDays"`
}

// UpdateCashSettingsRequest changes only the fields that are present.
type UpdateCashSettingsRequest struct {
	UserID      int64   `json:"userId"`
	Cushion     *string `json:"cushion,omitempty"`
	HorizonDays *int    `json:"horizonDays,omitempty"`
	MaxAgeDays  *int    `json:"maxAgeDays,omitempty"`
}

type SetCheckpointRequest struct {
	UserID          int64  `json:"userId"`
	CompleteThrough string `json:"completeThrough"`
}

type Checkpoint struct {
	CompleteThrough string `json:"completeThrough"`
}

type Account struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	ClosedOn string `json:"closedOn,omitempty"`
}

// AccountWithBalance is an account as listed. A null balance is unknown, not zero.
type AccountWithBalance struct {
	Account
	Balance *CashBalance `json:"balance"`
}

type CreateAccountRequest struct {
	UserID int64  `json:"userId"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
}

type RenameAccountRequest struct {
	UserID  int64  `json:"userId"`
	Account string `json:"account"`
	Name    string `json:"name"`
}

type CloseAccountRequest struct {
	UserID   int64  `json:"userId"`
	Account  string `json:"account"`
	ClosedOn string `json:"closedOn,omitempty"` // today if absent
}

type BalanceEntry struct {
	Account string `json:"account"`
	Amount  string `json:"amount"` // on cards, positive is owed
}

// RecordBalancesRequest records balances taken at one moment, all or none.
type RecordBalancesRequest struct {
	UserID   int64          `json:"userId"`
	Balances []BalanceEntry `json:"balances"`
	AsOf     *time.Time     `json:"asOf,omitempty"` // now if absent
}

type RecordedBalances struct {
	AsOf     time.Time      `json:"asOf"`
	Balances []BalanceEntry `json:"balances"`
}

type BalanceRecord struct {
	Amount string    `json:"amount"`
	AsOf   time.Time `json:"asOf"`
	Source string    `json:"source"`
}

// BalanceHistory lists an account's balances, newest first.
type BalanceHistory struct {
	Account  string          `json:"account"`
	Balances []BalanceRecord `json:"balances"`
}

type PaySource struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Frequency string `json:"frequency"`
	AnchorOn  string `json:"anchorOn"`
	SecondDay int    `json:"secondDay,omitempty"`
	Amount    string `json:"amount"`
	EndsOn    string `json:"endsOn,omitempty"`
}

type CreatePaySourceRequest struct {
	UserID    int64  `json:"userId"`
	Name      string `json:"name"`
	Frequency string `json:"frequency"`
	AnchorOn  string `json:"anchorOn"`
	SecondDay int    `json:"secondDay,omitempty"`
	Amount    string `json:"amount"`
}

type UpdatePaySourceRequest struct {
	UserID    int64   `json:"userId"`
	Source    string  `json:"source"`
	Name      *string `json:"name,omitempty"`
	Frequency *string `json:"frequency,omitempty"`
	AnchorOn  *string `json:"anchorOn,omitempty"`
	SecondDay *int    `json:"secondDay,omitempty"`
	Amount    *string `json:"amount,omitempty"`
}

type EndPaySourceRequest struct {
	UserID    int64  `json:"userId"`
	Source    string `json:"source,omitempty"`
	LastPayOn string `json:"lastPayOn"`
}

// PayRule sets money aside from pay. Amount is null when WholePay is true, and
// PayOfMonth is null when the rule applies to every pay.
type PayRule struct {
	ID         int64   `json:"id"`
	Source     string  `json:"source"`
	PayOfMonth *int    `json:"payOfMonth"`
	Amount     *string `json:"amount"`
	WholePay   bool    `json:"wholePay"`
	StartsOn   string  `json:"startsOn"`
	EndsOn     string  `json:"endsOn,omitempty"`
}

// CreatePayRuleRequest needs exactly one of Amount and WholePay. Source may be
// left out when the user has one pay source.
type CreatePayRuleRequest struct {
	UserID     int64   `json:"userId"`
	Source     string  `json:"source,omitempty"`
	PayOfMonth *int    `json:"payOfMonth,omitempty"`
	Amount     *string `json:"amount,omitempty"`
	WholePay   bool    `json:"wholePay,omitempty"`
	StartsOn   string  `json:"startsOn,omitempty"`
	EndsOn     string  `json:"endsOn,omitempty"`
}

type EndPayRuleRequest struct {
	UserID int64  `json:"userId"`
	RuleID int64  `json:"ruleId"`
	EndsOn string `json:"endsOn"`
}

type EndedPayRule struct {
	RuleID int64  `json:"ruleId"`
	EndsOn string `json:"endsOn"`
}

const (
	CashStatusOK          = "ok"
	CashStatusNeedsUpdate = "needs_update"
)

// CashPosition is the cash answer. WiggleRoom, FreeToSpend and Projection are
// null when Status is needs_update.
type CashPosition struct {
	Status                      string           `json:"status"`
	Today                       string           `json:"today"`
	Horizon                     string           `json:"horizon"`
	Reasons                     []CashNotice     `json:"reasons"`
	Warnings                    []CashNotice     `json:"warnings"`
	WiggleRoom                  *string          `json:"wiggleRoom"`
	FreeToSpend                 *string          `json:"freeToSpend"`
	BudgetLeft                  *string          `json:"budgetLeft"`
	Totals                      *CashTotals      `json:"totals"`
	Accounts                    []CashAccount    `json:"accounts"`
	TransactionsCompleteThrough string           `json:"transactionsCompleteThrough,omitempty"`
	Pays                        []CashPay        `json:"pays"`
	SetAsides                   []CashSetAside   `json:"setAsides"`
	PlannedCosts                []CashCostItem   `json:"plannedCosts"`
	BudgetLines                 []CashBudgetLine `json:"budgetLines"`
	LoggedSince                 []CashTxn        `json:"loggedSince"`
	Unmapped                    []CashTxn        `json:"unmapped"`
	Settings                    CashSettings     `json:"settings"`
	Projection                  *CashProjection  `json:"projection,omitempty"`
}

// CashNotice is a reason or a warning, naming what it is about.
type CashNotice struct {
	Code          string `json:"code"`
	Message       string `json:"message"`
	Account       string `json:"account,omitempty"`
	PaySource     string `json:"paySource,omitempty"`
	Cost          string `json:"cost,omitempty"`
	TransactionID int64  `json:"transactionId,omitempty"`
	HouseholdID   int64  `json:"householdId,omitempty"`
	Budget        string `json:"budget,omitempty"` // whose is missing: a household or "personal"
	Date          string `json:"date,omitempty"`
	Days          int    `json:"days,omitempty"`
	// Fix is added by the CLI to reasons: the commands that resolve this one.
	Fix []CashFix `json:"fix,omitempty"`
}

// CashFix is one command to run, and when it applies.
type CashFix struct {
	When string `json:"when,omitempty"`
	Run  string `json:"run"`
}

type CashAccount struct {
	Name     string       `json:"name"`
	Kind     string       `json:"kind"`
	Balance  *CashBalance `json:"balance"`            // null is unknown, not zero
	ClosedOn string       `json:"closedOn,omitempty"` // a closed card still owing
}

type CashBalance struct {
	Amount  string    `json:"amount"`
	AsOf    time.Time `json:"asOf"`
	AgeDays int       `json:"ageDays"`
}

// CashTotals are the terms of the results:
//
//	wiggleRoom  = chequing + payThisMonth - cards - loggedSince - paidSince - unspentBudget - setAside
//	freeToSpend = wiggleRoom - plannedCosts - cushion
//
// PayAfterMonthEnd and SetAsideAfterMonthEnd are information only and are in
// neither result, and Savings is never counted.
type CashTotals struct {
	Chequing              string `json:"chequing"`
	PayThisMonth          string `json:"payThisMonth"`
	PayAfterMonthEnd      string `json:"payAfterMonthEnd"`
	Cards                 string `json:"cards"`
	LoggedSince           string `json:"loggedSince"`
	PaidSince             string `json:"paidSince"`
	UnspentBudget         string `json:"unspentBudget"`
	SetAside              string `json:"setAside"`
	SetAsideAfterMonthEnd string `json:"setAsideAfterMonthEnd"`
	PlannedCosts          string `json:"plannedCosts"`
	Cushion               string `json:"cushion"`
	Savings               string `json:"savings"`
}

type CashPay struct {
	Source   string `json:"source"`
	PayOn    string `json:"payOn"`
	Date     string `json:"date"` // the day received, else payOn
	Amount   string `json:"amount"`
	Received bool   `json:"received"`
	State    string `json:"state"`
	Counted  string `json:"counted"`
	Waiting  bool   `json:"waiting,omitempty"` // due, said not to have landed, and taken as coming
}

type CashSetAside struct {
	Source  string `json:"source"`
	PayOn   string `json:"payOn"`
	Amount  string `json:"amount"`
	MovedOn string `json:"movedOn,omitempty"`
	Counted string `json:"counted"`
}

type CashCostItem struct {
	Name            string `json:"name"`
	DueOn           string `json:"dueOn"` // identifies the occurrence
	Date            string `json:"date"`
	Amount          string `json:"amount"`
	Status          string `json:"status"`
	PaidOn          string `json:"paidOn,omitempty"`
	FromAccount     string `json:"fromAccount,omitempty"` // absent is chequing
	TransactionID   *int64 `json:"transactionId,omitempty"`
	Confidence      string `json:"confidence"`
	FromSavings     bool   `json:"fromSavings,omitempty"` // never touches free to spend or the projection
	CoveredByBudget string `json:"coveredByBudget"`
	Counted         string `json:"counted"`
}

type CashBudgetLine struct {
	HouseholdID  *int64 `json:"householdId,omitempty"`
	Budget       string `json:"budget"`
	Line         string `json:"line"`
	Allocation   string `json:"allocation"`
	Spent        string `json:"spent"`
	PaidUnlogged string `json:"paidUnlogged"`
	Unspent      string `json:"unspent"`
}

type CashTxn struct {
	ID          int64     `json:"id"`
	Date        time.Time `json:"date"`
	Amount      string    `json:"amount"`
	Description string    `json:"description,omitempty"`
}

type CashProjection struct {
	Days   []CashDay `json:"days,omitempty"` // only when asked for
	Lowest CashDay   `json:"lowest"`
}

type CashDay struct {
	Date    string `json:"date"`
	Balance string `json:"balance"`
}

// ---- pays ----

// Pay is one payday, derived or stored. A null SetAsideChoice follows the rules
// and "0.00" means nothing is set aside this time.
type Pay struct {
	Source         string     `json:"source"`
	PayOn          string     `json:"payOn"`
	State          string     `json:"state"` // as the position uses it
	ExpectedAmount string     `json:"expectedAmount"`
	FromSchedule   bool       `json:"fromSchedule"`
	ReceivedOn     string     `json:"receivedOn,omitempty"`
	ReceivedAt     *time.Time `json:"receivedAt,omitempty"`
	ReceivedAmount *string    `json:"receivedAmount,omitempty"`
	WaitingAsOf    *time.Time `json:"waitingAsOf,omitempty"` // when it was last said not to have landed
	SetAsideChoice *string    `json:"setAsideChoice"`
	MovedOn        string     `json:"setAsideMovedOn,omitempty"`
	MovedAt        *time.Time `json:"setAsideMovedAt,omitempty"`
}

type ListPaysQuery struct {
	UserID int64
	Source string // empty lists every current source
	From   string
	To     string
}

type ScheduledPay struct {
	Date   string  `json:"date"`
	Amount *string `json:"amount,omitempty"` // absent follows the source
}

type LoadPayScheduleRequest struct {
	UserID int64          `json:"userId"`
	Source string         `json:"source,omitempty"`
	Pays   []ScheduledPay `json:"pays"`
}

type LoadedPaySchedule struct {
	Source string `json:"source"`
	Count  int    `json:"count"`
	First  string `json:"first"`
	Last   string `json:"last"`
}

// Marks take a day (On), or the exact instant (At) when it is known, never both.
// With neither, it happened now.

type ReceivePayRequest struct {
	UserID int64      `json:"userId"`
	Source string     `json:"source,omitempty"`
	PayOn  string     `json:"payOn"`
	Amount string     `json:"amount"`
	On     string     `json:"on,omitempty"`
	At     *time.Time `json:"at,omitempty"`
}

type PayRequest struct {
	UserID int64  `json:"userId"`
	Source string `json:"source,omitempty"`
	PayOn  string `json:"payOn"`
}

// SetAsideRequest needs exactly one of Amount ("0" is nothing this time) and UseRule.
type SetAsideRequest struct {
	UserID  int64   `json:"userId"`
	Source  string  `json:"source,omitempty"`
	PayOn   string  `json:"payOn"`
	Amount  *string `json:"amount,omitempty"`
	UseRule bool    `json:"useRule,omitempty"`
}

type SetAsideMovedRequest struct {
	UserID int64      `json:"userId"`
	Source string     `json:"source,omitempty"`
	PayOn  string     `json:"payOn"`
	On     string     `json:"on,omitempty"`
	At     *time.Time `json:"at,omitempty"`
	Undo   bool       `json:"undo,omitempty"`
}

// ---- planned costs ----

type PlannedCost struct {
	ID                int64  `json:"id"`
	Name              string `json:"name"`
	Amount            string `json:"amount"`
	FirstDueOn        string `json:"firstDueOn"`
	EveryMonths       *int   `json:"everyMonths"` // null is a one-off
	EndsOn            string `json:"endsOn,omitempty"`
	Category          string `json:"category,omitempty"` // code
	HouseholdID       *int64 `json:"householdId,omitempty"`
	FromAccount       string `json:"fromAccount,omitempty"` // absent is chequing
	BudgetMonthOffset int    `json:"budgetMonthOffset"`
	Confidence        string `json:"confidence"`
	Notes             string `json:"notes,omitempty"`
}

type CreatePlannedCostRequest struct {
	UserID            int64  `json:"userId"`
	Name              string `json:"name"`
	Amount            string `json:"amount"`
	FirstDueOn        string `json:"firstDueOn"`
	EveryMonths       *int   `json:"everyMonths,omitempty"`
	EndsOn            string `json:"endsOn,omitempty"`
	Category          string `json:"category,omitempty"`
	HouseholdID       *int64 `json:"householdId,omitempty"`
	FromAccount       string `json:"fromAccount,omitempty"`
	BudgetMonthOffset int    `json:"budgetMonthOffset,omitempty"`
	Confidence        string `json:"confidence,omitempty"`
	Notes             string `json:"notes,omitempty"`
}

type UpdatePlannedCostRequest struct {
	UserID            int64   `json:"userId"`
	Cost              string  `json:"cost"`
	Name              *string `json:"name,omitempty"`
	Amount            *string `json:"amount,omitempty"`
	FirstDueOn        *string `json:"firstDueOn,omitempty"`
	EveryMonths       *int    `json:"everyMonths,omitempty"`
	ClearEveryMonths  bool    `json:"clearEveryMonths,omitempty"`
	Category          *string `json:"category,omitempty"`
	ClearCategory     bool    `json:"clearCategory,omitempty"` // also clears the household and budget month
	HouseholdID       *int64  `json:"householdId,omitempty"`
	ClearHouseholdID  bool    `json:"clearHouseholdId,omitempty"`
	FromAccount       *string `json:"fromAccount,omitempty"`
	ClearFromAccount  bool    `json:"clearFromAccount,omitempty"`
	BudgetMonthOffset *int    `json:"budgetMonthOffset,omitempty"`
	Confidence        *string `json:"confidence,omitempty"`
	Notes             *string `json:"notes,omitempty"`
}

type EndPlannedCostRequest struct {
	UserID int64  `json:"userId"`
	Cost   string `json:"cost"`
	LastOn string `json:"lastOn"`
}

// Occurrence is one due date of a planned cost. DueOn identifies it, even when moved.
type Occurrence struct {
	Cost          string     `json:"cost"`
	DueOn         string     `json:"dueOn"`
	Date          string     `json:"date"` // dueOn unless moved
	Amount        string     `json:"amount"`
	Status        string     `json:"status"`
	Overdue       bool       `json:"overdue"`
	PaidOn        string     `json:"paidOn,omitempty"`
	PaidAt        *time.Time `json:"paidAt,omitempty"`
	FromAccount   string     `json:"fromAccount,omitempty"`
	TransactionID *int64     `json:"transactionId,omitempty"`
}

type PayOccurrenceRequest struct {
	UserID        int64      `json:"userId"`
	Cost          string     `json:"cost"`
	DueOn         string     `json:"dueOn"`
	On            string     `json:"on,omitempty"`
	At            *time.Time `json:"at,omitempty"`
	Amount        *string    `json:"amount,omitempty"`
	FromAccount   string     `json:"fromAccount,omitempty"`
	TransactionID *int64     `json:"transactionId,omitempty"`
}

type OccurrenceRequest struct {
	UserID int64  `json:"userId"`
	Cost   string `json:"cost"`
	DueOn  string `json:"dueOn"`
}

// ChangeOccurrenceRequest changes what is given and keeps the rest; Reset goes
// back to the rule.
type ChangeOccurrenceRequest struct {
	UserID  int64   `json:"userId"`
	Cost    string  `json:"cost"`
	DueOn   string  `json:"dueOn"`
	MovedTo string  `json:"movedTo,omitempty"`
	Amount  *string `json:"amount,omitempty"`
	Reset   bool    `json:"reset,omitempty"`
}

type LinkTransactionRequest struct {
	UserID        int64  `json:"userId"`
	Cost          string `json:"cost"`
	DueOn         string `json:"dueOn"`
	TransactionID int64  `json:"transactionId"`
}
