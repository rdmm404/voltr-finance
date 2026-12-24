package forecast_test

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"rdmm404/voltr-finance/internal/app/forecast"
)

// The golden files hold the original page's output for a set of its parameters,
// written by testdata/generate.js. This file maps those parameters onto Input
// and compares every figure.

// committedGolden uses invented parameters. privateGoldenEnv names a file made
// with generate.js --private, which stays outside the repository.
const (
	committedGolden  = "testdata/golden.json"
	privateGoldenEnv = "VOLTR_FORECAST_PARITY_GOLDEN"
)

type goldenFile struct {
	Constants struct {
		Deduction float64
		Scale     float64
		Tiers     [2]float64
		AnchorDay int
	}
	Cases []goldenCase
}

type goldenCase struct {
	Name   string
	Params params
	Want   struct {
		Rows     []map[string]any
		Pays     []map[string]any
		Summary  map[string]float64
		Years    []map[string]float64
		PaidOff  *string
		Target   []map[string]float64
		Warnings []string
		Changes  []struct {
			Params  params
			Summary map[string]float64
		}
	}
}

// monthParam is a month index, or -1 for the page's "auto".
type monthParam int

func (m *monthParam) UnmarshalJSON(data []byte) error {
	if string(data) == `"auto"` {
		*m = -1
		return nil
	}
	var n int
	err := json.Unmarshal(data, &n)
	*m = monthParam(n)
	return err
}

type params struct {
	Salary, RaisePct, SecondSalary                                     float64
	RaiseMonth, SecondMonth, RetirementFrom                            int
	RetirementPct, MatchRate                                           float64
	OpeningChequing, Floor, Share, Target, Refund                      float64
	Spending, Flexible, Rent, RentPct1, RentPct2, Inflation            float64
	RentMonth                                                          int
	JanuaryExtras, HolidayTotal, HolidayAdvance                        float64
	HolidayAdvanceMonth                                                int
	BuyPrice, Prep, Insurance, Running, Down, Apr                      float64
	BuyMonth, Fee3Month                                                monthParam
	Term                                                               int
	TripBudget, TripAdvance                                            float64
	TripMonth, TripAdvanceMonth, Fee1Month, Fee2Month                  int
	Fee1, Fee2, Fee3, Room, RoomLimit                                  float64
	BufferBalance, BufferNeeds, BufferMonths, BufferMonthsJob, Benefit float64
	InsideAll, TopUp, Borrow, TaxAtSource                              bool
	Order                                                              string
}

func cents(v float64) forecast.Cents { return forecast.Cents(math.Round(v * 100)) }

var pageStart = forecast.Month{Year: 2027, Month: time.January}

// ontario2026 is the 2026 federal and Ontario schedule.
func ontario2026(scale float64) forecast.TaxTable {
	brackets := func(pairs ...float64) []forecast.Bracket {
		var out []forecast.Bracket
		for i := 0; i < len(pairs); i += 2 {
			out = append(out, forecast.Bracket{Threshold: cents(pairs[i]), Rate: pairs[i+1]})
		}
		return out
	}
	band := func(over, base, rate, maximum float64) forecast.PremiumBand {
		return forecast.PremiumBand{Over: cents(over), Base: cents(base), Rate: rate, Maximum: cents(maximum)}
	}
	table := forecast.TaxTable{
		EmploymentAmount: cents(1501),
		CPPRate:          .0595, CPPBaseRate: .0495, CPPExemption: cents(3500), CPPMaximum: cents(4230.45), YMPE: cents(74600),
		CPP2Rate: .04, CPP2Maximum: cents(416), YAMPE: cents(85000),
		EIRate: .0163, EIMaximum: cents(1123.07), EIInsurable: cents(68900),
		Federal: forecast.Jurisdiction{
			Brackets:      brackets(0, .14, 58523, .205, 117045, .26, 181440, .29, 258482, .33),
			BasicPersonal: cents(16452),
		},
		Provincial: forecast.Jurisdiction{
			Brackets:      brackets(0, .0505, 53891, .0915, 107785, .1116, 150000, .1216, 220000, .1316),
			BasicPersonal: cents(12989),
		},
		Surtax: brackets(5818, .2, 7446, .36),
		HealthPremium: []forecast.PremiumBand{
			band(20000, 0, .06, 300), band(36000, 300, .06, 450), band(48000, 450, .25, 600),
			band(72000, 600, .25, 750), band(200000, 750, .25, 900),
		},
		Scale: scale,
	}
	// Ontario does not index its top two thresholds.
	table.Provincial.Brackets[3].Frozen, table.Provincial.Brackets[4].Frozen = true, true
	return table
}

func input(g goldenFile, p params) forecast.Input {
	at := pageStart.Add
	in := forecast.Input{
		Start: pageStart, Months: 36,
		OpeningChequing: cents(p.OpeningChequing), ChequingFloor: cents(p.Floor),
		TaxTables: map[int]forecast.TaxTable{2026: ontario2026(g.Constants.Scale)},
		Salary: &forecast.Salary{
			Annual:      cents(p.Salary),
			Calendar:    forecast.PayCalendar{Anchor: time.Date(2027, 1, g.Constants.AnchorDay, 0, 0, 0, 0, time.UTC), EveryDays: 14},
			PaysPerYear: 26,
			Deductions:  []forecast.Deduction{{Key: "insurance", PerPay: cents(g.Constants.Deduction)}},
			Retirement: forecast.Retirement{
				Percent: p.RetirementPct, From: at(p.RetirementFrom), TaxAtSource: p.TaxAtSource, RefundMonth: time.April,
				Match: []forecast.MatchTier{{UpToPercent: g.Constants.Tiers[0], Rate: 1}, {UpToPercent: g.Constants.Tiers[1], Rate: p.MatchRate}},
			},
		},
		Refunds: []forecast.Refund{{Key: "spring", Month: time.April, Amount: cents(p.Refund), PhaseOut: cents(16452)}},
		// The page's room figure is from before the January the forecast starts in.
		Registered:    &forecast.RegisteredAccount{Room: cents(p.Room) + cents(p.RoomLimit), YearlyLimit: cents(p.RoomLimit)},
		SavingsTarget: &forecast.SavingsTarget{Monthly: cents(p.Target), Tolerance: cents(50)},
		Rules:         forecast.SavingRules{OffTheTopPercent: p.Share},
	}
	if p.RaisePct != 0 {
		in.Salary.Changes = []forecast.SalaryChange{{From: at(p.RaiseMonth), RaisePercent: p.RaisePct}}
	}
	if p.SecondSalary > 0 {
		in.SecondIncome = &forecast.SecondIncome{From: at(p.SecondMonth), AnnualGross: cents(p.SecondSalary)}
	}

	inflation := &forecast.Rise{First: at(12), Percent: []forecast.YearPercent{{FromYear: 2027, Percent: p.Inflation}}}
	if p.Rent > 0 {
		in.Costs = append(in.Costs, forecast.RecurringCost{Key: "rent", Monthly: cents(p.Rent), Rise: &forecast.Rise{
			First:   forecast.Month{Year: 2027, Month: time.Month(p.RentMonth + 1)},
			Percent: []forecast.YearPercent{{FromYear: 2027, Percent: p.RentPct1}, {FromYear: 2028, Percent: p.RentPct2}},
		}})
	}
	in.Costs = append(in.Costs,
		forecast.RecurringCost{Key: "other", Monthly: cents(p.Spending) - cents(p.Rent), Rise: inflation},
		forecast.RecurringCost{Key: "flexible", Monthly: cents(p.Flexible), Flexible: true, Rise: inflation},
	)

	in.OneOffs = []forecast.OneOff{
		{Key: "january", Amount: cents(p.JanuaryExtras), Month: at(0)},
		{Key: "holiday advance", Amount: cents(min(p.HolidayAdvance, p.HolidayTotal)), Month: at(p.HolidayAdvanceMonth)},
		{Key: "holiday rest", Amount: cents(max(0, p.HolidayTotal-p.HolidayAdvance)), Month: at(3)},
		{Key: "fee1", Amount: cents(p.Fee1), Month: at(p.Fee1Month)},
		{Key: "fee2", Amount: cents(p.Fee2), Month: at(p.Fee2Month), Before: "bike"},
		{Key: "fee3", Amount: cents(p.Fee3), Month: at(int(p.Fee3Month))},
	}
	if p.Fee3Month < 0 {
		in.OneOffs[5].After = &forecast.AfterGoal{Goal: "bike", Months: 6, NotBefore: at(p.Fee2Month + 12)}
	}

	needs := max(1, p.BufferNeeds)
	goals := map[string]forecast.Goal{
		"bike": {
			Key: "bike", Target: cents(p.BuyPrice*1.13 + p.Prep), Spend: forecast.WhenFunded,
			MonthlyCost: cents(p.Insurance + p.Running), ShortfallFromChequing: true, Registered: p.InsideAll,
		},
		"trip": {
			Key: "trip", Target: cents(p.TripBudget), Spend: forecast.InMonth, Month: at(p.TripMonth), Registered: p.InsideAll,
			Advance: &forecast.Advance{Amount: cents(p.TripAdvance), Month: at(p.TripAdvanceMonth)},
		},
		"buffer": {
			Key: "buffer", Target: cents(needs * p.BufferMonths), Saved: cents(p.BufferBalance), Registered: true, Paused: !p.TopUp,
		},
	}
	if p.BuyMonth >= 0 {
		g := goals["bike"]
		g.Spend, g.Month = forecast.InMonth, at(int(p.BuyMonth))
		goals["bike"] = g
	}
	for _, key := range strings.Split(p.Order, ",") {
		in.Goals = append(in.Goals, goals[key])
	}
	// The page treats a raise over 10% as a new job: from then on the emergency
	// fund has a higher target and fills first. That is the page's rule, not the
	// engine's, so it becomes a dated plan change here.
	if p.RaisePct > 10 && p.RaiseMonth < in.Months {
		order := []string{"buffer"}
		for _, key := range strings.Split(p.Order, ",") {
			if key != "buffer" {
				order = append(order, key)
			}
		}
		in.PlanChanges = []forecast.PlanChange{{
			From: at(p.RaiseMonth), Order: order,
			Targets: map[string]forecast.Cents{"buffer": cents(max(needs*p.BufferMonths, needs*p.BufferMonthsJob))},
		}}
	}
	if p.Borrow {
		in.Rules.BorrowFrom = []string{"trip", "bike", forecast.Overflow}
	}
	return in
}

// checker collects mismatches and keeps the largest difference seen.
type checker struct {
	t        testing.TB
	name     string
	worst    float64
	compared int
	failures int
}

func (c *checker) number(field string, got, want float64) {
	c.compared++
	d := math.Abs(got - want)
	c.worst = max(c.worst, d)
	if d > 0.01 {
		c.fail("%s: got %.4f, page %.4f", field, got, want)
	}
}

func (c *checker) money(field string, got forecast.Cents, want float64) {
	c.number(field, float64(got)/100, want)
}

func (c *checker) equal(field string, got, want any) {
	c.compared++
	if fmt.Sprint(got) != fmt.Sprint(want) {
		c.fail("%s: got %v, page %v", field, got, want)
	}
}

func (c *checker) fail(format string, args ...any) {
	c.failures++
	if c.failures <= 8 {
		c.t.Errorf(c.name+": "+format, args...)
	}
}

// monthIndex is the page's month number, -1 for never.
func monthIndex(m forecast.Month) int {
	if m.IsZero() {
		return -1
	}
	return m.Sub(pageStart)
}

func byKey[T any](items []T, key func(T) string) map[string]T {
	out := map[string]T{}
	for _, item := range items {
		out[key(item)] = item
	}
	return out
}

func goalsByKey(r forecast.Result) map[string]forecast.GoalSummary {
	return byKey(r.Goals, func(g forecast.GoalSummary) string { return g.Key })
}

func (c *checker) headline(prefix string, r forecast.Result, want map[string]float64) {
	goals, s := goalsByKey(r), r.Summary
	bike, trip, buffer := goals["bike"], goals["trip"], goals["buffer"]
	c.money(prefix+"avgNet", s.AverageTakeHome, want["avgNet"])
	c.money(prefix+"free", s.FreeCash, want["free"])
	c.money(prefix+"cash", s.RetirementCashCost, want["cash"])
	c.equal(prefix+"bikeAt", monthIndex(bike.SpentMonth), want["bikeAt"])
	c.money(prefix+"bikeShort", bike.Shortfall, want["bikeShort"])
	c.equal(prefix+"tripAt", monthIndex(trip.FundedMonth), want["tripAt"])
	c.money(prefix+"tripShort", trip.Shortfall, want["tripShort"])
	c.money(prefix+"minChequing", s.LowestChequing, want["minChequing"])
	c.money(prefix+"bufferEnd", buffer.EndBalance, want["bufferEnd"])
	c.money(prefix+"invested", s.InvestedEnd, want["invested"])
	c.money(prefix+"overflow", s.OverflowEnd, want["overflow"])
	c.money(prefix+"bikeEnd", bike.EndBalance, want["bikeEnd"])
	c.equal(prefix+"bufferDoneAt", monthIndex(buffer.FundedMonth), want["bufferDoneAt"])
}

func (c *checker) check(g goldenFile, tc goldenCase) forecast.Result {
	in := input(g, tc.Params)
	r, err := forecast.Run(in)
	if err != nil {
		c.t.Fatalf("%s: %v", tc.Name, err)
	}
	p, want := tc.Params, tc.Want

	c.equal("row count", len(r.Months), len(want.Rows))
	bought := false
	for i, row := range r.Months {
		w := want.Rows[i]
		goals := byKey(row.Goals, func(g forecast.GoalMonth) string { return g.Key })
		costs := byKey(row.Costs, func(c forecast.CostAmount) string { return c.Key })
		bike, trip, buffer := goals["bike"], goals["trip"], goals["buffer"]
		bought = bought || bike.Spent > 0
		rentRise := costs["rent"].Amount
		if p.Rent > 0 {
			rentRise -= cents(p.Rent)
		}
		flexible := costs["flexible"].Amount
		fields := map[string]forecast.Cents{
			"chequing": row.Chequing, "bikeBalance": bike.Balance, "tripBalance": trip.Balance, "tripProgress": trip.Progress,
			"investedBalance": row.InvestedBalance, "spend": row.Spend, "income": row.Income, "second": row.SecondIncome,
			"refund": row.Refund, "recurring": row.RecurringSpend, "rentRise": rentRise, "overflow": row.Overflow,
			"overflowBalance": row.OverflowBalance, "running": row.RunningCosts, "oneOffs": row.OneOffs,
			"bikeIn": bike.Contribution, "tripIn": trip.Contribution, "invested": row.Invested, "bufferIn": buffer.Contribution,
			"bufferAdded": buffer.Balance - cents(p.BufferBalance), "chequingChange": row.ChequingChange,
			"bikeSpent": bike.Spent, "bikeShort": bike.Shortfall, "tripFromFund": trip.FromFund,
			"tripAdvance": trip.Advance, "tripAdvanceShort": trip.AdvanceShort, "borrowed": row.Borrowed,
			"borrowedTrip": trip.Borrowed, "borrowedBike": bike.Borrowed, "borrowedOverflow": row.BorrowedOverflow,
			"deposits": row.RegisteredDeposits, "withdrawals": row.RegisteredWithdraw, "room": row.RegisteredRoom,
			"regular": row.RegularPay, "extra": row.ExtraPay, "flexible": flexible, "committed": row.RecurringSpend - flexible,
		}
		// Two figures derived from rounded cents can be a cent off the page.
		derived := map[string]bool{"committed": true, "rentRise": true, "bufferAdded": true}
		for name, got := range fields {
			expected := w[name].(float64)
			if derived[name] {
				expected = float64(cents(expected)) / 100
				if math.Abs(float64(got)/100-expected) <= 0.011 {
					got = cents(expected)
				}
			}
			c.money(fmt.Sprintf("month %d %s", i, name), got, expected)
		}
		c.equal(fmt.Sprintf("month %d count", i), row.PayCount, w["count"])
		c.equal(fmt.Sprintf("month %d bought", i), bought, w["bought"])
		if p.Flexible > 0 {
			// inflation is a ratio, so it is only as exact as the cents behind it.
			if got, expected := float64(flexible)/float64(cents(p.Flexible))-1, w["inflation"].(float64); math.Abs(got-expected) > 1e-3 {
				c.fail("month %d inflation: got %v, page %v", i, got, expected)
			}
		}
		// Every numeric field of the page's row must be compared.
		for name := range w {
			if _, ok := fields[name]; !ok && !slices.Contains([]string{"m", "count", "bought", "inflation"}, name) {
				c.fail("month %d: page field %q is not compared", i, name)
			}
		}
	}

	c.equal("pay count", len(r.Paycheques), len(want.Pays))
	for i, pay := range r.Paycheques {
		w := want.Pays[i]
		c.equal(fmt.Sprintf("pay %d date", i), pay.Date.Format(time.DateOnly), w["d"])
		for name, got := range map[string]forecast.Cents{
			"G": pay.Gross, "net": pay.Net, "tax": pay.Tax, "cpe": pay.CPPEI, "r": pay.Retirement,
			"ltd": pay.Deductions, "match": pay.Match, "saved": pay.TaxSaved,
		} {
			c.money(fmt.Sprintf("pay %d %s", i, name), got, w[name].(float64))
		}
	}

	c.headline("", r, want.Summary)
	goals, s, year := goalsByKey(r), r.Summary, r.Years[0]
	c.money("spend", s.AverageSpend, want.Summary["spend"])
	c.money("total", year.Retirement+year.Match, want.Summary["total"])
	c.money("own", year.Retirement, want.Summary["own"])
	c.money("match", year.Match, want.Summary["match"])
	c.money("saved", year.TaxSaved, want.Summary["saved"])
	c.money("tripAtSpend", goals["trip"].ProgressAtSpend, want.Summary["tripAtSpend"])
	c.equal("gAt", r.OneOffs[5].Month.Sub(pageStart), want.Summary["gAt"])
	c.equal("minMonth", monthIndex(s.LowestChequingMonth), want.Summary["minMonth"])
	c.money("minRoom", s.LowestRoom, want.Summary["minRoom"])
	c.money("bikeTarget", goals["bike"].Target, want.Summary["bikeTarget"])
	c.money("bufferTarget", goals["buffer"].Target, want.Summary["bufferTarget"])
	c.money("tripAdvanceShort", goals["trip"].AdvanceShort, want.Summary["tripAdvanceShort"])

	for i, y := range r.Years {
		w := want.Years[i]
		c.money("year mine", y.Gross, w["mine"])
		c.money("year second", y.SecondGross, w["second"])
		c.money("year gross", y.Gross+y.SecondGross, w["gross"])
		c.money("year net", y.TakeHome, w["net"])
		c.money("year refunds", y.Refunds, w["ref"])
		c.money("year retirement", y.Retirement+y.Match, w["rrsp"])
		c.money("year cash", y.TakeHome+y.Refunds, w["cash"])
		c.money("year deposits", y.RegisteredDeposits, w["deposits"])
	}
	paidOff := "<nil>"
	if !year.DeductionsPaidOff.IsZero() {
		paidOff = year.DeductionsPaidOff.Format(time.DateOnly)
	}
	wantPaidOff := "<nil>"
	if want.PaidOff != nil {
		wantPaidOff = *want.PaidOff
	}
	c.equal("paid off", paidOff, wantPaidOff)

	for i, w := range want.Target {
		got := r.Months[i].Target
		c.money(fmt.Sprintf("target %d take-home", i), got.TakeHome, w["tk"])
		c.money(fmt.Sprintf("target %d ceiling", i), got.MaxSpend, w["ceil"])
		// The status rule lives in the page's chart code.
		planned, quiet, ceiling := want.Rows[i]["recurring"].(float64), want.Rows[i]["committed"].(float64), w["ceil"]
		status := forecast.TargetMissed
		if ceiling+50 >= planned {
			status = forecast.TargetMet
		} else if ceiling+50 >= quiet {
			status = forecast.TargetNeedsCuts
		}
		c.equal(fmt.Sprintf("target %d status", i), got.Status, status)
	}

	var codes []string
	for _, w := range r.Warnings {
		code := string(w.Code)
		if subject := w.OneOff + w.Goal; w.OneOff != "" {
			code += ":" + w.OneOff
		} else if subject != "" {
			code += ":" + w.Goal
		}
		codes = append(codes, code)
	}
	slices.Sort(codes)
	wantCodes := slices.Clone(want.Warnings)
	slices.Sort(wantCodes)
	c.equal("warnings", codes, wantCodes)

	// Each of the page's what-if rows must be expressible as changes.
	var scenarios []forecast.Scenario
	for i, change := range want.Changes {
		scenarios = append(scenarios, forecast.Scenario{Name: strconv.Itoa(i), Changes: c.changesBetween(g, p, change.Params)})
	}
	comparison, err := forecast.Compare(in, scenarios)
	if err != nil {
		c.t.Fatalf("%s: %v", tc.Name, err)
	}
	for i, v := range comparison.Variants {
		w := want.Changes[i].Summary
		c.sameResult(v.Name, v.Result, input(g, want.Changes[i].Params))
		c.headline(v.Name+" ", v.Result, w)
		c.number(v.Name+" delta free", float64(v.Delta.FreeCash)/100, float64(cents(w["free"])-cents(want.Summary["free"]))/100)
		never := func(m float64) float64 {
			if m < 0 {
				return 36
			}
			return m
		}
		for _, d := range v.Delta.Goals {
			if d.Key == "bike" {
				c.equal(v.Name+" delta purchase months", d.SpentSooner, never(want.Summary["bikeAt"])-never(w["bikeAt"]))
			}
		}
	}
	return r
}

func (c *checker) sameResult(name string, got forecast.Result, want forecast.Input) {
	expected, err := forecast.Run(want)
	if err != nil {
		c.t.Fatalf("%s: %v", c.name, err)
	}
	c.compared++
	if !reflect.DeepEqual(got, expected) {
		c.fail("%s: changes do not reproduce the input they describe", name)
	}
}

// changesBetween says how to get from one set of page parameters to another
// with Change values, round-tripped through JSON. It fails on any difference it
// does not know how to express.
func (c *checker) changesBetween(g goldenFile, from, to params) []forecast.Change {
	var out []forecast.Change
	at := pageStart.Add
	money := func(v forecast.Cents) *forecast.Cents { return &v }
	percent := func(v float64) *float64 { return &v }
	rest := from

	if from.Order != to.Order || from.RaisePct != to.RaisePct || from.RaiseMonth != to.RaiseMonth {
		target := input(g, to)
		var order []string
		for _, goal := range target.Goals {
			order = append(order, goal.Key)
		}
		out = append(out,
			forecast.Change{Op: forecast.OpClearSalaryChanges},
			forecast.Change{Op: forecast.OpClearPlan},
			forecast.Change{Op: forecast.OpGoalOrder, Order: order})
		if to.RaisePct != 0 {
			out = append(out, forecast.Change{Op: forecast.OpRaise, Percent: percent(to.RaisePct), From: at(to.RaiseMonth)})
		}
		for _, plan := range target.PlanChanges {
			out = append(out, forecast.Change{Op: forecast.OpGoalOrder, Order: plan.Order, From: plan.From})
			for key, amount := range plan.Targets {
				out = append(out, forecast.Change{Op: forecast.OpGoalTarget, Key: key, Amount: money(amount), From: plan.From})
			}
		}
		rest.Order, rest.RaisePct, rest.RaiseMonth = to.Order, to.RaisePct, to.RaiseMonth
	}
	if from.Share != to.Share {
		out = append(out, forecast.Change{Op: forecast.OpOffTheTop, Percent: percent(to.Share)})
		rest.Share = to.Share
	}
	if from.SecondSalary != to.SecondSalary || from.SecondMonth != to.SecondMonth {
		out = append(out, forecast.Change{Op: forecast.OpSecondIncome, Amount: money(cents(to.SecondSalary)), From: at(to.SecondMonth)})
		rest.SecondSalary, rest.SecondMonth = to.SecondSalary, to.SecondMonth
	}
	if from.RetirementPct != to.RetirementPct {
		out = append(out, forecast.Change{Op: forecast.OpRetirementPercent, Percent: percent(to.RetirementPct)})
		rest.RetirementPct = to.RetirementPct
	}
	if from.Flexible != to.Flexible {
		out = append(out, forecast.Change{Op: forecast.OpCostAdd, Key: "flexible", Amount: money(cents(to.Flexible) - cents(from.Flexible))})
		rest.Flexible = to.Flexible
	}
	if from.BuyPrice != to.BuyPrice {
		delta := cents(to.BuyPrice*1.13+to.Prep) - cents(from.BuyPrice*1.13+from.Prep)
		out = append(out, forecast.Change{Op: forecast.OpGoalAddTarget, Key: "bike", Amount: money(delta)})
		rest.BuyPrice = to.BuyPrice
	}
	if from.Insurance != to.Insurance {
		out = append(out, forecast.Change{Op: forecast.OpGoalAddRunningCost, Key: "bike", Amount: money(cents(to.Insurance) - cents(from.Insurance))})
		rest.Insurance = to.Insurance
	}
	if from.JanuaryExtras != to.JanuaryExtras {
		out = append(out, forecast.Change{Op: forecast.OpOneOffAdd, Key: "january", Amount: money(cents(to.JanuaryExtras) - cents(from.JanuaryExtras))})
		rest.JanuaryExtras = to.JanuaryExtras
	}
	if rest != to {
		c.t.Fatalf("%s: no changes written for the difference between %+v and %+v", c.name, rest, to)
	}

	data, err := json.Marshal(out)
	if err != nil {
		c.t.Fatal(err)
	}
	parsed, err := forecast.ParseChanges(data)
	if err != nil {
		c.t.Fatalf("%s: %v in %s", c.name, err, data)
	}
	return parsed
}

func loadGolden(t testing.TB, path string) goldenFile {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var g goldenFile
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	if err := decoder.Decode(&g); err != nil {
		t.Fatal(err)
	}
	return g
}

func runParity(t *testing.T, path string) []forecast.Result {
	g := loadGolden(t, path)
	var results []forecast.Result
	worst, compared, failed := 0.0, 0, 0
	for _, tc := range g.Cases {
		c := &checker{t: t, name: tc.Name}
		results = append(results, c.check(g, tc))
		worst, compared = max(worst, c.worst), compared+c.compared
		if c.failures > 0 {
			failed++
			t.Logf("%s: %d mismatches", tc.Name, c.failures)
		}
	}
	t.Logf("%d cases, %d figures compared, %d cases with mismatches, largest difference $%.4f", len(g.Cases), compared, failed, worst)
	return results
}

func TestParityWithPage(t *testing.T) {
	results := runParity(t, committedGolden)

	// The invented cases must buffer reaching each branch of the model.
	seen := map[forecast.WarningCode]bool{}
	var extraPay, advance, overflow, needsCuts, placedAfter bool
	for _, r := range results {
		for _, w := range r.Warnings {
			seen[w.Code] = true
		}
		for _, m := range r.Months {
			extraPay = extraPay || m.ExtraPay > 0
			overflow = overflow || m.Overflow > 0
			needsCuts = needsCuts || (m.Target != nil && m.Target.Status == forecast.TargetNeedsCuts)
			for _, g := range m.Goals {
				advance = advance || g.Advance > 0
			}
		}
		placedAfter = placedAfter || (r.OneOffs[5].InHorizon && !r.Goals[0].SpentMonth.IsZero())
	}
	for _, code := range []forecast.WarningCode{
		forecast.WarnChequingNegative, forecast.WarnChequingBelowFloor, forecast.WarnGoalNeverFunded, forecast.WarnGoalSpentShort,
		forecast.WarnGoalShortAtDate, forecast.WarnRoomExceeded, forecast.WarnOneOffAfterGoal, forecast.WarnOneOffBeyondHorizon,
		forecast.WarnBorrowed, forecast.WarnAdvanceShort, forecast.WarnGoalBelowTarget,
	} {
		if !seen[code] {
			t.Errorf("no invented case produces %s", code)
		}
	}
	for name, ok := range map[string]bool{"third pay": extraPay, "advance": advance, "overflow": overflow, "needs cuts": needsCuts, "one-off after goal": placedAfter} {
		if !ok {
			t.Errorf("no invented case reaches: %s", name)
		}
	}
}

func TestParityWithPagePrivate(t *testing.T) {
	path := os.Getenv(privateGoldenEnv)
	if path == "" {
		t.Skip(privateGoldenEnv + " is unset")
	}
	runParity(t, path)

	// The saved scenarios are the named cases after the first, which is the
	// page's defaults.
	g := loadGolden(t, path)
	base, saved := g.Cases[0], 0
	for _, tc := range g.Cases[1:] {
		if strings.HasPrefix(tc.Name, "random ") {
			continue
		}
		c := &checker{t: t, name: tc.Name}
		in, err := forecast.Apply(input(g, base.Params), c.changesBetween(g, base.Params, tc.Params))
		if err != nil {
			t.Fatal(err)
		}
		got, err := forecast.Run(in)
		if err != nil {
			t.Fatal(err)
		}
		c.sameResult("scenario", got, input(g, tc.Params))
		saved++
	}
	t.Logf("%d saved scenarios reproduced as changes to the defaults", saved)
}
