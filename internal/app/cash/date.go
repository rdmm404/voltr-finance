package cash

import (
	"time"
	_ "time/tzdata" // the production image has no zoneinfo
)

var toronto = func() *time.Location {
	location, err := time.LoadLocation("America/Toronto")
	if err != nil {
		panic(err)
	}
	return location
}()

// Date is a calendar day as YYYY-MM-DD, so ordinary comparison orders it. Empty means none.
type Date string

// DateOf is the Toronto calendar day of an instant.
func DateOf(t time.Time) Date { return Date(t.In(toronto).Format(time.DateOnly)) }

// Time is the day at UTC midnight, for arithmetic and for database DATE values.
func (d Date) Time() time.Time {
	t, _ := time.Parse(time.DateOnly, string(d))
	return t
}

func (d Date) AddDays(n int) Date { return Date(d.Time().AddDate(0, 0, n).Format(time.DateOnly)) }

func (d Date) MonthStart() Date {
	if d == "" {
		return ""
	}
	return d[:8] + "01"
}

func (d Date) AddMonths(n int) Date {
	return Date(d.MonthStart().Time().AddDate(0, n, 0).Format(time.DateOnly))
}

func (d Date) MonthEnd() Date { return d.AddMonths(1).AddDays(-1) }

// DaysBetween counts the days from one date to another, negative if to is earlier.
func DaysBetween(from, to Date) int { return int(to.Time().Sub(from.Time()).Hours() / 24) }

// Noon is the instant stored when only the day of something is known.
func Noon(d Date) time.Time {
	t := d.Time()
	return time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, toronto)
}

// StartOfDay is 00:00:00 on d in Toronto.
func StartOfDay(d Date) time.Time {
	t := d.Time()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, toronto)
}

// EndOfDay is the last microsecond of d in Toronto (23:59:59.999999, matching
// PostgreSQL timestamptz precision).
func EndOfDay(d Date) time.Time {
	return StartOfDay(d.AddDays(1)).Add(-time.Microsecond)
}

// dayOnly reports an instant that says which day and no more: noon, as this code
// stores a day, or midnight, as transactions are often logged, both Toronto.
func dayOnly(t time.Time) bool {
	local := t.In(toronto)
	hour, minute, second := local.Clock()
	return (hour == 0 || hour == 12) && minute == 0 && second == 0 && local.Nanosecond() == 0
}

// moment splits an instant into its day and, unless only the day is known, the
// instant itself.
func moment(t time.Time) (Date, *time.Time) {
	if dayOnly(t) {
		return DateOf(t), nil
	}
	return DateOf(t), &t
}

// Exact is the instant, or nil when it only says which day.
func Exact(t time.Time) *time.Time {
	_, at := moment(t)
	return at
}

// Valid reports whether d is a real calendar day.
func (d Date) Valid() bool {
	_, err := time.Parse(time.DateOnly, string(d))
	return err == nil
}

// ParseMonth reads a month like 2027-03 as its first day.
func ParseMonth(value string) (Date, bool) {
	first := Date(value + "-01")
	return first, first.Valid()
}
