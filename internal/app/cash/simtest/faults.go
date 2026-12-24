package simtest

import (
	"math/rand/v2"
	"slices"
	"time"
)

// The mistakes a person makes while believing the books are complete.
const (
	PaymentUnmarked  = "payment unmarked"
	PayUnmarked      = "pay unmarked"
	PayEarly         = "pay early, unmarked"
	MoveUnmarked     = "set-aside moved, unmarked"
	SpendUnlogged    = "transaction missing"
	WrongDate        = "transaction with wrong date"
	WrongAmount      = "transaction with wrong amount"
	CardBetween      = "card payment between balances"
	RuleNotEdited    = "rule edit not recorded"
	PriceNotUpdated  = "cost price not updated"
	LinkMissing      = "transaction not linked"
	NoBudgetForMonth = "month's budget missing"
)

// FaultKinds lists them with how often each is put in.
var FaultKinds = []struct {
	Name   string
	Weight int
}{
	{PaymentUnmarked, 10}, {PayUnmarked, 10}, {PayEarly, 10}, {MoveUnmarked, 10}, {SpendUnlogged, 12}, {WrongDate, 10},
	{WrongAmount, 10}, {CardBetween, 10}, {RuleNotEdited, 7}, {PriceNotUpdated, 8}, {LinkMissing, 8}, {NoBudgetForMonth, 3},
}

func pickFault(r *rand.Rand) string {
	total := 0
	for _, k := range FaultKinds {
		total += k.Weight
	}
	n := r.IntN(total)
	for _, k := range FaultKinds {
		if n -= k.Weight; n < 0 {
			return k.Name
		}
	}
	return ""
}

// Faulty makes books that are complete and freshly refreshed except for one or
// two specific mistakes, asked shortly after the fact the first one is about.
func Faulty(seed uint64, h Hazards) Scenario {
	r := rand.New(rand.NewPCG(seed, 0xfa17))
	first := pickFault(r)
	second := ""
	if r.IntN(4) == 0 {
		second = pickFault(r)
	}
	// Some households have no fact of the wanted kind: try another one.
	for attempt := range uint64(200) {
		if s, ok := faulty(seed+attempt*1_000_003, h, r, first, second); ok {
			return s
		}
	}
	panic("no household for fault " + first)
}

func faulty(seed uint64, h Hazards, r *rand.Rand, first, second string) (Scenario, bool) {
	base := Generate(seed, h)
	start := base.Config.Start
	last := DayOf(base.Now)
	kind := map[string]Kind{PaymentUnmarked: CostPaid, PayUnmarked: PayLands, PayEarly: PayLands, MoveUnmarked: SetMoved,
		SpendUnlogged: Spend, WrongDate: Spend, WrongAmount: Spend, PriceNotUpdated: CostPaid, LinkMissing: CostPaid}[first]
	var targets []Event
	for _, e := range base.Events {
		day := DayOf(e.At)
		if e.Kind != kind || day.After(last) || !day.After(start.AddDate(0, 0, 3)) || e.Account == Partner {
			continue
		}
		if (first == LinkMissing && !base.needsLink(e)) || (first == PriceNotUpdated && e.Cost == 1) {
			continue
		}
		targets = append(targets, e)
	}
	target := Event{At: At(start.AddDate(0, 0, 8+r.IntN(max(1, base.Config.Days-8))), 12)}
	if kind != "" {
		if len(targets) == 0 {
			return Scenario{}, false
		}
		target = targets[r.IntN(len(targets))]
	}
	if first == RuleNotEdited && base.Config.Rule == nil {
		return Scenario{}, false
	}
	today := DayOf(target.At).AddDate(0, 0, r.IntN(4))
	if first == PayEarly {
		early := target.PayOn.AddDate(0, 0, -1-r.IntN(2))
		if !early.After(start) {
			return Scenario{}, false
		}
		for i, e := range base.Events {
			if e.ID == target.ID {
				base.Events[i].At = At(early, 9+r.IntN(8))
				target = base.Events[i]
			}
		}
		// Often asked before the payday the pay was due on.
		today = early.AddDate(0, 0, r.IntN(4))
	}
	base.Now = At(today, 23)
	if first == RuleNotEdited {
		edited := *base.Config.Rule
		edited.Cents = max(edited.Cents, 10000) + int64(1+r.IntN(5))*10000
		edited.StartsOn = start.AddDate(0, 0, r.IntN(max(1, int(today.Sub(start).Hours()/24))))
		base.Config.NewRule, base.Config.EditUnrecorded = &edited, true
	}

	s := base.Complete(seed)
	// The person refreshes: every balance, then "I've entered everything".
	refreshed := At(today.AddDate(0, 0, -[]int{0, 0, 0, 1}[r.IntN(4)]), 8+r.IntN(14))
	if r.IntN(5) > 0 && !refreshed.After(target.At) {
		refreshed = target.At.Add(time.Duration(1+r.IntN(3)) * time.Hour)
	}
	if refreshed.After(s.Now) {
		refreshed = s.Now.Add(-30 * time.Minute)
	}
	s.Events = slices.DeleteFunc(s.Events, func(e Event) bool {
		return (e.Kind == Balances && e.At.After(refreshed)) || (e.Kind == Checkpoint)
	})
	nextID := 0
	for _, e := range s.Events {
		nextID = max(nextID, e.ID)
	}
	add := func(e Event) {
		nextID++
		e.ID = nextID
		s.Events = append(s.Events, e)
	}
	add(Event{Kind: Balances, At: refreshed, Accounts: []string{Chequing, CardA, CardB}})
	add(Event{Kind: Checkpoint, At: s.Now.Add(-5 * time.Minute), Claim: true})

	apply := func(fault string, about *Event) bool {
		// drop removes one record matching the predicate.
		drop := func(match func(Event) bool) bool {
			var found []int
			for i, e := range s.Events {
				if !e.At.After(s.Now) && match(e) {
					found = append(found, i)
				}
			}
			if len(found) == 0 {
				return false
			}
			i := found[r.IntN(len(found))]
			s.Events = slices.Delete(s.Events, i, i+1)
			return true
		}
		change := func(match func(Event) bool, edit func(*Event)) bool {
			var found []int
			for i, e := range s.Events {
				if !e.At.After(s.Now) && match(e) {
					found = append(found, i)
				}
			}
			if len(found) == 0 {
				return false
			}
			edit(&s.Events[found[r.IntN(len(found))]])
			return true
		}
		is := func(k Kind, match func(Event) bool) func(Event) bool {
			return func(e Event) bool { return e.Kind == k && (about == nil || match(e)) }
		}
		var t Event
		if about != nil {
			t = *about
		}
		samePay := func(e Event) bool { return e.PayOn.Equal(t.PayOn) }
		sameCost := func(e Event) bool { return e.Cost == t.Cost && e.Due.Equal(t.Due) }
		sameRef := func(e Event) bool { return e.Ref == t.ID }
		switch fault {
		case PaymentUnmarked:
			if !drop(is(MarkPaid, sameCost)) {
				return false
			}
			// Half the time it was not typed in as a transaction either.
			if about != nil && r.IntN(2) == 0 {
				drop(is(Log, sameRef))
			}
			return true
		case PayUnmarked, PayEarly:
			return drop(is(MarkReceived, samePay))
		case MoveUnmarked:
			return drop(is(MarkMoved, samePay))
		case SpendUnlogged:
			return drop(is(Log, sameRef))
		case WrongDate:
			return change(is(Log, sameRef), func(e *Event) {
				shift := []int{-20, -5, -3, -1, 1, 3, 20}[r.IntN(7)]
				e.When = At(DayOf(e.When).AddDate(0, 0, shift), 12)
				e.DayOnly = true
			})
		case WrongAmount:
			return change(is(Log, sameRef), func(e *Event) {
				for _, x := range s.Events {
					if x.ID == e.Ref {
						e.Cents = max(100, x.Cents+[]int64{-5000, -900, -100, 100, 900, 5000}[r.IntN(6)])
					}
				}
			})
		case LinkMissing:
			return change(func(e Event) bool {
				return e.Kind == MarkPaid && e.Link && s.needsLink(e) && (about == nil || sameCost(e))
			}, func(e *Event) { e.Link = false })
		case PriceNotUpdated:
			raise := int64(1+r.IntN(40)) * 100
			var paid Event
			if !change(func(e Event) bool { return e.Kind == CostPaid && e.Cost != 1 && (about == nil || sameCost(e)) }, func(e *Event) {
				e.Cents += raise
				paid = *e
			}) {
				return false
			}
			// The mark keeps the old price; the statement's figure is logged.
			return change(func(e Event) bool { return e.Kind == MarkPaid && e.Cost == paid.Cost && e.Due.Equal(paid.Due) }, func(*Event) {})
		case CardBetween:
			day := today.AddDate(0, 0, -r.IntN(2))
			card := []string{CardA, CardB}[r.IntN(2)]
			paidAt := At(day, 13)
			owed := s.balance(card, paidAt)
			if owed <= 0 {
				return false
			}
			apart := []int{0, 0, 1}[r.IntN(3)]
			early, late := At(day.AddDate(0, 0, -apart), 9), At(day, 17)
			before, after := []string{Chequing}, []string{CardA, CardB}
			if r.IntN(2) == 0 {
				before, after = after, before
			}
			s.Events = slices.DeleteFunc(s.Events, func(e Event) bool { return e.Kind == Balances && e.At.After(early.Add(-time.Hour)) })
			add(Event{Kind: CardPayment, At: paidAt, Account: card, Cents: owed})
			add(Event{Kind: Balances, At: early, Accounts: before})
			add(Event{Kind: Balances, At: late, Accounts: after})
			return true
		case RuleNotEdited:
			return s.Config.EditUnrecorded
		case NoBudgetForMonth:
			s.Config.NoBudget = true
			return true
		}
		return false
	}
	about := &target
	if kind == "" {
		about = nil
	}
	if !apply(first, about) {
		return Scenario{}, false
	}
	// Nobody says a pay is still out once it has arrived.
	s.Events = slices.DeleteFunc(s.Events, func(e Event) bool {
		return e.Kind == SaidWaiting && slices.ContainsFunc(s.Events, func(x Event) bool {
			return x.Kind == PayLands && x.PayOn.Equal(e.PayOn) && !x.At.After(e.At)
		})
	})
	s.Faults = []string{first}
	// The second mistake is any other fact; skip it if there is none.
	if second != "" && second != first && second != CardBetween && second != RuleNotEdited && apply(second, nil) {
		s.Faults = append(s.Faults, second)
	}
	return s, true
}
