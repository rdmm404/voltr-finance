package forecast

import (
	"math"
	"slices"
)

// near is the slack, in dollars, within which a goal counts as full.
const near = 0.5

type incomeMonth struct {
	count                               int
	regular, extra, second, refund      float64
	regularNoRetirement                 float64
	retirement, match, saved, gross, tk float64
}

// secondGross is the second income's gross within one calendar year, up to the
// end of the horizon.
func secondGross(in Input, year int) float64 {
	s := in.SecondIncome
	if s == nil {
		return 0
	}
	from := s.From
	if from.IsZero() {
		from = in.Start
	}
	months := 0
	for m := (Month{Year: year, Month: 1}); m.Year == year; m = m.Add(1) {
		if !m.Before(from) && m.Before(in.Start.Add(in.Months)) && s.pays(m) {
			months++
		}
	}
	gross := 0.0
	for m := (Month{Year: year, Month: 1}); m.Year == year && months > 0; m = m.Add(1) {
		if !m.Before(from) && m.Before(in.Start.Add(in.Months)) && s.pays(m) {
			gross += s.annualAt(m) / 12
		}
	}
	return gross
}

// taxSavedSoFar is the tax the year-to-date contributions saved.
func taxSavedSoFar(in Input) float64 {
	y := in.YearToDate
	if y.TaxSaved != 0 || y.RetirementContributions == 0 {
		return y.TaxSaved.dollars()
	}
	table := tableFor(in, in.Start.Year)
	annual := salaryAt(*in.Salary, in.Start)
	return table.incomeTax(annual, 0, in.Options) - table.incomeTax(annual, y.RetirementContributions.dollars(), in.Options)
}

func incomes(in Input, pays []pay) []incomeMonth {
	months := make([]incomeMonth, in.Months)
	savedByYear := map[int]float64{}
	if in.Salary != nil && in.YearToDate != nil {
		savedByYear[in.Start.Year] = taxSavedSoFar(in)
		savedByYear[in.Start.Year-1] = in.YearToDate.LastYearTaxSaved.dollars()
	}
	for _, p := range pays {
		m := &months[MonthOf(p.date).Sub(in.Start)]
		m.count++
		if p.regular {
			m.regular += p.net
			m.regularNoRetirement += p.netNoRetirement
		} else {
			m.extra += p.net
		}
		m.gross += p.gross
		m.retirement += p.retirement
		m.match += p.match
		m.saved += p.saved
		savedByYear[p.date.Year()] += p.saved
	}
	for _, p := range in.OtherPay {
		if i := MonthOf(p.Date).Sub(in.Start); i >= 0 && i < in.Months && !p.Date.Before(in.startDate()) {
			m := &months[i]
			m.count++
			m.regular += p.Amount.dollars()
			m.regularNoRetirement += p.Amount.dollars()
		}
	}
	if c := in.CurrentMonth; c != nil {
		months[0].regular, months[0].extra = c.Pay.dollars(), 0
		months[0].regularNoRetirement = c.Pay.dollars()
	}
	for i := range months {
		m, month := &months[i], in.Start.Add(i)
		if s := in.SecondIncome; s != nil && !month.Before(s.From) && s.pays(month) {
			if s.NetMonthly != 0 {
				m.second = s.NetMonthly.dollars()
			} else if gross := s.annualAt(month); gross > 0 {
				m.second = tableFor(in, month.Year).netAnnual(gross, in.Options) / 12
			}
			if i == 0 {
				m.second *= in.firstShare()
			}
		}
		for _, r := range in.Refunds {
			if r.Month != month.Month || (i == 0 && r.DueDay > 0 && r.DueDay < in.StartDay) {
				continue
			}
			amount := r.Amount.dollars()
			if r.PhaseOut > 0 {
				amount *= math.Max(0, 1-secondGross(in, month.Year-1)/r.PhaseOut.dollars())
			}
			m.refund += amount
		}
		if s := in.Salary; s != nil && !s.Retirement.TaxAtSource && s.Retirement.RefundMonth == month.Month {
			m.refund += savedByYear[month.Year-1]
		}
		m.tk = m.regular + m.extra + m.second + m.refund
	}
	return months
}

func riseFactor(rise *Rise, month Month) float64 {
	if rise == nil || len(rise.Percent) == 0 {
		return 1
	}
	factor := 1.0
	for at := rise.First; !month.Before(at); at = at.Add(12) {
		factor *= 1 + percentFor(rise.Percent, at.Year)/100
	}
	return factor
}

// inflation compounds Input.Inflation each January after the start year.
func inflation(in Input) *Rise {
	return &Rise{First: Month{Year: in.Start.Year + 1, Month: 1}, Percent: in.Inflation}
}

// costAt is a recurring cost in the i-th month.
func costAt(in Input, cost RecurringCost, i int) float64 {
	month := in.Start.Add(i)
	if (!cost.From.IsZero() && month.Before(cost.From)) || (!cost.Until.IsZero() && cost.Until.Before(month)) {
		return 0
	}
	var due Cents
	for _, d := range cost.Due {
		if d.Month == month {
			due += d.Amount
		}
	}
	rise := riseFactor(cost.Rise, month)
	amount, bills := cost.Monthly.dollars()*rise, due.dollars()*rise
	switch {
	case i > 0:
		return amount + bills
	case cost.DueDay == 0:
		return amount*in.firstShare() + bills
	case cost.DueDay < in.StartDay:
		return bills
	}
	return amount + bills
}

// shortfallFromChequing reports whether what the goal lacks is paid.
func shortfallFromChequing(in Input, g Goal) bool {
	return g.ShortfallFromChequing || (in.Options.PayGoalShortfalls && g.Spend == InMonth)
}

// goalState is a goal's running position in dollars.
type goalState struct {
	Goal
	target                  float64 // in force this month
	stated                  float64 // the target before any indexing
	balance                 float64
	advanced, advancedShort float64 // advance paid from the fund and from chequing
	owed                    float64
	done                    bool
	advanceAt               int
	spendAt                 int // month index for InMonth
}

func (g *goalState) progress() float64 { return g.balance + g.advanced + g.advancedShort }

type goalMonth struct {
	target                                                           float64
	contribution, balance, progress, borrowed, advance, advanceShort float64
	spent, fromFund, shortfall                                       float64
	indexing                                                         float64 // target over stated target
}

type row struct {
	income                                incomeMonth
	costs                                 []float64
	recurring, flexible, running, oneOffs float64
	change, chequing                      float64
	goals                                 []goalMonth
	invested, investedBal                 float64
	overflow, overflowBal                 float64
	borrowed, borrowedOverflow            float64
	deposits, withdrawals, room           float64
}

type projection struct {
	rows  []row
	goals []*goalState
	spent []int // month index each goal was spent, or -1
}

// sortedPlanChanges returns the changes oldest first.
func sortedPlanChanges(changes []PlanChange) []PlanChange {
	sorted := slices.Clone(changes)
	slices.SortStableFunc(sorted, func(a, b PlanChange) int { return a.From.Sub(b.From) })
	return sorted
}

// simulate runs the month loop. oneOffs holds each month's total.
func simulate(in Input, months []incomeMonth, oneOffs []float64) projection {
	p := projection{spent: make([]int, len(in.Goals))}
	byKey := map[string]int{}
	for i, goal := range in.Goals {
		goal.ShortfallFromChequing = shortfallFromChequing(in, goal)
		if goal.MonthlyCostRise == nil && in.Options.InflateRunningCosts {
			goal.MonthlyCostRise = inflation(in)
		}
		g := &goalState{Goal: goal, stated: goal.Target.dollars(), balance: goal.Saved.dollars(), advanceAt: -1, spendAt: -1}
		if goal.Spend == InMonth {
			g.spendAt = goal.Month.Sub(in.Start)
		}
		if goal.Advance != nil && goal.Advance.Amount > 0 {
			g.advanceAt = goal.Advance.Month.Sub(in.Start)
			if goal.Spend == InMonth {
				g.advanceAt = min(g.advanceAt, g.spendAt)
			}
		}
		p.goals = append(p.goals, g)
		p.spent[i] = -1
		byKey[goal.Key] = i
	}
	order := make([]int, len(in.Goals))
	for i := range order {
		order[i] = i
	}
	changes := sortedPlanChanges(in.PlanChanges)

	floor := in.ChequingFloor.dollars()
	chequing := in.OpeningChequing.dollars()
	share := in.Rules.OffTheTopPercent / 100
	var invested, overflow, overflowOwed, room, restore, yearly float64
	if in.Registered != nil {
		room, yearly = in.Registered.Room.dollars(), in.Registered.YearlyLimit.dollars()
		restore = in.Registered.WithdrawnThisYear.dollars()
	}

	for m := range in.Months {
		month := in.Start.Add(m)
		// Changes dated before the start apply from the first month.
		for len(changes) > 0 && !month.Before(changes[0].From) {
			change := changes[0]
			changes = changes[1:]
			for i, key := range change.Order {
				order[i] = byKey[key]
			}
			for key, target := range change.Targets {
				p.goals[byKey[key]].stated = target.dollars()
			}
		}
		for _, g := range p.goals {
			g.target = g.stated
			if in.Options.InflateKeepTargets && g.Spend == Keep {
				g.target *= riseFactor(inflation(in), month)
			}
		}
		if m > 0 && month.Month == 1 {
			if in.Registered != nil && in.Registered.Limits != nil {
				yearly = in.Registered.limit(month.Year)
			}
			room += yearly + restore
			restore = 0
		}
		r := row{income: months[m], goals: make([]goalMonth, len(p.goals)), oneOffs: oneOffs[m]}
		for _, cost := range in.Costs {
			amount := costAt(in, cost, m)
			// What is known of the first month holds no flexible spending, so that
			// stays as planned for the days left.
			if m == 0 && in.CurrentMonth != nil && !cost.Flexible {
				amount = 0
			}
			r.costs = append(r.costs, amount)
			r.recurring += amount
			if cost.Flexible {
				r.flexible += amount
			}
		}
		if m == 0 && in.CurrentMonth != nil {
			r.recurring = in.CurrentMonth.Spend.dollars() + r.flexible
		}
		for _, g := range p.goals {
			if g.done {
				r.running += g.MonthlyCost.dollars() * riseFactor(g.MonthlyCostRise, month)
			}
		}

		before := chequing
		chequing += r.income.tk - (r.recurring + r.running + r.oneOffs)

		// Sweep what is above the floor and not needed by later one-offs.
		held := 0.0
		for k := m + 1; k < in.Months; k++ {
			held += oneOffs[k]
		}
		sweep := math.Max(0, chequing-floor-held)
		chequing -= sweep

		// Repay borrowing first.
		repaid := make([]float64, len(p.goals))
		repaidOverflow := 0.0
		for _, g := range p.goals {
			if g.done {
				g.owed = 0
			}
		}
		for _, key := range in.Rules.BorrowFrom {
			if key == Overflow {
				repaidOverflow = math.Min(sweep, overflowOwed)
				sweep -= repaidOverflow
				overflowOwed -= repaidOverflow
				overflow += repaidOverflow
				continue
			}
			i := byKey[key]
			g := p.goals[i]
			repaid[i] = math.Min(sweep, g.owed)
			sweep -= repaid[i]
			g.owed -= repaid[i]
			g.balance += repaid[i]
		}
		r.change = chequing - before

		toInvest := sweep * share
		rest := sweep - toInvest
		for _, i := range order {
			g := p.goals[i]
			if g.done || g.Paused {
				continue
			}
			amount := math.Min(rest, math.Max(0, g.target-g.progress()))
			g.balance += amount
			r.goals[i].contribution += amount
			rest -= amount
		}

		// The remainder is invested, as far as the registered room allows.
		toInvest += rest
		if in.Registered != nil {
			used := 0.0
			for i, g := range p.goals {
				if g.Registered {
					used += r.goals[i].contribution
				}
			}
			if available := math.Max(0, room-used); toInvest > available {
				r.overflow = toInvest - available
				toInvest = available
			}
		}
		invested += toInvest
		overflow += r.overflow
		r.invested = toInvest
		r.overflow += repaidOverflow
		for i := range p.goals {
			r.goals[i].contribution += repaid[i]
		}

		spend := func(i int) {
			g := p.goals[i]
			gm := &r.goals[i]
			gm.progress = g.progress()
			gm.fromFund = g.balance
			gm.shortfall = math.Max(0, g.target-g.progress())
			gm.spent = gm.fromFund + gm.shortfall
			g.balance = 0
			g.done = true
			p.spent[i] = m
		}
		due := func(g *goalState) bool {
			if g.done {
				return false
			}
			switch g.Spend {
			case WhenFunded:
				return g.progress() >= g.target-near
			case InMonth:
				return m == g.spendAt
			}
			return false
		}

		for i, g := range p.goals {
			if g.done || m != g.advanceAt {
				continue
			}
			paid := math.Min(g.Advance.Amount.dollars(), g.target)
			fromFund := math.Min(g.balance, paid)
			g.balance -= fromFund
			g.advanced += fromFund
			g.advancedShort = paid - fromFund
			chequing -= paid - fromFund
			r.goals[i].advance, r.goals[i].advanceShort = paid, paid-fromFund
		}

		for _, i := range order {
			if g := p.goals[i]; g.ShortfallFromChequing && due(g) {
				spend(i)
				chequing -= r.goals[i].shortfall
			}
		}
		if len(in.Rules.BorrowFrom) > 0 && chequing < floor-near {
			need := floor - chequing
			for _, key := range in.Rules.BorrowFrom {
				if key == Overflow {
					take := math.Min(overflow, need)
					overflow -= take
					need -= take
					overflowOwed += take
					r.borrowedOverflow = take
					r.borrowed += take
					continue
				}
				i := byKey[key]
				g := p.goals[i]
				if g.done {
					continue
				}
				take := math.Min(g.balance, need)
				g.balance -= take
				need -= take
				g.owed += take
				r.goals[i].borrowed = take
				r.borrowed += take
			}
			chequing += r.borrowed
		}

		for i, g := range p.goals {
			r.goals[i].target = g.target
			r.goals[i].indexing = 1
			if g.stated > 0 {
				r.goals[i].indexing = g.target / g.stated
			}
			if gm := &r.goals[i]; gm.spent == 0 {
				gm.progress = g.progress()
			}
			if !g.ShortfallFromChequing && due(g) {
				spend(i)
			}
		}

		for i, g := range p.goals {
			gm := &r.goals[i]
			gm.balance = g.balance
			if g.Registered {
				r.deposits += gm.contribution
				r.withdrawals += gm.fromFund + gm.advance - gm.advanceShort + gm.borrowed
			}
		}
		r.deposits += r.invested
		room -= r.deposits
		restore += r.withdrawals
		r.room = room
		r.chequing, r.investedBal, r.overflowBal = chequing, invested, overflow
		p.rows = append(p.rows, r)
	}
	return p
}

// limit is the latest entry at or before year, else YearlyLimit.
func (r RegisteredAccount) limit(year int) float64 {
	best, amount := 0, r.YearlyLimit
	for y, a := range r.Limits {
		if y <= year && y > best {
			best, amount = y, a
		}
	}
	return amount.dollars()
}

func borrowKeysValid(rules SavingRules, goals []Goal) bool {
	for _, key := range rules.BorrowFrom {
		if key != Overflow && !slices.ContainsFunc(goals, func(g Goal) bool { return g.Key == key }) {
			return false
		}
	}
	return true
}
