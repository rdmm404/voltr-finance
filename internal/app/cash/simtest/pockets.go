package simtest

import (
	"slices"
	"time"
)

// Saved reports a cost that is large and rare enough to be saved up for.
func (c Cost) Saved() bool { return (c.Every >= 3 || !c.Repeats()) && c.Cents >= 100_00 }

// HasPocket reports one that is saved up for in a pocket of chequing.
func (c Cost) HasPocket() bool { return c.Saved() && c.PaidFrom != Savings }

// part is a payment to come and what there is for it.
type part struct {
	on         time.Time // the day it is due, moved or not
	due        time.Time
	left       int64
	have, hold int64
	active     bool // it is being saved up for
}

// change is money in or out of a pocket on a day.
type change struct {
	on    time.Time
	cents int64
	fill  bool
	paid  bool // for what it is for
}

// amount is what is left after changes that never take more than there is, with a
// day's money in before its money out.
func amount(changes []change) (int64, []change) {
	slices.SortStableFunc(changes, func(a, b change) int {
		if !a.on.Equal(b.on) {
			return a.on.Compare(b.on)
		}
		in := func(c change) int {
			if c.cents > 0 {
				return 0
			}
			return 1
		}
		return in(a) - in(b)
	})
	var total int64
	for i := range changes {
		if total+changes[i].cents < 0 {
			changes[i].cents = -total
		}
		total += changes[i].cents
	}
	return total, changes
}

// inPocket is what the pocket of a cost in chequing holds.
func (s Scenario) inPocket(c Cost) (int64, []change) {
	var changes []change
	for _, e := range s.Happened() {
		switch {
		case e.Cost != c.ID || !e.At.After(s.Config.Opened):
		case e.Kind == PocketMove:
			changes = append(changes, change{on: DayOf(e.At), cents: e.Cents, fill: !e.Due.IsZero()})
		case e.Kind == CostPaid && e.Account != Partner && e.Account != Savings:
			changes = append(changes, change{on: DayOf(e.At), cents: -e.Cents, paid: true})
		}
	}
	return amount(changes)
}

// toPay are the payments of a cost still to come, soonest first.
func (s Scenario) toPay(c Cost) []*part {
	var out []*part
	today := s.Today()
	for _, due := range c.Dues(today.AddDate(2, 0, 0)) {
		left := s.owed(c, due)
		if left == 0 || c.skips(due) {
			continue
		}
		on := c.when(due)
		start := MonthStart(DayOf(s.Config.Opened))
		if last := MonthStart(on).AddDate(0, -c.Every, 0); c.Repeats() && last.After(start) {
			start = last
		}
		out = append(out, &part{on: on, due: due, left: left,
			active: c.Saved() && !on.Before(today) && months(start, on) > 0 && !MonthStart(today).Before(start)})
	}
	slices.SortStableFunc(out, func(a, b *part) int { return a.on.Compare(b.on) })
	return out
}

// monthly is a month's equal part of what is missing, or all of it when no later
// month can add to it.
func (s Scenario) monthly(p *part, have int64) int64 {
	if !p.active {
		return 0
	}
	if n := months(s.Today(), p.on); n > 1 {
		return (p.left - have) / int64(n)
	}
	return p.left - have
}

// saving is how far along a cost saved up for in chequing is, and what its pocket
// holds besides.
func (s Scenario) saving(c Cost) (parts []*part, spare int64) {
	there, changes := s.inPocket(c)
	parts = s.toPay(c)
	spare = there
	for _, p := range parts {
		p.have = min(p.left, spare)
		spare -= p.have
	}
	filled, out, put := false, false, int64(0)
	for _, x := range changes {
		if !MonthStart(x.on).Equal(MonthStart(s.Today())) || x.paid || x.cents == 0 {
			continue
		}
		switch {
		case x.fill:
			filled = true
			put += x.cents
		case filled && x.cents > 0:
			put += x.cents
		case filled:
			out = true
		}
	}
	// Before this month's first pay its whole share is held. After it, what the pay
	// was short of, unless money was taken out again. The last month always needs
	// everything.
	before, rest := max(0, there-put), -put
	goal := map[*part]int64{}
	for _, p := range parts {
		had := min(p.left, before)
		before -= had
		goal[p] = had + s.monthly(p, had)
		rest += s.monthly(p, had)
	}
	for _, p := range parts {
		switch {
		case !filled:
			p.hold = s.monthly(p, p.have)
		case !out:
			p.hold = max(0, min(goal[p]-p.have, rest))
			rest -= p.hold
		}
		if p.active && months(s.Today(), p.on) <= 1 {
			p.hold = p.left - p.have
		}
	}
	return parts, spare
}

// short is what chequing holds for the costs savings pays: what is missing of each
// and of the account itself.
func (s Scenario) short() (total int64) {
	there := s.Balance(Savings, s.Now)
	pocket := max(0, there)
	moved := false
	month := MonthStart(s.Today())
	if s.Config.Pocket {
		changes := []change{{on: DayOf(s.Config.Opened), cents: max(0, s.Config.Opening[Savings])}}
		for _, e := range s.Happened() {
			switch {
			case !e.At.After(s.Config.Opened):
			case e.Kind == Transfer && e.To == Savings:
				changes = append(changes, change{on: DayOf(e.At), cents: e.Cents})
			case e.Kind == CostPaid && e.Account == Savings:
				changes = append(changes, change{on: DayOf(e.At), cents: -e.Cents})
			}
		}
		pocket, changes = amount(changes)
		moved = slices.ContainsFunc(changes, func(c change) bool { return c.cents > 0 && MonthStart(c.on).Equal(month) })
	} else {
		moved = slices.ContainsFunc(s.Happened(), func(e Event) bool {
			return e.Kind == Transfer && e.To == Savings && e.At.After(s.Config.Opened) && MonthStart(DayOf(e.At)).Equal(month)
		})
	}
	var parts []*part
	for _, c := range s.Config.Costs {
		if c.PaidFrom != Savings {
			continue
		}
		for _, p := range s.toPay(c) {
			if p.active || !p.on.After(s.Horizon()) || s.Config.Pocket {
				parts = append(parts, p)
			}
		}
	}
	slices.SortStableFunc(parts, func(a, b *part) int { return a.on.Compare(b.on) })
	rest, relied := pocket, false
	for _, p := range parts {
		p.have = min(p.left, rest)
		rest -= p.have
		switch soon := !p.on.After(s.Horizon()); {
		case soon:
			p.hold = p.left - p.have
		case p.active && (!moved || months(s.Today(), p.on) <= 1):
			p.hold = s.monthly(p, p.have)
		}
		total += p.hold
		relied = relied || p.active || !p.on.After(s.Horizon())
	}
	if (s.Config.Pocket && relied) || total > 0 {
		total += pocket - there // overdrawn, or less than the pocket should hold
	}
	return total
}

// fills are what a pay that lands now puts in the pockets, soonest due first.
func (s Scenario) fills() map[int]int64 {
	outside := s.Balance(Chequing, s.Now)
	type want struct {
		cost int
		*part
	}
	var wants []want
	for _, c := range s.Config.Costs {
		if !c.HasPocket() {
			continue
		}
		there, _ := s.inPocket(c)
		outside -= there
		parts, _ := s.saving(c)
		for _, p := range parts {
			wants = append(wants, want{c.ID, p})
		}
	}
	slices.SortStableFunc(wants, func(a, b want) int { return a.on.Compare(b.on) })
	out := map[int]int64{}
	for _, w := range wants {
		if cents := min(w.hold, outside); cents > 0 {
			out[w.cost] += cents
			outside -= cents
		}
	}
	return out
}

// pockets adds what each pay puts in the pockets, and now and then a person who
// takes some out again or puts more in.
func (g *gen) pockets() {
	var pays []Event
	for _, e := range g.s.Happened() {
		if e.Kind == PayLands && e.At.After(g.s.Config.Opened) {
			pays = append(pays, e)
		}
	}
	for _, pay := range pays {
		then := *g.s
		then.Now = pay.At
		fills := then.fills()
		for _, c := range g.s.Config.Costs {
			if fills[c.ID] > 0 {
				g.add(Event{Kind: PocketMove, At: pay.At, Cost: c.ID, Due: pay.Due, Cents: fills[c.ID], Rec: pay.Rec})
			}
			t := pay.At.Add(time.Duration(1+g.IntN(100)) * time.Hour)
			if !c.HasPocket() || t.After(g.s.Now) || !g.chance(.2) {
				continue
			}
			then.Events, then.Now = g.s.Events, t
			e := Event{Kind: PocketMove, At: t, Cost: c.ID, Cents: g.money(10, 200), Rec: g.written(t)}
			if there, _ := then.inPocket(c); there > 100 && g.chance(.6) {
				e.Cents = -1 - g.Int64N(there)
			}
			g.add(e)
		}
	}
}
