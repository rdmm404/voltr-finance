// Package cash answers "how much money is free to spend" from the accounts, the
// monthly budgets, pay, set-asides and planned costs.
//
// An account starts from one opening balance. Its balance is never stored: it is
// the opening plus everything recorded on it since, and a bank check compares the
// two.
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

type OccurrenceStatus string

const (
	Expected OccurrenceStatus = "expected"
	Paid     OccurrenceStatus = "paid"
	Skipped  OccurrenceStatus = "skipped"
)

type Account struct {
	ID   int64       `json:"id"`
	Name string      `json:"name"`
	Kind AccountKind `json:"kind"`
	// PaymentDay is the day of the month a card is paid; 31 is the last day of any.
	PaymentDay int  `json:"paymentDay,omitempty"`
	ClosedOn   Date `json:"closedOn,omitempty"`
}

// LastDay is the payment day of a card that names none: the end of the month.
const LastDay = 31

type ReadingKind string

const (
	Opening ReadingKind = "opening" // where a tracked account starts
	Check   ReadingKind = "check"   // compared with what is logged
	Value   ReadingKind = "value"   // what an investment was worth
)

// Reading is what the bank showed at one moment. On cards, positive is owed.
type Reading struct {
	ID          int64       `json:"id"`
	AccountID   int64       `json:"accountId"`
	Kind        ReadingKind `json:"kind"`
	AmountCents int64       `json:"amountCents"`
	AsOf        time.Time   `json:"asOf"`
	Source      string      `json:"source"`
	RecordedAt  time.Time   `json:"recordedAt"`
	// AdjustmentCents is the part of a difference accepted without an explanation.
	AdjustmentCents *int64 `json:"adjustmentCents,omitempty"`
	Reason          string `json:"reason,omitempty"`
}

// Balance is a worked out balance, or an investment's typed value.
type Balance struct {
	AccountID   int64     `json:"accountId"`
	AmountCents int64     `json:"amountCents"` // on cards, positive is owed
	AsOf        time.Time `json:"asOf"`
}

// AccountState is an account with its readings. Settle fills in the rest.
type AccountState struct {
	Account
	Readings []Reading `json:"-"` // oldest first

	Balance *Balance `json:"balance"` // nil without an opening or a value; not zero
	// LastCheck is the newest reading: the opening until there is a check.
	LastCheck *Reading `json:"lastCheck,omitempty"`
	// DifferenceCents is that reading less what is logged up to it. It is worked
	// out again each time, so logging what was missing clears it.
	DifferenceCents int64 `json:"differenceCents"`
	SinceCheck      int   `json:"transactionsSinceCheck"`
	CheckDueOn      Date  `json:"checkDueOn,omitempty"`
}

// Opening is the reading a tracked account starts from.
func (a AccountState) Opening() *Reading {
	for i := range a.Readings {
		if a.Readings[i].Kind == Opening {
			return &a.Readings[i]
		}
	}
	return nil
}

// Transfer is money between two of the user's own accounts. Paying a card is one,
// so it is never spending.
type Transfer struct {
	ID            int64      `json:"id"`
	FromAccountID int64      `json:"fromAccountId"`
	ToAccountID   int64      `json:"toAccountId"`
	AmountCents   int64      `json:"amountCents"`
	On            Date       `json:"on"`
	At            *time.Time `json:"at,omitempty"`
	Notes         string     `json:"notes,omitempty"`
	RecordedAt    time.Time  `json:"recordedAt"`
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

// Marks (received, paid) always carry a day. The instant is set only when it is
// known; it decides whether a reading taken the same day includes the mark.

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
	// The transfer that took the set-aside out of chequing, if there is one.
	TransferID *int64 `json:"transferId,omitempty"`
	MovedOn    Date   `json:"movedOn,omitempty"`
	MovedCents int64  `json:"movedCents,omitempty"`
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

type CostKind string

const (
	OneOff       CostKind = "one_off"
	Bill         CostKind = "bill"
	Subscription CostKind = "subscription"
)

type Unit string

const (
	Weeks  Unit = "week"
	Months Unit = "month"
	Years  Unit = "year"
)

// Every is how often a payment repeats.
type Every struct {
	Count int  `json:"count"`
	Unit  Unit `json:"unit"`
}

// Price is what a repeating payment costs from a day on.
type Price struct {
	StartsOn    Date  `json:"startsOn"`
	AmountCents int64 `json:"amountCents"`
}

// PlannedCost is a one-off cost, or a bill or subscription that repeats.
type PlannedCost struct {
	ID          int64    `json:"id"`
	UserID      int64    `json:"-"`
	Name        string   `json:"name"`
	Kind        CostKind `json:"kind"`
	AmountCents int64    `json:"amountCents"`      // until the first of Prices
	Prices      []Price  `json:"prices,omitempty"` // oldest first
	Varies      bool     `json:"varies,omitempty"` // the amount is only about right
	FirstDueOn  Date     `json:"firstDueOn"`
	Every       *Every   `json:"every,omitempty"` // nil is a one-off
	EndsOn      Date     `json:"endsOn,omitempty"`
	CategoryID  *int64   `json:"categoryId,omitempty"`  // set when a budget line also plans for it
	HouseholdID *int64   `json:"householdId,omitempty"` // nil is the personal budget
	// Statement holds what it is called on statements, besides its own name.
	Statement []string `json:"statementNames,omitempty"`
	// SaveUp holds money back ahead of time; nil follows the settings.
	SaveUp *bool `json:"saveUp,omitempty"`
	// PaidFromAccountID is what usually pays it; nil is the open chequing account.
	PaidFromAccountID *int64 `json:"paidFromAccountId,omitempty"`
	// BudgetMonthOffset is 1 when the cost belongs to the month after it is due.
	BudgetMonthOffset int          `json:"budgetMonthOffset"`
	Notes             string       `json:"notes,omitempty"`
	CreatedOn         Date         `json:"createdOn,omitempty"`
	Occurrences       []Occurrence `json:"occurrences,omitempty"` // touched ones only
}

// Repeats reports a bill or subscription.
func (c PlannedCost) Repeats() bool { return c.Every != nil }

// PriceOn is what the cost comes to when due on a day.
func (c PlannedCost) PriceOn(day Date) int64 {
	amount := c.AmountCents
	for _, p := range c.Prices {
		if p.StartsOn <= day {
			amount = p.AmountCents
		}
	}
	return amount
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
	MaxAgeDays   int   `json:"maxAgeDays"` // of logged transactions
	CheckDays    int   `json:"checkDays"`  // between bank checks
	// SaveFromMonths is how rare a payment must be to be saved for.
	SaveFromMonths int `json:"saveFromMonths"`
}

// DefaultSettings applies until the user saves their own.
func DefaultSettings() Settings {
	return Settings{HorizonDays: 14, MaxAgeDays: 3, CheckDays: 14, SaveFromMonths: 3}
}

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
	AllocationCents int64 // the total
	RecurringCents  int64 // the part of it that is bills and subscriptions due that month
	CategoryIDs     []int64
}

type Transaction struct {
	ID          int64     `json:"id"`
	AuthorID    int64     `json:"authorId"`
	HouseholdID *int64    `json:"householdId,omitempty"`
	CategoryID  *int64    `json:"categoryId,omitempty"`
	AccountID   *int64    `json:"accountId,omitempty"` // nil on what predates the accounts
	AmountCents int64     `json:"amountCents"`
	At          time.Time `json:"date"`
	RecordedAt  time.Time `json:"recordedAt"`
	Description string    `json:"description,omitempty"`
}

// Snapshot is everything Calculate reads.
type Snapshot struct {
	UserID          int64
	Accounts        []AccountState // open accounts
	Transfers       []Transfer
	CompleteThrough Date // empty if never said
	Sources         []IncomeSource
	Costs           []PlannedCost
	SharedCosts     []PlannedCost // what others in the user's households repeat, on its lines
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
	CodeCheckDue            Code = "check_due"
	CodeConfirmPay          Code = "confirm_pay"
	CodeConfirmPayment      Code = "confirm_payment"
	CodeMissingBudget       Code = "missing_budget"
	CodeTransactionsUnknown Code = "transactions_incomplete"

	// Warnings.
	CodeDifference        Code = "balance_difference"
	CodeCheckSoon         Code = "savings_check_due"
	CodeNoAccount         Code = "transactions_without_account"
	CodeOpeningDay        Code = "taken_as_in_opening"
	CodeCardPaymentMissed Code = "card_payment_not_logged"
	CodeLowBeforePayment  Code = "low_before_card_payment"
	CodePayMayHaveLanded  Code = "pay_may_have_landed"
	CodeOverdueCost       Code = "overdue_cost"
	CodeMayBePaid         Code = "may_be_paid"
	CodePossibleDuplicate Code = "possible_duplicate"
	CodeSameDay           Code = "same_day_as_opening"
	CodeSetAsideUnsure    Code = "set_aside_unsure"
	CodePayWaiting        Code = "pay_waiting"
	CodeAssumedPayment    Code = "assumed_payment"
	CodePriceChanged      Code = "price_changed"
	CodeChargedAfterEnd   Code = "charged_after_end"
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
	Date        Date   `json:"date,omitempty"` // the pay, due or reading date concerned
	Days        int    `json:"days,omitempty"` // age
	AmountCents int64  `json:"amountCents,omitempty"`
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
	Unmapped        []Transaction  `json:"unmapped"`
	Unassigned      []Transaction  `json:"unassigned"` // the user's, naming no account
	SavedForBills   []SavedBill    `json:"savedForBills"`
	Settings        Settings       `json:"settings"`
	Totals          Totals         `json:"totals"`

	// The results are nil when Status is needs_update, and so is Projection.
	UnbudgetedCents *int64      `json:"unbudgetedCents"`
	FreeCents       *int64      `json:"freeToSpendCents"`
	Limit           *Limit      `json:"limit"`
	Projection      *Projection `json:"projection"`
	// BudgetLeftCents is what remains on budget lines less unmapped spending.
	BudgetLeftCents int64 `json:"budgetLeftCents"`
}

type LimitKind string

const (
	ThisMonth   LimitKind = "this_month"
	LowestPoint LimitKind = "lowest_point"
)

// Limit says which of the two figures set free to spend: what this month leaves,
// or the lowest chequing gets once the next card payment has gone out.
type Limit struct {
	By          LimitKind `json:"by"`
	Date        Date      `json:"date"` // the month's end, or the lowest day
	MonthCents  int64     `json:"thisMonthCents"`
	LowestCents int64     `json:"lowestPointCents"`
	LowestOn    Date      `json:"lowestOn"`
	// From is the next card payment: today's spending leaves chequing then.
	From Date `json:"from"`
}

// SavedBill is money held back for a payment too rare for one month to carry.
type SavedBill struct {
	PlannedCostID int64  `json:"plannedCostId"`
	Name          string `json:"name"`
	DueOn         Date   `json:"dueOn"`
	AmountCents   int64  `json:"amountCents"`
	SavedCents    int64  `json:"savedCents"`
	// Counted is false once the bill itself is subtracted in full.
	Counted bool `json:"counted"`
}

// Totals are the terms of the two results:
//
//	unbudgeted = Chequing + PayThisMonth - Cards - Unassigned - Unspent - SetAside
//	this month = unbudgeted - Costs - Saved - Cushion
//
// Pay after month end, and what would be set aside from it, is information only:
// next month's budget is not subtracted, so its income must not be added.
type Totals struct {
	ChequingCents              int64 `json:"chequingCents"`
	PayThisMonthCents          int64 `json:"payThisMonthCents"`
	PayAfterMonthEndCents      int64 `json:"payAfterMonthEndCents"`
	CardsCents                 int64 `json:"cardsCents"`
	UnassignedCents            int64 `json:"unassignedCents"` // spending that names no account
	UnspentCents               int64 `json:"unspentBudgetCents"`
	SetAsideCents              int64 `json:"setAsideCents"`
	SetAsideAfterMonthEndCents int64 `json:"setAsideAfterMonthEndCents"`
	CostsCents                 int64 `json:"plannedCostsCents"`
	SavedForBillsCents         int64 `json:"savedForBillsCents"`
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
	// Waiting marks a due pay counted as still coming because it was said today
	// not to have landed.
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
	Kind              CostKind         `json:"kind"`
	DueOn             Date             `json:"dueOn"` // identifies the occurrence
	Date              Date             `json:"date"`  // DueOn unless moved
	AmountCents       int64            `json:"amountCents"`
	Status            OccurrenceStatus `json:"status"`
	PaidOn            Date             `json:"paidOn,omitempty"`
	PaidFromAccountID *int64           `json:"paidFromAccountId,omitempty"` // nil is chequing
	TransactionID     *int64           `json:"transactionId,omitempty"`
	Matched           bool             `json:"matched,omitempty"` // paid by a transaction of the same name
	Varies            bool             `json:"varies,omitempty"`  // the amount is only about right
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
	RecurringCents  int64  `json:"recurringCents,omitempty"`
	SpentCents      int64  `json:"spentCents"`
	// PaidUnloggedCents is money already gone for this line with no transaction yet.
	PaidUnloggedCents int64 `json:"paidUnloggedCents"`
	UnspentCents      int64 `json:"unspentCents"`
}

// Projection is the chequing balance at the end of each of the next 42 days.
// Budgets are spent evenly on the card paid next, and cards on their payment day.
type Projection struct {
	Days []DayBalance `json:"days"`
	// Lowest is over every day; Limit has the one that counts.
	Lowest   DayBalance    `json:"lowest"`
	Payments []CardPayment `json:"cardPayments"`
}

type DayBalance struct {
	Date         Date  `json:"date"`
	BalanceCents int64 `json:"balanceCents"`
}

type CardPayment struct {
	AccountID   int64  `json:"accountId"`
	Account     string `json:"account"`
	Date        Date   `json:"date"`
	AmountCents int64  `json:"amountCents"`
}
