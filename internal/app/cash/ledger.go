package cash

import (
	"maps"
	"slices"
	"time"
)

// entry is one movement on one account.
type entry struct {
	on    Date
	at    *time.Time // nil when only the day is known
	cents int64      // added to the balance; on cards, to what is owed
	// early is set when the money may have left before on, but not before early.
	early Date
	what  string // for a person: "$12.00 for lunch"
}

// flow is money in or out of a pocket, as far as the pocket had it.
type flow struct {
	on        Date
	cents     int64
	fill      bool // put in by a pay
	release   bool // it paid the cost the pocket is for
	overspent bool // given up because too much was spent
}

// Settle works out the balance of every account in a snapshot, and how each
// stands against its last bank check.
func Settle(in *Snapshot, now time.Time) {
	c := newCalculation(*in, now)
	c.match()
	c.settle()
	in.Accounts = c.p.Accounts
}

// follows reports whether something happened after a reading was taken. tie is
// true when only the day is known and it is the reading's day.
func follows(r Reading, on Date, at *time.Time) (after, tie bool) {
	if day := DateOf(r.AsOf); at == nil || on != day {
		return on > day, on == day
	}
	return at.After(r.AsOf), false
}

// settle adds up each account; one with pockets holds what they hold too. What
// names an account by its day alone, on the day the account was opened, came after
// the opening: saying the account is how one says so.
func (c *calculation) settle() {
	c.covering = map[int64][]int64{}
	c.moves, c.flows, c.recorded = map[int64][]entry{}, map[int64][]flow{}, map[int64]int64{}
	early := Date("")
	add := func(id *int64, on Date, at *time.Time, cents int64, ifTied bool, what string) (tie bool) {
		pocket, account := c.holder(id)
		if account == nil {
			return false
		}
		opening := account.Opening()
		if opening == nil || cents == 0 {
			return false
		}
		after, tie := follows(*opening, on, at)
		if after || (tie && ifTied) {
			c.moves[account.ID] = append(c.moves[account.ID], entry{on: on, at: at, cents: cents, early: early, what: what})
			if pocket != nil {
				c.flows[pocket.ID] = append(c.flows[pocket.ID], flow{on: on, cents: cents})
			}
		}
		return tie
	}
	spend := func(id *int64, cents int64) int64 {
		if _, account := c.holder(id); account != nil && account.Kind == Card {
			return cents // more is owed
		}
		return -cents
	}

	for _, t := range c.in.Transactions {
		on, at := moment(t.At)
		// A cost budgeted in the month after it is due is often logged under a day
		// of that month: rent of the 31st under the 1st. It may have left earlier.
		if d := c.pays[t.ID]; d != nil && d.cost.BudgetMonthOffset != 0 && d.item.Date < on {
			early = d.item.Date.AddDays(-matchDays)
		}
		what := money(t.AmountCents)
		if t.Description != "" {
			what += " for " + t.Description
		}
		add(t.AccountID, on, at, spend(t.AccountID, t.AmountCents), true, what)
		early = ""
		if pocket := c.releases(t); pocket != nil {
			c.flows[pocket.ID] = append(c.flows[pocket.ID], flow{on: on, cents: -t.AmountCents, release: true})
		}
	}
	for _, t := range c.in.Transfers {
		on, at := moment(t.At)
		out, from := c.holder(&t.FromAccountID)
		in, to := c.holder(&t.ToAccountID)
		if from != nil && from == to {
			// Within one account: the bank sees nothing.
			for _, side := range []struct {
				pocket *AccountState
				cents  int64
			}{{out, -t.AmountCents}, {in, t.AmountCents}} {
				if side.pocket != nil {
					c.flows[side.pocket.ID] = append(c.flows[side.pocket.ID], flow{on: on, cents: side.cents, fill: t.PaychequeID != nil,
						overspent: side.cents < 0 && t.Notes == Overspent})
				}
			}
			continue
		}
		add(&t.FromAccountID, on, at, spend(&t.FromAccountID, t.AmountCents), true, money(t.AmountCents)+" to "+c.nameOf(t.ToAccountID))
		add(&t.ToAccountID, on, at, spend(&t.ToAccountID, -t.AmountCents), true, "")
	}
	if chequing := c.chequing(); chequing != nil {
		for _, source := range c.in.Sources {
			for _, p := range source.Paycheques {
				if p.ReceivedAt == nil || p.ReceivedCents == nil {
					continue
				}
				if on, at := moment(*p.ReceivedAt); add(&chequing.ID, on, at, *p.ReceivedCents, false, "") {
					c.warn(Notice{Code: CodeSameDay, IncomeSourceID: source.ID, AccountID: chequing.ID, Date: p.PayOn},
						"%s pay arrived the day chequing was opened and is taken to be in the opening balance: give the time it landed if it is not", source.Name)
				}
			}
		}
	}

	for i := range c.p.Accounts {
		c.balance(&c.p.Accounts[i])
	}
	c.cover()
}

func (c *calculation) nameOf(id int64) string {
	accounts := slices.Clone(c.in.ClosedPockets)
	for _, a := range c.in.Accounts {
		accounts = append(accounts, a.Account)
	}
	if name := Names(accounts)[id]; name != "" {
		return name
	}
	return "another account"
}

// releases is the pocket a payment of a cost takes money out of: the cost's own,
// when its account or, for chequing, a card paid. A payment that names a pocket
// came out of that one.
func (c *calculation) releases(t Transaction) *AccountState {
	d := c.pays[t.ID]
	if d == nil || t.AmountCents <= 0 {
		return nil
	}
	pocket, bank := c.holder(d.cost.PocketID)
	if pocket == nil || bank == nil {
		return nil
	}
	if t.AccountID == nil {
		if bank.Kind == Chequing && t.AuthorID == c.in.UserID {
			return pocket
		}
		return nil
	}
	if named, payer := c.holder(t.AccountID); payer != nil && named == nil && (payer.ID == bank.ID || (payer.Kind == Card && bank.Kind == Chequing)) {
		return pocket
	}
	return nil
}

// replay is what a pocket should hold. Nothing comes out of it that was not in
// it: the rest came from outside the pocket. What went in on a day comes first.
func replay(flows []flow) (int64, []flow) {
	flows = slices.Clone(flows)
	slices.SortStableFunc(flows, func(a, b flow) int {
		if d := compareDates(a.on, b.on); d != 0 || (a.cents > 0) == (b.cents > 0) {
			return d
		}
		if a.cents > 0 {
			return -1
		}
		return 1
	})
	var total int64
	for i := range flows {
		flows[i].cents = max(flows[i].cents, -total)
		total += flows[i].cents
	}
	return total, slices.DeleteFunc(flows, func(f flow) bool { return f.cents == 0 })
}

// cover works out what is in each pocket. An account never has less than nothing
// outside its pockets: what is missing comes out of them, those for nothing that
// is due first, then the latest due. Nothing of that is recorded, so the next
// money in puts it back.
func (c *calculation) cover() {
	for i := range c.p.Accounts {
		bank := &c.p.Accounts[i]
		if bank.Kind == Pocket || bank.Balance == nil {
			continue
		}
		type held struct {
			*AccountState
			due Date
		}
		var pockets []held
		outside := bank.Balance.AmountCents
		for j := range c.p.Accounts {
			a := &c.p.Accounts[j]
			if a.ParentID == nil || *a.ParentID != bank.ID {
				continue
			}
			c.recorded[a.ID], c.flows[a.ID] = replay(c.flows[a.ID])
			a.Balance = &Balance{AccountID: a.ID, AmountCents: c.recorded[a.ID], AsOf: c.now}
			outside -= c.recorded[a.ID]
			pockets = append(pockets, held{a, c.pocketDue(a.ID)})
		}
		slices.SortStableFunc(pockets, func(a, b held) int {
			if (a.due == "") != (b.due == "") {
				if a.due == "" {
					return -1
				}
				return 1
			}
			return compareDates(b.due, a.due)
		})
		for _, p := range pockets {
			p.ShortCents = min(max(0, -outside), p.Balance.AmountCents)
			p.Balance.AmountCents -= p.ShortCents
			outside += p.ShortCents
			bank.PocketCents += p.Balance.AmountCents
			c.covering[bank.ID] = append(c.covering[bank.ID], p.ID)
		}
	}
}

// pocketDue is the next day something a pocket is for is due, or empty.
func (c *calculation) pocketDue(id int64) Date {
	first := Date("")
	for _, cost := range c.in.Costs {
		if cost.PocketID == nil || *cost.PocketID != id {
			continue
		}
		if next, ok := c.next(cost, ""); ok && (first == "" || next.on < first) {
			first = next.on
		}
	}
	return first
}

// holder is the account the bank knows an id by: for a pocket, the one it is in.
// pocket is set when the id is an open pocket.
func (c *calculation) holder(id *int64) (pocket, account *AccountState) {
	if i := slices.IndexFunc(c.in.ClosedPockets, func(a Account) bool { return id != nil && a.ID == *id }); i >= 0 {
		return nil, c.account(c.in.ClosedPockets[i].ParentID)
	}
	account = c.account(id)
	if account != nil && account.Kind == Pocket {
		return account, c.account(account.ParentID)
	}
	return nil, account
}

func (c *calculation) balance(a *AccountState) {
	a.Balance, a.LastCheck, a.DifferenceCents, a.SinceCheck, a.CheckDueOn, a.PocketCents, a.ShortCents = nil, nil, 0, 0, "", 0, 0
	if a.Kind == Pocket {
		return // once its account is settled
	}
	var last *Reading
	for i, r := range a.Readings {
		if !r.AsOf.After(c.now) && (last == nil || !r.AsOf.Before(last.AsOf)) {
			last = &a.Readings[i]
		}
	}
	if a.Kind == Investment {
		c.valued(a, last)
		return
	}
	opening := a.Opening()
	if opening == nil || opening.AsOf.After(c.now) {
		return
	}
	a.LastCheck = last
	a.CheckDueOn = DateOf(last.AsOf).AddDays(c.in.Settings.BankCheckEveryDays)
	total := opening.AmountCents
	atCheck := opening.AmountCents
	for _, r := range a.Readings {
		if r.AdjustmentCents != nil {
			total += *r.AdjustmentCents
			atCheck += *r.AdjustmentCents
		}
	}
	// Something known only by the day of the check may be on either side of it, so
	// it goes wherever the two agree best.
	var either []int64
	for _, e := range c.moves[a.ID] {
		total += e.cents
		switch after, tie := follows(*last, e.on, e.at); {
		case tie, after && e.early != "" && e.early <= DateOf(last.AsOf):
			either = append(either, e.cents)
		case !after:
			atCheck += e.cents
		}
	}
	a.Balance = &Balance{AccountID: a.ID, AmountCents: total, AsOf: c.now}
	if last.Kind == Check {
		a.DifferenceCents = closest(last.AmountCents-atCheck, either)
	}
	for _, t := range c.in.Transactions {
		if _, account := c.holder(t.AccountID); account != nil && account.ID == a.ID {
			on, at := moment(t.At)
			if after, _ := follows(*last, on, at); after || t.RecordedAt.After(last.AsOf) {
				a.SinceCheck++
			}
		}
	}
}

// valued is an investment: its last typed value and what was moved in or out
// since.
func (c *calculation) valued(a *AccountState, last *Reading) {
	if last == nil {
		return
	}
	a.LastCheck = last
	total := last.AmountCents
	for _, t := range c.in.Transfers {
		sign := int64(0)
		switch a.ID {
		case t.ToAccountID:
			sign = 1
		case t.FromAccountID:
			sign = -1
		}
		on, at := moment(t.At)
		if after, tie := follows(*last, on, at); after || (tie && t.RecordedAt.After(last.RecordedAt)) {
			total += sign * t.AmountCents
		}
	}
	a.Balance = &Balance{AccountID: a.ID, AmountCents: total, AsOf: last.AsOf}
}

// closest is what is left of a difference once the best choice of the amounts
// is taken out of it.
func closest(difference int64, amounts []int64) int64 {
	left := map[int64]bool{difference: true}
	for _, amount := range amounts {
		if len(left) > 1<<12 {
			break
		}
		for _, value := range slices.Collect(maps.Keys(left)) {
			left[value-amount] = true
		}
	}
	best := difference
	for value := range left {
		if a, b := max(value, -value), max(best, -best); a < b || (a == b && value > best) {
			best = value
		}
	}
	return best
}

// account is an open account by id.
func (c *calculation) account(id *int64) *AccountState {
	if id == nil {
		return nil
	}
	i := slices.IndexFunc(c.p.Accounts, func(a AccountState) bool { return a.ID == *id })
	if i < 0 {
		return nil
	}
	return &c.p.Accounts[i]
}

func (c *calculation) chequing() *AccountState {
	i := slices.IndexFunc(c.p.Accounts, func(a AccountState) bool { return a.Kind == Chequing })
	if i < 0 {
		return nil
	}
	return &c.p.Accounts[i]
}
