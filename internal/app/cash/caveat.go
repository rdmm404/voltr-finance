package cash

import "time"

// Caveat is a warning that could move the figures, saying which way, or "" if
// it could not.
func (p Position) Caveat(warning Notice) string {
	switch warning.Code {
	case CodeSetAsideUnsure, CodeAssumedPayment, CodeCardClosed:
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
	case CodePayMayHaveLanded, CodeCreditSinceBalance, CodePaidAccountUnknown:
		return "high"
	case CodeMayBePaid, CodePossibleDuplicate, CodeSameDay, CodePaidFromClosed:
		return "low"
	case CodePayWaiting:
		// Counted as still coming, unless it is so late in the month that it is not.
		if p.Today.AddDays(1).MonthStart() == p.Today.MonthStart() {
			return "high"
		}
		return "low"
	case CodeBalancesApart:
		// A card paid between the two snapshots: high if the card's is the later one.
		var chequing, card time.Time
		for _, a := range p.Accounts {
			switch {
			case a.Balance == nil:
			case a.ID == warning.AccountID:
				card = a.Balance.AsOf
			case a.Kind == Chequing:
				chequing = a.Balance.AsOf
			}
		}
		if card.After(chequing) {
			return "high"
		}
		return "low"
	}
	return ""
}
