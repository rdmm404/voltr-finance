package simtest

import (
	"maps"
	"math/rand/v2"
	"slices"
	"time"
)

type gen struct {
	*rand.Rand
	s *Scenario
}

func (g *gen) chance(p float64) bool { return g.Float64() < p }
func (g *gen) money(lo, hi int) int64 {
	return int64(lo+g.IntN(hi-lo+1)) * 100
}

func (g *gen) add(e Event) { e.ID = len(g.s.Events) + 1; g.s.Events = append(g.s.Events, e) }

// written is a good record of something that happened at t.
func (g *gen) written(t time.Time) Record {
	at := t.Add(time.Duration(g.IntN(70)) * time.Hour)
	if at.After(g.s.Now) {
		at = t
	}
	return Record{At: at, DayOnly: g.chance(.4)}
}

// Generate makes one household whose books are complete and right.
func Generate(seed uint64) Scenario {
	g := &gen{Rand: rand.New(rand.NewPCG(seed, 0x5eed)), s: &Scenario{}}
	s := g.s
	start := Day(2027, time.Month(1+g.IntN(12)), 1+g.IntN(28))
	last := start.AddDate(0, 0, 3+g.IntN(75))
	s.Now = At(last, 8+g.IntN(15))
	cfg := &s.Config
	*cfg = Config{Opened: At(start, 6+g.IntN(14)), Opening: map[string]int64{Chequing: g.money(2000, 9000), Savings: g.money(0, 9000)},
		PaymentDays: map[string]int{}, Cushion: g.money(0, 15) * 100, UpcomingCostsDays: []int{0, 14, 14, 30}[g.IntN(4)],
		PayAnchor: start.AddDate(0, 0, g.IntN(14)), PayEvery: []int{14, 14, 7, 0}[g.IntN(4)], PayCents: g.money(1500, 3000),
		Midnight: g.chance(.5), NextBudget: g.chance(.5), RentByMonth: g.chance(.5),
		Lines: []Line{{Rent, true, 0}, {Food, true, g.money(300, 800)}, {Bills, true, g.money(0, 150)}, {Fun, false, g.money(50, 400)}}}
	if cfg.PayEvery == 7 {
		cfg.PayAnchor = start.AddDate(0, 0, g.IntN(7)) // no payday before the anchor
	}
	accounts := []string{Chequing}
	for i, card := range []string{CardA, CardB} {
		if n := g.IntN(10); n > i*4 { // most have two
			cfg.PaymentDays[card] = []int{31, 31, 1 + g.IntN(28)}[g.IntN(3)]
			cfg.Opening[card] = g.money(0, 900)
			accounts = append(accounts, card)
		}
	}
	anyAccount := func() string { return accounts[g.IntN(len(accounts))] }
	soon := func(days int) time.Time { return start.AddDate(0, 0, g.IntN(days)) }

	rent := Cost{ID: 1, Name: "Rent", Cents: g.money(900, 2200), Exact: true, Every: 1, Category: Rent, PaidFrom: Chequing, FirstDue: MonthEnd(start), Offset: 1}
	if rent.FirstDue = dayIn(start, 31); rent.FirstDue.Day() < 31 {
		rent.FirstDue = MonthStart(start).AddDate(0, 1, 0) // a 31st cannot be named here
		rent.Offset = 0
	}
	cfg.Costs = []Cost{rent, {ID: 2, Name: "Phone", Cents: g.money(30, 90), Every: 1, Category: Bills, PaidFrom: anyAccount(), FirstDue: soon(28)}}
	add := func(p float64, c Cost) {
		if g.chance(p) {
			cfg.Costs = append(cfg.Costs, c)
		}
	}
	add(.6, Cost{ID: 3, Name: "Festival", Cents: g.money(50, 900), PaidFrom: anyAccount(), FirstDue: soon(100)})
	add(.6, Cost{ID: 4, Name: "Insurance", Cents: g.money(200, 1800), Every: []int{3, 6, 12}[g.IntN(3)], PaidFrom: anyAccount(), Category: []int{NoCategory, Bills}[g.IntN(2)], FirstDue: soon(300)})
	add(.4, Cost{ID: 5, Name: "Bike", Cents: g.money(50, 400), PaidFrom: anyAccount(), Category: Fun, FirstDue: soon(80)})
	add(.4, Cost{ID: 6, Name: "Cleaner", Cents: g.money(40, 120), Weeks: 1 + g.IntN(4), PaidFrom: anyAccount(), Category: Bills, FirstDue: soon(20)})
	add(.3, Cost{ID: 7, Name: "Tax", Cents: g.money(100, 900), PaidFrom: Savings, Category: []int{NoCategory, Fun}[g.IntN(2)], FirstDue: soon(80)})
	for i := range cfg.Costs {
		c := &cfg.Costs[i]
		if c.Repeats() && c.ID != 1 && g.chance(.1) {
			c.EndsOn = start.AddDate(0, 0, 15+g.IntN(60))
			if c.EndsOn.Before(c.FirstDue) {
				c.EndsOn = c.FirstDue
			}
		}
		c.Moved = map[time.Time]time.Time{}
		for _, due := range c.Dues(last.AddDate(0, 0, 45)) {
			switch to := due.AddDate(0, 0, g.IntN(9)-3); {
			case g.chance(.05):
				c.Skipped = append(c.Skipped, due)
			case c.ID != 1 && c.Every < 3 && c.Weeks == 0 && g.chance(.1) && !to.Before(start) && MonthStart(to).Equal(MonthStart(due)):
				c.Moved[due] = to
			}
		}
	}

	// Pays, with money moved to savings after some of them.
	for _, payOn := range s.PayDates(start, last.AddDate(0, 0, 3)) {
		day := payOn
		if g.chance(.25) {
			day = day.AddDate(0, 0, g.IntN(5)-2)
		}
		at := At(day, 7+g.IntN(15))
		if !at.After(cfg.Opened) {
			at = cfg.Opened.Add(time.Hour)
		}
		if at.After(s.Now) {
			if !payOn.After(last) {
				s.Waiting = append(s.Waiting, payOn)
			}
			continue
		}
		e := Event{Kind: PayLands, At: at, Due: payOn, Cents: cfg.PayCents, Rec: g.written(at)}
		if g.chance(.2) {
			e.Cents += g.money(-200, 300)
		}
		e.Rec.DayOnly = e.Rec.DayOnly && !DayOf(at).Equal(start)
		g.add(e)
		if t := at.Add(time.Duration(1+g.IntN(200)) * time.Hour); g.chance(.3) && !t.After(s.Now) {
			g.add(Event{Kind: Transfer, At: t, Cents: g.money(100, 900), Account: Chequing, To: Savings, Rec: g.written(t)})
		}
	}
	for _, c := range cfg.Costs {
		for _, due := range c.Dues(last.AddDate(0, 0, 3)) {
			if c.skips(due) {
				continue
			}
			day := c.when(due)
			if g.chance(.25) {
				day = day.AddDate(0, 0, g.IntN(5)-2)
			}
			at := At(day, 7+g.IntN(15))
			if !at.After(cfg.Opened) {
				at = cfg.Opened.Add(time.Hour)
			}
			if at.After(s.Now) {
				continue
			}
			e := Event{Kind: CostPaid, At: at, Cost: c.ID, Due: due, Cents: c.Cents, Category: c.Category, Account: c.PaidFrom, Rec: g.written(at)}
			if c.ID != 1 && g.chance(.2) {
				e.Cents = c.Cents * int64(90+g.IntN(21)) / 100
			}
			if c.PaidFrom != Savings && g.chance(.1) {
				e.Account = anyAccount()
			}
			if !c.Exact || g.chance(.5) {
				g.add(e)
				continue
			}
			// In two or three parts over a few days, one of them maybe the partner's.
			parts := 2 + g.IntN(2)
			for n := range parts {
				part := e
				part.Cents = c.Cents / int64(parts)
				if n == 0 {
					part.Cents = c.Cents - part.Cents*int64(parts-1)
				}
				part.At = e.At.Add(time.Duration(n*(1+g.IntN(30))) * time.Hour)
				if part.At.After(s.Now) {
					continue
				}
				part.Rec = g.written(part.At)
				if n > 0 && g.chance(.2) {
					part.Account = Partner
				}
				g.add(part)
			}
		}
	}
	for day := start; !day.After(last); day = day.AddDate(0, 0, 1) {
		for range g.IntN(3) {
			at := At(day, 7+g.IntN(15))
			if at.After(s.Now) {
				continue
			}
			e := Event{Kind: Spend, At: at, Cents: g.money(3, 120) + 37, Category: []int{Food, Food, Bills, Fun, Misc}[g.IntN(5)], Account: anyAccount(), Rec: g.written(at)}
			if g.chance(.1) && e.Category != Fun && e.Category != Misc {
				e.Account = Partner
			}
			if g.chance(.03) && e.Account != Partner {
				e.Cents = -e.Cents // a refund
			}
			if g.chance(.06) {
				e.For = MonthStart(at).AddDate(0, 1, 0) // stocking up for next month
			}
			g.add(e)
		}
		// Cards are paid on their day or by hand in between.
		for _, card := range s.Cards() {
			at := At(day, 12+g.IntN(8))
			if due := s.nextPayment(card, day).Equal(day); at.After(cfg.Opened) && !at.After(s.Now) && g.chance(map[bool]float64{true: .85, false: .03}[due]) {
				if owed := s.Balance(card, at); owed > 0 {
					g.add(Event{Kind: Transfer, At: at, Account: Chequing, To: card, Cents: owed, Rec: g.written(at)})
				}
			}
		}
	}
	for day := start.AddDate(0, 0, 1+g.IntN(10)); !day.After(last); day = day.AddDate(0, 0, 3+g.IntN(12)) {
		if at := At(day, 7+g.IntN(15)); !at.After(s.Now) {
			g.add(Event{Kind: BankCheck, At: at})
		}
	}
	cfg.Pocket = g.chance(.5)
	g.pockets()
	return *s
}

// The mistakes a person makes while believing the books are complete.
const (
	Unlogged     = "not written down"
	WrongAmount  = "wrong amount"
	WrongAccount = "wrong account"
	NoAccount    = "no account"
	Unnamed      = "bill without its name"
	Unmarked     = "one-off not linked"
	SaidNothing  = "late pay not mentioned"
)

var FaultKinds = []string{Unlogged, WrongAmount, WrongAccount, NoAccount, Unnamed, Unmarked, SaidNothing}

// Faulty is Generate with one or two mistakes in the books.
func Faulty(seed uint64) Scenario {
	s := Generate(seed)
	r := rand.New(rand.NewPCG(seed, 0xfa17))
	for range 1 + r.IntN(2) {
		for range 20 {
			if fault := FaultKinds[r.IntN(len(FaultKinds))]; s.spoil(fault, r) {
				s.Faults = append(s.Faults, fault)
				break
			}
		}
	}
	return s
}

func (s *Scenario) spoil(fault string, r *rand.Rand) bool {
	if fault == SaidNothing {
		said := len(s.Waiting) > 0
		s.Waiting = nil
		return said
	}
	accounts := append([]string{Chequing}, s.Cards()...)
	var fits []int
	for i, e := range s.Events {
		c := s.Cost(e.Cost)
		if e.At.After(s.Now) || !e.At.After(s.Config.Opened) || e.Kind == BankCheck || e.Kind == PocketMove || !s.perfect(e) {
			continue
		}
		logged := e.Kind == Spend || e.Kind == CostPaid
		mine := logged && e.Account != Partner && e.Account != Savings
		if map[string]bool{Unlogged: true, WrongAmount: true, WrongAccount: mine && len(accounts) > 1, NoAccount: mine,
			Unnamed: e.Kind == CostPaid && c.Repeats(), Unmarked: e.Kind == CostPaid && !c.Repeats()}[fault] {
			fits = append(fits, i)
		}
	}
	if len(fits) == 0 {
		return false
	}
	e := &s.Events[fits[r.IntN(len(fits))]]
	switch fault {
	case Unlogged:
		e.Rec.At = time.Time{}
	case WrongAmount:
		e.Rec.Cents = e.Cents + []int64{-5000, -900, 100, 900, 5000}[r.IntN(5)]
		if e.Kind != Spend {
			e.Rec.Cents = max(100, e.Rec.Cents)
		}
		if e.Rec.Cents == 0 {
			return false
		}
	case WrongAccount:
		e.Rec.Account = accounts[r.IntN(len(accounts))]
		if e.Rec.Account == e.Account {
			e.Rec.Account = ""
			return false
		}
	case NoAccount:
		e.Rec.NoAccount = true
	case Unnamed:
		e.Rec.Unnamed = true
	case Unmarked:
		e.Rec.Unmarked = true
	}
	return true
}

// Shrink removes events and configuration while fails still holds.
func Shrink(s Scenario, fails func(Scenario) bool) Scenario {
	for size := len(s.Events) / 2; size > 0; {
		removed := false
		for i := 0; i < len(s.Events); {
			// Pay that arrived stays, or the world holds paydays that never came.
			var kept []Event
			end := min(i+size, len(s.Events))
			for _, e := range s.Events[i:end] {
				if e.Kind == PayLands {
					kept = append(kept, e)
				}
			}
			candidate := s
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
		candidate.Config.PaymentDays = maps.Clone(s.Config.PaymentDays)
		change(&candidate.Config)
		if fails(candidate) {
			s = candidate
		}
	}
	try(func(c *Config) { c.Midnight = false })
	try(func(c *Config) { c.Pocket = false })
	try(func(c *Config) { c.UpcomingCostsDays = 0 })
	try(func(c *Config) { c.Cushion = 0 })
	try(func(c *Config) { c.PayCents = 200000 })
	for id := 1; id <= 7; id++ {
		if !slices.ContainsFunc(s.Events, func(e Event) bool { return e.Cost == id }) {
			try(func(c *Config) { c.Costs = slices.DeleteFunc(c.Costs, func(x Cost) bool { return x.ID == id }) })
		}
	}
	for category := Rent; category <= Fun; category++ {
		if !slices.ContainsFunc(s.Config.Costs, func(c Cost) bool { return c.Category == category }) {
			try(func(c *Config) {
				c.Lines = slices.DeleteFunc(c.Lines, func(x Line) bool { return x.Category == category })
			})
		}
	}
	return s
}
