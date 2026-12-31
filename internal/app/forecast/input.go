package forecast

import "time"

// Input is everything a forecast depends on.
type Input struct {
	Start Month
	// StartDay is the first day still to come in Start; zero means the 1st.
	// Pays before it have happened and belong in YearToDate.
	StartDay int
	// Months counts calendar months, including a partial first one.
	Months int
	// ReportFrom, when set, leaves earlier months out of the result. They are
	// still run, so what happens in them carries through.
	ReportFrom Month

	// OpeningChequing is the balance on the start date.
	OpeningChequing Cents
	ChequingFloor   Cents

	Salary       *Salary
	SecondIncome *SecondIncome
	// OtherPay is take-home known by date, from pay with no payroll detail.
	OtherPay []Payment
	// CurrentMonth, when set, is what is still to come in Start as far as it is
	// already known. It replaces that month's pay and recurring costs.
	CurrentMonth *CurrentMonth
	// YearToDate is what happened in Start's calendar year before the start date.
	YearToDate *YearToDate
	// TaxTables are keyed by calendar year. A year without a table uses the
	// latest earlier one, or the earliest known one.
	TaxTables map[int]TaxTable
	// Inflation is used only by the Options that index amounts.
	Inflation []YearPercent

	Costs   []RecurringCost
	OneOffs []OneOff
	// Goals are in priority order.
	Goals []Goal
	// PlanChanges alter the order or targets from a given month.
	PlanChanges []PlanChange
	Rules       SavingRules
	Refunds     []Refund

	// Registered is a tax-sheltered account with limited contribution room.
	// Nil means investing is never capped.
	Registered *RegisteredAccount
	// SavingsTarget, when set, is checked against every month.
	SavingsTarget *SavingsTarget

	Options Options
}

// YearToDate carries payroll totals into a forecast that starts mid-year.
type YearToDate struct {
	Gross Cents // pensionable earnings
	CPP   Cents
	CPP2  Cents
	EI    Cents
	// RetirementContributions and TaxSaved feed next year's refund. A zero
	// TaxSaved is estimated from the contributions.
	RetirementContributions Cents
	TaxSaved                Cents
	// LastYearTaxSaved is still to be refunded in this year's refund month.
	LastYearTaxSaved Cents
}

// Payment is money received on a day.
type Payment struct {
	Date   time.Time
	Amount Cents
}

// CurrentMonth holds the rest of the first month's facts.
type CurrentMonth struct {
	Pay   Cents // take-home still to arrive
	Spend Cents // recurring spending still to go out, flexible costs aside
}

// Salary is the income paid through a pay calendar with payroll deductions.
type Salary struct {
	Annual Cents
	// Changes apply in order of From; each builds on the salary before it.
	Changes  []SalaryChange
	Calendar PayCalendar
	// PaysPerYear may be left zero for weekly, biweekly, four-weekly and
	// day-of-month calendars.
	PaysPerYear int
	Deductions  []Deduction
	Retirement  Retirement
	// First and Last bound the paydays, inclusive; zero is open.
	First time.Time
	Last  time.Time
}

// SalaryChange takes effect on pays dated in From or later. Set Annual for a new
// salary, or RaisePercent for a raise on the previous one.
type SalaryChange struct {
	From Month
	// On, when set, is used instead of From: the change applies to pays dated
	// that day or later.
	On           time.Time
	Annual       Cents
	RaisePercent float64
}

// PayCalendar is one of: every EveryDays days counted from Anchor (7 weekly,
// 14 biweekly); DaysOfMonth (one for monthly, two for semimonthly, a day past
// the month's end meaning its last day); or explicit Dates. Dates given along
// with a pattern replace it from the first of them to the last, as a loaded pay
// schedule does.
type PayCalendar struct {
	Anchor      time.Time
	EveryDays   int
	DaysOfMonth []int
	Dates       []time.Time
}

// Deduction is a fixed amount taken after tax from every pay.
type Deduction struct {
	Key    string
	PerPay Cents
}

// Retirement is a percent-of-pay contribution with an employer match.
type Retirement struct {
	Percent float64
	From    Month
	// Match tiers are cumulative and ascending, e.g. up to 1% at 1.0 and then
	// up to 8% at 0.5.
	Match []MatchTier
	// TaxAtSource lowers tax on each pay. Otherwise a year's tax saving comes
	// back in RefundMonth of the next year.
	TaxAtSource bool
	RefundMonth time.Month
}

// MatchTier matches contributions from the previous tier up to UpToPercent.
type MatchTier struct {
	UpToPercent float64
	Rate        float64
}

// SecondIncome is modelled as a flat net amount per month.
type SecondIncome struct {
	From        Month
	AnnualGross Cents
	// NetMonthly overrides the estimate from AnnualGross and the tax tables.
	NetMonthly Cents
	// Changes to AnnualGross, applied like a salary's. A change part way
	// through a month counts from the next one.
	Changes []SalaryChange
	// Until is the last month paid; zero is open.
	Until Month
}

// RecurringCost is paid every month.
type RecurringCost struct {
	Key     string
	Monthly Cents
	// Flexible marks spending that could be cut to meet the savings target.
	Flexible bool
	Rise     *Rise
	// From and Until bound the months the cost is paid, inclusive. Zero is open.
	From  Month
	Until Month
	// DueDay decides whether a partial first month still pays it. Zero means
	// the cost is spread over the month and is prorated.
	DueDay int
	// Due are the bills and subscriptions paid as part of this cost, each in its
	// own month on top of Monthly. They rise with it.
	Due []DueAmount
}

type DueAmount struct {
	Month  Month
	Amount Cents
}

// Rise compounds a cost at First and every twelve months after it.
type Rise struct {
	First   Month
	Percent []YearPercent
}

// YearPercent applies from FromYear until a later entry.
type YearPercent struct {
	FromYear int
	Percent  float64
}

// OneOff is a single payment. Its cash is held back from savings in the months
// before it.
type OneOff struct {
	Key    string
	Amount Cents
	Month  Month
	// After, when set, replaces Month with a date that follows a goal.
	After *AfterGoal
	// Before names a goal this payment is expected to precede.
	Before string
}

// AfterGoal places a payment Months after a goal is spent, but never earlier
// than NotBefore. It is not placed if the goal is never spent.
type AfterGoal struct {
	Goal      string
	Months    int
	NotBefore Month
}

// SpendKind says when a goal's money is used.
type SpendKind int

const (
	// Keep is never spent, such as an emergency fund.
	Keep SpendKind = iota
	// WhenFunded is spent in the first month the target is reached.
	WhenFunded
	// InMonth is spent in a fixed month, funded or not.
	InMonth
)

// Goal is one savings target.
type Goal struct {
	Key    string
	Target Cents
	Saved  Cents
	Spend  SpendKind
	Month  Month // only for InMonth
	// Advance is a part of the target paid early.
	Advance *Advance
	// MonthlyCost starts the month after the goal is spent.
	MonthlyCost Cents
	// MonthlyCostRise raises MonthlyCost, from the first anniversary whether or
	// not the goal has been spent by then.
	MonthlyCostRise *Rise
	// ShortfallFromChequing pays what the goal lacks from chequing, before
	// borrowing covers the month. Without it the spend happens after borrowing
	// and the shortfall is only reported.
	ShortfallFromChequing bool
	// Registered keeps the money inside the registered account.
	Registered bool
	// Paused stops contributions.
	Paused bool
}

// Advance is paid in Month, from the goal first and then from chequing. A month
// after the goal's own is treated as the goal's month.
type Advance struct {
	Amount Cents
	Month  Month
}

// PlanChange applies from the month From onwards. Later changes build on
// earlier ones.
type PlanChange struct {
	From Month
	// Order, when set, is the new priority order and names every goal once.
	Order []string
	// Targets replaces the targets of the goals it names.
	Targets map[string]Cents
}

// Overflow is the bucket holding money the registered account has no room for.
// It may appear in SavingRules.BorrowFrom.
const Overflow = "overflow"

// SavingRules controls how spare cash is split.
type SavingRules struct {
	// OffTheTopPercent is invested before any goal.
	OffTheTopPercent float64
	// BorrowFrom lists goal keys (and Overflow) that cover a month ending under
	// the chequing floor, in order. Later surplus repays them in the same order.
	// Empty lets chequing dip.
	BorrowFrom []string
}

// RegisteredAccount gains YearlyLimit every January after the start month, plus
// the previous year's withdrawals.
type RegisteredAccount struct {
	// Room is what can still be contributed as of the start date.
	Room        Cents
	YearlyLimit Cents
	// Limits override YearlyLimit from their year until a later entry.
	Limits map[int]Cents
	// WithdrawnThisYear, before the start date, returns as room next January.
	WithdrawnThisYear Cents
}

// Refund arrives in the same calendar month every year.
type Refund struct {
	Key    string
	Month  time.Month
	Amount Cents
	// PhaseOut shrinks the refund in proportion to the second income's gross of
	// the previous calendar year, reaching zero at this amount. Zero disables.
	PhaseOut Cents
	// DueDay, if before StartDay, means the first month's refund has arrived.
	DueDay int
}

// SavingsTarget is a monthly amount to save out of regular pay.
type SavingsTarget struct {
	Monthly Cents
	// Tolerance is how far a month may miss and still count.
	Tolerance Cents
}

// Options switch on corrections to the ported model. All are off by default.
type Options struct {
	// PayGoalShortfalls pays what a dated goal lacks from chequing.
	PayGoalShortfalls bool `json:"pay_goal_shortfalls,omitempty"`
	// RunningCostsAreSpending counts goals' monthly costs in free cash and in
	// the savings target.
	RunningCostsAreSpending bool `json:"running_costs_are_spending,omitempty"`
	// IndexTaxTables raises a year without its own table by Inflation.
	IndexTaxTables bool `json:"index_tax_tables,omitempty"`
	// DeductEnhancedCPP deducts the enhanced part of CPP and all of CPP2 from
	// taxable income, leaving only the base part as a credit.
	DeductEnhancedCPP bool `json:"deduct_enhanced_cpp,omitempty"`
	// ClaimEmploymentAmount claims the federal Canada employment amount.
	ClaimEmploymentAmount bool `json:"claim_employment_amount,omitempty"`
	// CPPByPayrollFormula deducts CPP and CPP2 the way CRA's T4127 does.
	CPPByPayrollFormula bool `json:"cpp_by_payroll_formula,omitempty"`
	// InflateRunningCosts raises goals' monthly costs that have no rise of
	// their own by Inflation each January.
	InflateRunningCosts bool `json:"inflate_running_costs,omitempty"`
	// InflateKeepTargets raises the targets of goals that are never spent by
	// Inflation each January.
	InflateKeepTargets bool `json:"inflate_keep_targets,omitempty"`
}

// OptionsFrom is options with every option.set among changes applied; other
// operations are ignored.
func OptionsFrom(options Options, changes []Change) Options {
	for _, c := range changes {
		if flag := options.byName(c.Key); c.Op == OpOption && flag != nil && c.Enabled != nil {
			*flag = *c.Enabled
		}
	}
	return options
}

func (o *Options) byName(name string) *bool {
	return map[string]*bool{
		"pay_goal_shortfalls":        &o.PayGoalShortfalls,
		"running_costs_are_spending": &o.RunningCostsAreSpending,
		"index_tax_tables":           &o.IndexTaxTables,
		"deduct_enhanced_cpp":        &o.DeductEnhancedCPP,
		"claim_employment_amount":    &o.ClaimEmploymentAmount,
		"cpp_by_payroll_formula":     &o.CPPByPayrollFormula,
		"inflate_running_costs":      &o.InflateRunningCosts,
		"inflate_keep_targets":       &o.InflateKeepTargets,
	}[name]
}
