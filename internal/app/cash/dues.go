package cash

import (
	"slices"
	"strings"
)

// due is one date a planned cost falls on, with the transactions that pay it.
type due struct {
	cost        PlannedCost
	o           Occurrence
	item        CostItem
	budgetMonth Date     // empty when no budget plans for it
	payer       *Account // nil when what was named is closed
	payments    []*Transaction
	reopened    bool // closed by a person with a transaction that is gone since
}

// left is what is still to be paid of it.
func (d *due) left() int64 { return max(d.item.AmountCents-d.item.PaidCents, 0) }

// settled reports that nothing more is to be paid: a person closed it, or its
// transactions add up. One payment settles an amount that is only about right,
// unless a person said that more is coming. Only transactions pay anything.
func (d *due) settled() bool {
	switch {
	case d.item.PaidCents <= 0:
		return false
	case d.o.Status == Paid && !d.reopened:
		return true
	case d.o.Status == Open:
		return d.left() == 0 && !d.cost.Varies
	}
	return d.left() == 0 || d.cost.Varies
}

// pending is a due date that is not paid or skipped, however far ahead.
type pending struct {
	on      Date // the day it is due, moved or not
	dueOn   Date
	cents   int64
	paid    int64
	covered int64 // held in a line of this month's budget
}

func (p pending) left() int64 { return max(0, p.cents-p.paid) }

// pending lists what is still to be paid of a cost up to a day.
func (c *calculation) pending(cost PlannedCost, to Date) []pending {
	var out []pending
	for _, o := range occurrences(cost, to) {
		p := pending{on: o.DueOn, dueOn: o.DueOn, cents: amountOf(cost, o)}
		if o.MovedTo != "" {
			p.on = o.MovedTo
		}
		if d := c.dueOn(cost, o.DueOn); d != nil {
			if d.item.Status != Expected {
				continue
			}
			p.paid, p.covered = d.item.PaidCents, d.item.CoveredByBudgetCents
		} else if o.Status == Skipped {
			continue
		}
		out = append(out, p)
	}
	return out
}

func (c *calculation) dueOn(cost PlannedCost, on Date) *due {
	for _, d := range c.dues {
		if d.cost.ID == cost.ID && d.o.DueOn == on {
			return d
		}
	}
	return nil
}

func (c *calculation) listDues() []*due {
	var dues []*due
	for _, cost := range c.in.Costs {
		for _, o := range occurrences(cost, c.until) {
			d := &due{cost: cost, o: o, item: CostItem{
				PlannedCostID: cost.ID, Name: cost.Name, Kind: cost.Kind, DueOn: o.DueOn, Date: o.DueOn, AmountCents: amountOf(cost, o),
				Status: Expected, PaidFromAccountID: cost.PaidFromAccountID, Varies: cost.Varies, MoreComing: o.Status == Open,
			}}
			if o.Status == Skipped {
				d.item.Status = Skipped
			}
			if o.MovedTo != "" {
				d.item.Date = o.MovedTo
			}
			if cost.CategoryID != nil {
				d.budgetMonth = o.DueOn.AddMonths(cost.BudgetMonthOffset)
			}
			account := c.account(cost.PaidFromAccountID)
			if cost.PaidFromAccountID == nil {
				account = c.chequing()
			}
			if account != nil {
				d.payer = &account.Account
			}
			d.item.FromSavings = c.away(cost)
			dues = append(dues, d)
		}
	}
	slices.SortStableFunc(dues, func(a, b *due) int { return compareDates(a.item.Date, b.item.Date) })
	return dues
}

// match finds the transactions behind the costs: those a person linked, then for
// bills and subscriptions those of the same name.
func (c *calculation) match() {
	c.dues = c.listDues()
	for _, cost := range c.in.Costs {
		for _, o := range cost.Occurrences {
			if o.Status == Skipped {
				continue
			}
			for _, id := range o.Payments {
				if cost.Repeats() {
					c.recurringPays[id] = true
				} else if cost.CategoryID != nil {
					c.months[id] = o.DueOn.AddMonths(cost.BudgetMonthOffset)
				}
			}
		}
	}
	for _, id := range c.in.PaidElsewhere {
		c.elsewhere[id] = true
	}
	for _, d := range c.dues {
		for i, t := range c.in.Transactions {
			if d.o.Status != Skipped && slices.Contains(d.o.Payments, t.ID) {
				c.take(d, &c.in.Transactions[i])
			}
		}
		d.reopened = len(d.payments) < len(d.o.Payments)
	}
	for _, d := range c.dues {
		if d.cost.Repeats() && d.o.Status != Skipped && !d.settled() {
			c.recognise(d)
		}
	}
	for _, d := range c.dues {
		slices.SortStableFunc(d.payments, func(a, b *Transaction) int { return a.At.Compare(b.At) })
		for _, t := range d.payments {
			d.item.TransactionIDs = append(d.item.TransactionIDs, t.ID)
			if d.cost.Repeats() {
				c.recurringPays[t.ID] = true
			}
		}
		if d.settled() {
			d.item.Status, d.item.PaidOn = Paid, DateOf(d.payments[len(d.payments)-1].At)
		}
	}
	c.matchShared()
}

// matchShared finds transactions paying other household members' recurring bills
// so manual household budget lines exclude them, matching the budget report.
func (c *calculation) matchShared() {
	if len(c.in.SharedCosts) == 0 {
		return
	}
	var owners []int64
	for _, cost := range c.in.SharedCosts {
		if !slices.Contains(owners, cost.UserID) {
			owners = append(owners, cost.UserID)
		}
	}
	slices.Sort(owners)
	claimed := map[int64]bool{}
	for id := range c.pays {
		claimed[id] = true
	}
	for _, owner := range owners {
		in := Snapshot{UserID: owner, Transactions: c.in.Transactions}
		for id := range claimed {
			in.PaidElsewhere = append(in.PaidElsewhere, id)
		}
		for _, cost := range c.in.SharedCosts {
			if cost.UserID == owner {
				in.Costs = append(in.Costs, cost)
				continue
			}
			for _, o := range cost.Occurrences {
				if o.Status != Skipped {
					in.PaidElsewhere = append(in.PaidElsewhere, o.Payments...)
				}
			}
		}
		sub := newCalculation(in, c.until.Time())
		sub.until = c.until
		sub.match()
		for _, cost := range in.Costs {
			for _, o := range cost.Occurrences {
				if o.Status != Skipped && cost.Repeats() {
					for _, id := range o.Payments {
						claimed[id] = true
						c.recurringPays[id] = true
					}
				}
			}
		}
		for _, d := range sub.dues {
			if d.cost.Repeats() && d.item.Status != Skipped {
				for _, t := range d.payments {
					claimed[t.ID] = true
					c.recurringPays[t.ID] = true
				}
			}
		}
	}
}

// free reports a transaction that pays nothing yet, for anyone.
func (c *calculation) free(t Transaction) bool { return c.pays[t.ID] == nil && !c.elsewhere[t.ID] }

func (c *calculation) take(d *due, t *Transaction) {
	d.payments, c.pays[t.ID] = append(d.payments, t), d
	d.item.PaidCents += t.AmountCents
}

// recognise takes the transactions of a bill's name around its date: first one
// that is about the whole amount, else those of its budget category as parts of
// it. Together they stay about what was expected, so that another purchase at the
// same place is not taken for the bill.
func (c *calculation) recognise(d *due) {
	var whole, parts []*Transaction
	for i := range c.in.Transactions {
		t := &c.in.Transactions[i]
		if !c.free(*t) || t.AmountCents <= 0 || !c.sharesCost(*t, d.cost) || !named(d.cost, *t) || distance(DateOf(t.At), d.item.Date) > matchDays {
			continue
		}
		if within(t.AmountCents, d.item.AmountCents, matchPercent) {
			whole = append(whole, t)
		} else if (!d.cost.Varies || d.o.Status == Open) && d.cost.CategoryID != nil && sameID(t.CategoryID, d.cost.CategoryID) && sameID(t.HouseholdID, d.cost.HouseholdID) {
			parts = append(parts, t)
		}
	}
	nearest := func(a, b *Transaction) int {
		return distance(DateOf(a.At), d.item.Date) - distance(DateOf(b.At), d.item.Date)
	}
	slices.SortStableFunc(whole, nearest)
	slices.SortStableFunc(parts, nearest)
	most := d.item.AmountCents + d.item.AmountCents*matchPercent/100
	for _, t := range append(whole, parts...) {
		if d.settled() {
			return
		}
		if d.item.PaidCents+t.AmountCents <= most {
			c.take(d, t)
			d.item.Matched = len(d.o.Payments) == 0
		}
	}
}

// sharesCost reports whether a transaction could pay a cost: the user's own, or
// for a household's cost, any of that household's.
func (c *calculation) sharesCost(t Transaction, cost PlannedCost) bool {
	return t.AuthorID == c.in.UserID || (cost.HouseholdID != nil && sameID(t.HouseholdID, cost.HouseholdID))
}

func (c *calculation) costs() {
	for _, d := range c.dues {
		if d.item.Status == Expected {
			c.unpaid(d)
		}
		if d.item.CountedCents != 0 || d.item.Status == Expected || d.item.Date >= c.today.MonthStart() {
			c.p.Costs = append(c.p.Costs, d.item)
		}
	}
	for _, cost := range c.in.Costs {
		if cost.Repeats() {
			c.charges(cost)
		}
	}
}

func distance(a, b Date) int {
	n := DaysBetween(a, b)
	return max(n, -n)
}

// budgetedAs reports a transaction of the cost's category and owner, in the month
// it is budgeted in or around its date.
func (c *calculation) budgetedAs(t Transaction, d *due) bool {
	return d.budgetMonth != "" && t.CategoryID != nil && *t.CategoryID == *d.cost.CategoryID && c.ownedBy(t, d.cost.HouseholdID) &&
		(c.budgetMonth(t) == d.budgetMonth || distance(DateOf(t.At), d.item.Date) <= matchDays)
}

// likely returns a transaction that pays nothing yet and looks like what is left
// of this cost: the same amount near its date, or about the same and budgeted
// as it.
func (c *calculation) likely(d *due) *Transaction {
	for i, t := range c.in.Transactions {
		if !c.free(t) || t.AmountCents <= 0 || slices.Contains(d.cost.Unlinked, t.ID) || (t.AuthorID != c.in.UserID && t.HouseholdID == nil) {
			continue
		}
		if (c.budgetedAs(t, d) && within(t.AmountCents, d.left(), matchPercent)) ||
			(t.AmountCents == d.left() && distance(DateOf(t.At), d.item.Date) <= matchDays) {
			return &c.in.Transactions[i]
		}
	}
	return nil
}

// unpaid counts what is left of a cost. What was paid of it is in the accounts.
func (c *calculation) unpaid(d *due) {
	c.ask(d)
	if d.item.FromSavings {
		return
	}
	rest := d.left()
	if !d.cost.Repeats() && d.budgetMonth == c.today.MonthStart() {
		if l := c.lineFor(d.cost.HouseholdID, d.cost.CategoryID); l != nil {
			d.item.CoveredByBudgetCents = min(l.room(), rest)
			l.covered += d.item.CoveredByBudgetCents
			// The projection pays it on its date, not spread with the line.
			rest -= d.item.CoveredByBudgetCents
		}
	}
	if d.item.Date <= c.horizon {
		d.item.CountedCents = rest
		c.p.Totals.CostsCents += rest
	}
	if d.item.Date <= c.until {
		on := max(d.item.Date, c.today)
		if d.payer != nil && d.payer.Kind == Card {
			c.events = append(c.events, movement{on: on, card: d.payer.ID, cents: d.left(), label: d.cost.Name})
		} else {
			c.project(on, -d.left(), d.cost.Name)
		}
	}
}

// ask points at what may have paid a cost, or says that nothing has.
func (c *calculation) ask(d *due) {
	about := Notice{PlannedCostID: d.cost.ID, Date: d.o.DueOn}
	t := c.likely(d)
	if d.cost.Repeats() {
		if d.item.Date > c.today {
			return
		}
		for i, x := range c.in.Transactions {
			if c.free(x) && x.AmountCents > 0 && c.sharesCost(x, d.cost) && named(d.cost, x) && distance(DateOf(x.At), d.item.Date) <= matchDays {
				t = &c.in.Transactions[i]
				break
			}
		}
		if t != nil {
			about.Code, about.TransactionID = CodeMayBePaid, t.ID
			c.warn(about, "the %s charge of %s may be %s, due %s at %s: link it if it is",
				DateOf(t.At).Time().Format("Jan 2"), money(t.AmountCents), d.cost.Name, d.item.Date, money(d.item.AmountCents))
			return
		}
		c.owing(d, about, c.isLate(d))
		return
	}
	switch {
	case t != nil && d.item.Date <= c.today && !d.item.FromSavings:
		about.Code, about.TransactionID = CodeConfirmPayment, t.ID
		c.need(about, "has %s (due %s) been paid? The transaction of %s looks like it", d.cost.Name, d.item.Date, DateOf(t.At))
	case t != nil && t.AmountCents == d.left():
		about.Code, about.TransactionID = CodeMayBePaid, t.ID
		c.warn(about, "a logged transaction looks like %s: link it if it is that payment", d.cost.Name)
	}
	about.TransactionID = 0
	c.owing(d, about, d.item.Date < c.today)
}

// owing warns about a cost whose day has come and that is not paid, or not all
// of it.
func (c *calculation) owing(d *due, about Notice, late bool) {
	switch {
	case d.item.PaidCents > 0 && d.item.Date <= c.today && !d.item.MoreComing:
		about.Code, about.AmountCents = CodePartlyPaid, d.left()
		orPrice := ""
		if d.cost.Repeats() {
			orPrice = ", or change its price"
		}
		c.warn(about, "%s of the %s for %s due %s is paid and the rest is still held: close it if nothing more is coming%s",
			money(d.item.PaidCents), money(d.item.AmountCents), d.cost.Name, d.item.Date, orPrice)
	case late && d.item.PaidCents > 0:
		about.Code, about.AmountCents = CodeOverdueCost, d.left()
		c.warn(about, "%s was due %s and more of it was still to come: link the rest, or close it", d.cost.Name, d.item.Date)
	case late:
		about.Code = CodeOverdueCost
		c.warn(about, "%s was due %s and no payment is logged", d.cost.Name, d.item.Date)
	}
}

// charges points out what the logged payments of a bill or subscription say
// about its price and its end. It changes neither.
func (c *calculation) charges(cost PlannedCost) {
	var last *due
	for _, d := range c.dues {
		if d.cost.ID == cost.ID && d.item.Status == Paid {
			last = d
		}
	}
	if last != nil && !cost.Varies && last.o.AmountCents == nil && last.o.Status != Paid {
		if paid := last.item.PaidCents; paid != last.item.AmountCents && paid != cost.PriceOn(c.today) {
			c.warn(Notice{Code: CodePriceChanged, PlannedCostID: cost.ID, TransactionID: last.item.TransactionIDs[0], Date: last.o.DueOn, AmountCents: paid},
				"%s charged %s on %s, not %s: change its price if this is the new one", cost.Name, money(paid), last.item.PaidOn, money(last.item.AmountCents))
		}
	}
	if cost.EndsOn == "" || cost.EndsOn >= c.today ||
		slices.ContainsFunc(c.in.Costs, func(x PlannedCost) bool {
			return x.ID != cost.ID && x.Repeats() && x.EndsOn == "" && strings.EqualFold(x.Name, cost.Name)
		}) {
		return
	}
	for _, t := range c.in.Transactions {
		if on := DateOf(t.At); on > cost.EndsOn && DaysBetween(on, c.today) <= 31 && t.AmountCents > 0 && c.free(t) && c.sharesCost(t, cost) && named(cost, t) {
			c.warn(Notice{Code: CodeChargedAfterEnd, PlannedCostID: cost.ID, TransactionID: t.ID, Date: on, AmountCents: t.AmountCents},
				"%s ended on %s but charged %s on %s", cost.Name, cost.EndsOn, money(t.AmountCents), on)
			return
		}
	}
}
