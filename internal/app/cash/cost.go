package cash

import "slices"

// months is how many months apart a payment falls, at least one.
func (e Every) months() int {
	switch e.Unit {
	case Weeks:
		return max(1, e.Count*7*12/365)
	case Years:
		return 12 * e.Count
	}
	return e.Count
}

// rarerThan reports whether a payment comes every so many months or less often.
func (e Every) rarerThan(months int) bool {
	if e.Unit == Weeks {
		return e.Count*7*12 >= months*365
	}
	return e.months() >= months
}

// perYear is how many times a year a payment falls, as a fraction.
func (e Every) perYear() (times, over int64) {
	switch e.Unit {
	case Weeks:
		return 52, int64(e.Count)
	case Years:
		return 1, int64(e.Count)
	}
	return 12, int64(e.Count)
}

func (e Every) valid() bool {
	return e.Count >= 1 && e.Count <= 120 && slices.Contains([]Unit{Weeks, Months, Years}, e.Unit)
}

// dueDates are the dates a cost's rule gives, up to a day.
func dueDates(cost PlannedCost, to Date) []Date {
	if cost.EndsOn != "" && cost.EndsOn < to {
		to = cost.EndsOn
	}
	var dates []Date
	day := cost.FirstDueOn.Time().Day()
	for n := 0; ; n++ {
		date := cost.FirstDueOn
		if n > 0 {
			switch {
			case cost.Every == nil:
				return dates
			case cost.Every.Unit == Weeks:
				date = date.AddDays(7 * n * cost.Every.Count)
			default:
				date = dayOfMonth(date.AddMonths(n*cost.Every.months()), day)
			}
		}
		if date > to {
			return dates
		}
		dates = append(dates, date)
	}
}

func isDue(cost PlannedCost, date Date) bool { return slices.Contains(dueDates(cost, date), date) }

// occurrences merges derived due dates with touched ones. A moved date may bring
// an occurrence in from beyond the range.
func occurrences(cost PlannedCost, to Date) []Occurrence {
	touched := map[Date]Occurrence{}
	for _, o := range cost.Occurrences {
		touched[o.DueOn] = o
	}
	out := []Occurrence{}
	for _, date := range dueDates(cost, to) {
		o, ok := touched[date]
		if !ok {
			o = Occurrence{DueOn: date, Status: Expected}
		}
		delete(touched, date)
		out = append(out, o)
	}
	for _, o := range touched {
		// What was paid stays history even if the rule changed. An unpaid row
		// survives only if its date still belongs to the rule.
		if len(o.Payments) > 0 || (o.MovedTo != "" && o.MovedTo <= to && isDue(cost, o.DueOn)) {
			out = append(out, o)
		}
	}
	slices.SortFunc(out, func(a, b Occurrence) int { return compareDates(a.DueOn, b.DueOn) })
	return out
}

// amountOf is what an occurrence comes to.
func amountOf(cost PlannedCost, o Occurrence) int64 {
	if o.AmountCents != nil {
		return *o.AmountCents
	}
	return cost.PriceOn(o.DueOn)
}

// DueIn is what a repeating payment takes from the budget of a month, and the
// first date it is due in it.
func DueIn(cost PlannedCost, month Date) (cents int64, first Date) {
	if !cost.Repeats() {
		return 0, ""
	}
	for _, o := range occurrences(cost, month.MonthEnd()) {
		if o.DueOn.AddMonths(cost.BudgetMonthOffset) != month.MonthStart() || o.Status == Skipped {
			continue
		}
		if first == "" {
			first = o.DueOn
		}
		cents += amountOf(cost, o)
	}
	return cents, first
}
