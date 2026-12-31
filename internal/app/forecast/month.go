package forecast

import (
	"fmt"
	"math"
	"time"
)

// Cents is an amount of money.
type Cents int64

func (c Cents) dollars() float64 { return float64(c) / 100 }

func toCents(dollars float64) Cents { return Cents(math.Round(dollars * 100)) }

// Month is a calendar month. The zero value means "never" in results and
// "unset" in inputs.
type Month struct {
	Year  int
	Month time.Month
}

// MarshalText writes "2006-01", or nothing for the zero month.
func (m Month) MarshalText() ([]byte, error) {
	if m.IsZero() {
		return []byte{}, nil
	}
	return []byte(m.first().Format(monthLayout)), nil
}

// String is "2006-01", or empty for the zero month.
func (m Month) String() string {
	text, _ := m.MarshalText()
	return string(text)
}

// UnmarshalText reads what MarshalText writes.
func (m *Month) UnmarshalText(text []byte) error {
	if len(text) == 0 {
		*m = Month{}
		return nil
	}
	date, err := time.Parse(monthLayout, string(text))
	if err != nil {
		return fmt.Errorf("month %q is not YYYY-MM", text)
	}
	*m = MonthOf(date)
	return nil
}

func (in Input) startDate() time.Time {
	return in.Start.first().AddDate(0, 0, max(1, in.StartDay)-1)
}

// firstShare is the part of the first month still to come.
func (in Input) firstShare() float64 {
	days := in.Start.days()
	return float64(days-max(1, in.StartDay)+1) / float64(days)
}

const monthLayout = "2006-01"

// MonthOf returns the calendar month holding date.
func MonthOf(date time.Time) Month { return Month{Year: date.Year(), Month: date.Month()} }

// IsZero reports whether m is unset.
func (m Month) IsZero() bool { return m == Month{} }

// Add returns the month n months after m.
func (m Month) Add(n int) Month {
	i := m.ordinal() + n
	year := i / 12
	month := i % 12
	if month < 0 {
		month += 12
		year--
	}
	return Month{Year: year, Month: time.Month(month + 1)}
}

// Sub returns the number of months from o to m.
func (m Month) Sub(o Month) int { return m.ordinal() - o.ordinal() }

// Before reports whether m is earlier than o.
func (m Month) Before(o Month) bool { return m.ordinal() < o.ordinal() }

func (m Month) ordinal() int { return m.Year*12 + int(m.Month) - 1 }

func (m Month) days() int { return m.first().AddDate(0, 1, -1).Day() }

func (m Month) first() time.Time { return time.Date(m.Year, m.Month, 1, 0, 0, 0, 0, time.UTC) }
