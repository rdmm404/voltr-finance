package cash

import (
	"slices"
	"time"
)

// A pattern date this close to a stored pay is that same pay, moved.
var patternTolerance = map[Frequency]int{Weekly: 3, Biweekly: 6, Semimonthly: 6, Monthly: 13}

type datedPay struct {
	Paycheque
	// beforeAnchor dates only count towards which pay of the month one is.
	beforeAnchor bool
}

// pays merges stored pays with those the pattern derives, sorted by payday. It
// covers whole months around the range so pay-of-month numbers are right.
func pays(source IncomeSource, from, to Date) []datedPay {
	var out []datedPay
	taken := map[Date]bool{}
	dates := patternDates(source, from.MonthStart().AddMonths(-1), to.MonthEnd().AddMonths(1).MonthEnd())

	// Within a loaded calendar, the calendar alone says when pay comes.
	var first, last Date
	for _, row := range source.Paycheques {
		if row.Origin == OriginSchedule {
			if first == "" || row.PayOn < first {
				first = row.PayOn
			}
			last = max(last, row.PayOn)
		}
	}
	// Each stored pay stands for at most one pattern date: the nearest.
	rows := slices.Clone(source.Paycheques)
	slices.SortFunc(rows, func(a, b Paycheque) int { return compareDates(a.PayOn, b.PayOn) })
	for _, row := range rows {
		best, bestGap := Date(""), patternTolerance[source.Frequency]+1
		for _, date := range dates {
			gap := DaysBetween(row.PayOn, date)
			gap = max(gap, -gap)
			if !taken[date] && gap < bestGap {
				best, bestGap = date, gap
			}
		}
		if best != "" {
			taken[best] = true
		}
		if row.ReceivedOn == "" && source.EndsOn != "" && row.PayOn > source.EndsOn {
			continue
		}
		out = append(out, datedPay{Paycheque: row})
	}
	for _, date := range dates {
		if taken[date] || (first != "" && date >= first && date <= last) || (source.EndsOn != "" && date > source.EndsOn) {
			continue
		}
		out = append(out, datedPay{Paycheque: Paycheque{PayOn: date, Origin: OriginManual}, beforeAnchor: date < source.AnchorOn})
	}
	slices.SortFunc(out, func(a, b datedPay) int { return compareDates(a.PayOn, b.PayOn) })
	return out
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

// patternDates extends the pattern both ways from the anchor.
func patternDates(source IncomeSource, from, to Date) []Date {
	var dates []Date
	add := func(date Date) {
		if date >= from && date <= to {
			dates = append(dates, date)
		}
	}
	switch source.Frequency {
	case Weekly, Biweekly:
		step := 7
		if source.Frequency == Biweekly {
			step = 14
		}
		offset := DaysBetween(source.AnchorOn, from) / step
		for date := source.AnchorOn.AddDays((offset - 1) * step); date <= to; date = date.AddDays(step) {
			add(date)
		}
	case Semimonthly, Monthly:
		for month := from.MonthStart(); month <= to; month = month.AddMonths(1) {
			a := dayOfMonth(month, source.AnchorOn.Time().Day())
			add(a)
			if source.Frequency == Semimonthly {
				if b := dayOfMonth(month, source.SecondDay); b != a {
					add(b)
				}
			}
		}
	}
	slices.Sort(dates)
	return dates
}

// dayOfMonth clamps, so the 31st means the last day of a shorter month.
func dayOfMonth(month Date, day int) Date {
	start := month.Time()
	last := start.AddDate(0, 1, -1).Day()
	return Date(start.AddDate(0, 0, min(day, last)-1).Format(time.DateOnly))
}

func compareDates(a, b Date) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}
