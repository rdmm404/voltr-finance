package cash

import "time"

// valueSlack is how many days from a day an investment's value still speaks for it.
const valueSlack = 3

// BalanceOn is what an account held at the end of a day, if that is known.
// Settle, or Calculate, need not have run.
func BalanceOn(in Snapshot, accountID int64, day Date, now time.Time) (int64, bool) {
	c := newCalculation(in, now)
	c.match()
	c.settle()
	a := c.account(&accountID)
	if a == nil {
		return 0, false
	}
	if a.Kind == Investment {
		best, gap := (*Reading)(nil), valueSlack+1
		for i, r := range a.Readings {
			if g := distance(DateOf(r.AsOf), day); g <= gap && g <= valueSlack {
				best, gap = &a.Readings[i], g
			}
		}
		if best == nil {
			return 0, false
		}
		return best.AmountCents, true
	}
	opening := a.Opening()
	if opening == nil || DateOf(opening.AsOf) > day || in.CompleteThrough < day {
		return 0, false
	}
	total := opening.AmountCents
	for _, r := range a.Readings {
		if r.AdjustmentCents != nil && DateOf(r.AsOf) <= day {
			total += *r.AdjustmentCents
		}
	}
	for _, e := range c.moves[a.ID] {
		if e.on <= day {
			total += e.cents
		}
	}
	return total, true
}

// DuePays are a source's paydays from one day through another, each with
// whatever has been recorded about it.
func DuePays(source IncomeSource, from, to Date) []Paycheque {
	var out []Paycheque
	for _, p := range pays(source, from, to) {
		if p.PayOn >= from && p.PayOn <= to && !p.beforeAnchor {
			out = append(out, p.Paycheque)
		}
	}
	return out
}
