package httpapi

import (
	"time"

	appcash "rdmm404/voltr-finance/internal/app/cash"
)

// BareDate reports whether an instant is exactly midnight UTC, which clients send
// when they know only the date, and returns that date. Read as an instant it
// would be the evening before in Toronto.
func BareDate(t time.Time) (appcash.Date, bool) {
	_, offset := t.Zone()
	hour, minute, second := t.Clock()
	if offset != 0 || hour != 0 || minute != 0 || second != 0 || t.Nanosecond() != 0 {
		return "", false
	}
	return appcash.Date(t.Format(time.DateOnly)), true
}
