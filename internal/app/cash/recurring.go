package cash

import (
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	soonDays = 7
	lateDays = 3
)

// words reads a statement line the way a person would: letters and digits,
// lower case, one space between words.
func words(text string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " ")
}

// calledIt reports whether a transaction carries one of a payment's names, as
// whole words.
func calledIt(cost PlannedCost, t Transaction) bool {
	text := " " + words(t.Description) + " "
	for _, name := range append([]string{cost.Name}, cost.Statement...) {
		if name = words(name); name != "" && strings.Contains(text, " "+name+" ") {
			return true
		}
	}
	return false
}

// within reports an amount no more than percent away from what was expected.
func within(amount, expected, percent int64) bool {
	off := amount - expected
	return max(off, -off)*100 <= expected*percent
}

type PaymentState string

const (
	StatePaid     PaymentState = "paid"
	StateDueSoon  PaymentState = "due_soon"
	StateLate     PaymentState = "late"
	StateUnknown  PaymentState = "unknown" // past due, and transactions are not logged that far
	StatePartly   PaymentState = "partly_paid"
	StateUpcoming PaymentState = "upcoming"
	StateEnded    PaymentState = "ended"
)

// RecurringItem is a bill or subscription as it stands today.
type RecurringItem struct {
	PlannedCost
	State PaymentState `json:"state"`
	// PriceCents is the price of the next payment, or of the last one.
	PriceCents int64 `json:"priceCents"`
	NextDueOn  Date  `json:"nextDueOn,omitempty"`
	// DueOn is the payment a late, unknown or partly paid state is about, and
	// PaidSoFar what has been paid of it.
	DueOn      Date       `json:"dueOn,omitempty"`
	PaidSoFar  int64      `json:"paidSoFarCents,omitempty"`
	LastPaidOn Date       `json:"lastPaidOn,omitempty"`
	LastPaid   int64      `json:"lastPaidCents,omitempty"`
	MonthCents int64      `json:"perMonthCents"`
	YearCents  int64      `json:"perYearCents"`
	Saved      *SavedBill `json:"saved,omitempty"`
	// NoBudgetLine is a category no line of this month's budget covers, so the
	// payment is counted as a planned cost.
	NoBudgetLine bool `json:"noBudgetLine,omitempty"`
}

// Recurring lists every bill and subscription with its state.
func Recurring(in Snapshot, now time.Time) []RecurringItem {
	c := newCalculation(in, now)
	c.match()
	c.settle()
	c.budgetLines()
	c.savings()
	out := []RecurringItem{}
	for _, cost := range in.Costs {
		if !cost.Repeats() {
			continue
		}
		item := RecurringItem{PlannedCost: cost}
		var late *due
		for _, d := range c.dues {
			if d.cost.ID != cost.ID {
				continue
			}
			switch {
			case d.item.Status == Paid:
				if d.item.PaidOn >= item.LastPaidOn {
					item.LastPaidOn, item.LastPaid = d.item.PaidOn, d.item.PaidCents
				}
			case d.item.Status == Expected && d.item.Date < c.today:
				late = d
			}
		}
		next, o, ok := c.next(cost, c.today)
		if ok {
			item.NextDueOn, item.PriceCents = next, amountOf(cost, o)
		} else {
			item.PriceCents = cost.PriceOn(max(c.today, cost.FirstDueOn))
		}
		if late != nil {
			item.DueOn, item.PaidSoFar = late.item.Date, late.item.PaidCents
		}
		item.State = c.state(cost, late, next, ok, item.LastPaidOn != "")
		if times, over := cost.Every.perYear(); item.State != StateEnded {
			item.YearCents = item.PriceCents * times / over
			item.MonthCents = item.PriceCents * times / over / 12
		}
		for i, saved := range c.p.SavedForBills {
			if saved.PlannedCostID == cost.ID {
				item.Saved = &c.p.SavedForBills[i]
			}
		}
		item.NoBudgetLine = cost.CategoryID == nil || c.lineFor(cost.HouseholdID, cost.CategoryID) == nil
		out = append(out, item)
	}
	slices.SortStableFunc(out, func(a, b RecurringItem) int {
		if ended := (a.State == StateEnded); ended != (b.State == StateEnded) {
			if ended {
				return 1
			}
			return -1
		}
		if a.NextDueOn != b.NextDueOn && a.NextDueOn != "" && b.NextDueOn != "" {
			return compareDates(a.NextDueOn, b.NextDueOn)
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

func (c *calculation) state(cost PlannedCost, late *due, next Date, more, paid bool) PaymentState {
	switch {
	case late != nil && late.item.PaidCents > 0:
		return StatePartly
	case late != nil && c.isLate(late):
		return StateLate
	case late != nil && late.item.Date.AddDays(lateDays) <= c.today:
		return StateUnknown
	case late != nil:
		return StateDueSoon
	case !more && cost.EndsOn != "":
		return StateEnded
	case more && next <= c.today.AddDays(soonDays):
		return StateDueSoon
	case paid:
		return StatePaid
	}
	return StateUpcoming
}

// isLate is three days past due with every transaction to then logged and none
// of them the payment.
func (c *calculation) isLate(d *due) bool {
	deadline := d.item.Date.AddDays(lateDays)
	return deadline <= c.today && c.in.CompleteThrough >= deadline
}

// next is the first unpaid date of a repeating payment from a day on.
func (c *calculation) next(cost PlannedCost, from Date) (Date, Occurrence, bool) {
	to := max(from, cost.FirstDueOn).AddMonths(2*cost.Every.months() + 2)
	for _, o := range occurrences(cost, to) {
		date := o.DueOn
		if o.MovedTo != "" {
			date = o.MovedTo
		}
		status := o.Status
		for _, d := range c.dues {
			if d.cost.ID == cost.ID && d.o.DueOn == o.DueOn {
				status = d.item.Status
			}
		}
		if date >= from && status == Expected {
			return date, o, true
		}
	}
	return "", Occurrence{}, false
}

// savings works out what should be put by already for payments too rare for the
// month they fall in. Each month from the one the last was due in holds an equal
// share, so the whole is there the month before the next.
func (c *calculation) savings() {
	for _, cost := range c.in.Costs {
		if !cost.Repeats() || (cost.EndsOn != "" && cost.EndsOn < c.today) {
			continue
		}
		if payer := c.account(cost.PaidFromAccountID); !c.in.Settings.Saves(cost) || (payer != nil && !payer.spends()) {
			continue
		}
		on, o, ok := c.next(cost, c.today)
		if !ok {
			continue
		}
		start := on.AddMonths(-cost.Every.months())
		if cost.CreatedOn.MonthStart() > start {
			start = cost.CreatedOn.MonthStart()
		}
		months := monthsBetween(start, on)
		held := min(monthsBetween(start, c.today)+1, months)
		if months <= 0 || held <= 0 {
			continue // due this month: counted in full
		}
		bill := SavedBill{PlannedCostID: cost.ID, Name: cost.Name, DueOn: on, AmountCents: amountOf(cost, o), Counted: on <= c.horizon}
		bill.SavedCents = bill.AmountCents * int64(held) / int64(months)
		if !bill.Counted {
			c.p.Totals.SavedForBillsCents += bill.SavedCents
		}
		c.p.SavedForBills = append(c.p.SavedForBills, bill)
	}
}

// Saves reports whether money is put by for a payment ahead of time.
func (s Settings) Saves(cost PlannedCost) bool {
	if cost.SaveUp != nil {
		return *cost.SaveUp
	}
	return cost.Repeats() && cost.Every.rarerThan(s.SaveFromMonths)
}

func monthsBetween(from, to Date) int {
	a, b := from.Time(), to.Time()
	return (b.Year()-a.Year())*12 + int(b.Month()) - int(a.Month())
}

// spends reports an account that free to spend looks at.
func (a AccountState) spends() bool { return a.Kind == Chequing || a.Kind == Card }

// ---- suggestions ----

// Suggestion is a charge that looks like a bill or subscription nobody added.
type Suggestion struct {
	Name        string  `json:"name"`
	AmountCents int64   `json:"amountCents"`
	Varies      bool    `json:"varies,omitempty"`
	Every       Every   `json:"every"`
	LastOn      Date    `json:"lastOn"`
	NextDueOn   Date    `json:"nextDueOn"`
	Charges     int     `json:"charges"`
	CategoryID  *int64  `json:"categoryId,omitempty"`
	HouseholdID *int64  `json:"householdId,omitempty"`
	AccountID   *int64  `json:"accountId,omitempty"`
	IDs         []int64 `json:"transactionIds"`
}

// steps are the gaps a repeating charge may have, in days.
var steps = []struct {
	every     Every
	low, high int
	charges   int
}{
	{Every{1, Weeks}, 6, 8, 4},
	{Every{2, Weeks}, 13, 15, 4},
	{Every{1, Months}, 26, 35, 3},
	{Every{2, Months}, 56, 66, 3},
	{Every{3, Months}, 85, 97, 3},
	{Every{6, Months}, 175, 190, 3},
	{Every{1, Years}, 355, 375, 2},
}

// steadyPercent is how far apart the charges of a fixed price may be.
const steadyPercent = 10

// Suggest looks through the user's transactions for charges that repeat: the
// same name, steady gaps and about the same amount. It never adds anything.
func Suggest(in Snapshot, now time.Time) []Suggestion {
	today := DateOf(now)
	logged := Date("") // how far the user's records go
	groups := map[string][]Transaction{}
	for _, t := range in.Transactions {
		if t.AuthorID != in.UserID || DateOf(t.At) > today {
			continue
		}
		logged = max(logged, DateOf(t.At))
		if t.AmountCents <= 0 || slices.ContainsFunc(in.Costs, func(c PlannedCost) bool { return calledIt(c, t) }) {
			continue
		}
		if name := merchant(t.Description); name != "" {
			groups[name] = append(groups[name], t)
		}
	}
	out := []Suggestion{}
	add := func(group []Transaction) bool {
		s, ok := repeating(slices.Clone(group), logged)
		if ok {
			out = append(out, s)
		}
		return ok
	}
	// Statements cut a name short or add to it, so names that start alike are
	// tried as one first. One word is too little to go by.
	names := slices.Sorted(maps.Keys(groups))
	for i := 0; i < len(names); {
		n := i + 1
		if strings.Contains(names[i], " ") {
			for n < len(names) && strings.HasPrefix(names[n], names[i]) {
				n++
			}
		}
		var together []Transaction
		for _, name := range names[i:n] {
			together = append(together, groups[name]...)
		}
		if n == i+1 || !add(together) {
			for _, name := range names[i:n] {
				add(groups[name])
			}
		}
		i = n
	}
	slices.SortStableFunc(out, func(a, b Suggestion) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out
}

// merchant is a description without the numbers that change from one charge to
// the next, such as a month or a reference.
func merchant(description string) string {
	var kept []string
	for _, word := range strings.Fields(words(description)) {
		if !strings.ContainsFunc(word, unicode.IsDigit) && !slices.Contains(monthNames, word) {
			kept = append(kept, word)
		}
	}
	return strings.Join(kept, " ")
}

var monthNames = strings.Fields("jan january feb february mar march apr april may jun june jul july aug august " +
	"sep sept september oct october nov november dec december")

// repeating looks at the latest charges of a group that are about as large as the
// last one. One that was entered twice counts once, and one that was never
// entered leaves a double gap, which is fine now and then.
func repeating(group []Transaction, logged Date) (Suggestion, bool) {
	slices.SortStableFunc(group, func(a, b Transaction) int { return a.At.Compare(b.At) })
	last := group[len(group)-1]
	on := DateOf(last.At)
	for _, step := range steps {
		// One that has missed its turn has probably stopped.
		if DaysBetween(on, logged) > step.high+soonDays {
			continue
		}
		run := []Transaction{last}
		low, high, first := last.AmountCents, last.AmountCents, on
		charges, missed := 1, 0
		weekly := false
	back:
		for i := len(group) - 2; i >= 0; i-- {
			t := group[i]
			gap := DaysBetween(DateOf(t.At), first)
			if !within(t.AmountCents, last.AmountCents, matchPercent) {
				break
			}
			switch {
			case gap == 0:
			case gap >= step.low && gap <= step.high:
				charges++
			case step.every.Unit != Weeks && gap >= 2*step.low && gap <= 2*step.high:
				charges++
				missed++
			default:
				break back
			}
			run, first = append(run, t), DateOf(t.At)
			// The latest three say how it goes now; it may have changed since.
			if charges == 3 && gap > 0 {
				weekly = fourWeekly(first, on, 2+missed)
			}
			low, high = min(low, t.AmountCents), max(high, t.AmountCents)
		}
		// Meals out can fall at steady gaps too. What sets a bill apart is its
		// amount, so one that moves about has to go on for longer. Once a month or
		// a year is a pattern of its own, and may drift a little.
		needed, usual := step.charges, step.every.Unit != Weeks && step.every.Count == 1
		if low != high && !(usual && within(low, high, steadyPercent)) {
			needed *= 2
		}
		if charges < needed || 2*missed >= charges {
			continue
		}
		every := step.every
		if every == (Every{1, Months}) && weekly {
			every = Every{4, Weeks}
		}
		slices.Reverse(run)
		s := Suggestion{
			Name: sharedName(run), AmountCents: last.AmountCents, Varies: low != high,
			Every: every, LastOn: on, Charges: charges, CategoryID: last.CategoryID, HouseholdID: last.HouseholdID, AccountID: last.AccountID,
		}
		s.NextDueOn = dueDates(PlannedCost{FirstDueOn: on, Every: &every}, on.AddDays(400))[1]
		for _, t := range run {
			s.IDs = append(s.IDs, t.ID)
		}
		return s, true
	}
	return Suggestion{}, false
}

// fourWeekly tells a charge every four weeks from a monthly one by where that
// many gaps have led. It has to fit clearly better, since a monthly charge can
// move a day or two around a weekend.
func fourWeekly(first, last Date, gaps int) bool {
	weeks := DaysBetween(first.AddDays(28*gaps), last)
	months := DaysBetween(dayOfMonth(first.AddMonths(gaps), first.Time().Day()), last)
	return 2*max(weeks, -weeks) < max(months, -months)
}

// sharedName is the longest run of words in every one of these descriptions, as
// the last one writes them, so that the next charge will carry it too.
func sharedName(charges []Transaction) string {
	split := func(text string) []string {
		return strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	}
	last := split(charges[len(charges)-1].Description)
	for size := len(last); size > 0; size-- {
		for at := 0; at+size <= len(last); at++ {
			name := strings.Join(last[at:at+size], " ")
			if merchant(name) != "" && !slices.ContainsFunc(charges, func(t Transaction) bool { return !calledIt(PlannedCost{Name: name}, t) }) {
				return name
			}
		}
	}
	return strings.TrimSpace(charges[len(charges)-1].Description)
}
