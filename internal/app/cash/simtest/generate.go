package simtest

import (
	"math/rand/v2"
	"slices"
	"time"
)

// Hazards switch on the awkward ways of recording, so that one class of failure
// can be turned off to look for others.
type Hazards struct {
	SplitBalances bool // accounts recorded at different moments
	DayOnly       bool // only the day of a mark or transaction is known
	Late          bool // things recorded late or never
	EarlyLatePay  bool
	Partner       bool
	Horizon       bool // horizon_days past month end
	Schedule      bool // loaded pay calendars
	Frequencies   bool // semimonthly and monthly pay
	Moves         bool // moved occurrences
	Ends          bool // income and costs that end
	Closed        bool // a card closed mid-story
	Waiting       bool // a late pay said not to have landed
	Savings       bool // a cost paid from savings
	Ahead         bool // spending logged before it happens, the same day
	Replaced      bool // a cost naming a closed account
	Midnight      bool // date-only transactions written at midnight
}

var AllHazards = Hazards{SplitBalances: true, DayOnly: true, Late: true, EarlyLatePay: true, Partner: true, Horizon: true,
	Schedule: true, Frequencies: true, Moves: true, Ends: true, Closed: true, Waiting: true,
	Savings: true, Ahead: true, Replaced: true, Midnight: true}

type gen struct {
	*rand.Rand
	h      Hazards
	s      *Scenario
	nextID int
}

func (g *gen) chance(p float64) bool { return g.Float64() < p }
func (g *gen) hour() int             { return 7 + g.IntN(16) }
func (g *gen) money(lo, hi int) int64 {
	return int64(lo+g.IntN(hi-lo+1)) * 100
}

func (g *gen) add(e Event) int {
	g.nextID++
	e.ID = g.nextID
	g.s.Events = append(g.s.Events, e)
	return e.ID
}

// delay says when something that happened at t is written down, if ever.
func (g *gen) delay(t time.Time) (time.Time, bool) {
	if !g.h.Late {
		return t, true
	}
	switch p := g.Float64(); {
	case p < .55:
		return t.Add(time.Duration(g.IntN(3)) * time.Hour), true
	case p < .9:
		return At(DayOf(t).AddDate(0, 0, 1+g.IntN(5)), g.hour()), true
	default:
		return time.Time{}, false
	}
}

// when is the instant written on a record of something that happened at t.
func (g *gen) when(t time.Time) (time.Time, bool) {
	if g.h.DayOnly && g.chance(.4) {
		return At(DayOf(t), 12), true
	}
	return t, false
}

// logDate is the date the person puts on a transaction.
func logDate(c Cost, due time.Time, paid time.Time) time.Time {
	month := c.BudgetMonth(due)
	switch {
	// Only a budgeted cost has a month to be dated in.
	case c.Category == NoCategory, month.Equal(MonthStart(DayOf(paid))):
		return paid
	case c.MonthOffset > 0:
		return At(month, 12) // rent, dated the 1st
	default:
		return At(due, 12)
	}
}

func (g *gen) log(ref int, happened time.Time, dated time.Time) {
	at, ok := g.delay(happened)
	if !ok {
		return
	}
	when, dayOnly := g.when(dated)
	g.add(Event{Kind: Log, At: at, Ref: ref, When: when, DayOnly: dayOnly})
}

// Generate makes one random household and its record keeping.
func Generate(seed uint64, h Hazards) Scenario {
	g := &gen{Rand: rand.New(rand.NewPCG(seed, 0x5eed)), h: h}
	start := Day(2027, time.March, 1)
	s := &Scenario{}
	g.s = s
	s.Config = Config{Start: start, Days: 20 + g.IntN(50), Cushion: g.money(0, 15) * 100,
		Opening: map[string]int64{Chequing: g.money(3000, 8000), CardA: g.money(0, 800), CardB: g.money(0, 500)},
		Lines: []Line{
			{Name: "Rent", Cents: 200000, Category: Rent, Household: true},
			{Name: "Food", Cents: g.money(400, 800), Category: Food, Household: true},
			{Name: "Bills", Cents: 15000, Category: Bills, Household: true},
			{Name: "Transit", Cents: g.money(80, 200), Category: Transit},
		},
		PayAnchor: start.AddDate(0, 0, g.IntN(14)), PayCents: g.money(1800, 3000),
		Costs: []Cost{
			{ID: 1, Name: "Rent", Cents: 200000, FirstDue: Day(2027, time.March, 31), EveryMonths: 1, Category: Rent, Household: true, MonthOffset: 1},
			{ID: 2, Name: "Phone", Cents: 5500, FirstDue: Day(2027, time.March, 2+g.IntN(26)), EveryMonths: 1, Category: Bills, Household: true,
				PaidFrom: []string{"", CardA, CardB}[g.IntN(3)]},
			{ID: 3, Name: "Festival", Cents: 40000, FirstDue: start.AddDate(0, 0, 10+g.IntN(60)),
				PaidFrom: []string{"", CardA, CardB}[g.IntN(3)]},
		}}
	if h.Horizon && g.chance(.3) {
		s.Config.HorizonDays = 1 + g.IntN(30)
	}
	if g.chance(.5) {
		r := &Rule{StartsOn: start}
		if g.chance(.7) {
			r.PayOfMonth = 1 + g.IntN(3)
		}
		if r.PayOfMonth == 0 || g.chance(.8) {
			r.Cents = g.money(100, 900)
		}
		s.Config.Rule = r
		if g.chance(.25) {
			edited := *r
			edited.Cents = g.money(100, 900)
			edited.StartsOn = start.AddDate(0, 0, 10+g.IntN(30))
			s.Config.NewRule = &edited
		}
	}
	last := start.AddDate(0, 0, s.Config.Days)
	s.Now = At(last, 23)
	// The unusual things come from their own stream, so that switching them off
	// leaves a seed's household as it was.
	x := rand.New(rand.NewPCG(seed, 0xbeef))
	g.unusual(x, h, last)
	wait := rand.New(rand.NewPCG(seed, 0x3a17))
	late := g.planWait(wait, h)
	last = start.AddDate(0, 0, s.Config.Days)
	s.Now = At(last, 23)
	all := []string{Chequing, CardA, CardB}
	g.add(Event{Kind: Balances, At: At(start, 6), Accounts: all})

	// Pays, set-aside choices and moves.
	for _, payOn := range s.PayDates(last.AddDate(0, 0, 45)) {
		cents := s.expected(payOn)
		if g.chance(.15) {
			g.add(Event{Kind: Choose, At: At(start, 7), PayOn: payOn, Cents: []int64{0, g.money(100, 700)}[g.IntN(2)]})
		}
		day := payOn
		if h.EarlyLatePay && g.chance(.25) {
			day = day.AddDate(0, 0, g.IntN(5)-2)
		}
		if day.Before(start) {
			day = start // early, but inside the story
		}
		if day.After(last) {
			continue
		}
		if g.chance(.2) {
			cents += g.money(-200, 300)
		}
		t := At(day, g.hour())
		g.add(Event{Kind: PayLands, At: t, PayOn: payOn, Cents: cents})
		if at, ok := g.delay(t); ok {
			when, dayOnly := g.when(t)
			g.add(Event{Kind: MarkReceived, At: at, PayOn: payOn, Cents: cents, When: when, DayOnly: dayOnly})
		}
		if aside := s.setAside(payOn, cents); aside > 0 && g.chance(.8) {
			moved := At(day.AddDate(0, 0, g.IntN(10)), g.hour())
			if moved.Before(t) {
				moved = t.Add(time.Hour)
			}
			g.add(Event{Kind: SetMoved, At: moved, PayOn: payOn, Cents: aside})
			if at, ok := g.delay(moved); ok {
				when, dayOnly := g.when(moved)
				g.add(Event{Kind: MarkMoved, At: at, PayOn: payOn, When: when, DayOnly: dayOnly})
			}
		}
	}

	// Planned costs.
	for _, c := range s.Config.Costs {
		reach := last
		if h.Moves {
			reach = last.AddDate(0, 0, 15)
		}
		for _, due := range c.Dues(reach) {
			if g.chance(.05) {
				g.add(Event{Kind: Skip, At: At(start, 7), Cost: c.ID, Due: due})
				continue
			}
			day := s.when(c.ID, due)
			if g.chance(.2) {
				day = day.AddDate(0, 0, g.IntN(5)-2)
			}
			if day.After(last) {
				continue
			}
			account, override := c.Account(), ""
			if c.ID != 1 && g.chance(.15) {
				account = []string{Chequing, CardA, CardB}[g.IntN(3)]
				if account != c.Account() {
					override = account
				}
			}
			t := At(day, g.hour())
			cents := c.Cents
			if c.ID != 1 && g.chance(.15) {
				cents += g.money(1, 30)
			}
			id := g.add(Event{Kind: CostPaid, At: t, Cost: c.ID, Due: due, Cents: cents, Category: c.Category, House: c.Household, Account: account})
			g.log(id, t, logDate(c, due, t))
			if at, ok := g.delay(t); ok {
				when, dayOnly := g.when(t)
				g.add(Event{Kind: MarkPaid, At: at, Cost: c.ID, Due: due, Cents: cents, Account: override, When: when, DayOnly: dayOnly, Link: g.chance(.3)})
			}
		}
	}

	// Ordinary spending and card payments.
	for d := start; !d.After(last); d = d.AddDate(0, 0, 1) {
		for range g.IntN(3) {
			t := At(d, g.hour())
			category := []int{Food, Food, Bills, Transit, Misc}[g.IntN(5)]
			e := Event{Kind: Spend, At: t, Cents: g.money(3, 120), Category: category, House: category == Food || category == Bills,
				Account: []string{CardA, CardA, CardB, Chequing}[g.IntN(4)]}
			if h.Partner && e.House && g.chance(.15) {
				e.Account = Partner
			}
			g.log(g.add(e), t, t)
		}
		if g.chance(.08) {
			card := []string{CardA, CardB}[g.IntN(2)]
			t := At(d, g.hour())
			if owed := s.balance(card, t); owed > 0 {
				g.add(Event{Kind: CardPayment, At: t, Account: card, Cents: owed})
			}
		}
	}

	// Balances and checkpoints.
	for d := start; !d.After(last); d = d.AddDate(0, 0, 1+g.IntN(3)) {
		t := At(d, g.hour())
		if h.SplitBalances && g.chance(.2) {
			for _, a := range all {
				if g.chance(.7) {
					g.add(Event{Kind: Balances, At: At(d, g.hour()), Accounts: []string{a}})
				}
			}
		} else {
			g.add(Event{Kind: Balances, At: t, Accounts: all})
		}
		back := 0
		if h.Late && g.chance(.15) {
			back = g.IntN(8)
		}
		g.add(Event{Kind: Checkpoint, At: t.Add(30 * time.Minute), Back: back})
	}
	// Usually the person refreshes shortly before asking.
	if g.chance(.8) {
		t := At(last.AddDate(0, 0, -[]int{0, 0, 0, 1, 2}[g.IntN(5)]), g.hour())
		g.add(Event{Kind: Balances, At: t, Accounts: all})
		g.add(Event{Kind: Checkpoint, At: At(last, 22)})
	}
	g.wait(wait, late)
	g.reviewed(rand.New(rand.NewPCG(seed, 0x7e71)), h, last)
	g.closeCard()
	s.Config.Midnight = h.Midnight
	return *s
}

// unusual sets up schedules, other frequencies, moves, ends and closures.
func (g *gen) unusual(x *rand.Rand, h Hazards, last time.Time) {
	s := g.s
	cfg := &s.Config
	start := cfg.Start
	if h.Frequencies {
		switch p := x.Float64(); {
		case p < .18:
			cfg.Frequency, cfg.SecondDay = "semimonthly", 15+x.IntN(17)
		case p < .36:
			cfg.Frequency, cfg.PayAnchor, cfg.PayCents = "monthly", start.AddDate(0, 0, x.IntN(31)), cfg.PayCents*2
		}
	}
	// A loaded calendar can swallow a neighbouring payday when semimonthly days
	// are only days apart, which no real payroll does (see the report).
	apart := cfg.SecondDay - cfg.PayAnchor.Day()
	crowded := cfg.Frequency == "semimonthly" && (apart < 12 || apart > 18)
	if h.Schedule && x.Float64() < .3 && !crowded {
		dates := s.pattern(last.AddDate(0, 0, 45))
		if len(dates) > 1 {
			from := x.IntN(len(dates) - 1)
			to := from + 2 + x.IntN(len(dates)-from-1)
			for _, d := range dates[from:to] {
				row := Scheduled{Pattern: d, Real: d}
				if x.Float64() < .4 {
					row.Real = d.AddDate(0, 0, []int{-2, -1, -1, 1}[x.IntN(4)])
					if row.Real.Before(start) {
						row.Real = d
					}
				}
				if x.Float64() < .1 {
					row.Cents = cfg.PayCents + int64(x.IntN(61)-30)*1000
				}
				cfg.Schedule = append(cfg.Schedule, row)
			}
		}
	}
	if h.Ends {
		if x.Float64() < .1 {
			cfg.PayEnds = start.AddDate(0, 0, 20+x.IntN(45))
		}
		for i := range cfg.Costs {
			if x.Float64() < .12 {
				cfg.Costs[i].EndsOn = start.AddDate(0, 0, 15+x.IntN(50))
			}
		}
	}
	if h.Moves {
		for _, c := range cfg.Costs {
			for _, due := range c.Dues(last.AddDate(0, 0, 15)) {
				to := due.AddDate(0, 0, x.IntN(16)-5)
				// A budgeted cost stays in its month, so there is no doubt which
				// budget its transaction belongs to.
				if x.Float64() >= .1 || to.Equal(due) || !to.After(start) || (c.Category != NoCategory && !MonthStart(to).Equal(MonthStart(due))) {
					continue
				}
				g.add(Event{Kind: Move, At: At(start, 7), Cost: c.ID, Due: due, PayOn: to})
			}
		}
	}
	if h.Closed && x.Float64() < .15 {
		if on := start.AddDate(0, 0, 6+x.IntN(cfg.Days)); !on.After(last) {
			cfg.ClosedCard, cfg.ClosedOn = CardB, on
		}
	}
}

// reviewed adds the cases a code review found.
func (g *gen) reviewed(x *rand.Rand, h Hazards, last time.Time) {
	s := g.s
	start := s.Config.Start
	if h.Replaced && x.Float64() < .15 {
		var named []int
		for _, c := range s.Config.Costs {
			if c.PaidFrom == "" {
				named = append(named, c.ID)
			}
		}
		if len(named) > 0 {
			s.Config.Replaced = named[x.IntN(len(named))]
		}
	}
	if h.Savings && x.Float64() < .2 {
		c := Cost{ID: 4, Name: "Tax", Cents: int64(100+x.IntN(900)) * 100, FirstDue: start.AddDate(0, 0, 5+x.IntN(60)),
			EveryMonths: x.IntN(2), PaidFrom: Savings}
		s.Config.Costs = append(s.Config.Costs, c)
		for _, due := range c.Dues(last) {
			if x.Float64() < .4 {
				continue
			}
			at := At(due, 9+x.IntN(10))
			id := g.add(Event{Kind: CostPaid, At: at, Cost: c.ID, Due: due, Cents: c.Cents, Account: Savings})
			if x.Float64() < .5 {
				g.add(Event{Kind: Log, At: at.Add(time.Hour), Ref: id, When: at})
			}
			if x.Float64() < .8 {
				g.add(Event{Kind: MarkPaid, At: at.Add(2 * time.Hour), Cost: c.ID, Due: due, Cents: c.Cents, When: at})
			}
		}
	}
	if h.Ahead && x.Float64() < .15 {
		today := s.Today()
		at := At(today, 15+x.IntN(6))
		typed := At(today, 7)
		if today.After(start) && x.Float64() < .5 {
			typed = At(today.AddDate(0, 0, -1), 20)
		}
		account := []string{Chequing, CardA}[x.IntN(2)]
		id := g.add(Event{Kind: Spend, At: at, Cents: int64(10+x.IntN(150)) * 100, Category: Food, House: true, Account: account})
		log := Event{Kind: Log, At: typed, Ref: id, When: at, Ahead: true}
		if x.Float64() < .3 {
			log.When, log.DayOnly = At(today, 12), true
		}
		g.add(log)
		g.add(Event{Kind: Balances, At: At(today, 8+x.IntN(6)), Accounts: []string{Chequing, CardA, CardB}})
	}
}

// planWait picks a pay that will be late and the day of asking: on or just after
// its due day, sometimes the last day of a month. Zero means no waiting.
func (g *gen) planWait(x *rand.Rand, h Hazards) time.Time {
	s := g.s
	cfg := &s.Config
	if !h.Waiting || x.Float64() >= .3 {
		return time.Time{}
	}
	if x.Float64() < .3 {
		end := Day(2027, time.April, 30)
		cfg.Days = int(end.Sub(cfg.Start).Hours() / 24)
		if cfg.Frequency == "" {
			since := int(end.Sub(cfg.Start).Hours()/24) - []int{0, 0, 1}[x.IntN(3)]
			cfg.PayAnchor, cfg.Schedule = cfg.Start.AddDate(0, 0, since%14), nil
		}
		dates := s.PayDates(end)
		if len(dates) == 0 || dates[len(dates)-1].Before(end.AddDate(0, 0, -3)) {
			return time.Time{}
		}
		return dates[len(dates)-1]
	}
	var dates []time.Time
	for _, d := range s.PayDates(cfg.Start.AddDate(0, 0, cfg.Days)) {
		if d.After(cfg.Start.AddDate(0, 0, 5)) {
			dates = append(dates, d)
		}
	}
	if len(dates) == 0 {
		return time.Time{}
	}
	d := dates[x.IntN(len(dates))]
	cfg.Days = int(d.Sub(cfg.Start).Hours()/24) + x.IntN(3)
	return d
}

// wait makes the planned pay late and has someone say so: today while it is
// still out, today with the money arriving later, or yesterday.
func (g *gen) wait(x *rand.Rand, payOn time.Time) {
	s := g.s
	if payOn.IsZero() {
		return
	}
	s.Events = slices.DeleteFunc(s.Events, func(e Event) bool {
		switch e.Kind {
		case PayLands, MarkReceived, SetMoved, MarkMoved:
			return e.PayOn.Equal(payOn)
		}
		return false
	})
	today := s.Today()
	said := today
	if today.After(payOn) && x.Float64() < .25 {
		said = today.AddDate(0, 0, -1)
	}
	hour := 9 + x.IntN(10)
	if x.Float64() < .6 {
		g.add(Event{Kind: Balances, At: At(said, hour-1), Accounts: []string{Chequing, CardA, CardB}})
	}
	g.add(Event{Kind: SaidWaiting, At: At(said, hour), PayOn: payOn})
	if x.Float64() >= .35 {
		return
	}
	cents := s.expected(payOn)
	if x.Float64() < .2 {
		cents += int64(x.IntN(501)-200) * 100
	}
	lands := At(today, max(hour+1, 9+x.IntN(13)))
	if !said.Equal(today) {
		lands = At(today, 7+x.IntN(14))
	}
	g.add(Event{Kind: PayLands, At: lands, PayOn: payOn, Cents: cents})
	if x.Float64() < .4 {
		g.add(Event{Kind: MarkReceived, At: lands.Add(time.Hour), PayOn: payOn, Cents: cents, When: lands})
	}
}

// closeCard moves what would have gone on a closed card to the other one.
func (g *gen) closeCard() {
	s := g.s
	card := s.Config.ClosedCard
	if card == "" {
		return
	}
	at := At(s.Config.ClosedOn, 12)
	s.Events = slices.DeleteFunc(s.Events, func(e Event) bool { return e.Kind == CardPayment && e.Account == card && e.At.After(at) })
	for i, e := range s.Events {
		if (e.Kind != Spend && e.Kind != CostPaid) || e.Account != card || !e.At.After(at) {
			continue
		}
		s.Events[i].Account = CardA
		if c, ok := s.Cost(e.Cost); ok && e.Kind == CostPaid {
			for j, m := range s.Events {
				if m.Kind == MarkPaid && m.Cost == e.Cost && m.Due.Equal(e.Due) {
					s.Events[j].Account = ""
					if c.Account() != CardA {
						s.Events[j].Account = CardA
					}
				}
			}
		}
	}
}

// Missing lists the records that would complete the books as of Now.
func (s Scenario) Missing() []Event {
	have := map[string]bool{}
	for _, e := range s.happened() {
		have[key(e)] = true
	}
	var out []Event
	id := 0
	for _, e := range s.Events {
		id = max(id, e.ID)
	}
	want := func(e Event) {
		if !have[key(e)] {
			id++
			e.ID = id
			e.At = s.Now.Add(-time.Minute)
			out = append(out, e)
		}
	}
	for _, e := range s.happened() {
		switch e.Kind {
		case Spend:
			want(Event{Kind: Log, Ref: e.ID, When: e.At})
		case CostPaid:
			c, ok := s.Cost(e.Cost)
			if !ok {
				continue
			}
			want(Event{Kind: Log, Ref: e.ID, When: logDate(c, e.Due, e.At)})
			override := ""
			if e.Account != c.Account() {
				override = e.Account
			}
			want(Event{Kind: MarkPaid, Cost: e.Cost, Due: e.Due, Cents: e.Cents, Account: override, When: e.At, Link: s.needsLink(e)})
		case PayLands:
			want(Event{Kind: MarkReceived, PayOn: e.PayOn, Cents: e.Cents, When: e.At})
		case SetMoved:
			want(Event{Kind: MarkMoved, PayOn: e.PayOn, When: e.At})
		}
	}
	return out
}

// needsLink: with no category, or with another purchase of the same amount in
// the same line and month, nothing but a link says which transaction paid a cost.
// The argument is the payment or its mark.
func (s Scenario) needsLink(payment Event) bool {
	c, ok := s.Cost(payment.Cost)
	if !ok || c.Category == NoCategory {
		return ok
	}
	// A transaction dated days away from when the money left is not evidently
	// that payment either (rent moved earlier, logged under the 1st).
	paid := payment.At
	if payment.Kind == MarkPaid {
		paid = payment.When
	}
	if gap := DayOf(logDate(c, payment.Due, paid)).Sub(DayOf(paid)); gap.Abs() > 48*time.Hour {
		return true
	}
	month := c.BudgetMonth(payment.Due)
	for _, e := range s.Events {
		own := e.Kind == CostPaid && e.Cost == payment.Cost && e.Due.Equal(payment.Due)
		if (e.Kind != Spend && e.Kind != CostPaid) || own || e.At.After(s.Now) || e.Cents != payment.Cents {
			continue
		}
		at := MonthStart(DayOf(e.At))
		if other, found := s.Cost(e.Cost); found && e.Kind == CostPaid {
			at = other.BudgetMonth(e.Due)
		}
		if e.Category == c.Category && e.House == c.Household && at.Equal(month) {
			return true
		}
	}
	return false
}

func key(e Event) string {
	switch e.Kind {
	case Log:
		return "log" + Event{Kind: Spend, ID: e.Ref}.String()
	case MarkPaid:
		return "paid" + Event{Kind: Skip, Cost: e.Cost, Due: e.Due}.String()
	case MarkReceived, MarkMoved:
		return string(e.Kind) + date(e.PayOn)
	}
	return ""
}

// Complete records everything that happened, at random moments after it did,
// and adds a checkpoint for today.
func (s Scenario) Complete(seed uint64) Scenario {
	r := rand.New(rand.NewPCG(seed, 0xc0de))
	out := s
	out.Events = slices.Clone(s.Events)
	for i, e := range out.Events {
		if e.Kind == MarkPaid {
			out.Events[i].Link = out.Events[i].Link || s.needsLink(e)
		}
	}
	happened := map[int]time.Time{}
	for _, e := range s.Events {
		happened[e.ID] = e.At
	}
	for _, m := range s.Missing() {
		var since time.Time
		switch m.Kind {
		case Log:
			since = happened[m.Ref]
		default:
			since = m.When
		}
		if span := s.Now.Sub(since); span > time.Hour {
			m.At = since.Add(time.Duration(r.Int64N(int64(span))))
		}
		out.Events = append(out.Events, m)
	}
	id := 0
	for _, e := range out.Events {
		id = max(id, e.ID)
	}
	// A pay that is still out is said to be so.
	for _, d := range s.PayDates(s.Today()) {
		if _, ok := s.landed(d); !ok && !d.Before(s.Config.Start) {
			id++
			out.Events = append(out.Events, Event{ID: id, Kind: SaidWaiting, At: s.Now, PayOn: d})
		}
	}
	out.Events = append(out.Events, Event{ID: id + 1, Kind: Checkpoint, At: s.Now})
	return out
}

// Explains bounds how far one record may move either answer.
func (s Scenario) Explains(e Event) int64 {
	switch e.Kind {
	case Log:
		for _, x := range s.Events {
			if x.ID == e.Ref {
				return x.Cents
			}
		}
	case MarkPaid:
		c, _ := s.Cost(e.Cost)
		return max(c.Cents, e.Cents)
	case MarkReceived:
		return max(s.expected(e.PayOn), e.Cents)
	case MarkMoved:
		for _, x := range s.Events {
			if x.Kind == SetMoved && x.PayOn.Equal(e.PayOn) {
				return x.Cents
			}
		}
	}
	return 0
}

// Shrink removes events and configuration while fails still holds.
func Shrink(s Scenario, fails func(Scenario) bool) Scenario {
	for size := len(s.Events) / 2; size > 0; {
		removed := false
		for i := 0; i < len(s.Events); {
			candidate := s
			// Pay that arrived stays: without it the world holds paydays that
			// never came, and the printed truth reads nothing like the case.
			end := min(i+size, len(s.Events))
			var kept []Event
			for _, e := range s.Events[i:end] {
				if e.Kind == PayLands {
					kept = append(kept, e)
				}
			}
			candidate.Events = slices.Concat(s.Events[:i], kept, s.Events[end:])
			if len(kept) < end-i && fails(candidate) {
				s, removed = candidate, true
			} else {
				i += size
			}
		}
		if !removed {
			size /= 2
		} else {
			size = max(1, min(size, len(s.Events)/2))
		}
	}
	try := func(change func(*Config)) {
		candidate := s
		candidate.Config.Costs = slices.Clone(s.Config.Costs)
		candidate.Config.Lines = slices.Clone(s.Config.Lines)
		change(&candidate.Config)
		if fails(candidate) {
			s = candidate
		}
	}
	try(func(c *Config) { c.Rule, c.NewRule, c.EditUnrecorded = nil, nil, false })
	try(func(c *Config) { c.Schedule = nil })
	try(func(c *Config) { c.ClosedCard = "" })
	try(func(c *Config) { c.Replaced = 0 })
	try(func(c *Config) { c.Midnight = false })
	try(func(c *Config) { c.PayEnds = time.Time{} })
	try(func(c *Config) { c.Frequency = "" })
	for i := range s.Config.Costs {
		try(func(c *Config) {
			if i < len(c.Costs) {
				c.Costs[i].EndsOn = time.Time{}
			}
		})
	}
	try(func(c *Config) { c.HorizonDays = 0 })
	try(func(c *Config) { c.Cushion = 0 })
	for _, id := range []int{3, 2, 1} {
		try(func(c *Config) { c.Costs = slices.DeleteFunc(c.Costs, func(x Cost) bool { return x.ID == id }) })
	}
	for _, cat := range []int{Transit, Bills, Food} {
		try(func(c *Config) { c.Lines = slices.DeleteFunc(c.Lines, func(x Line) bool { return x.Category == cat }) })
	}
	return s
}
