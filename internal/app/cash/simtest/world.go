package simtest

import (
	"slices"
	"time"
)

// Figures are the answer and its parts.
type Figures struct {
	Chequing, Cards, PayComing, Unspent int64
	Costs, Saved                        int64
	Unbudgeted, Month, Lowest, Free     int64
	LowestOn, From                      time.Time
}

// Balance is the true balance of an account at a moment; on a card, what is owed.
func (s Scenario) Balance(account string, t time.Time) int64 {
	total, sign := s.Config.Opening[account], int64(1)
	if account == CardA || account == CardB {
		sign = -1
	}
	for _, e := range s.Events {
		if e.At.After(t) || !e.At.After(s.Config.Opened) || e.Kind == BankCheck {
			continue
		}
		if e.Kind == PayLands {
			if account == Chequing {
				total += e.Cents
			}
			continue
		}
		if e.Account == account {
			total -= sign * e.Cents
		}
		if e.To == account {
			total += sign * e.Cents
		}
	}
	return total
}

func (s Scenario) event(kind Kind, cost int, due time.Time) (Event, bool) {
	for _, e := range s.Events {
		if e.Kind == kind && e.Cost == cost && e.Due.Equal(due) && !e.At.After(s.Now) {
			return e, true
		}
	}
	return Event{}, false
}

// owed is what is left to pay of a cost due on a day. One payment settles an
// amount that was only about right.
func (s Scenario) owed(c Cost, due time.Time) int64 {
	left := c.Cents
	for _, e := range s.Events {
		if e.Kind == CostPaid && e.Cost == c.ID && e.Due.Equal(due) && !e.At.After(s.Now) {
			if !c.Exact {
				return 0
			}
			left -= e.Cents
		}
	}
	return max(0, left)
}

func (s Scenario) waiting(payOn time.Time) bool { return slices.ContainsFunc(s.Waiting, payOn.Equal) }

type move struct {
	on    time.Time
	card  string // empty is chequing
	cents int64
}

// BillsIn is what the bills of a line come to in a month.
func (s Scenario) BillsIn(line Line, month time.Time) int64 {
	var total int64
	for _, c := range s.Config.Costs {
		if !c.Repeats() || c.Category != line.Category {
			continue
		}
		for _, due := range c.Dues(MonthEnd(month)) {
			if c.BudgetMonth(due).Equal(month) && !c.skips(due) {
				total += c.Cents
			}
		}
	}
	return total
}

// Truth is the answer someone who saw everything would give.
func (s Scenario) Truth() Figures {
	today, horizon := s.Today(), s.Horizon()
	end, month, tomorrow := MonthEnd(today), MonthStart(today), today.AddDate(0, 0, 1)
	far := today.AddDate(0, 0, 41)
	f := Figures{Chequing: s.Balance(Chequing, s.Now)}
	for _, card := range s.Cards() {
		f.Cards += s.Balance(card, s.Now)
	}
	var moves []move

	for _, payOn := range s.PayDates(DayOf(s.Config.Opened), far) {
		pay, landed := s.event(PayLands, 0, payOn)
		cents, on := s.Config.PayCents, payOn
		if landed {
			cents, on = pay.Cents, today
		}
		thisMonth := landed || !payOn.After(end)
		if s.waiting(payOn) {
			on = tomorrow
			thisMonth = !tomorrow.After(end) // on the last day it is next month's money
		}
		if !landed {
			moves = append(moves, move{on: on, cents: cents})
			if thisMonth {
				f.PayComing += cents
			}
		}
	}

	line := func(category int) int {
		return slices.IndexFunc(s.Config.Lines, func(l Line) bool { return l.Category == category })
	}
	type held struct {
		due   time.Time
		cents int64
	}
	var holds []held
	owing := map[int]int64{} // still to be paid out of each line this month
	type inLine struct {
		on          time.Time
		owed, saved int64
	}
	later := map[int][]inLine{} // the part of that moved past the horizon
	// What is put by for a cost by now, of all of it.
	share := func(c Cost, next time.Time) int64 {
		// A share a month from when the last was due, or from the start.
		start := MonthStart(DayOf(s.Config.Opened))
		if last := MonthStart(next).AddDate(0, -c.Every, 0); c.Repeats() && last.After(start) {
			start = last
		}
		n, k := months(start, next), months(start, today)+1
		if n <= 0 || k <= 0 {
			return 0
		}
		return c.Cents * int64(min(n, k)) / int64(n)
	}
	var claims []held // on savings
	for _, c := range s.Config.Costs {
		saves := (c.Every >= 3 || !c.Repeats()) && c.Cents >= 100_00
		if c.PaidFrom == Savings {
			for _, due := range c.Dues(today.AddDate(2, 0, 0)) {
				owed, on := s.owed(c, due), c.when(due)
				switch {
				case owed == 0 || c.skips(due):
				case !on.After(horizon):
					claims = append(claims, held{on, owed})
				case saves:
					claims = append(claims, held{on, share(c, on)})
				}
			}
			continue
		}
		for _, due := range c.Dues(today.AddDate(2, 0, 0)) {
			owed := s.owed(c, due)
			if owed == 0 || c.skips(due) {
				continue
			}
			on := c.when(due)
			var cents int64
			if saves && !on.Before(today) {
				cents = share(c, on)
				holds = append(holds, held{on, cents})
				if on.After(horizon) {
					f.Saved += cents
				}
			}
			if i := line(c.Category); i >= 0 && c.BudgetMonth(due).Equal(month) {
				owing[i] += owed
				if on.After(horizon) {
					later[i] = append(later[i], inLine{on, owed, cents})
				}
			} else if !on.After(horizon) {
				f.Costs += owed
			}
			if on.Before(today) {
				on = today
			}
			from := move{on: on, cents: -owed}
			if c.PaidFrom != Chequing {
				from.card, from.cents = c.PaidFrom, owed
			}
			moves = append(moves, from)
		}
	}
	// Savings pays its earliest cost first; what it is short of has to come from
	// chequing, whatever the day.
	slices.SortStableFunc(claims, func(a, b held) int { return a.due.Compare(b.due) })
	there := s.Balance(Savings, s.Now)
	for _, claim := range claims {
		if claim.cents == 0 {
			continue
		}
		if there < 0 { // what moves there fills that hole first
			claim.cents -= there
			there = 0
		}
		short := claim.cents - min(there, claim.cents)
		there -= claim.cents - short
		holds = append(holds, held{far.AddDate(1, 0, 0), short})
		f.Saved += short
	}

	var toSpend int64
	for i, l := range s.Config.Lines {
		left := l.Hand + s.BillsIn(l, month)
		for _, c := range s.Config.Costs {
			if !c.Repeats() || c.Category != l.Category || c.PaidFrom != Savings {
				continue
			}
			for _, due := range c.Dues(end) {
				if c.BudgetMonth(due).Equal(month) && !c.skips(due) {
					left -= c.Cents // savings pays it, not this month's money
				}
			}
		}
		for _, e := range s.Happened() {
			counts := MonthStart(DayOf(e.At))
			if e.Kind == CostPaid {
				counts = s.Cost(e.Cost).BudgetMonth(e.Due) // whatever day it was paid
			}
			if (e.Kind == Spend || e.Kind == CostPaid) && e.Account != Savings && e.Category == l.Category && counts.Equal(month) {
				left -= e.Cents
			}
		}
		left = max(0, left)
		f.Unspent += left
		f.Costs += max(0, owing[i]-left)
		// What the line holds is not held again as savings. Earlier dates come first.
		slices.SortStableFunc(later[i], func(a, b inLine) int { return a.on.Compare(b.on) })
		room := left - owing[i]
		for _, l := range later[i] {
			room += l.owed
		}
		for _, l := range later[i] {
			room = max(0, room)
			f.Saved -= min(l.saved, l.owed, room)
			f.Costs -= max(0, l.owed-room) // it is not due yet
			room -= l.owed
		}
		toSpend += left - min(left, owing[i])
	}

	f.Unbudgeted = f.Chequing + f.PayComing - f.Cards - f.Unspent
	f.Month = f.Unbudgeted - f.Costs - f.Saved - s.Config.Cushion

	// Forward from today: budgets go evenly on the card paid next.
	spend := map[time.Time]int64{}
	for m := month; !m.After(far); m = m.AddDate(0, 1, 0) {
		first, total := today, toSpend
		if m.After(month) {
			first, total = m, 0
			for _, l := range s.Config.Lines {
				planned := l.Hand
				for _, c := range s.Config.Costs {
					if !c.Repeats() && c.Category == l.Category && c.BudgetMonth(c.FirstDue).Equal(m) && !c.skips(c.FirstDue) {
						planned -= c.Cents
					}
				}
				total += max(0, planned)
			}
		}
		days := int64(MonthEnd(m).Sub(first).Hours()/24) + 1
		for n := range days {
			spend[first.AddDate(0, 0, int(n))] = total*(n+1)/days - total*n/days
		}
	}
	chequing, owed := f.Chequing, map[string]int64{}
	pay := func(card string) {
		if owed[card] > 0 {
			chequing -= owed[card]
			owed[card] = 0
		}
	}
	for _, card := range s.Cards() {
		owed[card] = s.Balance(card, s.Now)
		next := s.nextPayment(card, today)
		if s.missed(card) {
			next = today
			pay(card)
		}
		if f.From.IsZero() || next.Before(f.From) {
			f.From = next
		}
	}
	if f.From.IsZero() {
		f.From = today
	}
	for day := today; !day.After(far); day = day.AddDate(0, 0, 1) {
		for _, m := range moves {
			switch {
			case !m.on.Equal(day):
			case m.card == "":
				chequing += m.cents
			default:
				owed[m.card] += m.cents
			}
		}
		soonest := ""
		for _, card := range s.Cards() {
			if soonest == "" || s.nextPayment(card, day).Before(s.nextPayment(soonest, day)) {
				soonest = card
			}
		}
		if soonest == "" {
			chequing -= spend[day]
		} else {
			owed[soonest] += spend[day]
		}
		for _, card := range s.Cards() {
			if s.nextPayment(card, day).Equal(day) {
				pay(card)
			}
		}
		spare := chequing - s.Config.Cushion
		for _, h := range holds {
			if h.due.After(day) {
				spare -= h.cents
			}
		}
		if !day.Before(f.From) && (f.LowestOn.IsZero() || spare < f.Lowest) {
			f.Lowest, f.LowestOn = spare, day
		}
	}
	f.Free = min(f.Month, f.Lowest)
	return f
}

func (s Scenario) nextPayment(card string, from time.Time) time.Time {
	if d := dayIn(from, s.Config.PaymentDays[card]); !d.Before(from) {
		return d
	}
	return dayIn(MonthStart(from).AddDate(0, 1, 0), s.Config.PaymentDays[card])
}

// missed reports a payment day gone by with money owed then and now, and nothing
// paid to the card since the one before.
func (s Scenario) missed(card string) bool {
	last := s.nextPayment(card, MonthStart(s.Today()))
	if !last.Before(s.Today()) {
		last = s.nextPayment(card, MonthStart(s.Today()).AddDate(0, -1, 0))
	}
	previous := s.nextPayment(card, MonthStart(last).AddDate(0, -1, 0))
	if last.Before(DayOf(s.Config.Opened)) || s.Balance(card, s.Now) <= 0 || s.Balance(card, At(last, 0).Add(24*time.Hour-8*time.Minute)) <= 0 {
		return false
	}
	return !slices.ContainsFunc(s.Happened(), func(e Event) bool {
		return e.Kind == Transfer && e.To == card && DayOf(e.At).After(previous) && e.At.After(s.Config.Opened)
	})
}

// LastCheck is when an account was last compared with the bank.
func (s Scenario) LastCheck() time.Time {
	last := s.Config.Opened
	for _, e := range s.Happened() {
		if e.Kind == BankCheck {
			last = e.At
		}
	}
	return last
}

// perfect reports a record with nothing wrong or missing.
func (s Scenario) perfect(e Event) bool {
	r := e.Rec
	return e.Kind == BankCheck || (s.Known(e) && r.Cents == 0 && r.Account == "" && !r.NoAccount && !r.Unnamed && !r.Unmarked)
}

// Broken lists what happened and was not written down rightly.
func (s Scenario) Broken() []Event {
	var out []Event
	for _, e := range s.Happened() {
		if !s.perfect(e) && e.At.After(s.Config.Opened) {
			out = append(out, e)
		}
	}
	return out
}

// Unknowable is what no one could see in the books: money that moved after the
// last bank check, or on its day, and was not written down rightly.
func (s Scenario) Unknowable() int64 {
	var total int64
	day := DayOf(s.LastCheck())
	for _, e := range s.Broken() {
		if !DayOf(e.At).Before(day) || e.Account == Partner {
			total += max(e.Cents, -e.Cents) + max(e.Rec.Cents, -e.Rec.Cents)
			if e.Kind == PayLands {
				total += max(0, s.Config.PayCents-e.Cents)
			}
		} else if off := e.Rec.Cents - e.Cents; e.Rec.Cents != 0 && len(s.Faults) > 1 {
			total += max(off, -off) // two mistakes can hide each other
		}
	}
	return total
}

// OnCheckDay is what is dated only by the day of the last bank check. It may be
// on either side of it, so it can hide as much of a difference.
func (s Scenario) OnCheckDay() int64 {
	var total int64
	last := s.LastCheck()
	for _, e := range s.Happened() {
		at, dayOnly := s.Dated(e)
		// Rent logged under the 1st may have left up to five days before it was due.
		early := e.Kind == CostPaid && s.Cost(e.Cost).Offset > 0 && !DayOf(last).Before(e.Due.AddDate(0, 0, -5)) && !DayOf(last).After(DayOf(at))
		if early {
			total += max(e.Cents, -e.Cents)
			continue
		}
		if s.Known(e) && e.Kind != BankCheck && (dayOnly || e.Rec.DayOnly) && (DayOf(at).Equal(DayOf(last)) || DayOf(e.At).Equal(DayOf(last))) {
			total += max(e.Cents, -e.Cents, e.Rec.Cents, -e.Rec.Cents)
		}
	}
	return total
}
