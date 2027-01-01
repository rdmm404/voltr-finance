package postgres

import (
	"errors"
	"math"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"rdmm404/voltr-finance/internal/app/cash"
)

// Numeric is an amount in cents as NUMERIC(12,2).
func Numeric(value *int64) pgtype.Numeric {
	if value == nil {
		return pgtype.Numeric{}
	}
	return pgtype.Numeric{Int: big.NewInt(*value), Exp: -2, Valid: true}
}

// Cents converts a NUMERIC(12,2) without going through floating point.
func Cents(n pgtype.Numeric) (int64, error) {
	if !n.Valid || n.NaN || n.Int == nil {
		return 0, errors.New("invalid amount")
	}
	value := n.Int.Int64()
	for exp := n.Exp + 2; exp != 0; {
		if exp > 0 {
			value, exp = value*10, exp-1
		} else {
			value, exp = value/10, exp+1
		}
	}
	return value, nil
}

// Money collects the first conversion error across many rows.
type Money struct{ Err error }

func (m *Money) Cents(n pgtype.Numeric) int64 {
	value, err := Cents(n)
	if m.Err == nil {
		m.Err = err
	}
	return value
}

func (m *Money) Optional(n pgtype.Numeric) *int64 {
	if !n.Valid {
		return nil
	}
	value := m.Cents(n)
	return &value
}

// RoundCents reads the transaction column, which is a float.
func RoundCents(amount float32) int64 { return int64(math.Round(float64(amount) * 100)) }

func Day(d pgtype.Date) cash.Date {
	if !d.Valid {
		return ""
	}
	return cash.Date(d.Time.Format(time.DateOnly))
}

func Date(d cash.Date) pgtype.Date { return pgtype.Date{Time: d.Time(), Valid: d != ""} }

func Moment(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}

func Instant(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *t, Valid: true}
}
