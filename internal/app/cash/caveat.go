package cash

// Caveat is a warning that could move the figures, saying which way, or "" if
// it could not.
func (p Position) Caveat(warning Notice) string {
	switch warning.Code {
	case CodeSetAsideUnsure, CodeAssumedPayment:
		return warning.Message // says so itself
	}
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
	case CodeMayBePaid, CodePossibleDuplicate, CodeSameDay, CodeNoAccount, CodeCardPaymentMissed:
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
			case a.ID != warning.AccountID || !a.spends():
			case (a.Kind == Card) == (warning.AmountCents > 0):
				return "high"
			default:
				return "low"
			}
		}
	}
	return ""
}
