// Package simtest keeps the true state of a made-up household and, separately,
// what its owner wrote down about it. It knows nothing about the implementation
// under test: the truth is computed from the case book's definitions.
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
	return time.Date(day.Year(), day.Month(), day.Day(), hour, 0, 0, 0, Toronto)
}

func MonthStart(d time.Time) time.Time { return Day(d.Year(), d.Month(), 1) }
func MonthEnd(d time.Time) time.Time   { return MonthStart(d).AddDate(0, 1, -1) }

// Account names.
const (
	Chequing = "chequing"
	CardA    = "card A"
	CardB    = "card B"
	// Savings pay some costs and never count.
	Savings = "savings"
	// Partner pays with money that is not tracked.
	Partner = "partner"
)

// Categories. Misc is in no budget line.
const (
	NoCategory = iota
	Rent
	Food
	Bills
	Transit
	Misc
)

var categoryNames = []string{"-", "rent", "food", "bills", "transit", "misc"}

type Line struct {
	Name      string
	Cents     int64
	Category  int
	Household bool
}

// Cost is a planned cost; EveryMonths 0 means one-off.
type Cost struct {
	ID          int
	Name        string
	Cents       int64
	FirstDue    time.Time
	EveryMonths int
	Category    int
	Household   bool
	MonthOffset int
	EndsOn      time.Time
	PaidFrom    string // empty means chequing
}

// Account is what pays the cost unless an occurrence says otherwise.
func (c Cost) Account() string {
	if c.PaidFrom == "" {
		return Chequing
	}
	return c.PaidFrom
}

// Rule sets money aside. PayOfMonth 0 means every pay; Cents 0 the whole pay.
type Rule struct {
	PayOfMonth int
	Cents      int64
	StartsOn   time.Time
}

type Config struct {
	Start       time.Time // a first of month
	Days        int
	Cushion     int64
	HorizonDays int
	Opening     map[string]int64
	Lines       []Line // the same budgets every month
	PayAnchor   time.Time
	PayCents    int64 // biweekly expected net
	Rule        *Rule
	// NewRule replaces Rule from its StartsOn: the person edited the rule. With
	// EditUnrecorded they have not written that down yet.
	NewRule        *Rule
	EditUnrecorded bool
	// Frequency is "" (biweekly), "semimonthly" or "monthly", on PayAnchor's day.
	Frequency string
	SecondDay int
	PayEnds   time.Time // zero means it does not end
	// Schedule is a loaded pay calendar: consecutive pattern dates and the days
	// pay really comes.
	Schedule []Scheduled
	// ClosedCard is paid off and closed on ClosedOn.
	ClosedCard string
	ClosedOn   time.Time
	// Replaced is a cost that still names a chequing account since closed; it is
	// really paid from the one that replaced it.
	Replaced int
	// Midnight writes about half of the date-only transactions at 00:00 Toronto,
	// as the agent does, instead of noon.
	Midnight bool
	// NoBudget: this month's budgets have not been created yet.
	NoBudget bool
	Costs    []Cost
}

// Scheduled is one row of a loaded calendar; Cents 0 means the usual pay.
type Scheduled struct {
	Pattern, Real time.Time
	Cents         int64
}

type Kind string

const (
	// Things that happen.
	Spend       Kind = "spend"
	PayLands    Kind = "pay lands"
	CostPaid    Kind = "cost paid"
	SetMoved    Kind = "set-aside moved"
	CardPayment Kind = "card payment"
	// Things the person records.
	Balances     Kind = "record balances"
	Log          Kind = "log transaction"
	MarkReceived Kind = "mark received"
	MarkPaid     Kind = "mark paid"
	MarkMoved    Kind = "mark moved"
	Checkpoint   Kind = "checkpoint"
	Choose       Kind = "choose set-aside"
	Skip         Kind = "skip occurrence"
	SaidWaiting  Kind = "say pay has not landed"
	Move         Kind = "move occurrence" // Due moves to PayOn
)

func (k Kind) recording() bool {
	switch k {
	case Spend, PayLands, CostPaid, SetMoved, CardPayment:
		return false
	}
	return true
}

// Event is one removable fact. At is when it happens or is written down.
type Event struct {
	ID   int
	Kind Kind
	At   time.Time

	Cents    int64
	Category int
	House    bool
	Account  string   // spend, cost paid, card payment
	Accounts []string // balances

	PayOn time.Time // pay, set-aside
	Cost  int       // cost paid, mark paid, skip
	Due   time.Time

	Ref  int       // Log: the Spend or CostPaid event
	When time.Time // the instant written on a mark or transaction
	// DayOnly means only the day was known: a mark then has no timestamp, and a
	// transaction is stored as noon.
	DayOnly bool
	Link    bool // MarkPaid: name the transaction
	Back    int  // Checkpoint: days before today
	Claim   bool // Checkpoint: "I've entered everything", whether or not it is so
	Ahead   bool // a Log typed before the money moves, the same day or the day before
}

type Scenario struct {
	Config Config
	Events []Event
	Now    time.Time
	Faults []string // the kinds of mistake put into these books
}

func (s Scenario) Today() time.Time { return DayOf(s.Now) }

func (s Scenario) Horizon() time.Time {
	h := s.Today().AddDate(0, 0, s.Config.HorizonDays)
	if end := MonthEnd(s.Today()); end.After(h) {
		return end
	}
	return h
}

func (s Scenario) Cost(id int) (Cost, bool) {
	for _, c := range s.Config.Costs {
		if c.ID == id {
			return c, true
		}
	}
	return Cost{}, false
}

// Dues are the due dates of a cost up to and including last.
func (c Cost) Dues(last time.Time) []time.Time {
	var out []time.Time
	if !c.EndsOn.IsZero() && c.EndsOn.Before(last) {
		last = c.EndsOn
	}
	if c.EveryMonths == 0 {
		if !c.FirstDue.After(last) {
			out = append(out, c.FirstDue)
		}
		return out
	}
	// The 31st, or the 30th of a 30-day month given as month end, stays month end.
	monthEnd := c.FirstDue.Equal(MonthEnd(c.FirstDue))
	for n := 0; ; n += c.EveryMonths {
		month := MonthStart(c.FirstDue).AddDate(0, n, 0)
		day := min(c.FirstDue.Day(), MonthEnd(month).Day())
		if monthEnd {
			day = MonthEnd(month).Day()
		}
		due := Day(month.Year(), month.Month(), day)
		if due.After(last) {
			return out
		}
		out = append(out, due)
	}
}

// BudgetMonth is the month whose budget holds an occurrence.
func (c Cost) BudgetMonth(due time.Time) time.Time {
	return MonthStart(due).AddDate(0, c.MonthOffset, 0)
}

// pattern lists the pattern's dates from the anchor up to and including last.
func (s Scenario) pattern(last time.Time) []time.Time {
	var out []time.Time
	cfg := s.Config
	switch cfg.Frequency {
	case "":
		for d := cfg.PayAnchor; !d.After(last); d = d.AddDate(0, 0, 14) {
			out = append(out, d)
		}
	default:
		for month := MonthStart(cfg.PayAnchor); !month.After(last); month = month.AddDate(0, 1, 0) {
			days := []int{cfg.PayAnchor.Day()}
			if cfg.Frequency == "semimonthly" {
				days = append(days, cfg.SecondDay)
			}
			for _, day := range days {
				d := Day(month.Year(), month.Month(), min(day, MonthEnd(month).Day()))
				if !d.Before(cfg.PayAnchor) && !d.After(last) {
					out = append(out, d)
				}
			}
		}
	}
	return out
}

// PayDates are the days pay is due up to and including last: the pattern, except
// where a loaded calendar says otherwise.
func (s Scenario) PayDates(last time.Time) []time.Time {
	var out []time.Time
	add := func(d time.Time) {
		if !d.After(last) && (s.Config.PayEnds.IsZero() || !d.After(s.Config.PayEnds)) {
			out = append(out, d)
		}
	}
	for _, d := range s.pattern(last.AddDate(0, 0, 40)) {
		if i := slices.IndexFunc(s.Config.Schedule, func(x Scheduled) bool { return x.Pattern.Equal(d) }); i >= 0 {
			add(s.Config.Schedule[i].Real)
		} else {
			add(d)
		}
	}
	slices.SortFunc(out, time.Time.Compare)
	return out
}

// expected is what a pay due on a day is expected to bring.
func (s Scenario) expected(payOn time.Time) int64 {
	for _, x := range s.Config.Schedule {
		if x.Real.Equal(payOn) && x.Cents != 0 {
			return x.Cents
		}
	}
	return s.Config.PayCents
}

// when is the day an occurrence is due, after any move.
func (s Scenario) when(cost int, due time.Time) time.Time {
	for _, e := range s.Events {
		if e.Kind == Move && e.Cost == cost && e.Due.Equal(due) && !e.At.After(s.Now) {
			return e.PayOn
		}
	}
	return due
}

// Closed reports whether an account is closed by the day of asking.
func (s Scenario) Closed(account string) bool {
	return account != "" && account == s.Config.ClosedCard && !s.Config.ClosedOn.After(s.Today())
}

// Features lists what is unusual about a household.
func (s Scenario) Features() []string {
	var out []string
	cfg := s.Config
	if len(cfg.Schedule) > 0 {
		out = append(out, "loaded schedule")
	}
	if cfg.Frequency != "" {
		out = append(out, cfg.Frequency+" pay")
	}
	if !cfg.PayEnds.IsZero() && cfg.PayEnds.Before(s.Horizon()) {
		out = append(out, "income ended")
	}
	if slices.ContainsFunc(cfg.Costs, func(c Cost) bool { return !c.EndsOn.IsZero() && c.EndsOn.Before(s.Horizon()) }) {
		out = append(out, "cost ended")
	}
	if s.Closed(cfg.ClosedCard) {
		out = append(out, "closed card")
	}
	for _, e := range s.Events {
		if e.Kind != SaidWaiting || e.At.After(s.Now) {
			continue
		}
		landed, ok := s.landed(e.PayOn)
		switch today := s.Today(); {
		case !DayOf(e.At).Equal(today):
			out = append(out, "waiting: said before today")
		case ok && landed.At.After(e.At):
			out = append(out, "waiting: landed after saying")
		case today.Equal(MonthEnd(today)):
			out = append(out, "waiting: last day of month")
		default:
			out = append(out, "waiting: still not landed")
		}
	}
	if cfg.Replaced != 0 {
		out = append(out, "cost names a replaced account")
	}
	if slices.ContainsFunc(cfg.Costs, func(c Cost) bool { return c.PaidFrom == Savings }) {
		out = append(out, "cost paid from savings")
	}
	if slices.ContainsFunc(s.Events, func(e Event) bool { return e.Ahead && !e.At.After(s.Now) }) {
		out = append(out, "spending logged ahead")
	}
	for _, kind := range []Kind{Move, Skip} {
		if slices.ContainsFunc(s.Events, func(e Event) bool { return e.Kind == kind && !e.At.After(s.Now) }) {
			out = append(out, string(kind))
		}
	}
	return out
}

func dollars(c int64) string {
	if c%100 == 0 {
		return fmt.Sprintf("%d", c/100)
	}
	return fmt.Sprintf("%.2f", float64(c)/100)
}

func stamp(t time.Time) string { return t.In(Toronto).Format("Jan 02 15h") }
func date(t time.Time) string  { return t.Format("Jan 02") }

func (e Event) String() string {
	cat := categoryNames[e.Category]
	if e.House {
		cat += " (household)"
	}
	noTime := ""
	if e.DayOnly {
		noTime = " (day only)"
	}
	switch e.Kind {
	case Spend:
		return fmt.Sprintf("spend #%d %s %s on %s", e.ID, dollars(e.Cents), cat, e.Account)
	case PayLands:
		return fmt.Sprintf("pay due %s lands: %s", date(e.PayOn), dollars(e.Cents))
	case CostPaid:
		return fmt.Sprintf("cost %d due %s is paid #%d: %s from %s", e.Cost, date(e.Due), e.ID, dollars(e.Cents), e.Account)
	case SetMoved:
		return fmt.Sprintf("set-aside of the %s pay moves to savings", date(e.PayOn))
	case CardPayment:
		return fmt.Sprintf("pays %s off %s from chequing", dollars(e.Cents), e.Account)
	case Balances:
		return "records balances: " + strings.Join(e.Accounts, ", ")
	case Log:
		wrong := ""
		if e.Cents != 0 {
			wrong = " as " + dollars(e.Cents)
		}
		return fmt.Sprintf("logs #%d%s dated %s%s", e.Ref, wrong, stamp(e.When), noTime)
	case MarkReceived:
		return fmt.Sprintf("marks the %s pay received %s at %s%s", date(e.PayOn), dollars(e.Cents), stamp(e.When), noTime)
	case MarkPaid:
		link := ""
		if e.Link {
			link = " linking the transaction"
		}
		from := ""
		if e.Account != "" {
			from = " from " + e.Account
		}
		return fmt.Sprintf("marks cost %d due %s paid %s%s at %s%s%s", e.Cost, date(e.Due), dollars(e.Cents), from, stamp(e.When), noTime, link)
	case MarkMoved:
		return fmt.Sprintf("marks the %s set-aside moved at %s%s", date(e.PayOn), stamp(e.When), noTime)
	case Checkpoint:
		if e.Claim {
			return "says everything is entered"
		}
		return fmt.Sprintf("checkpoint: complete through %d day(s) ago", e.Back)
	case Choose:
		return fmt.Sprintf("sets aside %s from the %s pay", dollars(e.Cents), date(e.PayOn))
	case SaidWaiting:
		return fmt.Sprintf("says pay due %s has not landed", date(e.PayOn))
	case Move:
		return fmt.Sprintf("moves cost %d due %s to %s", e.Cost, date(e.Due), date(e.PayOn))
	case Skip:
		return fmt.Sprintf("skips cost %d due %s", e.Cost, date(e.Due))
	}
	return string(e.Kind)
}

// String is the readable timeline printed for a failing seed.
func (s Scenario) String() string {
	var b strings.Builder
	cfg := s.Config
	if len(s.Faults) > 0 {
		fmt.Fprintf(&b, "faults: %s\n", strings.Join(s.Faults, ", "))
	}
	if cfg.NoBudget {
		b.WriteString("this month has no budget yet\n")
	}
	fmt.Fprintf(&b, "start %s, asked %s, horizon_days %d, cushion %s\n", cfg.Start.Format("2006-01-02"), stamp(s.Now), cfg.HorizonDays, dollars(cfg.Cushion))
	fmt.Fprintf(&b, "opening: chequing %s, card A %s, card B %s\n", dollars(cfg.Opening[Chequing]), dollars(cfg.Opening[CardA]), dollars(cfg.Opening[CardB]))
	b.WriteString("budget lines:")
	for _, l := range cfg.Lines {
		fmt.Fprintf(&b, " %s %s", l.Name, dollars(l.Cents))
	}
	fmt.Fprintf(&b, "\npay %s biweekly from %s\n", dollars(cfg.PayCents), date(cfg.PayAnchor))
	if cfg.Frequency != "" {
		fmt.Fprintf(&b, "pay is %s, second day %d\n", cfg.Frequency, cfg.SecondDay)
	}
	if !cfg.PayEnds.IsZero() {
		fmt.Fprintf(&b, "income ends %s\n", date(cfg.PayEnds))
	}
	for _, x := range cfg.Schedule {
		fmt.Fprintf(&b, "loaded schedule: %s comes %s %s\n", date(x.Pattern), date(x.Real), dollars(x.Cents))
	}
	if cfg.Midnight {
		b.WriteString("date-only transactions of even-numbered logs are written at midnight\n")
	}
	if cfg.Replaced != 0 {
		fmt.Fprintf(&b, "cost %d still names a closed chequing account\n", cfg.Replaced)
	}
	if cfg.ClosedCard != "" {
		fmt.Fprintf(&b, "%s is paid off from chequing and closed on %s at 12h\n", cfg.ClosedCard, date(cfg.ClosedOn))
	}
	for _, c := range cfg.Costs {
		if !c.EndsOn.IsZero() {
			fmt.Fprintf(&b, "cost %d ends %s\n", c.ID, date(c.EndsOn))
		}
	}
	if r := cfg.Rule; r != nil {
		fmt.Fprintf(&b, "set-aside rule: pay_of_month %d, amount %s (0 = every/whole) from %s\n", r.PayOfMonth, dollars(r.Cents), date(r.StartsOn))
	}
	if r := cfg.NewRule; r != nil {
		fmt.Fprintf(&b, "rule edited: pay_of_month %d, amount %s from %s (recorded: %t)\n", r.PayOfMonth, dollars(r.Cents), date(r.StartsOn), !cfg.EditUnrecorded)
	}
	for _, c := range cfg.Costs {
		fmt.Fprintf(&b, "cost %d %s %s first %s every %d month(s) category %s offset %d paid from %s\n", c.ID, c.Name, dollars(c.Cents), date(c.FirstDue), c.EveryMonths, categoryNames[c.Category], c.MonthOffset, c.Account())
	}
	events := slices.Clone(s.Events)
	slices.SortStableFunc(events, func(a, b Event) int { return a.At.Compare(b.At) })
	for _, e := range events {
		if !e.At.After(s.Now) {
			fmt.Fprintf(&b, "  %s  %s\n", stamp(e.At), e)
		}
	}
	return b.String()
}
