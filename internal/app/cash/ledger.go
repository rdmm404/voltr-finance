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

// settle adds up each account. What names an account by its day alone, on the
// day the account was opened, came after the opening: saying the account is how
// one says so.
func (c *calculation) settle() {
	c.moves = map[int64][]entry{}
	early := Date("")
	add := func(account *AccountState, on Date, at *time.Time, cents int64, ifTied bool) (tie bool) {
		opening := account.Opening()
		if opening == nil || cents == 0 {
			return false
		}
		after, tie := follows(*opening, on, at)
		if after || (tie && ifTied) {
			c.moves[account.ID] = append(c.moves[account.ID], entry{on: on, at: at, cents: cents, early: early})
		}
		return tie
	}
	spend := func(account *AccountState, cents int64) int64 {
		if account.Kind == Card {
			return cents // more is owed
		}
		return -cents
	}

	for _, t := range c.in.Transactions {
		a := c.account(t.AccountID)
		if a == nil {
			continue
		}
		on, at := moment(t.At)
		// A cost budgeted in the month after it is due is often logged under a day
		// of that month: rent of the 31st under the 1st. It may have left earlier.
		if d := c.pays[t.ID]; d != nil && d.cost.BudgetMonthOffset != 0 && d.item.Date < on {
			early = d.item.Date.AddDays(-matchDays)
		}
		add(a, on, at, spend(a, t.AmountCents), true)
		early = ""
	}
	for _, t := range c.in.Transfers {
		on, at := moment(t.At)
		if a := c.account(&t.FromAccountID); a != nil {
			add(a, on, at, spend(a, t.AmountCents), true)
		}
		if a := c.account(&t.ToAccountID); a != nil {
			add(a, on, at, spend(a, -t.AmountCents), true)
		}
	}
	if chequing := c.chequing(); chequing != nil {
		for _, source := range c.in.Sources {
			for _, p := range source.Paycheques {
				if p.ReceivedAt == nil || p.ReceivedCents == nil {
					continue
				}
				if on, at := moment(*p.ReceivedAt); add(chequing, on, at, *p.ReceivedCents, false) {
					c.warn(Notice{Code: CodeSameDay, IncomeSourceID: source.ID, AccountID: chequing.ID, Date: p.PayOn},
						"%s pay arrived the day chequing was opened and is taken to be in the opening balance: give the time it landed if it is not", source.Name)
				}
			}
		}
	}

	for i := range c.p.Accounts {
		c.balance(&c.p.Accounts[i])
	}
}

func (c *calculation) balance(a *AccountState) {
	a.Balance, a.LastCheck, a.DifferenceCents, a.SinceCheck, a.CheckDueOn = nil, nil, 0, 0, ""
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
	a.CheckDueOn = DateOf(last.AsOf).AddDays(c.in.Settings.CheckDays)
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
		if t.AccountID != nil && *t.AccountID == a.ID {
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
