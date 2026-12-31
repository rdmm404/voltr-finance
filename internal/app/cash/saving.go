package cash

import "slices"

// Money for a cost is put by where the cost is paid from. For one paid from
// chequing or a card that is chequing, and nobody has to do anything. For one
// paid from savings, or from a pocket there, chequing holds what is not there
// yet, until someone moves it.

// Saves reports whether money is put by for a cost ahead of time.
func (s Settings) Saves(cost PlannedCost) bool {
	if cost.SaveUp != nil {
		return *cost.SaveUp
	}
	return !cost.Repeats() || cost.Every.rarerThan(s.SaveFromMonths)
}

func monthsBetween(from, to Date) int {
	a, b := from.Time(), to.Time()
	return (b.Year()-a.Year())*12 + int(b.Month()) - int(a.Month())
}

// putBy is what should be put by in a month for a cost due on a day. From start,
// each month before the one it is due in adds an equal share, so the whole is
// there the month before.
func (cost PlannedCost) putBy(month, start, on Date, cents int64) int64 {
	saving := cost.Saving
	if saving.PausedFrom >= start && month >= saving.PausedFrom && month < saving.PausedUntil {
		month = saving.PausedFrom.AddMonths(-1)
	}
	var base int64
	if saving.From >= start {
		start, base = saving.From, min(saving.BaseCents, cents)
	}
	months := monthsBetween(start, on)
	done := monthsBetween(start, month) + 1
	switch {
	case done <= 0:
		return base
	case done >= months:
		return cents
	}
	return base + (cents-base)*int64(done)/int64(months)
}

// saveStart is the month saving for a due date begins: the one the last was due
// in, or the one the cost was added in.
func (cost PlannedCost) saveStart(on Date) Date {
	start := cost.CreatedOn.MonthStart()
	if cost.Repeats() {
		start = max(start, on.AddMonths(-cost.Every.months()))
	}
	return start
}

// savings works out what is put by today. A cost paid from chequing holds its
// money until it leaves; money that is still to go to savings is held throughout.
func (c *calculation) savings() {
	c.p.SavedForBills = c.putAside(c.today.MonthStart(), c.horizon)
	for _, bill := range c.p.SavedForBills {
		if !bill.Counted {
			c.p.Totals.SavedForBillsCents += bill.SavedCents
		}
	}
}

// putAside is what is put by in a month for each cost. What is due up to full is
// needed whole. Several costs may share an account: the earliest due comes first.
func (c *calculation) putAside(month, full Date) []SavedBill {
	bills := []SavedBill{}
	for _, cost := range c.in.Costs {
		if !c.in.Settings.Saves(cost) {
			continue
		}
		payer := c.account(cost.PaidFromAccountID)
		away := payer != nil && !payer.spends()
		if away {
			for _, d := range c.dues {
				if d.cost.ID == cost.ID && d.item.Status == Expected && d.item.Date <= full && d.left() > 0 {
					bills = append(bills, SavedBill{PlannedCostID: cost.ID, Name: cost.Name, DueOn: d.item.Date, AmountCents: d.left(), TargetCents: d.left(), AccountID: &payer.ID})
				}
			}
		}
		from := max(c.today, month)
		if away {
			from = max(from, full.AddDays(1))
		}
		on, o, ok := c.next(cost, from)
		if !ok {
			continue
		}
		start, amount := cost.saveStart(on), amountOf(cost, o)
		if monthsBetween(start, on) <= 0 || monthsBetween(month, on) < 0 || month < start {
			continue // due this month: counted in full
		}
		var paid int64
		if d := c.dueOn(cost, o.DueOn); d != nil {
			paid = d.item.PaidCents
		}
		bill := SavedBill{PlannedCostID: cost.ID, Name: cost.Name, DueOn: on, AmountCents: max(0, amount-paid), Counted: !away && on <= c.horizon}
		bill.TargetCents = max(0, cost.putBy(month, start, on, amount)-paid)
		if cost.Saving.PausedFrom >= start && month < cost.Saving.PausedUntil {
			bill.PausedUntil = cost.Saving.PausedUntil
		} else if cost.Saving.From >= start && month < cost.Saving.From {
			bill.PausedUntil = cost.Saving.From
		}
		if away {
			bill.AccountID = &payer.ID
		}
		bills = append(bills, bill)
	}
	slices.SortStableFunc(bills, func(a, b SavedBill) int { return compareDates(a.DueOn, b.DueOn) })
	there := map[int64]int64{}
	for i := range bills {
		b := &bills[i]
		if b.AccountID != nil {
			left, seen := there[*b.AccountID]
			if !seen {
				left = max(0, c.account(b.AccountID).unassigned())
			}
			b.AwayCents = min(left, b.TargetCents)
			there[*b.AccountID] = left - b.AwayCents
		}
		b.SavedCents = b.TargetCents - b.AwayCents
	}
	return bills
}

func (c *calculation) dueOn(cost PlannedCost, on Date) *due {
	for _, d := range c.dues {
		if d.cost.ID == cost.ID && d.o.DueOn == on {
			return d
		}
	}
	return nil
}

// heldOn is what chequing holds for it on a day ahead.
func (b SavedBill) heldOn(day Date) int64 {
	if b.AccountID != nil || b.DueOn > day {
		return b.SavedCents
	}
	return 0
}

// breakdown spells out where the money in chequing is going.
func (c *calculation) breakdown() {
	t := c.p.Totals
	add := func(kind UseKind, label string, cents int64) {
		if cents != 0 || kind == UseFree {
			c.p.Breakdown = append(c.p.Breakdown, ChequingUse{Kind: kind, Label: label, AmountCents: cents})
		}
	}
	short := func(d Date) string { return d.Time().Format("Jan 2") }
	for _, a := range c.p.Accounts {
		if a.Kind == Card {
			add(UseCard, "Owed on "+a.Name, a.Balance.AmountCents)
		}
	}
	add(UseUnassigned, "Spending that names no account", t.UnassignedCents)
	var covered int64
	for _, l := range c.lines {
		covered += l.covered
	}
	add(UseCosts, "Bills and costs due by "+short(c.p.Horizon), t.CostsCents+covered)
	add(UseBudgets, "Left to spend in this month's budgets", t.UnspentCents-covered)
	for _, bill := range c.p.SavedForBills {
		if !bill.Counted {
			label := "Saved for " + bill.Name + ", due " + short(bill.DueOn)
			if bill.AccountID != nil {
				label = "To move to " + c.account(bill.AccountID).Name + " for " + bill.Name + ", due " + short(bill.DueOn)
			}
			add(UseSaved, label, bill.SavedCents)
		}
	}
	add(UseCushion, "Cushion", t.CushionCents)
	add(UseLowest, "Kept for the lowest point ahead, "+short(c.p.Limit.LowestOn), c.p.Limit.MonthCents-*c.p.FreeCents)
	add(UsePay, "Pay still to come this month", -t.PayThisMonthCents)
	add(UseFree, "Free to spend", *c.p.FreeCents)
}

// repayMonths is how long chequing is owed what it paid for a cost of savings.
const repayMonths = 2

// transfers suggests moving money for a cost to the account that pays it, as far
// as chequing can spare it before the next pay, or back into chequing when that
// or a card paid instead. Free to spend stays the same or goes up.
func (c *calculation) transfers() {
	chequing := c.chequing()
	spare := c.spare()
	for _, a := range c.p.Accounts {
		if a.spends() || a.Balance == nil {
			continue
		}
		var missing, taken int64
		var names []string
		for _, bill := range c.p.SavedForBills {
			if bill.AccountID != nil && *bill.AccountID == a.ID {
				missing += bill.SavedCents
				taken += bill.AwayCents
				if bill.SavedCents > 0 && !slices.Contains(names, bill.Name) {
					names = append(names, bill.Name)
				}
			}
		}
		if cents := min(missing, spare); cents > 0 {
			spare -= cents
			c.p.Transfers = append(c.p.Transfers, SuggestedTransfer{FromAccountID: chequing.ID, From: chequing.Name, ToAccountID: a.ID, To: a.Name, AmountCents: cents, Costs: names})
		}
		if owed, names := c.owedBy(a); min(owed, a.unassigned()-taken) > 0 {
			c.p.Transfers = append(c.p.Transfers, SuggestedTransfer{FromAccountID: a.ID, From: a.Name, ToAccountID: chequing.ID, To: chequing.Name,
				AmountCents: min(owed, a.unassigned()-taken), Costs: names, Back: true})
		}
	}
}

// owedBy is what chequing and the cards paid lately for costs of a savings
// account, less what came back from it since.
func (c *calculation) owedBy(a AccountState) (cents int64, names []string) {
	since := c.today.AddMonths(-repayMonths)
	for _, d := range c.dues {
		if d.cost.PaidFromAccountID == nil || *d.cost.PaidFromAccountID != a.ID {
			continue
		}
		for _, t := range d.payments {
			if payer := c.account(t.AccountID); payer != nil && payer.spends() && DateOf(t.At) >= since {
				cents += t.AmountCents
				if !slices.Contains(names, d.cost.Name) {
					names = append(names, d.cost.Name)
				}
			}
		}
	}
	for _, t := range c.in.Transfers {
		if to := c.account(&t.ToAccountID); t.FromAccountID == a.ID && to != nil && to.spends() && DateOf(t.At) >= since {
			cents -= t.AmountCents
		}
	}
	return cents, names
}

// spare is what can leave chequing today without it falling below the cushion
// and the money it holds for others, before the next pay.
func (c *calculation) spare() int64 {
	next := Date("")
	for _, pay := range c.p.Pays {
		if pay.State == PayComing && pay.Date > c.today && (next == "" || pay.Date < next) {
			next = pay.Date
		}
	}
	var least int64
	for i, day := range c.p.Projection.Days {
		if next != "" && day.Date >= next {
			break
		}
		left := day.BalanceCents - c.p.Totals.CushionCents
		for _, bill := range c.p.SavedForBills {
			if bill.AccountID == nil {
				left -= bill.heldOn(day.Date)
			}
		}
		if i == 0 || left < least {
			least = left
		}
	}
	return max(0, least)
}
