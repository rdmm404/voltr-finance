package forecast

import "time"

// Result is a completed forecast. Months that never happen are zero.
type Result struct {
	Paycheques []Paycheque
	Months     []MonthResult
	Goals      []GoalSummary
	Years      []YearSummary
	OneOffs    []PlacedOneOff
	Summary    Summary
	Warnings   []Warning
}

// Paycheque is one salary payment.
type Paycheque struct {
	Date       time.Time
	Gross      Cents
	Net        Cents
	Tax        Cents
	CPPEI      Cents // CPP + CPP2 + EI
	CPP        Cents
	CPP2       Cents
	EI         Cents
	Retirement Cents
	Deductions Cents
	Match      Cents
	TaxSaved   Cents
}

// MonthResult is one row of the forecast.
type MonthResult struct {
	Month Month

	PayCount     int
	RegularPay   Cents // the pays a month normally has: PaysPerYear / 12
	ExtraPay     Cents // any beyond those
	SecondIncome Cents
	Refund       Cents
	Income       Cents

	Costs          []CostAmount
	RecurringSpend Cents
	RunningCosts   Cents
	OneOffs        Cents
	Spend          Cents

	// ChequingChange is what the month kept in (or drew from) chequing before
	// purchases, advances and borrowing.
	ChequingChange Cents
	Chequing       Cents

	Goals           []GoalMonth
	Invested        Cents
	InvestedBalance Cents
	Overflow        Cents
	OverflowBalance Cents

	Borrowed           Cents
	BorrowedOverflow   Cents
	RegisteredDeposits Cents
	RegisteredWithdraw Cents
	RegisteredRoom     Cents

	// Target is nil for a partial first month.
	Target *TargetResult
}

// CostAmount is a recurring cost after its rises.
type CostAmount struct {
	Key    string
	Amount Cents
}

// GoalMonth is one goal's month.
type GoalMonth struct {
	Key          string
	Target       Cents // in force this month
	Contribution Cents // includes repayments
	Balance      Cents
	Progress     Cents // balance plus advance already paid
	Borrowed     Cents
	Advance      Cents
	AdvanceShort Cents // part of Advance paid from chequing
	Spent        Cents // full cost in the month it is spent
	FromFund     Cents // part of the cost taken from the goal
	Shortfall    Cents // part of the cost the goal lacked
}

// TargetStatus grades a month against the savings target.
type TargetStatus string

const (
	// TargetMet fits planned spending.
	TargetMet TargetStatus = "met"
	// TargetNeedsCuts needs less flexible spending.
	TargetNeedsCuts TargetStatus = "needs_cuts"
	// TargetMissed misses even with no flexible spending.
	TargetMissed TargetStatus = "missed"
)

// TargetResult checks regular pay, before retirement contributions, against the
// savings target.
type TargetResult struct {
	TakeHome  Cents
	MaxSpend  Cents
	Planned   Cents
	Committed Cents // planned without flexible costs
	Status    TargetStatus
}

// GoalSummary is a goal's outcome over the horizon.
type GoalSummary struct {
	Key string
	// Target is the one in force when the goal was spent, or at the end of the
	// horizon if it was not.
	Target Cents
	// FundedMonth is the first month, up to the month it is spent, in which
	// progress reaches Target (less any indexing still to come).
	FundedMonth Month
	SpentMonth  Month
	// ProgressAtSpend and Shortfall are zero until the goal is spent.
	ProgressAtSpend Cents
	Shortfall       Cents
	AdvanceShort    Cents
	EndBalance      Cents
	Borrowed        Cents
}

// YearSummary totals twelve months counted from the start.
type YearSummary struct {
	Start              Month
	Gross              Cents
	SecondGross        Cents
	TakeHome           Cents
	Refunds            Cents
	Retirement         Cents // own contributions
	Match              Cents
	TaxSaved           Cents
	RegisteredDeposits Cents
	// DeductionsPaidOff is the first pay with no CPP or EI left to pay.
	DeductionsPaidOff time.Time
}

// PlacedOneOff is a one-off with its resolved month.
type PlacedOneOff struct {
	Key       string
	Month     Month
	Amount    Cents
	InHorizon bool
}

// Summary is the headline outcome. "First year" figures cover the first twelve
// months, or the whole horizon if shorter.
type Summary struct {
	AverageTakeHome Cents
	AverageSpend    Cents
	FreeCash        Cents
	// FreeAfterPurchases is FreeCash once every goal with a running cost is
	// bought: the same average over the twelve months after the last of them,
	// running costs taken off. It is nil when there is no such goal, or the
	// horizon does not hold twelve months after the last purchase.
	FreeAfterPurchases *Cents `json:",omitempty"`
	// TightestAfterPurchases is the lowest of those months counting only the
	// usual number of pays and no refund.
	TightestAfterPurchases *Cents `json:",omitempty"`
	// RetirementCashCost is the first year's own contribution, less tax saved
	// if it is saved at source.
	RetirementCashCost Cents

	LowestChequing      Cents
	LowestChequingMonth Month
	LowestRoom          Cents
	InvestedEnd         Cents
	OverflowEnd         Cents
	TargetMonthsMet     int
}

// WarningCode identifies a problem or note; callers write the sentences.
type WarningCode string

const (
	WarnChequingNegative      WarningCode = "chequing_negative"
	WarnChequingBelowFloor    WarningCode = "chequing_below_floor"
	WarnGoalNeverFunded       WarningCode = "goal_never_funded"
	WarnGoalSpentShort        WarningCode = "goal_spent_short"
	WarnGoalShortAtDate       WarningCode = "goal_short_at_date"
	WarnGoalDateBeyondHorizon WarningCode = "goal_date_beyond_horizon"
	WarnRoomExceeded          WarningCode = "registered_room_exceeded"
	WarnOneOffAfterGoal       WarningCode = "one_off_not_before_goal"
	WarnOneOffBeyondHorizon   WarningCode = "one_off_beyond_horizon"
	WarnBorrowed              WarningCode = "borrowed"
	WarnAdvanceShort          WarningCode = "advance_short"
	WarnGoalBelowTarget       WarningCode = "goal_below_target_at_end"
)

// Severity ranks a warning.
type Severity string

const (
	SeverityProblem Severity = "problem"
	SeverityWatch   Severity = "watch"
	SeverityNote    Severity = "note"
)

// Warning carries the facts behind one code; unused fields are zero.
type Warning struct {
	Code     WarningCode
	Severity Severity
	Goal     string // a goal key or Overflow
	OneOff   string
	Month    Month
	Months   []Month
	Amount   Cents
}
