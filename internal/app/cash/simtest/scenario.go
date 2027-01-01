// Package simtest keeps the true state of a made-up household and, on each thing
// that happened, what its owner wrote down about it. It knows nothing about the
// implementation under test: the truth is computed from the proposal's rules.
package simtest

import (
	"fmt"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"
)

var Toronto = func() *time.Location {
	l, err := time.LoadLocation("America/Toronto")
	if err != nil {
		panic(err)
	}
	return l
}()

// Day is a calendar day (UTC midnight).
func Day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// DayOf is the Toronto day of an instant.
func DayOf(t time.Time) time.Time {
	y, m, d := t.In(Toronto).Date()
	return Day(y, m, d)
}

// At is an hour of a calendar day in Toronto.
func At(day time.Time, hour int) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), hour, 7, 0, 0, Toronto)
}

func MonthStart(d time.Time) time.Time { return Day(d.Year(), d.Month(), 1) }
func MonthEnd(d time.Time) time.Time   { return MonthStart(d).AddDate(0, 1, -1) }

func dayIn(month time.Time, day int) time.Time {
	return Day(month.Year(), month.Month(), min(day, MonthEnd(month).Day()))
}

func months(from, to time.Time) int {
	return (to.Year()-from.Year())*12 + int(to.Month()) - int(from.Month())
}

// Account names.
const (
	Chequing = "chequing"
	CardA    = "card A"
	CardB    = "card B"
	Savings  = "savings"
	Partner  = "partner" // money that is not the user's
)

// Categories. Misc is in no budget line.
const (
	NoCategory = iota
	Rent
	Food
	Bills
	Fun
	Misc
)

var categoryNames = []string{"-", "rent", "food", "bills", "fun", "misc"}

// Line is a budget line. Hand is the part set by hand; the bills due in a month
// come on top.
type Line struct {
	Category  int
	Household bool
	Hand      int64
}

// Cost is a one-off, or with Every or Weeks a bill.
type Cost struct {
	ID       int
	Name     string
	Cents    int64
	Exact    bool // the amount is known, and paid once its parts add up
	FirstDue time.Time
	Every    int // months
	Weeks    int
	Category int
	Offset   int // months from the due date to its budget
	PaidFrom string
	EndsOn   time.Time
	Moved    map[time.Time]time.Time
	Skipped  []time.Time
}

func (c Cost) Repeats() bool { return c.Every+c.Weeks > 0 }

// Dues are the due dates up to and including last.
func (c Cost) Dues(last time.Time) []time.Time {
	var out []time.Time
	if !c.EndsOn.IsZero() && c.EndsOn.Before(last) {
		last = c.EndsOn
	}
	for n := 0; ; n++ {
		due := c.FirstDue
		if c.Every > 0 {
			due = dayIn(MonthStart(c.FirstDue).AddDate(0, n*c.Every, 0), c.FirstDue.Day())
		} else {
			due = due.AddDate(0, 0, 7*n*c.Weeks)
		}
		if due.After(last) {
			return out
		}
		out = append(out, due)
		if !c.Repeats() {
			return out
		}
	}
}

func (c Cost) BudgetMonth(due time.Time) time.Time { return MonthStart(due).AddDate(0, c.Offset, 0) }

func (c Cost) skips(due time.Time) bool { return slices.ContainsFunc(c.Skipped, due.Equal) }

// when is the day a payment is due after any move.
func (c Cost) when(due time.Time) time.Time {
	if to, ok := c.Moved[due]; ok {
		return to
	}
	return due
}

type Config struct {
	Opened            time.Time        // the moment every account was opened
	Opening           map[string]int64 // what each then held or owed
	PaymentDays       map[string]int   // of the cards the person has
	Lines             []Line
	Costs             []Cost
	PayAnchor         time.Time
	PayEvery          int // days; 0 is monthly on the anchor's day
	PayCents          int64
	Cushion           int64
	UpcomingCostsDays int
	Midnight          bool // a day alone is written as midnight instead of noon
	NextBudget        bool // next month's budgets are made already
	Pocket            bool // all of savings is in one pocket of it
	RentByMonth       bool // rent is logged under the 1st of the month it is for
}

type Kind string

const (
	Spend     Kind = "spend"
	PayLands  Kind = "pay lands"
	CostPaid  Kind = "cost paid"
	Transfer  Kind = "transfer" // Account to To
	BankCheck Kind = "bank check"
	// PocketMove is money in or out of the pocket of a cost in chequing. Due is the
	// pay that put it in, if one did.
	PocketMove Kind = "pocket"
)

// Record is what was written down about an event.
type Record struct {
	At        time.Time // zero: nothing was
	DayOnly   bool      // without the time of day
	Cents     int64     // a wrong amount
	Account   string    // a wrong account
	NoAccount bool
	Unnamed   bool // a bill's payment without the bill's name
	Unmarked  bool // a one-off's payment logged but not linked to it
}

// Event is something that really happened.
type Event struct {
	ID       int
	Kind     Kind
	At       time.Time
	Cents    int64
	Account  string
	To       string
	Category int
	Cost     int
	Due      time.Time // of a cost, or a pay
	For      time.Time // the month something was bought for, when not its own
	Rec      Record
}

type Scenario struct {
	Config  Config
	Events  []Event
	Now     time.Time
	Waiting []time.Time // pays said just now not to have landed
	Faults  []string
}

func (s Scenario) Today() time.Time { return DayOf(s.Now) }

func (s Scenario) Horizon() time.Time {
	h := s.Today().AddDate(0, 0, s.Config.UpcomingCostsDays)
	if end := MonthEnd(s.Today()); end.After(h) {
		return end
	}
	return h
}

func (s Scenario) Cost(id int) Cost {
	i := slices.IndexFunc(s.Config.Costs, func(c Cost) bool { return c.ID == id })
	if i < 0 {
		return Cost{}
	}
	return s.Config.Costs[i]
}

func (s Scenario) Cards() []string {
	var out []string
	for _, name := range []string{CardA, CardB} {
		if s.Config.PaymentDays[name] > 0 {
			out = append(out, name)
		}
	}
	return out
}

func (s Scenario) Happened() []Event {
	var out []Event
	for _, e := range s.Events {
		if !e.At.After(s.Now) {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b Event) int { return a.At.Compare(b.At) })
	return out
}

// Known reports whether something was written down by now.
func (s Scenario) Known(e Event) bool { return !e.Rec.At.IsZero() && !e.Rec.At.After(s.Now) }

// Dated is the date written on an event's transaction. One budgeted in another
// month may be dated there.
func (s Scenario) Dated(e Event) (at time.Time, dayOnly bool) {
	if e.Kind == CostPaid {
		if c := s.Cost(e.Cost); s.Config.RentByMonth && c.Offset > 0 && MonthStart(DayOf(e.At)).Before(c.BudgetMonth(e.Due)) {
			return At(c.BudgetMonth(e.Due), 12), true
		}
	}
	return e.At, e.Rec.DayOnly
}

// PayDates are all days pay is due between two days.
func (s Scenario) PayDates(from, to time.Time) []time.Time {
	var out []time.Time
	if s.Config.PayEvery == 0 {
		for month := MonthStart(from); !month.After(to); month = month.AddDate(0, 1, 0) {
			if d := dayIn(month, s.Config.PayAnchor.Day()); !d.Before(from) && !d.After(to) {
				out = append(out, d)
			}
		}
		return out
	}
	d := s.Config.PayAnchor
	for d.After(from) {
		d = d.AddDate(0, 0, -s.Config.PayEvery)
	}
	for ; !d.After(to); d = d.AddDate(0, 0, s.Config.PayEvery) {
		if !d.Before(from) {
			out = append(out, d)
		}
	}
	return out
}

func dollars(c int64) string   { return fmt.Sprintf("%.2f", float64(c)/100) }
func stamp(t time.Time) string { return t.In(Toronto).Format("2006-01-02 15h") }
func date(t time.Time) string  { return t.Format("Jan 02") }

func (e Event) String() string {
	text := ""
	switch e.Kind {
	case Spend:
		text = fmt.Sprintf("spend %s %s on %s", dollars(e.Cents), categoryNames[e.Category], e.Account)
	case PayLands:
		text = fmt.Sprintf("pay due %s lands: %s", date(e.Due), dollars(e.Cents))
	case CostPaid:
		text = fmt.Sprintf("cost %d due %s paid: %s from %s", e.Cost, date(e.Due), dollars(e.Cents), e.Account)
	case Transfer:
		text = fmt.Sprintf("%s %s from %s to %s", e.Kind, dollars(e.Cents), e.Account, e.To)
	case PocketMove:
		text = fmt.Sprintf("pocket of cost %d %s, pay %s", e.Cost, dollars(e.Cents), date(e.Due))
	case BankCheck:
		return "bank check"
	}
	if e.Rec.At.IsZero() {
		return text + "; NOT WRITTEN DOWN"
	}
	text += "; written " + stamp(e.Rec.At)
	for what, is := range map[string]bool{"day only": e.Rec.DayOnly, "no account": e.Rec.NoAccount, "unnamed": e.Rec.Unnamed,
		"unmarked": e.Rec.Unmarked, "as " + dollars(e.Rec.Cents): e.Rec.Cents != 0, "on " + e.Rec.Account: e.Rec.Account != ""} {
		if is {
			text += ", " + what
		}
	}
	return text
}

// String is the readable timeline printed for a failing seed.
func (s Scenario) String() string {
	var b strings.Builder
	cfg := s.Config
	fmt.Fprintf(&b, "faults %v, asked %s, horizon %d, cushion %s, midnight %t, next budget %t\n", s.Faults, stamp(s.Now), cfg.UpcomingCostsDays, dollars(cfg.Cushion), cfg.Midnight, cfg.NextBudget)
	fmt.Fprintf(&b, "opened %s with %v (cents), card payment days %v\n", stamp(cfg.Opened), cfg.Opening, cfg.PaymentDays)
	for _, l := range cfg.Lines {
		fmt.Fprintf(&b, "line %s %s by hand\n", categoryNames[l.Category], dollars(l.Hand))
	}
	fmt.Fprintf(&b, "pay %s every %d days (0 monthly) from %s, said to be waiting %v\n", dollars(cfg.PayCents), cfg.PayEvery, date(cfg.PayAnchor), s.Waiting)
	for _, c := range cfg.Costs {
		fmt.Fprintf(&b, "cost %d %s %s first %s every %d months/%d weeks, %s, offset %d, from %s, ends %s, moved %v, skipped %v\n", c.ID, c.Name, dollars(c.Cents),
			c.FirstDue.Format(time.DateOnly), c.Every, c.Weeks, categoryNames[c.Category], c.Offset, c.PaidFrom, date(c.EndsOn), c.Moved, c.Skipped)
	}
	for _, e := range s.Happened() {
		fmt.Fprintf(&b, "  %s  #%d %s\n", stamp(e.At), e.ID, e)
	}
	return b.String()
}
