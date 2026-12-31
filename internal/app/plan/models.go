// Package plan is what a user means to do with money over the coming years:
// goals, pay facts, assumptions and saved scenarios. It reads balances, pay
// calendars, budgets and planned costs from the cash side and keeps no copy of
// them, and it turns the whole into a forecast.
package plan

import (
	"rdmm404/voltr-finance/internal/app/cash"
	"rdmm404/voltr-finance/internal/app/forecast"
)

type Confidence string

const (
	Confirmed Confidence = "confirmed"
	Assumed   Confidence = "assumed"
	Rough     Confidence = "rough"
)

// Sureness says how much an entered figure can be trusted.
type Sureness struct {
	Confidence Confidence `json:"confidence,omitempty"`
	Note       string     `json:"note,omitempty"`
}

type GoalKind string

const (
	Keep GoalKind = "keep" // held, never spent
	Buy  GoalKind = "buy"
)

type SpendRule string

const (
	WhenFunded SpendRule = "funded"
	InMonth    SpendRule = "month"
)

type GoalStatus string

const (
	Active GoalStatus = "active"
	Paused GoalStatus = "paused" // still shown, nothing is added
	Done   GoalStatus = "done"   // left out of forecasts
)

// Goal is one thing money is saved for. Its target is the sum of Parts.
type Goal struct {
	ID       int64    `json:"id"`
	UserID   int64    `json:"userId"`
	Name     string   `json:"name"`
	Kind     GoalKind `json:"kind"`
	Priority int      `json:"priority"`
	Parts    []Part   `json:"parts"`

	Spend   SpendRule      `json:"spend,omitempty"` // buy only
	SpendOn forecast.Month `json:"spendOn,omitzero"`
	Advance *Advance       `json:"advance,omitempty"`
	// MonthlyCost runs from the month after the goal is spent. Once a goal is
	// done, its running costs belong in the budget.
	MonthlyCost   forecast.Cents `json:"monthlyCost,omitempty"`
	PaysShortfall bool           `json:"paysShortfall"`

	AccountID  *int64     `json:"accountId,omitempty"`
	Registered bool       `json:"registered,omitempty"`
	BorrowRank *int       `json:"borrowRank,omitempty"`
	Private    bool       `json:"private,omitempty"`
	Status     GoalStatus `json:"status"`
	Sureness
}

// Part is one piece of a target, such as a price, its tax or preparation.
type Part struct {
	Name   string         `json:"name,omitempty"`
	Amount forecast.Cents `json:"amount"`
	Sureness
}

// Advance is the part of a target paid early.
type Advance struct {
	Amount forecast.Cents `json:"amount"`
	On     forecast.Month `json:"on"`
}

// Target is the all-in amount.
func (g Goal) Target() forecast.Cents {
	var total forecast.Cents
	for _, p := range g.Parts {
		total += p.Amount
	}
	return total
}

// Earmark moves a share of a shared account to or from a goal.
type Earmark struct {
	ID     int64          `json:"id"`
	GoalID int64          `json:"goalId"`
	Amount forecast.Cents `json:"amount"`
	On     cash.Date      `json:"on"`
	Note   string         `json:"note,omitempty"`
}

// ProgressSource says where a goal's saved amount comes from.
type ProgressSource string

const (
	FromBalance  ProgressSource = "account_balance" // the only goal in its account
	FromEarmarks ProgressSource = "earmarks"
	NoProgress   ProgressSource = "none" // no account, or no balance recorded
)

// Progress is real money held for a goal. Saved is nil when unknown.
type Progress struct {
	Goal   Goal            `json:"goal"`
	Target forecast.Cents  `json:"target"`
	Saved  *forecast.Cents `json:"saved"`
	Source ProgressSource  `json:"source"`
	AsOf   cash.Date       `json:"asOf,omitempty"`
}

// FollowCost is paid MonthsAfter a goal is spent, but never before NotBefore.
type FollowCost struct {
	ID          int64          `json:"id"`
	GoalID      int64          `json:"goalId"`
	Name        string         `json:"name"`
	Amount      forecast.Cents `json:"amount"`
	MonthsAfter int            `json:"monthsAfter"`
	NotBefore   forecast.Month `json:"notBefore,omitzero"`
	Sureness
}

// Prerequisite is a planned cost expected to fall before a goal is spent.
type Prerequisite struct {
	GoalID        int64 `json:"goalId"`
	PlannedCostID int64 `json:"plannedCostId"`
}

// Payroll is what turns an income source's gross salary into pay.
type Payroll struct {
	IncomeSourceID    int64          `json:"incomeSourceId"`
	UserID            int64          `json:"userId"` // the source's owner
	Salary            []SalaryRate   `json:"salary"` // oldest first
	RetirementPercent float64        `json:"retirementPercent,omitempty"`
	RetirementFrom    forecast.Month `json:"retirementFrom,omitzero"`
	Match             []MatchTier    `json:"match,omitempty"`
	Deductions        []Deduction    `json:"deductions,omitempty"`
	TaxAtSource       bool           `json:"taxAtSource,omitempty"`
	RefundMonth       int            `json:"refundMonth,omitempty"`
	WithholdingScale  float64        `json:"withholdingScale,omitempty"` // zero is 1
	// SharedHouseholdID lets that household's members count this income. They are
	// never shown the salary, but may be able to work it out from the totals,
	// for one through a refund that shrinks as this income rises.
	SharedHouseholdID *int64       `json:"sharedHouseholdId,omitempty"`
	YearToDate        []YearToDate `json:"yearToDate,omitempty"`
	Sureness
}

type SalaryRate struct {
	EffectiveOn cash.Date      `json:"effectiveOn"`
	Annual      forecast.Cents `json:"annual"`
	Sureness
}

type MatchTier struct {
	UpToPercent float64 `json:"upToPercent"`
	Rate        float64 `json:"rate"`
}

type Deduction struct {
	Name   string         `json:"name"`
	PerPay forecast.Cents `json:"perPay"`
	Sureness
}

// YearToDate is a payslip's totals through a date.
type YearToDate struct {
	Through cash.Date `json:"through"`
	forecast.YearToDate
	Sureness
}

// AssumptionName is one of the single numbers a plan rests on.
type AssumptionName string

const (
	FlexibleMonthly        AssumptionName = "flexible_monthly" // spending outside the budget, dollars
	OffTheTopPercent       AssumptionName = "off_the_top_percent"
	SavingsTarget          AssumptionName = "savings_target" // dollars a month
	SavingsTargetTolerance AssumptionName = "savings_target_tolerance"
	InflationPercent       AssumptionName = "inflation_percent"
	// FrozenTaxYear applies one year's tax table to every year, until the
	// published_tax_tables correction is on.
	FrozenTaxYear      AssumptionName = "frozen_tax_year"
	OverflowBorrowRank AssumptionName = "overflow_borrow_rank"
)

// Assumption is stored as a decimal; money names are in dollars.
type Assumption struct {
	Name  AssumptionName `json:"name"`
	Value float64        `json:"value"`
	Sureness
}

// PublishedTaxTables is the correction this package adds to the forecast's.
const PublishedTaxTables = "published_tax_tables"

// Rise raises budgeted spending every AnniversaryMonth from FirstYear. A nil
// CategoryID covers everything without a rise of its own.
type Rise struct {
	ID               int64      `json:"id"`
	CategoryID       *int64     `json:"categoryId,omitempty"`
	AnniversaryMonth int        `json:"anniversaryMonth"`
	FirstYear        int        `json:"firstYear"`
	Rates            []RiseRate `json:"rates"`
}

type RiseRate struct {
	FromYear int     `json:"fromYear"`
	Percent  float64 `json:"percent"`
	Sureness
}

// Room is the registered account's contribution room on a date.
type Room struct {
	AsOf              cash.Date      `json:"asOf"`
	Amount            forecast.Cents `json:"amount"`
	WithdrawnThisYear forecast.Cents `json:"withdrawnThisYear,omitempty"`
	Sureness
}

type YearLimit struct {
	Year   int            `json:"year"`
	Amount forecast.Cents `json:"amount"`
	Sureness
}

type Refund struct {
	ID       int64          `json:"id"`
	Name     string         `json:"name"`
	Month    int            `json:"month"`
	Amount   forecast.Cents `json:"amount"`
	PhaseOut forecast.Cents `json:"phaseOut,omitempty"`
	Sureness
}

// Facts is every stored assumption of one user.
type Facts struct {
	Assumptions []Assumption `json:"assumptions,omitempty"`
	// CorrectionsOff are the corrections this user switched off; the rest are on.
	CorrectionsOff []string    `json:"correctionsOff,omitempty"`
	Rises          []Rise      `json:"rises,omitempty"`
	Rooms          []Room      `json:"rooms,omitempty"` // newest first
	Limits         []YearLimit `json:"limits,omitempty"`
	Refunds        []Refund    `json:"refunds,omitempty"`
}

// Scenario is a named list of changes to the plan. Stored changes name goals as
// "goal:<id>" and planned costs as "cost:<id>"; input may use names.
type Scenario struct {
	ID      int64             `json:"id"`
	Name    string            `json:"name"`
	Note    string            `json:"note,omitempty"`
	Changes []forecast.Change `json:"changes"`
	// Broken says why the plan can no longer be changed this way; empty if it can.
	Broken string `json:"broken,omitempty"`
}

// Origin says why a baseline was saved.
type Origin string

const (
	Manual       Origin = "manual"
	EachMonth    Origin = "monthly"
	BeforeChange Origin = "before_change"
)

// Baseline is a saved forecast, to compare reality or a later forecast with.
type Baseline struct {
	ID     int64  `json:"id"`
	Name   string `json:"name,omitempty"`
	Origin Origin `json:"origin"`
	// Rough marks one taken while the cash position needed an update.
	Rough   bool      `json:"rough,omitempty"`
	TakenOn cash.Date `json:"takenOn"`
	// Inputs is stored for the record and never sent out.
	Inputs forecast.Input  `json:"-"`
	Months []BaselineMonth `json:"months"`
	Goals  []Outcome       `json:"goals"`
}

// Outcome is what a forecast says of one goal. A zero month is not within it.
type Outcome struct {
	GoalID      int64          `json:"goalId"`
	Name        string         `json:"name"`
	Private     bool           `json:"private,omitempty"`
	Target      forecast.Cents `json:"target"`
	FundedMonth forecast.Month `json:"fundedMonth,omitzero"`
	SpentMonth  forecast.Month `json:"spentMonth,omitzero"`
	Shortfall   forecast.Cents `json:"shortfall,omitempty"`
}

type BaselineMonth struct {
	Month         forecast.Month           `json:"month"`
	TakeHome      forecast.Cents           `json:"takeHome"`
	Spending      forecast.Cents           `json:"spending"`
	Chequing      forecast.Cents           `json:"chequing"`
	Saved         forecast.Cents           `json:"saved"`
	SavingsTarget *forecast.Cents          `json:"savingsTarget,omitempty"`
	Goals         map[int64]forecast.Cents `json:"goals"` // balance by goal id
}
