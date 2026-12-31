package api

import "encoding/json"

// Money in the plan API is a decimal string, months are "2006-01". Documents,
// facts, goals and changes are passed as raw JSON objects in the plan's own
// field names (without the "Cents" suffix); docs/cli.md describes them.

// PlanUser says who is asking and whose budgets count.
type PlanUser struct {
	UserID       int64   `json:"userId"`
	HouseholdIDs []int64 `json:"householdIds,omitempty"`
}

type PlanGoal struct {
	Name     string  `json:"name"`
	Private  bool    `json:"private,omitempty"`
	Kind     string  `json:"kind"`
	Status   string  `json:"status"`
	Priority int     `json:"priority"`
	Target   *string `json:"target"`
	// Saved is real money from balances; null if unknown.
	Saved       *string  `json:"saved"`
	SavedAsOf   string   `json:"savedAsOf,omitempty"`
	Percent     *int     `json:"percent"`
	FundedMonth *string  `json:"fundedMonth"` // in the current plan; null if never
	SpentMonth  *string  `json:"spentMonth"`
	Shortfall   *string  `json:"shortfall"`
	Warnings    []string `json:"warnings,omitempty"`
	// Detail is the goal as stored; only goals show fills it.
	Detail json.RawMessage `json:"detail,omitempty"`
}

type PlanGoals struct {
	Goals    []PlanGoal `json:"goals"`
	Warnings []string   `json:"warnings"`
}

// PlanGoalRequest adds or edits a goal; only the fields given change.
type PlanGoalRequest struct {
	PlanUser
	Goal json.RawMessage `json:"goal"`
}

type PlanGoalNameRequest struct {
	PlanUser
	Goal   string `json:"goal"`
	Status string `json:"status,omitempty"`
	Amount string `json:"amount,omitempty"` // earmark; negative takes it back
	On     string `json:"on,omitempty"`
	Note   string `json:"note,omitempty"`
}

type PlanOrderRequest struct {
	PlanUser
	Goals []string `json:"goals"`
}

// PlanChanged lists what a write changed, or would change on a dry run.
type PlanChanged struct {
	DryRun  bool     `json:"dryRun,omitempty"`
	Changes []string `json:"changes"`
}

type PlanForecastRequest struct {
	PlanUser
	Scenario    string          `json:"scenario,omitempty"`
	Changes     json.RawMessage `json:"changes,omitempty"`
	From        string          `json:"from,omitempty"`
	Months      int             `json:"months,omitempty"`
	Corrections string          `json:"corrections,omitempty"` // all, none or left out
	HidePrivate bool            `json:"hidePrivate,omitempty"`
	Monthly     bool            `json:"monthly,omitempty"`
}

type PlanCompareRequest struct {
	PlanForecastRequest
	Scenarios []string `json:"scenarios"`
}

type PlanAmountAt struct {
	Amount string `json:"amount"`
	Month  string `json:"month"`
}

type PlanGoalOutcome struct {
	Name        string  `json:"name"`
	Private     bool    `json:"private,omitempty"`
	Target      *string `json:"target"`
	FundedMonth *string `json:"fundedMonth"`
	SpentMonth  *string `json:"spentMonth"`
	Shortfall   *string `json:"shortfall"`
}

type PlanWarning struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

// PlanMonthShift says how a goal's months moved. A sooner figure counts months,
// positive being earlier, and is null unless the goal gets there both times.
// The plan month is the one compared against; null means not within the
// forecast's months.
type PlanMonthShift struct {
	FundedSooner    *int    `json:"fundedSooner"`
	PlanFundedMonth *string `json:"planFundedMonth"`
	FundedMonth     *string `json:"fundedMonth"`
	SpentSooner     *int    `json:"spentSooner"`
	PlanSpentMonth  *string `json:"planSpentMonth"`
	SpentMonth      *string `json:"spentMonth"`
}

// PlanGoalShift compares a goal with the current plan.
type PlanGoalShift struct {
	Name string `json:"name"`
	PlanMonthShift
	Shortfall *string `json:"shortfall"` // change
}

type PlanDifference struct {
	FreePerMonth   string          `json:"freePerMonth"`
	LowestChequing string          `json:"lowestChequing"`
	InvestedAtEnd  string          `json:"investedAtEnd"`
	Goals          []PlanGoalShift `json:"goals"`
}

type PlanMonth struct {
	Month    string            `json:"month"`
	Income   string            `json:"income"`
	Spending string            `json:"spending"`
	Chequing string            `json:"chequing"`
	Invested string            `json:"invested"`
	Goals    map[string]string `json:"goals"` // balances by name
}

type PlanForecast struct {
	Scenario string `json:"scenario,omitempty"`
	// Status is needs_update when the forecast starts from old or missing
	// balances, for the Reasons given: treat it as rough.
	Status   string            `json:"status"`
	Reasons  []string          `json:"reasons"`
	Cautions []string          `json:"cautions"`
	From     string            `json:"from"`
	Months   int               `json:"months"`
	Goals    []PlanGoalOutcome `json:"goals"`
	// FreePerMonth averages the first twelve months.
	FreePerMonth string `json:"freePerMonth"`
	// FreeAfterPurchases is free money a month once every goal with a running
	// cost is bought, those costs taken off; null if there is no such figure.
	FreeAfterPurchases *string `json:"freeAfterPurchases"`
	// TightestAfterPurchases is the lowest of those months with only the usual
	// number of pays and no refund. It can be negative, and is null with the above.
	TightestAfterPurchases *string         `json:"tightestAfterPurchases"`
	LowestChequing         PlanAmountAt    `json:"lowestChequing"`
	InvestedAtEnd          string          `json:"investedAtEnd"`
	Warnings               []PlanWarning   `json:"warnings"`
	Notes                  []string        `json:"notes"`
	Difference             *PlanDifference `json:"difference,omitempty"`
	// Assumptions are the assumed or rough figures this answer rests on.
	Assumptions []PlanBasis `json:"assumptions"`
	Monthly     []PlanMonth `json:"monthly,omitempty"`
}

type PlanComparison struct {
	Plan      PlanForecast   `json:"plan"`
	Scenarios []PlanForecast `json:"scenarios"`
	Broken    []PlanScenario `json:"broken,omitempty"`
}

// PlanEffect is what one change does to one goal.
type PlanEffect struct {
	Change string   `json:"change"`
	Notes  []string `json:"notes,omitempty"`
	PlanMonthShift
	Shortfall *string `json:"shortfall"`
}

// PlanSensitivity lists, per goal, the changes that move it, largest first.
type PlanSensitivity struct {
	Goal    string       `json:"goal"`
	Private bool         `json:"private,omitempty"`
	Months  int          `json:"months"` // how far the forecast looks
	Effects []PlanEffect `json:"effects"`
}

type PlanScenario struct {
	Name    string          `json:"name"`
	Note    string          `json:"note,omitempty"`
	Changes json.RawMessage `json:"changes,omitempty"`
	Broken  string          `json:"broken,omitempty"`
}

type PlanScenarioRequest struct {
	PlanUser
	Name     string          `json:"name"`
	RenameTo string          `json:"renameTo,omitempty"`
	Note     string          `json:"note,omitempty"`
	Changes  json.RawMessage `json:"changes,omitempty"`
}

type PlanApplyRequest struct {
	PlanUser
	Document json.RawMessage `json:"document"`
	DryRun   bool            `json:"dryRun,omitempty"`
}

type PlanCorrectionsRequest struct {
	PlanUser
	On bool `json:"on"`
}

type PlanFacts struct {
	Facts    json.RawMessage `json:"facts"`
	Payrolls json.RawMessage `json:"payrolls"`
}

type PlanBaselineRequest struct {
	PlanForecastRequest
	Name string `json:"name,omitempty"`
}

type PlanBaselineRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Origin is manual, monthly, or before_change: saved ahead of the day's first
	// change to the plan.
	Origin  string `json:"origin"`
	Rough   bool   `json:"rough"` // balances needed an update when it was saved
	TakenOn string `json:"takenOn"`
}

// PlanGoalAt is one goal in one forecast. A null month is not within it.
type PlanGoalAt struct {
	Target      *string `json:"target"`
	FundedMonth *string `json:"fundedMonth"`
	SpentMonth  *string `json:"spentMonth"`
	Shortfall   *string `json:"shortfall"`
}

// PlanGoalDrift is a goal in a baseline and in today's forecast. Then or Now is
// null when the goal was not in that one, and MonthsLater, negative being
// sooner, when either has no month.
type PlanGoalDrift struct {
	Name        string      `json:"name"`
	Private     bool        `json:"private,omitempty"`
	Then        *PlanGoalAt `json:"then"`
	Now         *PlanGoalAt `json:"now"`
	MonthsLater *int        `json:"monthsLater"`
}

type PlanDocumentChange struct {
	What string `json:"what"`
	Then string `json:"then,omitempty"`
	Now  string `json:"now,omitempty"`
}

// PlanSince is a baseline beside today's forecast, and what changed in the plan
// between them.
type PlanSince struct {
	Baseline PlanBaselineRef      `json:"baseline"`
	Goals    []PlanGoalDrift      `json:"goals"`
	Changes  []PlanDocumentChange `json:"changes"`
	// Status and Reasons are of today's balances.
	Status  string   `json:"status"`
	Reasons []string `json:"reasons"`
}

type PlanBasis struct {
	What       string `json:"what"`
	Value      string `json:"value"`
	Confidence string `json:"confidence"`
	Note       string `json:"note,omitempty"`
}

// PlanOperation is one kind of change and the fields it takes.
type PlanOperation struct {
	Op       string   `json:"op"`
	Required []string `json:"required"`
	Optional []string `json:"optional,omitempty"`
	Example  string   `json:"example,omitempty"` // the --change form; added by the CLI
}
