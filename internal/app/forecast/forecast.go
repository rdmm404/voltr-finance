package forecast

import (
	"fmt"
	"math"
	"slices"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
)

// placementPasses bounds the search for a stable date for one-offs that follow
// a goal, since placing them can move the goal.
const placementPasses = 4

// Run projects in. It does not modify it.
func Run(in Input) (Result, error) {
	if err := validate(in); err != nil {
		return Result{}, err
	}
	pays := paycheques(in)
	months := incomes(in, pays)

	placed := make([]Month, len(in.OneOffs))
	for i, o := range in.OneOffs {
		placed[i] = o.Month
		if o.After != nil {
			placed[i] = o.After.NotBefore
		}
	}
	run := func() projection {
		totals := make([]float64, in.Months)
		for i, o := range in.OneOffs {
			if at := placed[i].Sub(in.Start); at >= 0 && at < in.Months {
				totals[at] += o.Amount.dollars()
			}
		}
		return simulate(in, months, totals)
	}
	p := run()
	for range placementPasses {
		moved := false
		for i, o := range in.OneOffs {
			if o.After == nil {
				continue
			}
			at := in.Start.Add(in.Months) // never placed
			if g := goalIndex(in.Goals, o.After.Goal); p.spent[g] >= 0 {
				at = in.Start.Add(p.spent[g] + o.After.Months)
			}
			if at.Before(o.After.NotBefore) {
				at = o.After.NotBefore
			}
			if at != placed[i] {
				placed[i], moved = at, true
			}
		}
		if !moved {
			break
		}
		p = run()
	}
	return report(in, pays, p, placed), nil
}

func goalIndex(goals []Goal, key string) int {
	return slices.IndexFunc(goals, func(g Goal) bool { return g.Key == key })
}

func validate(in Input) error {
	if in.Start.IsZero() || in.Start.Month < 1 || in.Start.Month > 12 {
		return apperrors.Validation("start month is required")
	}
	if in.Months < 1 || in.Months > 1200 {
		return apperrors.Validation("horizon must be between 1 and 1200 months")
	}
	if s := in.Salary; s != nil {
		pattern, days := s.Calendar.EveryDays > 0, len(s.Calendar.DaysOfMonth) > 0
		if (pattern && days) || (!pattern && !days && len(s.Calendar.Dates) == 0) {
			return apperrors.Validation("pay calendar needs an interval or days of the month, or dates")
		}
		if paysPerYear(*s) < 1 {
			return apperrors.Validation("pays per year is required")
		}
		if slices.ContainsFunc(s.Calendar.DaysOfMonth, func(d int) bool { return d < 1 || d > 31 }) {
			return apperrors.Validation("pay days must be between 1 and 31")
		}
		if s.Calendar.EveryDays > 0 && s.Calendar.Anchor.IsZero() {
			return apperrors.Validation("pay calendar anchor is required")
		}
		if s.Retirement.Percent > 0 && !s.Retirement.TaxAtSource && s.Retirement.RefundMonth == 0 {
			return apperrors.Validation("a retirement refund month is required")
		}
	}
	for _, r := range in.Refunds {
		if r.Month < 1 || r.Month > 12 {
			return apperrors.Validation("a refund month is required")
		}
	}
	if !in.ReportFrom.IsZero() && (in.ReportFrom.Before(in.Start) || !in.ReportFrom.Before(in.Start.Add(in.Months))) {
		return apperrors.Validation("the reported months are outside the horizon")
	}
	needsTables := in.Salary != nil || (in.SecondIncome != nil && in.SecondIncome.NetMonthly == 0 && in.SecondIncome.AnnualGross > 0)
	if needsTables && len(in.TaxTables) == 0 {
		return apperrors.Validation("tax tables are required")
	}
	if in.StartDay < 0 || in.StartDay > in.Start.days() {
		return apperrors.Validation("start day is not in the start month")
	}
	o := in.Options
	if (o.IndexTaxTables || o.InflateRunningCosts || o.InflateKeepTargets) && len(in.Inflation) == 0 {
		return apperrors.Validation("inflation is required by the options that index amounts")
	}
	for year, t := range in.TaxTables {
		if o.DeductEnhancedCPP && t.CPPRate > 0 && t.CPPBaseRate <= 0 {
			return apperrors.Validation(fmt.Sprintf("tax table %d needs a CPP base rate", year))
		}
		if o.ClaimEmploymentAmount && t.EmploymentAmount <= 0 {
			return apperrors.Validation(fmt.Sprintf("tax table %d needs an employment amount", year))
		}
	}
	for _, c := range in.Costs {
		if !c.From.IsZero() && !c.Until.IsZero() && c.Until.Before(c.From) {
			return apperrors.Validation("a cost cannot end before it starts")
		}
	}
	seen := map[string]bool{Overflow: true, "": true}
	for _, g := range in.Goals {
		if seen[g.Key] {
			return apperrors.Validation("goal keys must be unique, non-empty and not reserved")
		}
		seen[g.Key] = true
		if g.Target < 0 || g.Saved < 0 {
			return apperrors.Validation("goal amounts cannot be negative")
		}
		if g.Spend == InMonth && g.Month.IsZero() {
			return apperrors.Validation("goal month is required")
		}
	}
	if !borrowKeysValid(in.Rules, in.Goals) {
		return apperrors.Validation("borrow order names an unknown goal")
	}
	for _, change := range in.PlanChanges {
		if change.Order != nil {
			named := map[string]bool{}
			for _, key := range change.Order {
				if goalIndex(in.Goals, key) < 0 || named[key] {
					return apperrors.Validation("a plan change order must name every goal once")
				}
				named[key] = true
			}
			if len(named) != len(in.Goals) {
				return apperrors.Validation("a plan change order must name every goal once")
			}
		}
		for key, target := range change.Targets {
			if goalIndex(in.Goals, key) < 0 || target < 0 {
				return apperrors.Validation("a plan change target needs a known goal and a non-negative amount")
			}
		}
	}
	for _, o := range in.OneOffs {
		// Money coming in would be held back as a negative amount and swept
		// before it arrives.
		if o.Amount < 0 {
			return apperrors.Validation("one-off amounts cannot be negative")
		}
		if o.After != nil && goalIndex(in.Goals, o.After.Goal) < 0 {
			return apperrors.Validation("one-off follows an unknown goal")
		}
		if o.Before != "" && goalIndex(in.Goals, o.Before) < 0 {
			return apperrors.Validation("one-off precedes an unknown goal")
		}
	}
	return nil
}

func report(in Input, pays []pay, p projection, placed []Month) Result {
	var out Result
	// from is the first month reported.
	from := 0
	if !in.ReportFrom.IsZero() {
		from = in.ReportFrom.Sub(in.Start)
	}
	for _, x := range pays {
		if MonthOf(x.date).Sub(in.Start) < from {
			continue
		}
		out.Paycheques = append(out.Paycheques, Paycheque{
			Date: x.date, Gross: toCents(x.gross), Net: toCents(x.net), Tax: toCents(x.tax), CPPEI: toCents(x.cpp + x.cpp2 + x.ei),
			CPP: toCents(x.cpp), CPP2: toCents(x.cpp2), EI: toCents(x.ei),
			Retirement: toCents(x.retirement), Deductions: toCents(x.deduction), Match: toCents(x.match), TaxSaved: toCents(x.saved),
		})
	}

	// Averages cover the first twelve whole months.
	skip := from
	if skip == 0 && in.StartDay > 1 && in.Months > 1 {
		skip = 1
	}
	window := min(12, in.Months-skip)
	var takeHome, spend, own, saved float64
	lowest, lowestAt, lowestRoom := p.rows[from].chequing, from, p.rows[from].room
	for m, r := range p.rows {
		month := in.Start.Add(m)
		row := MonthResult{
			Month: month, PayCount: r.income.count,
			RegularPay: toCents(r.income.regular), ExtraPay: toCents(r.income.extra), SecondIncome: toCents(r.income.second),
			Refund: toCents(r.income.refund), Income: toCents(r.income.tk),
			RecurringSpend: toCents(r.recurring), RunningCosts: toCents(r.running), OneOffs: toCents(r.oneOffs),
			Spend:          toCents(r.recurring + r.running + r.oneOffs),
			ChequingChange: toCents(r.change), Chequing: toCents(r.chequing),
			Invested: toCents(r.invested), InvestedBalance: toCents(r.investedBal),
			Overflow: toCents(r.overflow), OverflowBalance: toCents(r.overflowBal),
			Borrowed: toCents(r.borrowed), BorrowedOverflow: toCents(r.borrowedOverflow),
			RegisteredDeposits: toCents(r.deposits), RegisteredWithdraw: toCents(r.withdrawals),
		}
		if in.Registered != nil {
			row.RegisteredRoom = toCents(r.room)
		}
		for i, amount := range r.costs {
			row.Costs = append(row.Costs, CostAmount{Key: in.Costs[i].Key, Amount: toCents(amount)})
		}
		for i, g := range r.goals {
			row.Goals = append(row.Goals, GoalMonth{
				Key: in.Goals[i].Key, Target: toCents(g.target), Contribution: toCents(g.contribution), Balance: toCents(g.balance), Progress: toCents(g.progress),
				Borrowed: toCents(g.borrowed), Advance: toCents(g.advance), AdvanceShort: toCents(g.advanceShort),
				Spent: toCents(g.spent), FromFund: toCents(g.fromFund), Shortfall: toCents(g.shortfall),
			})
		}
		planned := r.recurring
		if in.Options.RunningCostsAreSpending {
			planned += r.running
		}
		if t := in.SavingsTarget; t != nil && m >= from && (m > 0 || in.StartDay <= 1) {
			home := r.income.regularNoRetirement + r.income.second
			ceiling, committed := home-t.Monthly.dollars(), planned-r.flexible
			status := TargetMissed
			switch {
			case ceiling+t.Tolerance.dollars() >= planned:
				status = TargetMet
				out.Summary.TargetMonthsMet++
			case ceiling+t.Tolerance.dollars() >= committed:
				status = TargetNeedsCuts
			}
			row.Target = &TargetResult{TakeHome: toCents(home), MaxSpend: toCents(ceiling), Planned: toCents(planned), Committed: toCents(committed), Status: status}
		}
		if m >= from {
			out.Months = append(out.Months, row)
		}

		if m >= skip && m < skip+window {
			takeHome += r.income.regular + r.income.extra + r.income.second
			spend += planned
			own += r.income.retirement
			saved += r.income.saved
		}
		if m >= from && r.chequing < lowest {
			lowest, lowestAt = r.chequing, m
		}
		if m >= from {
			lowestRoom = math.Min(lowestRoom, r.room)
		}
	}

	out.Goals = summariseGoals(in, p)
	s := &out.Summary
	s.FreeAfterPurchases, s.TightestAfterPurchases = freeAfterPurchases(in, p, from)
	average, averageSpend := takeHome/float64(window), spend/float64(window)
	s.AverageTakeHome, s.AverageSpend, s.FreeCash = toCents(average), toCents(averageSpend), toCents(average-averageSpend)
	cost := own
	if in.Salary != nil && in.Salary.Retirement.TaxAtSource {
		cost -= saved
	}
	s.RetirementCashCost = toCents(cost)
	s.LowestChequing, s.LowestChequingMonth = toCents(lowest), in.Start.Add(lowestAt)
	if in.Registered != nil {
		s.LowestRoom = toCents(lowestRoom)
	}
	last := p.rows[len(p.rows)-1]
	s.InvestedEnd, s.OverflowEnd = toCents(last.investedBal), toCents(last.overflowBal)

	out.Years = years(in, pays, p)
	for i, o := range in.OneOffs {
		at := placed[i].Sub(in.Start)
		out.OneOffs = append(out.OneOffs, PlacedOneOff{Key: o.Key, Month: placed[i], Amount: o.Amount, InHorizon: at >= from && at < in.Months})
	}
	out.Warnings = warnings(in, out)
	return out
}

// freeAfterPurchases is nil unless every goal with a running cost is bought
// with twelve months left after the last of them.
func freeAfterPurchases(in Input, p projection, from int) (average, tightest *Cents) {
	last := -1
	for i, g := range in.Goals {
		if g.MonthlyCost <= 0 {
			continue
		}
		if p.spent[i] < 0 {
			return nil, nil
		}
		last = max(last, p.spent[i])
	}
	start := max(last+1, from)
	if last < 0 || start+12 > len(p.rows) {
		return nil, nil
	}
	var free float64
	low := math.Inf(1)
	for _, r := range p.rows[start : start+12] {
		ordinary := r.income.regular + r.income.second - r.recurring - r.running
		free += ordinary + r.income.extra
		low = math.Min(low, ordinary)
	}
	a, t := toCents(free/12), toCents(low)
	return &a, &t
}

func summariseGoals(in Input, p projection) []GoalSummary {
	var out []GoalSummary
	for i, g := range p.goals {
		// Once spent, later plan changes no longer concern the goal.
		reference := p.rows[len(p.rows)-1].goals[i]
		if m := p.spent[i]; m >= 0 {
			reference = p.rows[m].goals[i]
		}
		target := reference.target
		s := GoalSummary{Key: g.Key, Target: toCents(target), EndBalance: toCents(g.balance), AdvanceShort: toCents(g.advancedShort)}
		last := in.Months - 1
		if g.Spend == InMonth {
			last = min(last, g.spendAt)
		}
		borrowed := 0.0
		for m, r := range p.rows {
			borrowed += r.goals[i].borrowed
			// An indexed target is judged at each month's own price level.
			needed := target / reference.indexing * r.goals[i].indexing
			if s.FundedMonth.IsZero() && m <= last && r.goals[i].progress >= needed-near {
				s.FundedMonth = in.Start.Add(m)
			}
		}
		s.Borrowed = toCents(borrowed)
		if m := p.spent[i]; m >= 0 {
			s.SpentMonth = in.Start.Add(m)
			s.ProgressAtSpend = toCents(p.rows[m].goals[i].progress)
			s.Shortfall = toCents(p.rows[m].goals[i].shortfall)
		}
		out = append(out, s)
	}
	return out
}

func years(in Input, pays []pay, p projection) []YearSummary {
	var out []YearSummary
	from := 0
	if !in.ReportFrom.IsZero() {
		from = in.ReportFrom.Sub(in.Start)
	}
	for first := from; first < in.Months; first += 12 {
		y := YearSummary{Start: in.Start.Add(first)}
		var gross, second, takeHome, refunds, own, match, saved, deposits float64
		for m := first; m < min(first+12, in.Months); m++ {
			r := p.rows[m]
			gross += r.income.gross
			if s := in.SecondIncome; s != nil && !in.Start.Add(m).Before(s.From) {
				share := 1.0
				if m == 0 {
					share = in.firstShare()
				}
				second += s.annualAt(in.Start.Add(m)) / 12 * share
			}
			takeHome += r.income.regular + r.income.extra + r.income.second
			refunds += r.income.refund
			own += r.income.retirement
			match += r.income.match
			saved += r.income.saved
			deposits += r.deposits
		}
		seen := false
		for _, x := range pays {
			m := MonthOf(x.date).Sub(in.Start)
			if m < first || m >= first+12 {
				continue
			}
			if seen && x.cpp+x.cpp2+x.ei < 1 {
				y.DeductionsPaidOff = x.date
				break
			}
			seen = true
		}
		y.Gross, y.SecondGross, y.TakeHome, y.Refunds = toCents(gross), toCents(second), toCents(takeHome), toCents(refunds)
		y.Retirement, y.Match, y.TaxSaved, y.RegisteredDeposits = toCents(own), toCents(match), toCents(saved), toCents(deposits)
		out = append(out, y)
	}
	return out
}
