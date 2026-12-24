package cash

import "slices"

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
			if cost.EveryMonths == nil {
				break
			}
			date = dayOfMonth(cost.FirstDueOn.AddMonths(n**cost.EveryMonths), day)
		}
		if date > to {
			break
		}
		dates = append(dates, date)
	}
	return dates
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
		if o.Status == Paid || (o.MovedTo != "" && o.MovedTo <= to && isDue(cost, o.DueOn)) {
			out = append(out, o)
		}
	}
	slices.SortFunc(out, func(a, b Occurrence) int { return compareDates(a.DueOn, b.DueOn) })
	return out
}
