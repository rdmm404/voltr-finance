package cash

import "slices"

// Money for a cost is put by where the cost is paid from. For one paid from
// chequing or a card that is chequing, and nobody has to do anything. For one
// paid from savings, or from a pocket there, chequing holds what is not there
// yet, until someone moves it.

// Saves reports whether money is put by ahead of time for a payment of a cost.
// Unless a person said so, that is for larger ones that do not come often.
func (s Settings) Saves(cost PlannedCost, cents int64) bool {
	if cost.SaveUp != nil {
		return *cost.SaveUp
	}
	if cost.SaveFrom != "" {
		return true
	}
	return cents >= s.SaveMinCents && (!cost.Repeats() || cost.Every.rarerThan(s.SaveFromMonths))
}

func monthsBetween(from, to Date) int {
	a, b := from.Time(), to.Time()
	return (b.Year()-a.Year())*12 + int(b.Month()) - int(a.Month())
}

// putBy is what should be put by in a month for a cost due on a day. From start,
// each month before the one it is due in adds an equal share, so the whole is
// there the month before.
func (saving Saving) putBy(month, start, on Date, cents int64) int64 {
	if monthsBetween(month, on) <= 1 {
		return cents // the last month cannot wait
	}
	if saving.PausedFrom != "" && month >= saving.PausedFrom && month < saving.PausedUntil {
		month = saving.PausedFrom.AddMonths(-1)
	}
	var base int64
	if saving.From != "" {
		start, base = saving.From, min(saving.BaseCents, cents)
	}
	months := monthsBetween(start, on)
	done := monthsBetween(start, month) + 1
	if done <= 0 {
		return base
	}
	return base + (cents-base)*int64(done)/int64(months)
}

// savingFor is how saving for a due date was changed, if it was.
func (cost PlannedCost) savingFor(dueOn Date) Saving {
	if cost.Saving.For != dueOn {
		return Saving{}
	}
	return cost.Saving
}

// saveStart is the month saving for a due date begins: the one the last was due
// in, or the one the cost was added in unless a person chose another.
func (cost PlannedCost) saveStart(on Date) Date {
	start := cost.CreatedOn.MonthStart()
	if cost.SaveFrom != "" {
		start = cost.SaveFrom
	}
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
		c.p.Totals.SavedForBillsCents += bill.extra()
	}
}

// putAside is what is put by in a month for each cost. A savings account needs the
// whole of what it pays up to full, saved for ahead of time or not.
func (c *calculation) putAside(month, full Date) []SavedBill {
	bills := []SavedBill{}
	for _, cost := range c.in.Costs {
		payer := c.account(cost.PaidFromAccountID)
		away := payer != nil && !payer.spends()
		to := Date("9999-12-31")
		if cost.Repeats() {
			to = max(full, month.AddMonths(cost.Every.months()+1).MonthEnd())
		}
		for _, p := range c.pending(cost, to) {
			bill := SavedBill{PlannedCostID: cost.ID, Name: cost.Name, DueOn: p.on, AmountCents: p.left(), TargetCents: p.left()}
			if away {
				bill.AccountID = &payer.ID
			}
			if !away || p.on > full {
				start, saving := cost.saveStart(p.on), cost.savingFor(p.dueOn)
				if !c.in.Settings.Saves(cost, p.cents) || p.on < max(c.today, month) || monthsBetween(start, p.on) <= 0 || month < start {
					continue
				}
				bill.Counted = !away && p.on <= c.horizon
				bill.TargetCents = max(0, saving.putBy(month, start, p.on, p.cents)-p.paid)
				if month == c.today.MonthStart() {
					bill.inBudget = p.covered
				}
				switch {
				case monthsBetween(month, p.on) <= 1:
				case saving.PausedFrom != "" && month < saving.PausedUntil:
					bill.PausedUntil = saving.PausedUntil
				case saving.From != "" && month < saving.From:
					bill.PausedUntil = saving.From
				}
			}
			if p.left() > 0 {
				bills = append(bills, bill)
			}
		}
	}
	slices.SortStableFunc(bills, func(a, b SavedBill) int { return compareDates(a.DueOn, b.DueOn) })
	c.fill(bills)
	return bills
}

// fill works out how much of each bill is in the account that pays it. Several
// may share one: the earliest due comes first. A savings account has no more than
// the bank shows, whatever its pockets add up to.
func (c *calculation) fill(bills []SavedBill) {
	there := map[int64]int64{} // outside its pockets, for an account that has some
	total := map[int64]int64{} // with its pockets
	for i := range bills {
		b := &bills[i]
		if b.AccountID == nil {
			b.SavedCents = b.TargetCents
			b.inBudget = min(b.inBudget, b.SavedCents)
			continue
		}
		if b.TargetCents == 0 {
			continue
		}
		_, bank := c.holder(b.AccountID)
		if _, seen := there[*b.AccountID]; !seen {
			there[*b.AccountID] = c.account(b.AccountID).unassigned()
		}
		if _, seen := total[bank.ID]; !seen && bank.Balance != nil {
			total[bank.ID] = bank.Balance.AmountCents
		}
		own, all := there[*b.AccountID], total[bank.ID]
		b.AwayCents = max(0, min(own, all, b.TargetCents))
		// What moves there fills a hole first.
		b.SavedCents = b.TargetCents - b.AwayCents - min(own, all, 0)
		// What moves there is in both, so the next bill does not fill the same hole.
		there[*b.AccountID], total[bank.ID] = own+b.SavedCents-b.TargetCents, all+b.SavedCents-b.TargetCents
	}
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
		if cents := bill.extra(); cents != 0 {
			label := "Saved for " + bill.Name + ", due " + short(bill.DueOn)
			if bill.AccountID != nil {
				label = "To move to " + c.account(bill.AccountID).Name + " for " + bill.Name + ", due " + short(bill.DueOn)
			}
			add(UseSaved, label, cents)
		}
	}
	add(UseCushion, "Cushion", t.CushionCents)
	add(UseLowest, "Kept for the lowest point ahead, "+short(c.p.Limit.LowestOn), c.p.Limit.MonthCents-*c.p.FreeCents)
	add(UsePay, "Pay still to come this month", -t.PayThisMonthCents)
	add(UseFree, "Free to spend", *c.p.FreeCents)
}

// repayMonths is how long chequing is owed what it paid for a cost of savings.
const repayMonths = 2

func (c *calculation) hasPockets(id int64) bool {
	return slices.ContainsFunc(c.p.Accounts, func(a AccountState) bool { return a.ParentID != nil && *a.ParentID == id })
}

// pocketless warns about costs paid from an account that was given pockets since.
func (c *calculation) pocketless() {
	for _, cost := range c.in.Costs {
		if payer := c.account(cost.PaidFromAccountID); payer != nil && c.hasPockets(payer.ID) && c.stillOpen(cost) {
			c.warn(Notice{Code: CodePocketNotChosen, AccountID: payer.ID, PlannedCostID: cost.ID},
				"%s is paid from %s, which has pockets: say which one pays it", cost.Name, payer.Name)
		}
	}
}

// transfers suggests moving money for a cost to the account that pays it, as far
// as chequing can spare it before the next pay, or back into chequing when that
// or a card paid instead. Free to spend stays the same or goes up.
func (c *calculation) transfers() {
	chequing := c.chequing()
	spare := c.spare()
	// What the bank has beyond what the costs need, whatever the pockets add up to.
	unclaimed := map[int64]int64{}
	for _, a := range c.p.Accounts {
		if a.Balance != nil {
			unclaimed[a.ID] = a.Balance.AmountCents
		}
	}
	for _, bill := range c.p.SavedForBills {
		if _, bank := c.holder(bill.AccountID); bank != nil {
			unclaimed[bank.ID] -= bill.AwayCents
		}
	}
	for _, a := range c.p.Accounts {
		// Transfers name a pocket where there are any.
		if a.spends() || a.Balance == nil || c.hasPockets(a.ID) {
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
		_, bank := c.holder(&a.ID)
		owed, names := c.owedBy(a)
		if cents := min(owed, a.unassigned()-taken, unclaimed[bank.ID]); cents > 0 {
			unclaimed[bank.ID] -= cents
			c.p.Transfers = append(c.p.Transfers, SuggestedTransfer{FromAccountID: a.ID, From: a.Name, ToAccountID: chequing.ID, To: chequing.Name,
				AmountCents: cents, Costs: names, Back: true})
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
	// A pay due today is in the balance already. Until it has landed it is not
	// there to move.
	var landing int64
	for _, pay := range c.p.Pays {
		if pay.State == PayComing && pay.Date == c.today && !pay.Waiting {
			landing += pay.AmountCents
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
		if i == 0 {
			left -= landing
		}
		if i == 0 || left < least {
			least = left
		}
	}
	return max(0, least)
}
