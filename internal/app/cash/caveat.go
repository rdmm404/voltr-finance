package cash

import "slices"

// Caveat is a warning that could move the figures, saying which way, or "" if
// it could not.
func (p Position) Caveat(warning Notice) string {
	if direction := p.Direction(warning); direction != "" {
		return "May be " + direction + ": " + warning.Message
	}
	return ""
}

// Direction says which way a warning could move the figures, "high" or "low",
// or "" if it could not.
func (p Position) Direction(warning Notice) string {
	switch warning.Code {
	case CodePayMayHaveLanded, CodeOpeningDay:
		return "high"
	case CodeMayBePaid, CodePartlyPaid, CodeSameDay, CodeNoAccount, CodeCardPaymentMissed:
		return "low"
	case CodePayWaiting:
		// Counted as still coming, unless it is so late in the month that it is not.
		if p.Today.AddDays(1).MonthStart() == p.Today.MonthStart() {
			return "high"
		}
		return "low"
	case CodeDifference:
		// The figures use what is logged, not what the bank showed.
		for _, a := range p.Accounts {
			switch {
			case a.ID != warning.AccountID:
			case !a.spends():
				// Less in savings than logged may leave a cost short.
				if warning.AmountCents < 0 && slices.ContainsFunc(p.SavedForBills, func(b SavedBill) bool { return !b.InChequing && b.SavedCents > 0 && p.within(*b.AccountID, a.ID) }) {
					return "high"
				}
			case (a.Kind == Card) == (warning.AmountCents > 0):
				return "high"
			default:
				return "low"
			}
		}
	}
	return ""
}

// within reports an account that is another one or a pocket of it.
func (p Position) within(id, account int64) bool {
	return id == account || slices.ContainsFunc(p.Accounts, func(a AccountState) bool { return a.ID == id && a.ParentID != nil && *a.ParentID == account })
}
