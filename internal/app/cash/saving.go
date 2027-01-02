package cash

import (
	"slices"
	"strings"
)

// Money for a cost is saved up in a pocket: a part of chequing, or of a savings
// account. Each month puts in an equal part of what is still missing. In chequing
// that is recorded when the month's first pay arrives; until then, and whenever a
// pay cannot fill it, chequing holds it back. Money for a savings account has to
// be moved there by a person, so chequing holds it until they do.

// Saves reports whether money is saved up ahead of time for a payment of a cost.
// Unless a person said so, that is for larger ones that do not come often, and for
// any in a pocket that come less than every month.
func (s Settings) Saves(cost PlannedCost, cents int64) bool {
	if cost.SaveUp != nil {
		return *cost.SaveUp
	}
	if cost.SaveFrom != "" || (cost.PocketID != nil && (!cost.Repeats() || cost.Every.months() > 1)) {
		return true
	}
	return cents >= s.AutoSaveMinCents && (!cost.Repeats() || cost.Every.rarerThan(s.AutoSaveMinIntervalMonths))
}

func monthsBetween(from, to Date) int {
	a, b := from.Time(), to.Time()
	return (b.Year()-a.Year())*12 + int(b.Month()) - int(a.Month())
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

// home is where the money for a cost is saved up: its pocket, or the savings
// account that pays it. Nil is chequing, where it has no pocket yet.
func (c *calculation) home(cost PlannedCost) *AccountState {
	if pocket := c.account(cost.PocketID); pocket != nil {
		return pocket
	}
	if payer := c.account(cost.PaidFromAccountID); payer != nil && !payer.spends() {
		return payer
	}
	return nil
}

// away reports a cost whose money is saved up outside chequing.
func (c *calculation) away(cost PlannedCost) bool {
	home := c.home(cost)
	if home == nil {
		return false
	}
	_, bank := c.holder(&home.ID)
	return bank != nil && !bank.spends()
}

// pot is one place money is saved up in, with what it is for.
type pot struct {
	home   *AccountState // nil is chequing without a pocket yet
	away   bool          // not in chequing
	cents  int64         // what is in it
	owed   int64         // the part of it chequing is owed
	pieces []*piece      // earliest due first
	// What happened to it this month, from the first pay that filled it on. In
	// savings, that is from the first money put in.
	settled bool
	put     int64
	taken   bool
}

// piece is one payment a pot saves up for.
type piece struct {
	cost PlannedCost
	pending
	saves bool  // its time to be saved up for has come
	soon  bool  // a savings account has to have all of it by now
	last  bool  // no later month can add to it
	n     int64 // months left, this one with them
	have  int64 // the part that is in the pot
	hold  int64 // what chequing holds back for it until it is in the pot
}

// share is what this month puts in, given what is in the pot.
func (p *piece) share(have int64) int64 {
	missing := p.left() - have
	switch {
	case p.soon, p.saves && p.last:
		return missing
	case p.saves:
		return missing / p.n
	}
	return 0
}

// must is the part of it that no later month can still add.
func (p *piece) must() bool { return p.soon || (p.saves && p.last) }

// pots lists what is saved up for in a month, and how much of it is there. in
// gives what a pot has; nil is as things stand.
func (c *calculation) pots(month, soon Date, in map[int64]int64) []*pot {
	var pots []*pot
	byHome := map[int64]*pot{}
	for _, cost := range c.in.Costs {
		home, away := c.home(cost), c.away(cost)
		to := Date("9999-12-31")
		if cost.Repeats() {
			to = max(soon, month.AddMonths(cost.Every.months()+1).MonthEnd())
		}
		var pieces []*piece
		for _, p := range c.pending(cost, to) {
			if p.left() == 0 || (in != nil && p.on < month) {
				continue
			}
			start, left := cost.saveStart(p.on), monthsBetween(month, p.on)
			pieces = append(pieces, &piece{cost: cost, pending: p, n: int64(max(left, 1)), last: left <= 1, soon: away && p.on <= soon,
				saves: c.in.Settings.Saves(cost, p.cents) && p.on >= max(c.today, month) && monthsBetween(start, p.on) > 0 && month >= start})
		}
		if home == nil {
			// Nothing is put aside yet, so there is nothing to share out either.
			if slices.ContainsFunc(pieces, func(p *piece) bool { return p.saves }) {
				x := &pot{pieces: pieces}
				if in != nil {
					x.cents = in[-cost.ID]
				}
				pots = append(pots, x)
			}
			continue
		}
		if len(pieces) == 0 {
			continue
		}
		if byHome[home.ID] == nil {
			byHome[home.ID] = c.potOf(home, away, month, in)
			pots = append(pots, byHome[home.ID])
		}
		byHome[home.ID].pieces = append(byHome[home.ID].pieces, pieces...)
	}
	for _, x := range pots {
		slices.SortStableFunc(x.pieces, func(a, b *piece) int { return compareDates(a.on, b.on) })
		x.fill()
	}
	slices.SortStableFunc(pots, func(a, b *pot) int { return compareDates(a.pieces[0].on, b.pieces[0].on) })
	return pots
}

func (c *calculation) potOf(home *AccountState, away bool, month Date, in map[int64]int64) *pot {
	x := &pot{home: home, away: away, cents: c.recorded[home.ID]}
	if home.Kind != Pocket {
		x.cents = max(0, home.unassigned())
	}
	if in != nil {
		x.cents = in[home.ID]
		return x
	}
	if away {
		owed, _ := c.owedBy(*home)
		x.owed = max(0, min(owed, x.cents))
	}
	for _, t := range c.in.Transfers {
		// Into the savings account itself. Its pockets keep their own list.
		if _, from := c.holder(&t.FromAccountID); t.ToAccountID == home.ID && home.Kind != Pocket && from != nil && from.spends() && DateOf(t.At).MonthStart() == month {
			x.settled = true
		}
	}
	for _, f := range c.flows[home.ID] {
		if f.on.MonthStart() != month || f.release {
			continue
		}
		switch {
		case away:
			x.settled = x.settled || f.cents > 0
		case f.fill:
			x.settled = true
			x.put += f.cents
		case x.settled && f.cents > 0:
			x.put += f.cents
		case x.settled:
			x.taken = true
		}
	}
	return x
}

// fill shares out what is in a pot, earliest due first, and works out what
// chequing still holds back for it this month.
func (x *pot) fill() {
	allot := func(cents int64, to func(*piece, int64)) {
		for _, p := range x.pieces {
			part := max(0, min(cents, p.left()))
			to(p, part)
			cents -= part
		}
	}
	allot(x.cents-x.owed, func(p *piece, part int64) { p.have = part })
	switch {
	case !x.settled:
		for _, p := range x.pieces {
			p.hold = p.share(p.have)
		}
	case x.away || x.taken:
		for _, p := range x.pieces {
			if p.must() {
				p.hold = p.left() - p.have
			}
		}
	default:
		// The pay that filled it may have come up short: what it was to put in less
		// what it did.
		want, rest := map[*piece]int64{}, -x.put
		allot(x.cents-x.put, func(p *piece, part int64) {
			share := p.share(part)
			want[p] = part + share
			rest += share
		})
		for _, p := range x.pieces {
			p.hold = max(0, min(want[p]-p.have, rest))
			rest -= p.hold
			if p.must() {
				p.hold = p.left() - p.have
			}
		}
	}
	// What chequing is owed can stay where it is instead, if it is needed there.
	for _, p := range x.pieces {
		part := min(p.hold, x.owed)
		p.have, p.hold, x.owed = p.have+part, p.hold-part, x.owed-part
	}
}

// loose is what is in a pot and not needed for anything in it.
func (x *pot) loose() int64 {
	cents := x.cents - x.owed
	for _, p := range x.pieces {
		cents -= p.have
	}
	return max(0, cents)
}

// gaps is what savings accounts that costs rely on are short of: overdrawn, or with
// less than their pockets should hold. Money moved there fills that before it adds
// anything, and the pockets covered last are put back first.
func (c *calculation) gaps() {
	c.short = map[int64]int64{}
	for _, bank := range c.p.Accounts {
		if bank.spends() || bank.Kind == Pocket || bank.Balance == nil {
			continue
		}
		order := c.covering[bank.ID]
		first := len(order) // the first pocket covered that a cost relies on
		for _, x := range c.saved {
			if !x.away || !slices.ContainsFunc(x.pieces, func(p *piece) bool { return p.saves || p.soon }) {
				continue
			}
			if _, in := c.holder(&x.home.ID); in.ID != bank.ID {
				continue
			}
			at := slices.Index(order, x.home.ID)
			if at < 0 && !slices.ContainsFunc(x.pieces, func(p *piece) bool { return p.hold > 0 }) {
				continue
			}
			first = min(first, max(at, 0))
			c.short[bank.ID] = max(0, -bank.Balance.AmountCents)
		}
		for _, id := range order[first:] {
			c.short[bank.ID] += c.account(&id).ShortCents
		}
		if cents := c.short[bank.ID]; cents > 0 {
			c.p.Totals.SavedForBillsCents += cents
		}
	}
}

// savings works out what is saved up by today. What is in chequing stays there
// until the cost is paid; what is still to go to savings is held throughout.
func (c *calculation) savings() {
	month := c.today.MonthStart()
	c.saved = c.pots(month, c.horizon, nil)
	c.gaps()
	used := map[int64]bool{}
	for _, x := range c.saved {
		if x.home != nil {
			used[x.home.ID] = true
		}
		if !x.away && x.home != nil {
			c.looseIn(*x.home, x.loose())
		}
		for _, p := range x.pieces {
			if !p.saves && !p.soon && p.have+p.hold == 0 {
				continue
			}
			bill := SavedBill{PlannedCostID: p.cost.ID, Name: p.cost.Name, DueOn: p.on, AmountCents: p.left(), SavedCents: p.have, HeldCents: p.hold,
				InChequing: !x.away, Counted: !x.away && p.on <= c.horizon}
			if x.home != nil {
				bill.AccountID = &x.home.ID
			}
			if !x.away {
				bill.inBudget = min(p.covered, p.have+p.hold)
			}
			c.p.SavedForBills = append(c.p.SavedForBills, bill)
			c.p.Totals.SavedForBillsCents += bill.extra()
		}
	}
	for _, a := range c.p.Accounts {
		if _, bank := c.holder(&a.ID); a.Kind == Pocket && !used[a.ID] && bank != nil && bank.Kind == Chequing {
			c.looseIn(a, c.recorded[a.ID])
		}
	}
	slices.SortStableFunc(c.p.SavedForBills, func(a, b SavedBill) int { return compareDates(a.DueOn, b.DueOn) })
}

func (c *calculation) looseIn(pocket AccountState, cents int64) {
	if cents > 0 {
		c.loose = append(c.loose, ChequingUse{Kind: UseSaved, Label: "In the pocket " + c.nameOf(pocket.ID), AmountCents: cents})
		c.p.Totals.SavedForBillsCents += cents
	}
}

// held is what chequing holds for a cost today.
func (b SavedBill) held() int64 {
	if b.InChequing {
		return b.SavedCents + b.HeldCents
	}
	return b.HeldCents
}

// heldOn is what chequing holds for it on a day ahead.
func (b SavedBill) heldOn(day Date) int64 {
	if !b.InChequing || b.DueOn > day {
		return b.held()
	}
	return 0
}

// heldOn is everything chequing holds for later on a day ahead.
func (c *calculation) heldOn(day Date) int64 {
	var cents int64
	for _, bill := range c.p.SavedForBills {
		cents += bill.heldOn(day)
	}
	for _, use := range c.loose {
		cents += use.AmountCents
	}
	for _, short := range c.short {
		cents += short
	}
	return cents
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
		label := "Saved for " + bill.Name + ", due " + short(bill.DueOn)
		if !bill.InChequing {
			label = "To move to " + c.nameOf(*bill.AccountID) + " for " + bill.Name + ", due " + short(bill.DueOn)
		}
		add(UseSaved, label, bill.extra())
	}
	c.p.Breakdown = append(c.p.Breakdown, c.loose...)
	for _, a := range c.p.Accounts {
		add(UseSaved, "To put back in "+a.Name+", which is short", c.short[a.ID])
	}
	add(UseCushion, "Cushion", t.CushionCents)
	add(UseLowest, "Kept for the lowest point ahead, "+short(c.p.Limit.LowestOn), c.p.Limit.MonthCents-*c.p.FreeCents)
	add(UsePay, "Pay still to come this month", -t.PayThisMonthCents)
	add(UseFree, "Free to spend", *c.p.FreeCents)
}

// repayMonths is how long chequing is owed what it paid for a cost of savings.
const repayMonths = 2

// transfers suggests moving money for a cost to the savings it is kept in, as far
// as chequing can spare it before the next pay, or back into chequing when that
// or a card paid instead. Free to spend stays the same or goes up.
func (c *calculation) transfers() {
	chequing := c.chequing()
	spare := c.spare()
	for _, a := range c.p.Accounts {
		if cents := min(c.short[a.ID], spare); cents > 0 {
			spare -= cents
			c.p.Transfers = append(c.p.Transfers, SuggestedTransfer{FromAccountID: chequing.ID, From: chequing.Name, ToAccountID: a.ID, To: a.Name, AmountCents: cents, Costs: []string{}})
		}
	}
	for _, x := range c.saved {
		if !x.away {
			continue
		}
		var missing int64
		var names []string
		for _, p := range x.pieces {
			missing += p.hold
			if p.hold > 0 && !slices.Contains(names, p.cost.Name) {
				names = append(names, p.cost.Name)
			}
		}
		if cents := min(missing, spare); cents > 0 {
			spare -= cents
			c.p.Transfers = append(c.p.Transfers, SuggestedTransfer{FromAccountID: chequing.ID, From: chequing.Name, ToAccountID: x.home.ID, To: c.nameOf(x.home.ID), AmountCents: cents, Costs: names})
		}
	}
	for i, a := range c.p.Accounts {
		if _, bank := c.holder(&a.ID); bank == nil || bank.spends() || a.Balance == nil || c.short[bank.ID] > 0 {
			continue
		}
		owed, names := c.owedBy(a)
		if x := slices.IndexFunc(c.saved, func(x *pot) bool { return x.home != nil && x.home.ID == a.ID }); x >= 0 {
			owed = min(c.saved[x].owed, max(0, a.Balance.AmountCents))
		} else if a.Kind == Pocket {
			owed = min(owed, a.Balance.AmountCents)
		} else {
			owed = min(owed, c.p.Accounts[i].unassigned())
		}
		if owed > 0 {
			c.p.Transfers = append(c.p.Transfers, SuggestedTransfer{FromAccountID: a.ID, From: c.nameOf(a.ID), ToAccountID: chequing.ID, To: chequing.Name,
				AmountCents: owed, Costs: names, Back: true})
		}
	}
}

// owedBy is what chequing and the cards paid lately for costs saved up in a
// savings account or a pocket of one, less what came back from it since. What
// was paid before a pocket held anything was not paid for it.
func (c *calculation) owedBy(a AccountState) (cents int64, names []string) {
	since := c.today.AddMonths(-repayMonths)
	if a.Kind == Pocket {
		if len(c.flows[a.ID]) == 0 {
			return 0, nil
		}
		since = max(since, c.flows[a.ID][0].on)
	}
	for _, d := range c.dues {
		if home := c.home(d.cost); home == nil || home.ID != a.ID {
			continue
		}
		for _, t := range d.payments {
			if _, payer := c.holder(t.AccountID); payer != nil && payer.spends() && DateOf(t.At) >= since {
				cents += t.AmountCents
				if !slices.Contains(names, d.cost.Name) {
					names = append(names, d.cost.Name)
				}
			}
		}
	}
	for _, t := range c.in.Transfers {
		if _, to := c.holder(&t.ToAccountID); t.FromAccountID == a.ID && to != nil && to.spends() && DateOf(t.At) >= since {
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
			if bill.InChequing {
				left -= bill.heldOn(day.Date)
			}
		}
		for _, use := range c.loose {
			left -= use.AmountCents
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

// ---- what a pay puts in ----

// fills is what a pay puts in the pockets of chequing: what each still needs this
// month, soonest due first, as far as the money outside them goes.
func (c *calculation) fills() []Transfer {
	chequing := c.chequing()
	if chequing == nil || chequing.Balance == nil {
		return nil
	}
	outside := chequing.Balance.AmountCents
	for _, a := range c.p.Accounts {
		if a.ParentID != nil && *a.ParentID == chequing.ID {
			outside -= c.recorded[a.ID]
		}
	}
	type part struct {
		pocket int64
		*piece
	}
	var parts []part
	for _, x := range c.pots(c.today.MonthStart(), c.horizon, nil) {
		for _, p := range x.pieces {
			if !x.away && x.home != nil && p.hold > 0 {
				parts = append(parts, part{x.home.ID, p})
			}
		}
	}
	slices.SortStableFunc(parts, func(a, b part) int { return compareDates(a.on, b.on) })
	var out []Transfer
	for _, p := range parts {
		cents := min(p.hold, outside)
		if cents <= 0 {
			break
		}
		outside -= cents
		if i := slices.IndexFunc(out, func(t Transfer) bool { return t.ToAccountID == p.pocket }); i >= 0 {
			out[i].AmountCents += cents
			continue
		}
		out = append(out, Transfer{FromAccountID: chequing.ID, ToAccountID: p.pocket, AmountCents: cents})
	}
	return out
}

// ---- next month ----

// PocketEffect is what a move in or out of a pocket does to it.
type PocketEffect struct {
	PocketID int64      `json:"pocketId"`
	Pocket   string     `json:"pocket"`
	Before   PocketSide `json:"before"`
	After    PocketSide `json:"after"`
	Next     Date       `json:"nextMonth"` // its first day
}

// PocketSide is how things stand one way.
type PocketSide struct {
	InCents    int64  `json:"inPocketCents"`
	HeldCents  int64  `json:"heldCents"`        // what chequing still holds back for it this month
	ShareCents int64  `json:"nextShareCents"`   // what next month puts in
	FreeCents  *int64 `json:"freeToSpendCents"` // nil when the position needs an update
	LeftCents  *int64 `json:"nextMonthLeft"`    // nil without a pay next month
}

// side sums up one pocket and what next month leaves.
func (c *calculation) side(pocket int64) PocketSide {
	out := PocketSide{InCents: c.recorded[pocket], FreeCents: c.p.FreeCents, LeftCents: c.leftNextMonth()}
	sum := func(pots []*pot) (hold int64) {
		for _, x := range pots {
			if x.home != nil && x.home.ID == pocket {
				for _, p := range x.pieces {
					hold += p.hold
				}
			}
		}
		return hold
	}
	out.HeldCents, out.ShareCents = sum(c.saved), sum(c.nextMonth())
	return out
}

// nextMonth is what next month saves up, once this month's shares are in.
func (c *calculation) nextMonth() []*pot {
	month := c.today.AddMonths(1)
	in := map[int64]int64{}
	for _, x := range c.saved {
		cents := x.loose()
		for _, p := range x.pieces {
			if p.on >= month {
				cents += p.have + p.hold
			}
		}
		if x.home != nil {
			in[x.home.ID] = cents
		} else {
			in[-x.pieces[0].cost.ID] = cents
		}
	}
	for _, a := range c.p.Accounts {
		if _, seen := in[a.ID]; !seen {
			if a.Kind == Pocket {
				in[a.ID] = c.recorded[a.ID]
			} else if !a.spends() {
				in[a.ID] = max(0, a.unassigned())
			}
		}
	}
	return c.pots(month, month.MonthEnd(), in)
}

// leftNextMonth is next month's pay less its budgets, the costs no budget covers
// and what is to be saved up, or nil when no pay is known.
func (c *calculation) leftNextMonth() *int64 {
	month := c.today.AddMonths(1)
	end := month.MonthEnd()
	var left int64
	paid := false
	for _, source := range c.in.Sources {
		for _, pay := range pays(source, month, end) {
			if pay.PayOn >= month && pay.PayOn <= end && !pay.beforeAnchor && pay.ReceivedAt == nil {
				left, paid = left+pay.NetCents, true
			}
		}
	}
	if !paid {
		return nil
	}
	lines := c.linesOf(month)
	for _, l := range lines {
		left -= max(l.AllocationCents-c.spentAhead(month, l)-c.paidAhead(month, l), 0)
	}
	for _, cost := range c.in.Costs {
		if c.away(cost) {
			continue // below, as money to be moved there
		}
		for _, p := range c.pending(cost, end) {
			if p.on < month || p.on > end {
				continue
			}
			covered := !cost.Repeats() && cost.CategoryID != nil && p.dueOn.AddMonths(cost.BudgetMonthOffset) == month &&
				slices.ContainsFunc(lines, func(l *line) bool {
					return sameID(l.HouseholdID, cost.HouseholdID) && slices.Contains(l.categories, *cost.CategoryID)
				})
			if !covered {
				left -= p.left()
			}
		}
	}
	for _, x := range c.nextMonth() {
		for _, p := range x.pieces {
			if !x.away && p.on <= end {
				left += p.have // it pays for itself, as far as it goes
			} else {
				left -= p.hold
			}
		}
	}
	return &left
}

// paidAhead is the part of a later month's manual line for one-off costs that
// earlier money pays. Recurring bills are separate from manual budget lines.
func (c *calculation) paidAhead(month Date, l *line) int64 {
	var total int64
	for _, cost := range c.in.Costs {
		if cost.Repeats() || c.away(cost) || cost.CategoryID == nil || !sameID(cost.HouseholdID, l.HouseholdID) || !slices.Contains(l.categories, *cost.CategoryID) {
			continue
		}
		for _, o := range occurrences(cost, month.MonthEnd()) {
			if o.Status == Skipped || o.DueOn.AddMonths(cost.BudgetMonthOffset) != month {
				continue
			}
			on := o.DueOn
			if o.MovedTo != "" {
				on = o.MovedTo
			}
			if on < month {
				total += amountOf(cost, o)
			} else if d := c.dueOn(cost, o.DueOn); d != nil {
				total += min(d.item.PaidCents, amountOf(cost, o))
			}
		}
	}
	return total
}

// ---- overspending ----

// Overspent is the note on a move out of a pocket that accepts overspending.
const Overspent = "overspent"

// shortfalls points at the pockets that overspending took from, and at what was
// given up for overspending that is no longer there.
func (c *calculation) shortfalls() {
	for _, bank := range c.p.Accounts {
		if bank.Kind == Pocket || bank.Balance == nil {
			continue
		}
		var short []AccountState
		for _, a := range c.p.Accounts {
			if a.ShortCents > 0 && *a.ParentID == bank.ID {
				short = append(short, a)
			}
		}
		if len(short) == 0 {
			c.givenUp(bank)
			continue
		}
		var total int64
		var names []string
		for _, a := range short {
			total += a.ShortCents
			names = append(names, money(a.ShortCents)+" of "+c.nameOf(a.ID))
		}
		about := Notice{Code: CodePocketsShort, AccountID: bank.ID, AmountCents: total}
		cause := ""
		if last, steps := (*step)(nil), c.outside(bank); steps != nil {
			for i, s := range steps {
				if s.before+s.cents < 0 && s.cents < 0 && s.what != "" && (s.before >= 0 || last == nil) {
					last = &steps[i]
				}
			}
			if last != nil {
				cause = " since " + last.what + " on " + last.on.Time().Format("Jan 2")
			}
		}
		c.warn(about, "%s has less than its pockets should hold%s, so %s is missing: the next money in puts it back, or move it out of the pocket to accept it",
			bank.Name, cause, strings.Join(names, " and "))
	}
}

// step is one change of what an account holds outside its pockets.
type step struct {
	on     Date
	cents  int64
	before int64
	what   string
	pocket int64 // the one it came out of or went into
	flow
}

// outside walks through what an account held outside its pockets, by what the
// pockets should hold.
func (c *calculation) outside(bank AccountState) []step {
	var steps []step
	left := bank.unassigned()
	for _, e := range c.moves[bank.ID] {
		steps = append(steps, step{on: e.on, cents: e.cents, what: e.what})
	}
	for _, a := range c.p.Accounts {
		if a.ParentID != nil && *a.ParentID == bank.ID {
			left -= a.ShortCents
			for _, f := range c.flows[a.ID] {
				steps = append(steps, step{on: f.on, cents: -f.cents, pocket: a.ID, flow: f})
			}
		}
	}
	// A day's money in comes before what was spent that day, and accepting what
	// was overspent after both.
	rank := func(s step) int {
		switch {
		case s.overspent:
			return 2
		case s.cents < 0:
			return 1
		}
		return 0
	}
	slices.SortStableFunc(steps, func(a, b step) int {
		if d := compareDates(a.on, b.on); d != 0 {
			return d
		}
		return rank(a) - rank(b)
	})
	for i := range slices.Backward(steps) {
		left -= steps[i].cents
		steps[i].before = left
	}
	return steps
}

// givenUp suggests putting back what a pocket gave up for overspending that is
// smaller or gone since.
func (c *calculation) givenUp(bank AccountState) {
	too := map[int64]int64{}
	for _, s := range c.outside(bank) {
		switch {
		case s.pocket == 0 || s.fill || s.release || s.on < c.today.AddMonths(-1).MonthStart():
		case s.overspent:
			too[s.pocket] += max(0, s.cents-max(0, -s.before))
		case s.cents < 0:
			too[s.pocket] = max(0, too[s.pocket]+s.cents)
		}
	}
	left := bank.unassigned()
	for _, a := range c.p.Accounts {
		if cents := min(too[a.ID], left); cents > 0 {
			left -= cents
			c.warn(Notice{Code: CodePocketGaveTooMuch, AccountID: a.ID, AmountCents: cents},
				"%s gave up %s for overspending that is smaller or gone since: move it back in", c.nameOf(a.ID), money(cents))
		}
	}
}
