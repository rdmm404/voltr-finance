package api

import "time"

// Money is a decimal string such as "1234.56", calendar days are YYYY-MM-DD and
// instants are RFC3339. Records are selected by name.

type CashSettings struct {
	CushionAmount              string `json:"cushionAmount"`
	UpcomingCostsDays          int    `json:"upcomingCostsDays"`
	TransactionsStaleAfterDays int    `json:"transactionsStaleAfterDays"`
	BankCheckEveryDays         int    `json:"bankCheckEveryDays"`
	// AutoSaveMinIntervalMonths is how rare a payment must be to be saved for.
	AutoSaveMinIntervalMonths int `json:"autoSaveMinIntervalMonths"`
	// AutoSaveMinAmount is the smallest payment that is saved for unasked.
	AutoSaveMinAmount string `json:"autoSaveMinAmount"`
}

// UpdateCashSettingsRequest changes only the fields that are present.
type UpdateCashSettingsRequest struct {
	UserID                     int64   `json:"userId"`
	CushionAmount              *string `json:"cushionAmount,omitempty"`
	UpcomingCostsDays          *int    `json:"upcomingCostsDays,omitempty"`
	TransactionsStaleAfterDays *int    `json:"transactionsStaleAfterDays,omitempty"`
	BankCheckEveryDays         *int    `json:"bankCheckEveryDays,omitempty"`
	AutoSaveMinIntervalMonths  *int    `json:"autoSaveMinIntervalMonths,omitempty"`
	AutoSaveMinAmount          *string `json:"autoSaveMinAmount,omitempty"`
}

type SetCheckpointRequest struct {
	UserID          int64  `json:"userId"`
	CompleteThrough string `json:"completeThrough"`
}

type Checkpoint struct {
	CompleteThrough string `json:"completeThrough"`
}

type Account struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	PaymentDay int    `json:"paymentDay,omitempty"` // cards; 31 is the last day of any month
	ClosedOn   string `json:"closedOn,omitempty"`
	PocketOf   string `json:"pocketOf,omitempty"` // the chequing or savings account a pocket is in
}

// AccountStatus is an account as it stands. Its balance is worked out from the
// opening one and everything logged since; an investment's is its last value.
type AccountStatus struct {
	Account
	Balance *string `json:"balance"` // null is unknown, not zero; on cards, positive is owed
	// NotAssigned is what an account with pockets holds outside them. Its balance
	// holds both.
	NotAssigned *string `json:"notAssigned,omitempty"`
	// Short is what a pocket should hold on top of its balance: its account does
	// not have it. The next money in puts it back.
	Short *string `json:"short,omitempty"`
	// LastCheck is the last thing the bank showed: the opening balance until
	// there is a check.
	LastCheck      *AccountReading `json:"lastCheck,omitempty"`
	DaysSinceCheck int             `json:"daysSinceCheck"`
	CheckDueOn     string          `json:"checkDueOn,omitempty"`
	// Difference is that reading less what is logged up to it.
	Difference             string `json:"difference"`
	TransactionsSinceCheck int    `json:"transactionsSinceCheck"`
}

type AccountReading struct {
	Kind   string    `json:"kind"` // opening, check or value
	Amount string    `json:"amount"`
	AsOf   time.Time `json:"asOf"`
	// Accepted is the part of a difference that was accepted unexplained.
	Accepted *string `json:"accepted,omitempty"`
	Reason   string  `json:"reason,omitempty"`
	Source   string  `json:"source"`
}

// CreateAccountRequest may carry the opening balance; an account counts only
// once it has one.
type CreateAccountRequest struct {
	UserID     int64      `json:"userId"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	PaymentDay int        `json:"paymentDay,omitempty"` // cards; the last day of the month if absent
	Balance    *string    `json:"balance,omitempty"`
	AsOf       *time.Time `json:"asOf,omitempty"` // now if absent
	// PocketOf adds a pocket of that chequing or savings account, empty and without a balance
	// or a kind.
	PocketOf string `json:"pocketOf,omitempty"`
}

type UpdateAccountRequest struct {
	UserID     int64   `json:"userId"`
	Account    string  `json:"account"`
	Name       *string `json:"name,omitempty"`
	PaymentDay *int    `json:"paymentDay,omitempty"`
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

// CheckAccountsRequest says what the bank shows at one moment, all or none.
type CheckAccountsRequest struct {
	UserID   int64          `json:"userId"`
	Balances []BalanceEntry `json:"balances"`
	AsOf     *time.Time     `json:"asOf,omitempty"` // now if absent
}

// CheckedAccount is an account after a check. Result is opening for its first
// balance, check for a comparison and value for an investment.
type CheckedAccount struct {
	Result string `json:"result"`
	AccountStatus
}

// AcceptDifferenceRequest counts what the last check found without explaining
// it; Undo takes that back.
type AcceptDifferenceRequest struct {
	UserID  int64  `json:"userId"`
	Account string `json:"account"`
	Reason  string `json:"reason,omitempty"`
	Undo    bool   `json:"undo,omitempty"`
}

// AccountHistory lists what the bank showed, newest first.
type AccountHistory struct {
	Account  string           `json:"account"`
	Readings []AccountReading `json:"readings"`
}

// Transfer is money between two of the user's accounts. Paying a card is one.
type Transfer struct {
	ID     int64      `json:"id"`
	From   string     `json:"from"`
	To     string     `json:"to"`
	Amount string     `json:"amount"`
	On     string     `json:"on"`
	At     *time.Time `json:"at,omitempty"`
	Notes  string     `json:"notes,omitempty"`
}

type CreateTransferRequest struct {
	UserID  int64      `json:"userId"`
	From    string     `json:"from"`
	To      string     `json:"to"`
	Amount  string     `json:"amount"`
	On      string     `json:"on,omitempty"`
	At      *time.Time `json:"at,omitempty"`
	Notes   string     `json:"notes,omitempty"`
	Preview bool       `json:"preview,omitempty"` // only show what it would do
	// HouseholdIDs are those whose budgets count next month.
	HouseholdIDs []int64 `json:"householdIds,omitempty"`
}

// AddedTransfer is a transfer and, when a pocket is on one side of it, what it
// does to that pocket. Logged is false for a preview.
type AddedTransfer struct {
	Transfer
	Logged bool          `json:"logged"`
	Pocket *PocketEffect `json:"pocket,omitempty"`
}

type PocketEffect struct {
	Name      string     `json:"name"`
	NextMonth string     `json:"nextMonth"` // YYYY-MM
	Before    PocketSide `json:"before"`
	After     PocketSide `json:"after"`
}

type PocketSide struct {
	In        string `json:"in"`
	Held      string `json:"held"`      // what chequing still holds back for it this month
	NextShare string `json:"nextShare"` // what next month puts in
	// FreeToSpend is null when the position needs an update, and NextMonthLeft
	// when no pay is known for next month.
	FreeToSpend   *string `json:"freeToSpend"`
	NextMonthLeft *string `json:"nextMonthLeft"`
}

type DeleteTransferRequest struct {
	UserID int64 `json:"userId"`
	ID     int64 `json:"id"`
}

type DeletedTransfer struct {
	ID int64 `json:"id"`
}

type PaySource struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Frequency string `json:"frequency"`
	AnchorOn  string `json:"anchorOn"`
	SecondDay int    `json:"secondDay,omitempty"`
	// Salary is today's yearly gross. FixedNet is the usual take-home of a job
	// without a salary.
	Salary   *string `json:"salary,omitempty"`
	FixedNet *string `json:"fixedNet,omitempty"`
	EndsOn   string  `json:"endsOn,omitempty"`
}

type CreatePaySourceRequest struct {
	UserID    int64  `json:"userId"`
	Name      string `json:"name"`
	Frequency string `json:"frequency"`
	AnchorOn  string `json:"anchorOn"`
	SecondDay int    `json:"secondDay,omitempty"`
	// One of them is needed: the yearly gross, or the take-home of each pay.
	Salary   *string `json:"salary,omitempty"`
	FixedNet *string `json:"fixedNet,omitempty"`
}

type UpdatePaySourceRequest struct {
	UserID    int64   `json:"userId"`
	Source    string  `json:"source"`
	Name      *string `json:"name,omitempty"`
	Frequency *string `json:"frequency,omitempty"`
	AnchorOn  *string `json:"anchorOn,omitempty"`
	SecondDay *int    `json:"secondDay,omitempty"`
	FixedNet  *string `json:"fixedNet,omitempty"` // empty removes it
}

// Payroll is what a job pays and holds back.
type Payroll struct {
	Source            string         `json:"source"`
	Salaries          []SalaryRate   `json:"salaries"`
	RetirementPercent float64        `json:"retirementPercent"`        // of gross
	RetirementFrom    string         `json:"retirementFrom,omitempty"` // YYYY-MM; absent is always
	TaxAtSource       bool           `json:"taxAtSource"`
	WithholdingScale  float64        `json:"withholdingScale"`
	Match             []MatchTier    `json:"match"`
	Deductions        []PayDeduction `json:"deductions"`
	Note              string         `json:"note,omitempty"`
	NextPay           *WorkedPay     `json:"nextPay,omitempty"`
}

// SalaryRate is a yearly gross salary from a day on. A raise is another one.
type SalaryRate struct {
	EffectiveOn string `json:"effectiveOn"`
	Annual      string `json:"annual"`
	Note        string `json:"note,omitempty"`
}

// MatchTier is what the employer adds per dollar of retirement savings, up to a
// percent of gross. It does not change take-home.
type MatchTier struct {
	UpToPercent float64 `json:"upToPercent"`
	Rate        float64 `json:"rate"` // 1 matches in full
}

// PayDeduction is a fixed amount taken after tax from every pay.
type PayDeduction struct {
	Name   string `json:"name"`
	PerPay string `json:"perPay"`
	Note   string `json:"note,omitempty"`
}

// WorkedPay is how a take-home was worked out: gross less the rest of it.
type WorkedPay struct {
	PayOn         string `json:"payOn"`
	Gross         string `json:"gross"`
	IncomeTax     string `json:"incomeTax"`
	CPP           string `json:"cpp"`
	EI            string `json:"ei"`
	Retirement    string `json:"retirement"`
	Deductions    string `json:"deductions"`
	Net           string `json:"net"`
	EmployerMatch string `json:"employerMatch"` // on top of gross
}

// UpdatePayrollRequest changes what it holds, all of it or nothing.
type UpdatePayrollRequest struct {
	UserID            int64          `json:"userId"`
	Source            string         `json:"source,omitempty"`
	RetirementPercent *float64       `json:"retirementPercent,omitempty"`
	RetirementFrom    *string        `json:"retirementFrom,omitempty"` // YYYY-MM; empty is always
	TaxAtSource       *bool          `json:"taxAtSource,omitempty"`
	WithholdingScale  *float64       `json:"withholdingScale,omitempty"`
	Note              *string        `json:"note,omitempty"`
	Salaries          []SalaryRate   `json:"salaries,omitempty"` // replaces the one from the same day
	RemoveSalaries    []string       `json:"removeSalaries,omitempty"`
	Deductions        []PayDeduction `json:"deductions,omitempty"` // replaces the one of the same name
	RemoveDeductions  []string       `json:"removeDeductions,omitempty"`
	Match             *[]MatchTier   `json:"match,omitempty"` // replaces all tiers
}

type EndPaySourceRequest struct {
	UserID    int64  `json:"userId"`
	Source    string `json:"source,omitempty"`
	LastPayOn string `json:"lastPayOn"`
}

const (
	CashStatusOK          = "ok"
	CashStatusNeedsUpdate = "needs_update"
)

// CashPosition is the cash answer. UnbudgetedCash, FreeToSpend, Limit and
// Projection are null when Status is needs_update.
type CashPosition struct {
	Status                      string           `json:"status"`
	Today                       string           `json:"today"`
	Horizon                     string           `json:"horizon"`
	Reasons                     []CashNotice     `json:"reasons"`
	Warnings                    []CashNotice     `json:"warnings"`
	UnbudgetedCash              *string          `json:"unbudgetedCash"`
	FreeToSpend                 *string          `json:"freeToSpend"`
	Limit                       *CashLimit       `json:"limit"`
	BudgetLeft                  *string          `json:"budgetLeft"`
	Totals                      *CashTotals      `json:"totals"`
	Accounts                    []AccountStatus  `json:"accounts"`
	TransactionsCompleteThrough string           `json:"transactionsCompleteThrough,omitempty"`
	Pays                        []CashPay        `json:"pays"`
	PlannedCosts                []CashCostItem   `json:"plannedCosts"`
	BudgetLines                 []CashBudgetLine `json:"budgetLines"`
	Unassigned                  []CashTxn        `json:"unassigned"` // the user's, naming no account
	Unmapped                    []CashTxn        `json:"unmapped"`   // in no budget line
	SavedForBills               []SavedBill      `json:"savedForBills"`
	// ChequingBreakdown says where the money in chequing is going and adds up to
	// it. SuggestedTransfers put money for a cost in the account that pays it.
	ChequingBreakdown  []ChequingUse       `json:"chequingBreakdown"`
	SuggestedTransfers []SuggestedTransfer `json:"suggestedTransfers"`
	Settings           CashSettings        `json:"settings"`
	Projection         *CashProjection     `json:"projection,omitempty"`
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
	Amount        string `json:"amount,omitempty"`
	// Fix is added by the CLI to reasons: the commands that resolve this one.
	Fix []CashFix `json:"fix,omitempty"`
}

// CashFix is one command to run, and when it applies.
type CashFix struct {
	When string `json:"when,omitempty"`
	Run  string `json:"run"`
}

// CashLimit says which of two figures set freeToSpend: what this month leaves, or
// the lowest chequing gets once the next card payment (From) has gone out.
type CashLimit struct {
	By          string `json:"by"`   // this_month or lowest_point
	Date        string `json:"date"` // the month's end, or the lowest day
	ThisMonth   string `json:"thisMonth"`
	LowestPoint string `json:"lowestPoint"`
	LowestOn    string `json:"lowestOn"`
	From        string `json:"from"`
}

// SavedBill is money saved up for a bill or a cost ahead of time. Saved is in
// Account already, and chequing holds Held until the rest of this month's share
// is there too.
type SavedBill struct {
	Name       string `json:"name"`
	DueOn      string `json:"dueOn"`
	Amount     string `json:"amount"`            // left to pay of it
	Account    string `json:"account,omitempty"` // a pocket, or the savings account that pays it; absent is chequing
	InChequing bool   `json:"inChequing"`        // Account is a part of chequing
	Saved      string `json:"saved"`
	Held       string `json:"held"`
	Counted    bool   `json:"counted"` // the cost itself is subtracted in full
}

// ChequingUse is one part of the money in chequing. Kind is card, no_account,
// costs, budgets, saved, cushion, lowest_point, pay_to_come (negative) or free.
type ChequingUse struct {
	Kind   string `json:"kind"`
	Label  string `json:"label"`
	Amount string `json:"amount"`
}

type SuggestedTransfer struct {
	From   string   `json:"from"`
	To     string   `json:"to"`
	Amount string   `json:"amount"`
	Costs  []string `json:"costs"`
	Back   bool     `json:"back,omitempty"` // repays chequing for what it paid
	// Run is added by the CLI: the command that logs it once it is made.
	Run string `json:"run,omitempty"`
}

// CashTotals are the terms of the results:
//
//	unbudgetedCash = chequing + payThisMonth - cards - unassigned - unspentBudget
//	limit.thisMonth = unbudgetedCash - plannedCosts - savedForBills - cushion
//
// PayAfterMonthEnd is information only and in neither, and Savings is never
// counted.
type CashTotals struct {
	Chequing         string `json:"chequing"`
	PayThisMonth     string `json:"payThisMonth"`
	PayAfterMonthEnd string `json:"payAfterMonthEnd"`
	Cards            string `json:"cards"`
	Unassigned       string `json:"unassigned"`
	UnspentBudget    string `json:"unspentBudget"`
	PlannedCosts     string `json:"plannedCosts"`
	SavedForBills    string `json:"savedForBills"`
	Cushion          string `json:"cushion"`
	Savings          string `json:"savings"`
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

type CashCostItem struct {
	Name            string  `json:"name"`
	Kind            string  `json:"kind"`  // one_off, bill or subscription
	DueOn           string  `json:"dueOn"` // identifies the occurrence
	Date            string  `json:"date"`
	Amount          string  `json:"amount"`
	Status          string  `json:"status"`
	Paid            string  `json:"paid"` // what its transactions add up to, which may be a part
	PaidOn          string  `json:"paidOn,omitempty"`
	FromAccount     string  `json:"fromAccount,omitempty"` // absent is chequing
	TransactionIDs  []int64 `json:"transactionIds,omitempty"`
	Matched         bool    `json:"matched,omitempty"`     // paid by a transaction of its name
	MoreComing      bool    `json:"moreComing,omitempty"`  // said not to be all paid yet
	Rough           bool    `json:"rough,omitempty"`       // the amount is only about right
	FromSavings     bool    `json:"fromSavings,omitempty"` // never touches free to spend or the projection
	CoveredByBudget string  `json:"coveredByBudget"`
	Counted         string  `json:"counted"`
}

type CashBudgetLine struct {
	HouseholdID *int64 `json:"householdId,omitempty"`
	Budget      string `json:"budget"`
	Line        string `json:"line"`
	Allocation  string `json:"allocation"`
	Recurring   string `json:"recurring"` // the part of it that is bills and subscriptions
	Spent       string `json:"spent"`
	Unspent     string `json:"unspent"`
}

type CashTxn struct {
	ID          int64     `json:"id"`
	Date        time.Time `json:"date"`
	Amount      string    `json:"amount"`
	Description string    `json:"description,omitempty"`
}

type CashProjection struct {
	Days         []CashDay         `json:"days,omitempty"` // only when asked for
	Lowest       CashDay           `json:"lowest"`
	CardPayments []CashCardPayment `json:"cardPayments"`
}

// CashCardPayment is a card payment the projection expects.
type CashCardPayment struct {
	Account string `json:"account"`
	Date    string `json:"date"`
	Amount  string `json:"amount"`
}

type CashDay struct {
	Date    string `json:"date"`
	Balance string `json:"balance"`
}

// ---- pays ----

// Pay is one payday, derived or stored.
type Pay struct {
	Source         string     `json:"source"`
	PayOn          string     `json:"payOn"`
	State          string     `json:"state"` // as the position uses it
	ExpectedAmount string     `json:"expectedAmount"`
	GrossAmount    *string    `json:"grossAmount,omitempty"` // as received, else worked out from the salary
	FromSchedule   bool       `json:"fromSchedule"`
	ReceivedOn     string     `json:"receivedOn,omitempty"`
	ReceivedAt     *time.Time `json:"receivedAt,omitempty"`
	ReceivedAmount *string    `json:"receivedAmount,omitempty"`
	WaitingAsOf    *time.Time `json:"waitingAsOf,omitempty"` // when it was last said not to have landed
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
// With neither, it happened today, at a time nobody said.

type ReceivePayRequest struct {
	UserID int64      `json:"userId"`
	Source string     `json:"source,omitempty"`
	PayOn  string     `json:"payOn"`
	Amount string     `json:"amount"`
	Gross  *string    `json:"gross,omitempty"` // absent is what the salary gives
	On     string     `json:"on,omitempty"`
	At     *time.Time `json:"at,omitempty"`
}

type PayRequest struct {
	UserID int64  `json:"userId"`
	Source string `json:"source,omitempty"`
	PayOn  string `json:"payOn"`
}

// ---- planned costs, bills and subscriptions ----

// Every is how often a payment repeats: 3 of unit month is once a quarter.
type Every struct {
	Count int    `json:"count"`
	Unit  string `json:"unit"` // week, month or year
}

type Price struct {
	StartsOn string `json:"startsOn"`
	Amount   string `json:"amount"`
}

// PlannedCost is a one-off cost, or a bill or subscription, which repeats.
type PlannedCost struct {
	ID                int64   `json:"id"`
	Name              string  `json:"name"`
	Kind              string  `json:"kind"`             // one_off, bill or subscription
	Amount            string  `json:"amount"`           // today's price
	Prices            []Price `json:"prices,omitempty"` // every one it has had or will have, when there is more than one
	Rough             bool    `json:"rough,omitempty"`  // the amount is only about right
	FirstDueOn        string  `json:"firstDueOn"`
	Every             *Every  `json:"every"` // null is a one-off
	EndsOn            string  `json:"endsOn,omitempty"`
	Category          string  `json:"category,omitempty"` // code
	HouseholdID       *int64  `json:"householdId,omitempty"`
	FromAccount       string  `json:"fromAccount,omitempty"`      // absent is chequing
	Pocket            string  `json:"pocket,omitempty"`           // where it is saved up
	StatementPattern  string  `json:"statementPattern,omitempty"` // a regular expression for what statements call it
	SaveUp            *bool   `json:"saveUp,omitempty"`           // absent follows the settings
	SaveFrom          string  `json:"saveFrom,omitempty"`         // YYYY-MM; absent is when it was added
	BudgetMonthOffset int     `json:"budgetMonthOffset"`
	Notes             string  `json:"notes,omitempty"`
}

// SavedCost is a cost after a write, with the budget lines that followed it.
type SavedCost struct {
	PlannedCost
	BudgetChanges []BudgetLineChange `json:"budgetChanges"`
	Remarks       []string           `json:"remarks,omitempty"`
}

type BudgetLineChange struct {
	HouseholdID *int64 `json:"householdId,omitempty"`
	Budget      string `json:"budget"`
	Month       string `json:"month"` // YYYY-MM
	Line        string `json:"line"`
	Before      string `json:"before"`
	After       string `json:"after"`
	Recurring   string `json:"recurring"` // the part of After that is bills and subscriptions
}

// RecurringPayment is a bill or subscription as it stands today.
type RecurringPayment struct {
	PlannedCost
	State      string     `json:"state"` // paid, partly_paid, due_soon, late, unknown, upcoming or ended
	NextDueOn  string     `json:"nextDueOn,omitempty"`
	NextAmount string     `json:"nextAmount"`
	DueOn      string     `json:"dueOn,omitempty"` // the date a late, unknown or partly paid state is about
	PaidSoFar  string     `json:"paidSoFar,omitempty"`
	LastPaidOn string     `json:"lastPaidOn,omitempty"`
	LastPaid   string     `json:"lastPaid,omitempty"`
	PerMonth   string     `json:"perMonth"`
	PerYear    string     `json:"perYear"`
	Saved      *SavedBill `json:"saved,omitempty"`
	// NoBudgetLine: nothing in this month's budget plans for it, so it is
	// subtracted as a planned cost.
	NoBudgetLine bool `json:"noBudgetLine,omitempty"`
}

type RecurringPayments struct {
	Payments []RecurringPayment `json:"payments"`
	PerMonth string             `json:"perMonth"` // all that have not ended
	PerYear  string             `json:"perYear"`
}

// SuggestedPayment is a charge that looks like a bill or subscription. Nothing
// is added until someone does.
type SuggestedPayment struct {
	Name           string  `json:"name"`
	Amount         string  `json:"amount"`
	Rough          bool    `json:"rough,omitempty"`
	Every          Every   `json:"every"`
	LastOn         string  `json:"lastOn"`
	NextDueOn      string  `json:"nextDueOn"`
	Charges        int     `json:"charges"`
	Category       string  `json:"category,omitempty"`
	HouseholdID    *int64  `json:"householdId,omitempty"`
	FromAccount    string  `json:"fromAccount,omitempty"`
	TransactionIDs []int64 `json:"transactionIds"`
	// Add is written by the CLI: the command that adds it.
	Add string `json:"add,omitempty"`
}

type CreatePlannedCostRequest struct {
	UserID            int64  `json:"userId"`
	Name              string `json:"name"`
	Kind              string `json:"kind,omitempty"` // one_off, or bill when it repeats
	Amount            string `json:"amount"`
	Rough             bool   `json:"rough,omitempty"`
	FirstDueOn        string `json:"firstDueOn"`
	Every             *Every `json:"every,omitempty"`
	EndsOn            string `json:"endsOn,omitempty"`
	Category          string `json:"category,omitempty"`
	HouseholdID       *int64 `json:"householdId,omitempty"`
	FromAccount       string `json:"fromAccount,omitempty"`
	Pocket            string `json:"pocket,omitempty"` // one of its own in chequing if absent
	StatementPattern  string `json:"statementPattern,omitempty"`
	SaveUp            *bool  `json:"saveUp,omitempty"`
	SaveFrom          string `json:"saveFrom,omitempty"` // YYYY-MM
	BudgetMonthOffset int    `json:"budgetMonthOffset,omitempty"`
	Notes             string `json:"notes,omitempty"`
	// AlreadyInBudget takes it out of the part of its line set by hand, so the
	// line's total stays.
	AlreadyInBudget bool `json:"alreadyInBudget,omitempty"`
}

type UpdatePlannedCostRequest struct {
	UserID int64   `json:"userId"`
	Cost   string  `json:"cost"`
	Name   *string `json:"name,omitempty"`
	Kind   *string `json:"kind,omitempty"`
	Amount *string `json:"amount,omitempty"`
	// PriceFrom is when a bill or subscription starts to cost Amount: the next
	// unpaid date if absent. Earlier dates keep the old price.
	PriceFrom         string  `json:"priceFrom,omitempty"`
	Rough             *bool   `json:"rough,omitempty"`
	FirstDueOn        *string `json:"firstDueOn,omitempty"`
	Every             *Every  `json:"every,omitempty"`
	ClearEvery        bool    `json:"clearEvery,omitempty"`
	Category          *string `json:"category,omitempty"`
	ClearCategory     bool    `json:"clearCategory,omitempty"` // also clears the household and budget month
	HouseholdID       *int64  `json:"householdId,omitempty"`
	ClearHouseholdID  bool    `json:"clearHouseholdId,omitempty"`
	FromAccount       *string `json:"fromAccount,omitempty"`
	ClearFromAccount  bool    `json:"clearFromAccount,omitempty"`
	Pocket            *string `json:"pocket,omitempty"`
	ClearPocket       bool    `json:"clearPocket,omitempty"`      // back to one of its own in chequing
	StatementPattern  *string `json:"statementPattern,omitempty"` // empty removes it
	SaveUp            *bool   `json:"saveUp,omitempty"`
	ClearSaveUp       bool    `json:"clearSaveUp,omitempty"` // back to the settings
	SaveFrom          *string `json:"saveFrom,omitempty"`    // YYYY-MM; empty is when it was added
	EndsOn            *string `json:"endsOn,omitempty"`      // empty removes it
	BudgetMonthOffset *int    `json:"budgetMonthOffset,omitempty"`
	Notes             *string `json:"notes,omitempty"`
}

type EndPlannedCostRequest struct {
	UserID int64  `json:"userId"`
	Cost   string `json:"cost"`
	LastOn string `json:"lastOn"`
}

// Occurrence is one due date of a planned cost. DueOn identifies it, even when moved.
type Occurrence struct {
	Cost           string  `json:"cost"`
	Kind           string  `json:"kind"`
	DueOn          string  `json:"dueOn"`
	Date           string  `json:"date"` // dueOn unless moved
	Amount         string  `json:"amount"`
	Status         string  `json:"status"`
	Overdue        bool    `json:"overdue"`
	Paid           string  `json:"paid"` // what its transactions add up to, which may be a part
	PaidOn         string  `json:"paidOn,omitempty"`
	FromAccount    string  `json:"fromAccount,omitempty"`
	TransactionIDs []int64 `json:"transactionIds,omitempty"`
	MoreComing     bool    `json:"moreComing,omitempty"`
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

// LinkTransactionRequest says which transactions paid a due date, on top of
// those linked before. Close says nothing more is coming, whatever they add up
// to, and More that more is. Either may come without a transaction.
type LinkTransactionRequest struct {
	UserID         int64   `json:"userId"`
	Cost           string  `json:"cost"`
	DueOn          string  `json:"dueOn"`
	TransactionIDs []int64 `json:"transactionIds,omitempty"`
	Close          bool    `json:"close,omitempty"`
	More           bool    `json:"more,omitempty"`
}

// UnlinkTransactionRequest says which transactions did not pay a cost, linked or
// recognised by name. They are not recognised as it again.
type UnlinkTransactionRequest struct {
	UserID         int64   `json:"userId"`
	Cost           string  `json:"cost"`
	DueOn          string  `json:"dueOn"`
	TransactionIDs []int64 `json:"transactionIds"`
}
