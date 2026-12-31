package plan

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
)

const defaultMonths = 36

// Corrections chooses which corrections a forecast runs with.
type Corrections string

const (
	StoredCorrections Corrections = ""
	AllCorrections    Corrections = "all"
	NoCorrections     Corrections = "none"
)

var correctionNames = []string{
	"pay_goal_shortfalls", "running_costs_are_spending", "index_tax_tables", "deduct_enhanced_cpp",
	"claim_employment_amount", "cpp_by_payroll_formula", "inflate_running_costs", "inflate_keep_targets",
	PublishedTaxTables,
}

const (
	goalPrefix   = "goal:"
	costPrefix   = "cost:"
	followPrefix = "follow:"
	linePrefix   = "line:"
	refundPrefix = "refund:"
	// FlexibleKey is the spending outside the budget.
	FlexibleKey = "flexible"
)

func goalKey(id int64) string   { return goalPrefix + strconv.FormatInt(id, 10) }
func costKey(id int64) string   { return costPrefix + strconv.FormatInt(id, 10) }
func followKey(id int64) string { return followPrefix + strconv.FormatInt(id, 10) }
func refundKey(id int64) string { return refundPrefix + strconv.FormatInt(id, 10) }

// facts is everything a forecast is built from.
type facts struct {
	userID   int64
	data     Data
	snapshot cash.Snapshot
	tables   map[int]forecast.TaxTable
	now      time.Time
}

// built is a forecast input and what a reader needs to make sense of it.
type built struct {
	input    forecast.Input
	progress map[int64]Progress
	notes    []string
	// othersIncome marks a second income that belongs to another user, whose
	// salary no output may show.
	othersIncome bool
	// The state of the cash position the forecast opens from.
	status            cash.Status
	reasons, cautions []string
}

// cautions are the position's warnings that put its figures in doubt.
func cautions(p cash.Position) []string {
	var out []string
	for _, w := range p.Warnings {
		if caveat := p.Caveat(w); caveat != "" {
			out = append(out, caveat)
		}
	}
	return out
}

func (b *built) note(format string, args ...any) {
	b.notes = append(b.notes, fmt.Sprintf(format, args...))
}

func monthOf(d cash.Date) forecast.Month {
	if d == "" {
		return forecast.Month{}
	}
	return forecast.MonthOf(d.Time())
}

func monthEnd(m forecast.Month) cash.Date {
	return cash.Date(time.Date(m.Year, m.Month+1, 0, 0, 0, 0, 0, time.UTC).Format(time.DateOnly))
}

// opening is the chequing money not already owed or spent. Money set aside but
// not yet moved stays, for the forecast to allocate.
func opening(p cash.Position) forecast.Cents {
	t := p.Totals
	return forecast.Cents(t.ChequingCents - t.CardsCents - t.UnassignedCents)
}

// build makes the input for a forecast from start, or from this month when start
// is zero. A later start still runs from today, so nothing in between is lost,
// and reports only the months asked for; skipAhead instead opens at start with
// today's balance, as the original page does.
func build(f facts, start forecast.Month, months int, corrections Corrections, skipAhead bool) (built, error) {
	b := built{progress: progress(f)}
	today := cash.DateOf(f.now)
	current := monthOf(today)
	if start.IsZero() {
		start = current
	}
	if start.Before(current) {
		return b, apperrors.Validation("a forecast cannot start in the past")
	}
	if months == 0 {
		months = defaultMonths
	}
	if months < 1 || months > 600 || start.Sub(current) > 600 {
		return b, apperrors.Validation("months is 1 to 600, starting within 50 years")
	}
	in := &b.input
	if start != current && !skipAhead {
		in.ReportFrom = start
		months += start.Sub(current)
		start = current
	}
	live := start == current
	in.Start, in.Months = start, months
	if live {
		in.StartDay = today.Time().Day()
	}
	end := monthEnd(start.Add(months - 1))

	position := cash.Calculate(f.snapshot, f.now)
	ahead := f.snapshot
	ahead.Settings.HorizonDays = int(end.Time().Sub(today.Time()).Hours() / 24)
	later := cash.Calculate(ahead, f.now)
	b.status, b.cautions = position.Status, cautions(position)
	for _, reason := range position.Reasons {
		b.reasons = append(b.reasons, reason.Message)
	}
	in.OpeningChequing = opening(position)
	in.ChequingFloor = forecast.Cents(f.snapshot.Settings.CushionCents)
	if !live {
		b.note("The opening balance is today's: nothing between now and %s is modelled", start.String())
	}

	options := options(f.data.Facts.CorrectionsOff, corrections)
	in.Options = options.forecast
	b.taxes(f, options.publishedTables)
	b.pay(f, later)
	if live {
		in.CurrentMonth = &forecast.CurrentMonth{
			Pay:   forecast.Cents(position.Totals.PayThisMonthCents),
			Spend: forecast.Cents(position.Totals.UnspentCents),
		}
		if len(f.data.Payrolls) > 0 && b.input.SecondIncome != nil {
			b.note("The second income's pay for the rest of this month is an estimate")
		}
	}
	b.spending(f)
	b.costs(f, position, later, live)
	b.shared(f)
	b.refunds(f)
	b.room(f)
	b.targets(f)
	b.goals(f, today)

	if in.Salary != nil && (start.Month > 1 || in.StartDay > 1) {
		in.YearToDate = b.yearToDate(f, mainHistory(f))
	}
	return b, nil
}

type chosen struct {
	forecast        forecast.Options
	publishedTables bool
}

// options switches on every correction but those stored as off.
func options(off []string, override Corrections) chosen {
	switch override {
	case AllCorrections:
		off = nil
	case NoCorrections:
		off = correctionNames
	}
	var out chosen
	on := true
	var changes []forecast.Change
	for _, name := range correctionNames {
		if slices.Contains(off, name) {
			continue
		}
		if name == PublishedTaxTables {
			out.publishedTables = true
			continue
		}
		changes = append(changes, forecast.Change{Op: forecast.OpOption, Key: name, Enabled: &on})
	}
	out.forecast = forecast.OptionsFrom(forecast.Options{}, changes)
	return out
}

func assumption(f Facts, name AssumptionName) (float64, bool) {
	for _, a := range f.Assumptions {
		if a.Name == name {
			return a.Value, true
		}
	}
	return 0, false
}

// own are the user's payrolls, the main salary first.
func own(f facts) []SourcePayroll {
	var out []SourcePayroll
	for _, p := range f.data.Payrolls {
		if p.UserID == f.userID && len(p.Salary) > 0 && (p.Source.EndsOn == "" || p.Source.EndsOn >= cash.DateOf(f.now)) {
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, func(a, b SourcePayroll) int {
		return cmp.Compare(b.Salary[len(b.Salary)-1].Annual, a.Salary[len(a.Salary)-1].Annual)
	})
	return out
}

// firstDay is the first day still to come.
func firstDay(in forecast.Input) cash.Date {
	return cash.Date(fmt.Sprintf("%04d-%02d-%02d", in.Start.Year, in.Start.Month, max(1, in.StartDay)))
}

// salaryFrom is the rate in force on a day and the later changes.
func salaryFrom(rates []SalaryRate, day cash.Date) (forecast.Cents, []forecast.SalaryChange) {
	annual := rates[0].Annual
	var changes []forecast.SalaryChange
	for _, r := range rates {
		if r.EffectiveOn <= day {
			annual = r.Annual
		} else {
			changes = append(changes, forecast.SalaryChange{From: monthOf(r.EffectiveOn), On: r.EffectiveOn.Time(), Annual: r.Annual})
		}
	}
	return annual, changes
}

// mainHistory is every rate of the main salary, for working out what it has
// already paid this year.
func mainHistory(f facts) []SalaryRate {
	if mine := own(f); len(mine) > 0 {
		return mine[0].Salary
	}
	return nil
}

func (b *built) taxes(f facts, published bool) {
	tables := map[int]forecast.TaxTable{}
	scale := 1.0
	if mine := own(f); len(mine) > 0 && mine[0].WithholdingScale > 0 {
		scale = mine[0].WithholdingScale
	}
	pinned, ok := assumption(f.data.Facts, FrozenTaxYear)
	for year, t := range f.tables {
		if !published && ok && year != int(pinned) {
			continue
		}
		t.Scale = scale
		tables[year] = t
	}
	b.input.TaxTables = tables
	inflation, _ := assumption(f.data.Facts, InflationPercent)
	b.input.Inflation = []forecast.YearPercent{{FromYear: b.input.Start.Year, Percent: inflation}}
}

// calendar is the source's pay pattern as payroll runs it.
func calendar(s PaySource) (forecast.PayCalendar, int) {
	anchor := s.AnchorOn.Time()
	switch s.Frequency {
	case cash.Weekly:
		return forecast.PayCalendar{Anchor: anchor, EveryDays: 7}, 52
	case cash.Semimonthly:
		return forecast.PayCalendar{DaysOfMonth: []int{anchor.Day(), s.SecondDay}}, 24
	case cash.Monthly:
		return forecast.PayCalendar{DaysOfMonth: []int{anchor.Day()}}, 12
	}
	return forecast.PayCalendar{Anchor: anchor, EveryDays: 14}, 26
}

func (b *built) pay(f facts, later cash.Position) {
	in := &b.input
	mine := own(f)
	main := int64(0)
	if len(mine) > 0 {
		p := mine[0]
		main = p.IncomeSourceID
		annual, changes := salaryFrom(p.Salary, firstDay(*in))
		salary := &forecast.Salary{Annual: annual, Changes: changes}
		salary.Calendar, salary.PaysPerYear = calendar(p.Source)
		salary.Calendar.Dates = scheduled(f, later, main)
		// An anchor still to come is a job not yet started.
		if p.Source.AnchorOn > cash.DateOf(f.now) {
			salary.First = p.Source.AnchorOn.Time()
		}
		if p.Source.EndsOn != "" {
			salary.Last = p.Source.EndsOn.Time()
		}
		salary.Retirement = forecast.Retirement{
			Percent: p.RetirementPercent, From: p.RetirementFrom, TaxAtSource: p.TaxAtSource, RefundMonth: time.Month(p.RefundMonth),
		}
		for _, t := range p.Match {
			salary.Retirement.Match = append(salary.Retirement.Match, forecast.MatchTier{UpToPercent: t.UpToPercent, Rate: t.Rate})
		}
		for _, d := range p.Deductions {
			salary.Deductions = append(salary.Deductions, forecast.Deduction{Key: d.Name, PerPay: d.PerPay})
		}
		in.Salary = salary
	}
	// Pay with no payroll on it is known only as the net amounts due.
	for _, item := range later.Pays {
		if item.IncomeSourceID != main && !item.Received {
			in.OtherPay = append(in.OtherPay, forecast.Payment{Date: item.Date.Time(), Amount: forecast.Cents(item.AmountCents)})
		}
	}

	var from, until forecast.Month
	var rates []SalaryRate
	others := 0
	for _, p := range f.data.Payrolls {
		if p.UserID == f.userID || len(p.Salary) == 0 || (p.Source.EndsOn != "" && p.Source.EndsOn < cash.DateOf(f.now)) {
			continue
		}
		others++
		if others == 1 {
			from, until, rates = monthOf(p.Salary[0].EffectiveOn), monthOf(p.Source.EndsOn), p.Salary
		}
	}
	if others > 0 {
		if from.Before(in.Start) {
			from = in.Start
		}
		annual, changes := salaryFrom(rates, cash.Date(from.String()+"-01"))
		in.SecondIncome = &forecast.SecondIncome{From: from, AnnualGross: annual, Changes: changes, Until: until}
		b.othersIncome = true
		if others > 1 {
			b.note("Only one shared income is counted; %d more are left out", others-1)
		}
	}
}

// scheduled is every payday of a source with a loaded pay schedule still ahead,
// as the cash side merges it with the pattern; nil without one.
func scheduled(f facts, later cash.Position, sourceID int64) []time.Time {
	month := cash.DateOf(f.now).MonthStart()
	loaded := slices.ContainsFunc(f.snapshot.Sources, func(s cash.IncomeSource) bool {
		return s.ID == sourceID && slices.ContainsFunc(s.Paycheques, func(p cash.Paycheque) bool {
			return p.Origin == cash.OriginSchedule && p.PayOn >= month
		})
	})
	if !loaded {
		return nil
	}
	var out []time.Time
	for _, item := range later.Pays {
		if item.IncomeSourceID == sourceID {
			out = append(out, item.PayOn.Time())
		}
	}
	return out
}

func (b *built) yearToDate(f facts, history []SalaryRate) *forecast.YearToDate {
	through := cash.Date("")
	var stored *forecast.YearToDate
	start := firstDay(b.input)
	if mine := own(f); len(mine) > 0 {
		for _, y := range mine[0].YearToDate {
			if y.Through.Time().Year() == b.input.Start.Year && y.Through < start && y.Through > through {
				through, stored = y.Through, &y.YearToDate
			}
		}
	}
	if stored != nil {
		return stored
	}
	past := b.input
	salary := *past.Salary
	salary.Annual, salary.Changes = salaryFrom(history, "")
	past.Salary = &salary
	estimate := forecast.EstimateYearToDate(past)
	if estimate.Gross > 0 {
		b.note("Payroll totals so far this year are estimated: enter a payslip's to replace them")
	}
	return &estimate
}

// budgets are the latest ones: next month's where an owner has made it.
func budgets(s cash.Snapshot) []cash.Budget {
	var out []cash.Budget
	for _, b := range s.Budgets {
		i := slices.IndexFunc(s.NextBudgets, func(n cash.Budget) bool { return sameID(n.HouseholdID, b.HouseholdID) })
		if i >= 0 {
			b = s.NextBudgets[i]
		}
		out = append(out, b)
	}
	return out
}

func sameID(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// riseFor turns a stored rise into one that starts at the first anniversary
// still ahead: today's budget already holds the earlier ones.
func riseFor(r Rise, today cash.Date) *forecast.Rise {
	first := forecast.Month{Year: r.FirstYear, Month: time.Month(r.AnniversaryMonth)}
	for !monthOf(today).Before(first) {
		first = first.Add(12)
	}
	out := &forecast.Rise{First: first}
	for _, rate := range r.Rates {
		out.Percent = append(out.Percent, forecast.YearPercent{FromYear: rate.FromYear, Percent: rate.Percent})
	}
	return out
}

// spending is each budget line without the bills and subscriptions in it, which
// costs adds in the months they fall due.
func (b *built) spending(f facts) {
	today := cash.DateOf(f.now)
	var general *forecast.Rise
	byCategory := map[int64]*forecast.Rise{}
	for _, r := range f.data.Facts.Rises {
		if r.CategoryID == nil {
			general = riseFor(r, today)
		} else {
			byCategory[*r.CategoryID] = riseFor(r, today)
		}
	}
	if general == nil {
		if percent, ok := assumption(f.data.Facts, InflationPercent); ok && percent != 0 {
			general = &forecast.Rise{First: forecast.Month{Year: b.input.Start.Year + 1, Month: 1}, Percent: []forecast.YearPercent{{FromYear: b.input.Start.Year, Percent: percent}}}
		}
	}
	index := map[string]int{}
	for _, budget := range budgets(f.snapshot) {
		if budget.Missing {
			b.note("There is no %s budget this month, so none of it is counted", budget.Name)
			continue
		}
		for _, l := range budget.Lines {
			key := linePrefix + l.Name
			amount := forecast.Cents(l.AllocationCents - l.RecurringCents)
			if i, ok := index[strings.ToLower(key)]; ok {
				b.input.Costs[i].Monthly += amount
				continue
			}
			rise := general
			for _, c := range l.CategoryIDs {
				if r, ok := byCategory[c]; ok {
					rise = r
				}
			}
			index[strings.ToLower(key)] = len(b.input.Costs)
			b.input.Costs = append(b.input.Costs, forecast.RecurringCost{Key: key, Monthly: amount, Rise: rise})
		}
	}
	flexible, _ := assumption(f.data.Facts, FlexibleMonthly)
	b.input.Costs = append(b.input.Costs, forecast.RecurringCost{
		Key: FlexibleKey, Monthly: dollars(flexible), Flexible: true, Rise: general,
	})
}

func dollars(v float64) forecast.Cents { return forecast.Cents(v*100 + 0.5) }

// covered reports whether a budget line plans for a cost.
func covered(cost cash.PlannedCost, all []cash.Budget) bool { return lineOf(cost, all) != "" }

// lineOf names the budget line that plans for a cost, if one does.
func lineOf(cost cash.PlannedCost, all []cash.Budget) string {
	if cost.CategoryID == nil {
		return ""
	}
	for _, b := range all {
		if !sameID(b.HouseholdID, cost.HouseholdID) {
			continue
		}
		for _, l := range b.Lines {
			if slices.Contains(l.CategoryIDs, *cost.CategoryID) {
				return l.Name
			}
		}
	}
	return ""
}

// due adds a bill or subscription to the recurring cost of a key, in a month.
func (b *built) due(key string, month forecast.Month, cents int64) {
	in := &b.input
	i := slices.IndexFunc(in.Costs, func(c forecast.RecurringCost) bool { return strings.EqualFold(c.Key, key) })
	if i < 0 {
		i = len(in.Costs)
		in.Costs = append(in.Costs, forecast.RecurringCost{Key: key})
	}
	in.Costs[i].Due = append(in.Costs[i].Due, forecast.DueAmount{Month: month, Amount: forecast.Cents(cents)})
}

// shared adds the bills and subscriptions other members pay from the household's
// lines: the plan counts those lines whole.
func (b *built) shared(f facts) {
	all := budgets(f.snapshot)
	for _, cost := range f.snapshot.SharedCosts {
		line := lineOf(cost, all)
		if line == "" {
			continue
		}
		for n := range b.input.Months {
			month := b.input.Start.Add(n)
			if n == 0 && b.input.CurrentMonth != nil {
				continue
			}
			if cents, _ := cash.DueIn(cost, cash.Date(month.String()+"-01")); cents > 0 {
				b.due(linePrefix+line, month, cents)
			}
		}
	}
}

func (b *built) costs(f facts, position, later cash.Position, live bool) {
	in := &b.input
	byID := map[int64]cash.PlannedCost{}
	for _, c := range f.snapshot.Costs {
		byID[c.ID] = c
	}
	before := map[int64]string{}
	for _, p := range f.data.Prerequisites {
		if goal, ok := findGoal(f.data.Goals, p.GoalID); ok && goal.Status != Done {
			before[p.PlannedCostID] = goalKey(p.GoalID)
		}
	}
	add := func(id int64, month forecast.Month, cents int64) {
		if cents > 0 {
			in.OneOffs = append(in.OneOffs, forecast.OneOff{Key: costKey(id), Amount: forecast.Cents(cents), Month: month, Before: before[id]})
		}
	}
	first := cash.Date(fmt.Sprintf("%04d-%02d-01", in.Start.Year, in.Start.Month))
	if live {
		// What the cash position still counts this month, covered or not: the
		// budget's unspent money already holds the covered part.
		for _, item := range position.Costs {
			if item.Status == cash.Expected && item.Date <= monthEnd(in.Start) {
				add(item.PlannedCostID, in.Start, item.CountedCents)
			}
		}
		first = monthEnd(in.Start).AddDays(1)
	}
	all := budgets(f.snapshot)
	for _, item := range later.Costs {
		cost := byID[item.PlannedCostID]
		if item.Status != cash.Expected || item.FromSavings || item.Date < first || item.Date > monthEnd(in.Start.Add(in.Months-1)) {
			continue
		}
		month := monthOf(item.Date)
		switch line := lineOf(cost, all); {
		case cost.Repeats() && line != "":
			b.due(linePrefix+line, month, item.AmountCents)
		case cost.Repeats() && !f.snapshot.Settings.Saves(cost):
			// Too frequent to hold money back for years ahead.
			b.due(costKey(cost.ID), month, item.AmountCents)
		default:
			add(item.PlannedCostID, month, item.AmountCents)
		}
	}
}

func (b *built) refunds(f facts) {
	for _, r := range f.data.Facts.Refunds {
		b.input.Refunds = append(b.input.Refunds, forecast.Refund{
			Key: refundKey(r.ID), Month: time.Month(r.Month), Amount: r.Amount, PhaseOut: r.PhaseOut,
		})
	}
}

// room carries the latest recorded figure forward to the start.
func (b *built) room(f facts) {
	if len(f.data.Facts.Rooms) == 0 {
		return
	}
	limits := map[int]forecast.Cents{}
	for _, l := range f.data.Facts.Limits {
		limits[l.Year] = l.Amount
	}
	limit := func(year int) forecast.Cents {
		best, amount := 0, forecast.Cents(0)
		for y, a := range limits {
			if y <= year && y > best {
				best, amount = y, a
			}
		}
		return amount
	}
	start := b.input.Start
	latest := f.data.Facts.Rooms[0] // newest first
	account := &forecast.RegisteredAccount{Room: latest.Amount, YearlyLimit: limit(start.Year), Limits: limits}
	for year := latest.AsOf.Time().Year() + 1; year <= start.Year; year++ {
		account.Room += limit(year)
	}
	if latest.AsOf.Time().Year() == start.Year {
		account.WithdrawnThisYear = latest.WithdrawnThisYear
	} else {
		account.Room += latest.WithdrawnThisYear
	}
	b.input.Registered = account
}

func (b *built) targets(f facts) {
	in := &b.input
	if v, ok := assumption(f.data.Facts, OffTheTopPercent); ok {
		in.Rules.OffTheTopPercent = v
	}
	if v, ok := assumption(f.data.Facts, SavingsTarget); ok {
		tolerance, _ := assumption(f.data.Facts, SavingsTargetTolerance)
		in.SavingsTarget = &forecast.SavingsTarget{Monthly: dollars(v), Tolerance: dollars(tolerance)}
	}
}

func findGoal(goals []Goal, id int64) (Goal, bool) {
	for _, g := range goals {
		if g.ID == id {
			return g, true
		}
	}
	return Goal{}, false
}

// activeGoals are those a forecast covers, in priority order.
func activeGoals(goals []Goal) []Goal {
	out := slices.DeleteFunc(slices.Clone(goals), func(g Goal) bool { return g.Status == Done })
	slices.SortStableFunc(out, func(a, b Goal) int { return cmp.Or(cmp.Compare(a.Priority, b.Priority), cmp.Compare(a.ID, b.ID)) })
	return out
}

// progress is the real money held for each goal.
func progress(f facts) map[int64]Progress {
	out := map[int64]Progress{}
	sharing := map[int64]int{}
	for _, g := range activeGoals(f.data.Goals) {
		if g.AccountID != nil {
			sharing[*g.AccountID]++
		}
	}
	today := cash.DateOf(f.now)
	for _, g := range f.data.Goals {
		p := Progress{Goal: g, Target: g.Target(), Source: NoProgress}
		var balance *cash.Balance
		if g.AccountID != nil {
			for _, a := range f.snapshot.Accounts {
				if a.ID == *g.AccountID {
					balance = a.Balance
				}
			}
		}
		switch {
		case g.Status == Done || g.AccountID == nil:
		case sharing[*g.AccountID] > 1:
			// With nothing earmarked to any of its goals, money in the account
			// could be any of theirs.
			total, own := earmarked(f, g.ID, today)
			anyone := slices.ContainsFunc(f.data.Goals, func(o Goal) bool {
				_, marked := earmarked(f, o.ID, today)
				return marked && o.Status != Done && o.AccountID != nil && *o.AccountID == *g.AccountID
			})
			if own || (balance != nil && (anyone || balance.AmountCents <= 0)) {
				total = max(0, total) // overEarmarked says when this hides something
				p.Saved, p.Source, p.AsOf = &total, FromEarmarks, today
			}
		case balance != nil:
			saved := max(0, forecast.Cents(balance.AmountCents))
			p.Saved, p.Source, p.AsOf = &saved, FromBalance, cash.DateOf(balance.AsOf)
		}
		out[g.ID] = p
	}
	return out
}

// earmarked is what has been set aside for a goal by a day, and whether
// anything ever was.
func earmarked(f facts, goalID int64, by cash.Date) (total forecast.Cents, any bool) {
	for _, e := range f.data.Earmarks {
		if e.GoalID == goalID && e.On <= by {
			total, any = total+e.Amount, true
		}
	}
	return total, any
}

// overdrawn reports whether a goal's earmarks fall below nothing on any date.
func overdrawn(earmarks []Earmark, goalID int64) bool {
	mine := slices.DeleteFunc(slices.Clone(earmarks), func(e Earmark) bool { return e.GoalID != goalID })
	slices.SortFunc(mine, func(a, b Earmark) int { return cmp.Compare(a.On, b.On) })
	var total forecast.Cents
	for i, e := range mine {
		total += e.Amount
		// Entries of one day are judged together.
		if total < 0 && (i == len(mine)-1 || mine[i+1].On != e.On) {
			return true
		}
	}
	return false
}

// overEarmarked warns about shared accounts whose goals claim more than is
// there, or leave some of it unclaimed.
func overEarmarked(f facts, p map[int64]Progress) []string {
	sharing := map[int64]int{}
	for _, g := range activeGoals(f.data.Goals) {
		if g.AccountID != nil {
			sharing[*g.AccountID]++
		}
	}
	claimed := map[int64]forecast.Cents{}
	for _, item := range p {
		if item.Source == FromEarmarks {
			claimed[*item.Goal.AccountID] += *item.Saved
		}
	}
	var out []string
	for _, a := range f.snapshot.Accounts {
		if sharing[a.ID] < 2 {
			continue
		}
		if a.Balance == nil {
			out = append(out, fmt.Sprintf("%s has no recorded balance, so what its goals hold is not known and nothing is counted for it", a.Name))
			continue
		}
		if slices.ContainsFunc(f.data.Goals, func(g Goal) bool {
			total, _ := earmarked(f, g.ID, cash.DateOf(f.now))
			return g.Status != Done && g.AccountID != nil && *g.AccountID == a.ID && total < 0
		}) {
			out = append(out, fmt.Sprintf("More was taken back from a goal in %s than it held: it counts as holding nothing", a.Name))
		}
		switch spare := forecast.Cents(a.Balance.AmountCents) - claimed[a.ID]; {
		case spare < 0 && claimed[a.ID] > 0:
			out = append(out, fmt.Sprintf("The goals in %s are earmarked for more than its balance", a.Name))
		case spare > 0:
			out = append(out, fmt.Sprintf("%s in %s belongs to no goal", display(spare), a.Name))
		}
	}
	return out
}

func (b *built) goals(f facts, today cash.Date) {
	in := &b.input
	type ranked struct {
		rank int
		key  string
	}
	var borrow []ranked
	for _, g := range activeGoals(f.data.Goals) {
		goal := forecast.Goal{
			Key: goalKey(g.ID), Target: g.Target(), MonthlyCost: g.MonthlyCost, ShortfallFromChequing: g.PaysShortfall,
			Registered: g.Registered, Paused: g.Status == Paused,
		}
		if saved := b.progress[g.ID].Saved; saved != nil {
			goal.Saved = *saved
		}
		switch g.Spend {
		case WhenFunded:
			goal.Spend = forecast.WhenFunded
		case InMonth:
			goal.Spend, goal.Month = forecast.InMonth, g.SpendOn
			if g.SpendOn.Before(in.Start) {
				goal.Month = in.Start
				b.note("The date of (%s) has passed: finish it or move its date", goalKey(g.ID))
			}
		}
		if a := g.Advance; a != nil {
			if a.On.Before(in.Start) {
				goal.Target = max(0, goal.Target-a.Amount)
			} else {
				goal.Advance = &forecast.Advance{Amount: a.Amount, Month: a.On}
			}
		}
		if g.BorrowRank != nil {
			borrow = append(borrow, ranked{*g.BorrowRank, goal.Key})
		}
		in.Goals = append(in.Goals, goal)
	}
	for _, g := range f.data.Goals {
		// Nothing links a goal to a budget line, so only its owner can say the
		// budget now holds the cost: by setting it to zero.
		if g.Status == Done && g.MonthlyCost > 0 {
			b.note("(%s) is finished, so its monthly running cost is no longer counted. Once the budget holds it, set that cost to zero to clear this note", goalKey(g.ID))
		}
	}
	if rank, ok := assumption(f.data.Facts, OverflowBorrowRank); ok {
		borrow = append(borrow, ranked{int(rank), forecast.Overflow})
	}
	slices.SortStableFunc(borrow, func(a, b ranked) int { return cmp.Compare(a.rank, b.rank) })
	for _, r := range borrow {
		in.Rules.BorrowFrom = append(in.Rules.BorrowFrom, r.key)
	}
	for _, c := range f.data.FollowCosts {
		goal, ok := findGoal(f.data.Goals, c.GoalID)
		if !ok || goal.Status == Done {
			name := c.Name
			if goal.Private {
				name = "A cost of a private goal"
			}
			b.note("%s follows a finished goal and is not counted: make it a planned cost", name)
			continue
		}
		notBefore := c.NotBefore
		if notBefore.Before(in.Start) {
			notBefore = in.Start
		}
		in.OneOffs = append(in.OneOffs, forecast.OneOff{
			Key: followKey(c.ID), Amount: c.Amount,
			After: &forecast.AfterGoal{Goal: goalKey(c.GoalID), Months: c.MonthsAfter, NotBefore: notBefore},
		})
	}
	b.notes = append(b.notes, overEarmarked(f, b.progress)...)
}
