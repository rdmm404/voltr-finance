// Package cash answers "how much money is free to spend" from account balance
// snapshots, the monthly budgets, pay, set-asides and planned costs.
//
// Money is int64 cents. Calendar days are Date values and, like month edges, are
// read in America/Toronto. Pays and recurring costs are derived in memory from
// their rules; rows exist only for what a person said or confirmed.
package cash

import "time"

type AccountKind string

const (
	Chequing   AccountKind = "chequing"
	Card       AccountKind = "card"
	Savings    AccountKind = "savings"
	Investment AccountKind = "investment"
)

type Frequency string

const (
	Weekly      Frequency = "weekly"
	Biweekly    Frequency = "biweekly"
	Semimonthly Frequency = "semimonthly"
	Monthly     Frequency = "monthly"
)

type PayOrigin string

const (
	OriginSchedule PayOrigin = "schedule"
	OriginManual   PayOrigin = "manual"
)

type Confidence string

const (
	Confirmed Confidence = "confirmed"
	Assumed   Confidence = "assumed"
	Rough     Confidence = "rough"
)

type OccurrenceStatus string

const (
	Expected OccurrenceStatus = "expected"
	Paid     OccurrenceStatus = "paid"
	Skipped  OccurrenceStatus = "skipped"
)

type Account struct {
	ID       int64       `json:"id"`
	Name     string      `json:"name"`
	Kind     AccountKind `json:"kind"`
	ClosedOn Date        `json:"closedOn,omitempty"`
}

type Balance struct {
	AccountID   int64     `json:"accountId"`
	AmountCents int64     `json:"amountCents"` // on cards, positive is owed
	AsOf        time.Time `json:"asOf"`
	Source      string    `json:"source"`
}

// AccountState is an open account with its latest balance; nil is not zero.
type AccountState struct {
	Account
	Balance *Balance `json:"balance"`
	// Previous is the balance taken before that one; only chequing needs it.
	Previous *Balance `json:"previousBalance,omitempty"`
}

type IncomeSource struct {
	ID          int64          `json:"id"`
	Name        string         `json:"name"`
	Frequency   Frequency      `json:"frequency"`
	AnchorOn    Date           `json:"anchorOn"`            // one real payday
	SecondDay   int            `json:"secondDay,omitempty"` // semimonthly only; the other is the anchor's day
	AmountCents int64          `json:"amountCents"`         // expected net pay
	EndsOn      Date           `json:"endsOn,omitempty"`
	Paycheques  []Paycheque    `json:"paycheques,omitempty"` // stored rows only
	Rules       []SetAsideRule `json:"rules,omitempty"`
}

// Marks (received, moved, paid) always carry a day. The instant is set only when
// it is known; it decides whether a balance taken the same day includes the mark.

// Paycheque is a pay that was scheduled or touched.
type Paycheque struct {
	ID            int64      `json:"id"`
	PayOn         Date       `json:"payOn"`
	Origin        PayOrigin  `json:"origin"`
	ExpectedCents *int64     `json:"expectedCents,omitempty"` // nil follows the source
	ReceivedOn    Date       `json:"receivedOn,omitempty"`
	ReceivedAt    *time.Time `json:"receivedAt,omitempty"`
	ReceivedCents *int64     `json:"receivedCents,omitempty"`
	SetAsideCents *int64     `json:"setAsideCents,omitempty"` // nil follows the rules, 0 is "not this time"
	MovedOn       Date       `json:"movedOn,omitempty"`
	MovedAt       *time.Time `json:"movedAt,omitempty"`
	// WaitingAsOf is when someone last said this pay had not landed.
	WaitingAsOf *time.Time `json:"waitingAsOf,omitempty"`
}

type SetAsideRule struct {
	ID          int64  `json:"id"`
	PayOfMonth  *int   `json:"payOfMonth,omitempty"`  // nil is every pay
	AmountCents *int64 `json:"amountCents,omitempty"` // nil is the whole pay
	StartsOn    Date   `json:"startsOn"`
	EndsOn      Date   `json:"endsOn,omitempty"`
}

type PlannedCost struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	AmountCents int64  `json:"amountCents"`
	FirstDueOn  Date   `json:"firstDueOn"`
	EveryMonths *int   `json:"everyMonths,omitempty"` // nil is a one-off
	EndsOn      Date   `json:"endsOn,omitempty"`
	CategoryID  *int64 `json:"categoryId,omitempty"`  // set when a budget line also plans for it
	HouseholdID *int64 `json:"householdId,omitempty"` // nil is the personal budget
	// PaidFromAccountID is what usually pays it; nil is the open chequing account.
	PaidFromAccountID *int64 `json:"paidFromAccountId,omitempty"`
	// BudgetMonthOffset is 1 when the cost belongs to the month after it is due.
	BudgetMonthOffset int          `json:"budgetMonthOffset"`
	Confidence        Confidence   `json:"confidence"`
	Notes             string       `json:"notes,omitempty"`
	Occurrences       []Occurrence `json:"occurrences,omitempty"` // touched ones only
}

// Occurrence is one touched due date of a planned cost.
type Occurrence struct {
	DueOn       Date             `json:"dueOn"` // the date the rule gives; identifies the occurrence
	MovedTo     Date             `json:"movedTo,omitempty"`
	AmountCents *int64           `json:"amountCents,omitempty"`
	Status      OccurrenceStatus `json:"status"`
	PaidOn      Date             `json:"paidOn,omitempty"`
	PaidAt      *time.Time       `json:"paidAt,omitempty"`
	// PaidFromAccountID overrides the cost's.
	PaidFromAccountID *int64 `json:"paidFromAccountId,omitempty"`
	TransactionID     *int64 `json:"transactionId,omitempty"`
}

type Settings struct {
	CushionCents int64 `json:"cushionCents"`
	HorizonDays  int   `json:"horizonDays"`
	MaxAgeDays   int   `json:"maxAgeDays"`
}

// DefaultSettings applies until the user saves their own.
func DefaultSettings() Settings { return Settings{HorizonDays: 14, MaxAgeDays: 3} }

// Budget is one owner's budget for the current month. Missing is set when an
// owner who has budgeted before has none this month.
type Budget struct {
	HouseholdID *int64 // nil is the personal budget
	Name        string
	Missing     bool
	Lines       []BudgetLine
}

type BudgetLine struct {
	ID              int64
	Name            string
	AllocationCents int64
	CategoryIDs     []int64
}

type Transaction struct {
	ID          int64     `json:"id"`
	AuthorID    int64     `json:"authorId"`
	HouseholdID *int64    `json:"householdId,omitempty"`
	CategoryID  *int64    `json:"categoryId,omitempty"`
	AmountCents int64     `json:"amountCents"`
	At          time.Time `json:"date"`
	RecordedAt  time.Time `json:"recordedAt"`
	Description string    `json:"description,omitempty"`
}

// Snapshot is everything Calculate reads.
type Snapshot struct {
	UserID          int64
	Accounts        []AccountState // open accounts
	ClosedCards     []AccountState // their debt is gone, so chequing must show what paid it
	CompleteThrough Date           // empty if never said
	Sources         []IncomeSource
	Costs           []PlannedCost
	Budgets         []Budget      // this month's
	NextBudgets     []Budget      // next month's, for owners who have made one; projection only
	Transactions    []Transaction // not deleted; authored by the user or in their households
	Settings        Settings
}

type Status string

const (
	StatusOK          Status = "ok"
	StatusNeedsUpdate Status = "needs_update"
)

// Code names a reason (blocks the results) or a warning (does not).
type Code string

const (
	// Reasons.
	CodeNoChequing          Code = "no_chequing_account"
	CodeMissingBalance      Code = "missing_balance"
	CodeStaleBalance        Code = "stale_balance"
	CodePaydaySinceBalance  Code = "payday_since_balance"
	CodeConfirmPay          Code = "confirm_pay"
	CodeConfirmPayment      Code = "confirm_payment"
	CodeMissingBudget       Code = "missing_budget"
	CodeTransactionsUnknown Code = "transactions_incomplete"

	// Warnings.
	CodeBalancesApart      Code = "balances_apart"
	CodePayMayHaveLanded   Code = "pay_may_have_landed"
	CodeOverdueCost        Code = "overdue_cost"
	CodeMayBePaid          Code = "may_be_paid"
	CodePossibleDuplicate  Code = "possible_duplicate"
	CodeSameDay            Code = "same_day_as_balance"
	CodePaidAccountUnknown Code = "paid_account_unknown"
	CodeCreditSinceBalance Code = "credit_since_balance"
	CodeSetAsideUnsure     Code = "set_aside_unsure"
	CodePayWaiting         Code = "pay_waiting"
	CodeAssumedPayment     Code = "assumed_payment"
	CodePaidFromClosed     Code = "paid_from_closed_account"
	CodeCardClosed         Code = "card_closed_since_balance"
)

// Notice is a reason or a warning, with whatever it is about.
type Notice struct {
	Code           Code   `json:"code"`
	Message        string `json:"message"`
	AccountID      int64  `json:"accountId,omitempty"`
	IncomeSourceID int64  `json:"incomeSourceId,omitempty"`
	PlannedCostID  int64  `json:"plannedCostId,omitempty"`
	TransactionID  int64  `json:"transactionId,omitempty"`
	// Budget names whose budget is missing: the household's name, with its id,
	// or "personal".
	HouseholdID int64  `json:"householdId,omitempty"`
	Budget      string `json:"budget,omitempty"`
	Date        Date   `json:"date,omitempty"` // the pay, due or balance date concerned
	Days        int    `json:"days,omitempty"` // age or gap
}

type Position struct {
	Status   Status   `json:"status"`
	Reasons  []Notice `json:"reasons"`
	Warnings []Notice `json:"warnings"`
	Today    Date     `json:"today"`
	Horizon  Date     `json:"horizon"` // later of month end and today + horizon days

	Accounts        []AccountState `json:"accounts"`
	CompleteThrough Date           `json:"transactionsCompleteThrough,omitempty"`
	Pays            []PayItem      `json:"pays"`
	SetAsides       []SetAsideItem `json:"setAsides"`
	Costs           []CostItem     `json:"plannedCosts"`
	BudgetLines     []LineItem     `json:"budgetLines"`
	LoggedSince     []Transaction  `json:"loggedSince"`
	Unmapped        []Transaction  `json:"unmapped"`
	Settings        Settings       `json:"settings"`
	Totals          Totals         `json:"totals"`

	// Both results are nil when Status is needs_update, and so is Projection.
	WiggleCents *int64      `json:"wiggleRoomCents"`
	FreeCents   *int64      `json:"freeToSpendCents"`
	Projection  *Projection `json:"projection"`
	// BudgetLeftCents is what remains on budget lines less unmapped spending.
	BudgetLeftCents int64 `json:"budgetLeftCents"`
}

// Totals are the terms of the two results:
//
//	wiggle = Chequing + PayThisMonth - Cards - LoggedSince - PaidSince - Unspent - SetAside
//	free   = wiggle - Costs - Cushion
//
// Pay after month end, and what would be set aside from it, is information only:
// next month's budget is not subtracted, so its income must not be added.
type Totals struct {
	ChequingCents              int64 `json:"chequingCents"`
	PayThisMonthCents          int64 `json:"payThisMonthCents"`
	PayAfterMonthEndCents      int64 `json:"payAfterMonthEndCents"`
	CardsCents                 int64 `json:"cardsCents"`
	LoggedSinceCents           int64 `json:"loggedSinceCents"`
	PaidSinceCents             int64 `json:"paidSinceCents"` // marked paid, not in a balance or logged since
	UnspentCents               int64 `json:"unspentBudgetCents"`
	SetAsideCents              int64 `json:"setAsideCents"`
	SetAsideAfterMonthEndCents int64 `json:"setAsideAfterMonthEndCents"`
	CostsCents                 int64 `json:"plannedCostsCents"`
	CushionCents               int64 `json:"cushionCents"`
	SavingsCents               int64 `json:"savingsCents"` // savings and investments: shown, never counted
}

type PayState string

const (
	PayComing    PayState = "coming"
	PayInBalance PayState = "in_balance"
	PayAssumed   PayState = "assumed_in_balance"
	PayUnknown   PayState = "unconfirmed"
)

type PayItem struct {
	IncomeSourceID int64    `json:"incomeSourceId"`
	Source         string   `json:"source"`
	PayOn          Date     `json:"payOn"`
	Date           Date     `json:"date"` // the day received, else PayOn
	AmountCents    int64    `json:"amountCents"`
	Received       bool     `json:"received"`
	State          PayState `json:"state"`
	CountedCents   int64    `json:"countedCents"`
	// Waiting marks a due pay counted as still coming because it was said, today
	// and after the chequing balance, not to have landed.
	Waiting bool `json:"waiting,omitempty"`
}

type SetAsideItem struct {
	IncomeSourceID int64  `json:"incomeSourceId"`
	Source         string `json:"source"`
	PayOn          Date   `json:"payOn"`
	AmountCents    int64  `json:"amountCents"`
	MovedOn        Date   `json:"movedOn,omitempty"`
	CountedCents   int64  `json:"countedCents"`
}

type CostItem struct {
	PlannedCostID     int64            `json:"plannedCostId"`
	Name              string           `json:"name"`
	DueOn             Date             `json:"dueOn"` // identifies the occurrence
	Date              Date             `json:"date"`  // DueOn unless moved
	AmountCents       int64            `json:"amountCents"`
	Status            OccurrenceStatus `json:"status"`
	PaidOn            Date             `json:"paidOn,omitempty"`
	PaidFromAccountID *int64           `json:"paidFromAccountId,omitempty"` // nil is chequing
	TransactionID     *int64           `json:"transactionId,omitempty"`
	Confidence        Confidence       `json:"confidence"`
	// FromSavings is paid from savings or investments: listed, but it never
	// touches free to spend or the projection.
	FromSavings bool `json:"fromSavings,omitempty"`
	// A cost budgeted in the current month stays in its line's unspent amount:
	// CoveredByBudgetCents is that part, and only the rest is counted here.
	CoveredByBudgetCents int64 `json:"coveredByBudgetCents"`
	CountedCents         int64 `json:"countedCents"` // subtracted as a planned cost
}

type LineItem struct {
	HouseholdID     *int64 `json:"householdId,omitempty"`
	Budget          string `json:"budget"`
	Line            string `json:"line"`
	AllocationCents int64  `json:"allocationCents"`
	SpentCents      int64  `json:"spentCents"`
	// PaidUnloggedCents is money already gone for this line with no transaction yet.
	PaidUnloggedCents int64 `json:"paidUnloggedCents"`
	UnspentCents      int64 `json:"unspentCents"`
}

// Projection is the chequing balance at the end of each of the next 42 days,
// assuming cards are paid off today and budgets are spent evenly.
type Projection struct {
	Days   []DayBalance `json:"days"`
	Lowest DayBalance   `json:"lowest"`
}

type DayBalance struct {
	Date         Date  `json:"date"`
	BalanceCents int64 `json:"balanceCents"`
}
