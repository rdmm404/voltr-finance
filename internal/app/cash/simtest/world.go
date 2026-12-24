package simtest

import (
	"slices"
	"time"
)

// Figures are the two answers and their parts. PayLater and SetAsideLater are
// the pays after month end up to the horizon: shown, counted in neither answer.
type Figures struct {
	Chequing, Cards, PayComing, Unspent, SetAside int64
	PayLater, SetAsideLater, Obligations, Cushion int64
	Wiggle, Free                                  int64
}

func (s Scenario) happened() []Event {
	var out []Event
	for _, e := range s.Events {
		if !e.At.After(s.Now) {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b Event) int { return a.At.Compare(b.At) })
	return out
}

// balance is the true balance of an account after everything up to t. A card
// balance is what is owed.
func (s Scenario) balance(account string, t time.Time) int64 {
	// Closing a card pays it off from chequing at noon that day.
	if card, at := s.Config.ClosedCard, At(s.Config.ClosedOn, 12); card != "" && !t.Before(at) {
		switch account {
		case card:
			return 0
		case Chequing:
			return s.flows(account, t) - s.flows(card, at)
		}
	}
	return s.flows(account, t)
}

// flows is a balance from the events alone.
func (s Scenario) flows(account string, t time.Time) int64 {
	total := s.Config.Opening[account]
	sign := int64(1)
	if account != Chequing {
		sign = -1
	}
	for _, e := range s.Events {
		if e.At.After(t) {
			continue
		}
		switch e.Kind {
		case Spend, CostPaid:
			if e.Account == account {
				total -= sign * e.Cents
			}
		case PayLands:
			if account == Chequing {
				total += e.Cents
			}
		case SetMoved:
			if account == Chequing {
				total -= e.Cents
			}
		case CardPayment:
			if account == Chequing {
				total -= e.Cents
			}
			if account == e.Account {
				total -= e.Cents
			}
		}
	}
	return total
}

func (s Scenario) paid(cost int, due time.Time) (Event, bool) {
	for _, e := range s.Events {
		if e.Kind == CostPaid && e.Cost == cost && e.Due.Equal(due) && !e.At.After(s.Now) {
			return e, true
		}
	}
	return Event{}, false
}

func (s Scenario) skipped(cost int, due time.Time) bool {
	return slices.ContainsFunc(s.Events, func(e Event) bool {
		return e.Kind == Skip && e.Cost == cost && e.Due.Equal(due) && !e.At.After(s.Now)
	})
}

func (s Scenario) landed(payOn time.Time) (Event, bool) {
	for _, e := range s.Events {
		if e.Kind == PayLands && e.PayOn.Equal(payOn) && !e.At.After(s.Now) {
			return e, true
		}
	}
	return Event{}, false
}

// setAside is what the person means to move out of a pay: their choice for it,
// else the rule.
func (s Scenario) setAside(payOn time.Time, payCents int64) int64 {
	choice := int64(-1)
	var at time.Time
	for _, e := range s.Events {
		if e.Kind == Choose && e.PayOn.Equal(payOn) && !e.At.After(s.Now) && !e.At.Before(at) {
			choice, at = e.Cents, e.At
		}
	}
	if choice >= 0 {
		return choice
	}
	r := s.Config.Rule
	if n := s.Config.NewRule; n != nil && !payOn.Before(n.StartsOn) {
		r = n
	}
	if r == nil || payOn.Before(r.StartsOn) {
		return 0
	}
	if r.PayOfMonth > 0 {
		ordinal := 0
		for _, d := range s.PayDates(payOn) {
			if MonthStart(d).Equal(MonthStart(payOn)) {
				ordinal++
			}
		}
		if ordinal != r.PayOfMonth {
			return 0
		}
	}
	if r.Cents == 0 {
		return payCents
	}
	return r.Cents
}

// Truth is the answer someone who saw everything would give.
func (s Scenario) Truth() Figures {
	today, horizon := s.Today(), s.Horizon()
	end, month := MonthEnd(today), MonthStart(today)
	f := Figures{Chequing: s.balance(Chequing, s.Now), Cards: s.balance(CardA, s.Now) + s.balance(CardB, s.Now), Cushion: s.Config.Cushion}

	for _, payOn := range s.PayDates(horizon.AddDate(0, 0, 14)) {
		pay, landed := s.landed(payOn)
		cents := s.expected(payOn)
		if landed {
			cents = pay.Cents
		}
		moved := slices.ContainsFunc(s.Events, func(e Event) bool {
			return e.Kind == SetMoved && e.PayOn.Equal(payOn) && !e.At.After(s.Now)
		})
		aside := s.setAside(payOn, cents)
		if moved {
			aside = 0
		}
		switch {
		case landed:
			f.SetAside += aside
		// Said on the last day to be still waiting, and it did not come: it is
		// next month's money.
		case !payOn.After(end) && !(today.Equal(end) && s.saidWaiting(payOn, time.Time{})):
			f.PayComing += cents
			f.SetAside += aside
		case !payOn.After(horizon):
			f.PayLater += cents
			f.SetAsideLater += aside
		}
	}

	// due is what is still to be paid out of each line of this month.
	due := map[int]int64{}
	for _, c := range s.Config.Costs {
		// A later date may have been moved to before the horizon.
		if c.PaidFrom == Savings {
			continue
		}
		for _, d := range c.Dues(horizon.AddDate(0, 0, 45)) {
			if _, ok := s.paid(c.ID, d); ok || s.skipped(c.ID, d) || s.when(c.ID, d).After(horizon) {
				continue
			}
			i := slices.IndexFunc(s.Config.Lines, func(l Line) bool { return l.Category == c.Category && l.Household == c.Household })
			if i >= 0 && c.BudgetMonth(d).Equal(month) {
				due[i] += c.Cents
			} else {
				f.Obligations += c.Cents
			}
		}
	}

	for i, line := range s.Config.Lines {
		var used int64
		for _, e := range s.happened() {
			if e.Kind == Spend && e.Category == line.Category && e.House == line.Household && MonthStart(DayOf(e.At)).Equal(month) {
				used += e.Cents
			}
		}
		// A paid cost has used its share of its month's line, logged or not. An
		// unpaid one stays inside what is left.
		for _, c := range s.Config.Costs {
			if c.Category != line.Category || c.Household != line.Household {
				continue
			}
			for _, d := range c.Dues(MonthEnd(month)) {
				if p, ok := s.paid(c.ID, d); ok && c.BudgetMonth(d).Equal(month) {
					used += p.Cents
				}
			}
		}
		// The rent paid before the story began is in the opening balance.
		if line.Category == Rent && month.Equal(s.Config.Start) {
			used += line.Cents
		}
		left := max(0, line.Cents-used)
		f.Unspent += left
		f.Obligations += max(0, due[i]-left)
	}

	f.Wiggle = f.Chequing + f.PayComing - f.Cards - f.Unspent - f.SetAside
	f.Free = f.Wiggle - f.Obligations - f.Cushion
	return f
}

// saidWaiting reports whether someone said today, at or after since, that the
// pay had not landed.
func (s Scenario) saidWaiting(payOn, since time.Time) bool {
	return slices.ContainsFunc(s.Events, func(e Event) bool {
		return e.Kind == SaidWaiting && e.PayOn.Equal(payOn) && !e.At.After(s.Now) && !e.At.Before(since) && DayOf(e.At).Equal(s.Today())
	})
}

// Records is everything written down by Now, and nothing else.
type Records struct {
	Waiting []PayMark // RecordedAt is when it was said
	// Closed is the last balance recorded for a card that has since been closed.
	Closed       *Snapshot
	Snapshots    []Snapshot
	Checkpoints  []Mark
	Transactions []Transaction
	Received     []PayMark
	Moved        []PayMark
	Choices      []PayMark
	Paid         []Payment
	Skipped      []Payment
}

type Snapshot struct {
	Account          string
	Cents            int64
	AsOf, RecordedAt time.Time
}

type Mark struct {
	Through    time.Time
	RecordedAt time.Time
}

type Transaction struct {
	ID       int // the event it describes
	At       time.Time
	LoggedAt time.Time
	Cents    int64
	Category int
	House    bool
	Partner  bool
}

// PayMark and Payment carry the day written down, and the exact instant only if
// it was known (At is zero otherwise).
type PayMark struct {
	PayOn      time.Time
	On         time.Time
	At         time.Time
	Cents      int64
	RecordedAt time.Time
}

type Payment struct {
	Cost       int
	Due        time.Time
	On         time.Time
	At         time.Time
	Account    string // only when it differs from the cost's
	Cents      int64
	Txn        int // 0 if no transaction was named
	RecordedAt time.Time
}

func (s Scenario) logged() map[int]bool {
	out := map[int]bool{}
	for _, e := range s.happened() {
		if e.Kind == Log {
			out[e.Ref] = true
		}
	}
	return out
}

// Records builds what the implementation is allowed to see.
func (s Scenario) Records() Records {
	var r Records
	byID := map[int]Event{}
	for _, e := range s.Events {
		byID[e.ID] = e
	}
	// March's rent left before the story began and was logged then.
	for _, line := range s.Config.Lines {
		if line.Category == Rent {
			at := At(s.Config.Start, 0)
			r.Transactions = append(r.Transactions, Transaction{ID: -1, At: At(s.Config.Start, 1), LoggedAt: at, Cents: line.Cents, Category: Rent, House: line.Household})
		}
	}
	seen := map[int]bool{}
	for _, e := range s.happened() {
		switch e.Kind {
		case Balances:
			for _, a := range e.Accounts {
				if s.Closed(a) {
					if e.At.Before(At(s.Config.ClosedOn, 12)) {
						r.Closed = &Snapshot{Account: a, Cents: s.balance(a, e.At), AsOf: e.At, RecordedAt: e.At}
					}
					continue
				}
				r.Snapshots = append(r.Snapshots, Snapshot{Account: a, Cents: s.balance(a, e.At), AsOf: e.At, RecordedAt: e.At})
			}
		case Log:
			ref, ok := byID[e.Ref]
			if !ok || (ref.At.After(e.At) && !e.Ahead) || seen[e.Ref] {
				continue
			}
			seen[e.Ref] = true
			if e.Cents != 0 {
				ref.Cents = e.Cents
			}
			at := e.When
			// Noon on a date that is not the moment itself is a bare date too.
			bare := e.DayOnly || (at.In(Toronto).Hour() == 12 && !at.Equal(ref.At))
			if s.Config.Midnight && bare && e.ID%2 == 0 {
				at = At(DayOf(at), 0)
			}
			r.Transactions = append(r.Transactions, Transaction{ID: ref.ID, At: at, LoggedAt: e.At, Cents: ref.Cents,
				Category: ref.Category, House: ref.House, Partner: ref.Account == Partner})
		case SaidWaiting:
			if !slices.ContainsFunc(r.Received, func(m PayMark) bool { return m.PayOn.Equal(e.PayOn) }) {
				r.Waiting = upsert(r.Waiting, PayMark{PayOn: e.PayOn, RecordedAt: e.At})
			}
		case MarkReceived:
			if _, ok := s.landed(e.PayOn); ok {
				r.Waiting = slices.DeleteFunc(r.Waiting, func(m PayMark) bool { return m.PayOn.Equal(e.PayOn) })
				r.Received = upsert(r.Received, PayMark{PayOn: e.PayOn, On: DayOf(e.When), At: e.exact(), Cents: e.Cents, RecordedAt: e.At})
			}
		case MarkMoved:
			if slices.ContainsFunc(s.Events, func(x Event) bool { return x.Kind == SetMoved && x.PayOn.Equal(e.PayOn) && !x.At.After(e.At) }) {
				r.Moved = upsert(r.Moved, PayMark{PayOn: e.PayOn, On: DayOf(e.When), At: e.exact(), RecordedAt: e.At})
			}
		case Choose:
			r.Choices = upsert(r.Choices, PayMark{PayOn: e.PayOn, Cents: e.Cents, RecordedAt: e.At})
		case MarkPaid:
			p, ok := s.paid(e.Cost, e.Due)
			if !ok || p.At.After(e.At) || slices.ContainsFunc(r.Paid, func(x Payment) bool { return x.Cost == e.Cost && x.Due.Equal(e.Due) }) {
				continue
			}
			payment := Payment{Cost: e.Cost, Due: e.Due, On: DayOf(e.When), At: e.exact(), Account: e.Account, Cents: e.Cents, RecordedAt: e.At}
			if e.Link {
				payment.Txn = p.ID
			}
			r.Paid = append(r.Paid, payment)
		case Skip:
			r.Skipped = append(r.Skipped, Payment{Cost: e.Cost, Due: e.Due, RecordedAt: e.At})
		}
	}
	// A link to a transaction that was never logged cannot be made.
	for i := range r.Paid {
		if !slices.ContainsFunc(r.Transactions, func(t Transaction) bool { return t.ID == r.Paid[i].Txn }) {
			r.Paid[i].Txn = 0
		}
	}
	// A checkpoint is honest: it never claims a day with an unlogged spend that
	// had already happened.
	for _, e := range s.happened() {
		if e.Kind != Checkpoint {
			continue
		}
		through := DayOf(e.At).AddDate(0, 0, -e.Back)
		for _, x := range s.Events {
			if e.Claim {
				break
			}
			if (x.Kind != Spend && x.Kind != CostPaid) || x.At.After(e.At) {
				continue
			}
			logged := slices.ContainsFunc(s.Events, func(l Event) bool { return l.Kind == Log && l.Ref == x.ID && !l.At.After(e.At) })
			if day := DayOf(x.At); !logged && !day.After(through) {
				through = day.AddDate(0, 0, -1)
			}
		}
		r.Checkpoints = append(r.Checkpoints, Mark{Through: through, RecordedAt: e.At})
	}
	return r
}

func (e Event) exact() time.Time {
	if e.DayOnly {
		return time.Time{}
	}
	return e.When
}

func upsert(items []PayMark, m PayMark) []PayMark {
	for i := range items {
		if items[i].PayOn.Equal(m.PayOn) {
			items[i] = m
			return items
		}
	}
	return append(items, m)
}

// Latest is the newest snapshot of each account.
func (r Records) Latest() map[string]Snapshot {
	out := map[string]Snapshot{}
	for _, s := range r.Snapshots {
		if old, ok := out[s.Account]; !ok || !s.AsOf.Before(old.AsOf) {
			out[s.Account] = s
		}
	}
	return out
}

// Unknowable bounds how much an answer may be too high without fault: money
// spent after the last balance of its account and not yet logged.
func (s Scenario) Unknowable() int64 {
	latest, logged := s.Records().Latest(), s.logged()
	var total int64
	byID := map[int]Event{}
	for _, e := range s.Events {
		byID[e.ID] = e
	}
	for _, e := range s.happened() {
		// A card paid off between the chequing balance and the card's, on the
		// same day, shows in the card only. Different days must warn.
		if e.Kind == CardPayment {
			before, ok1 := latest[Chequing]
			card, ok2 := latest[e.Account]
			if ok1 && ok2 && e.At.After(before.AsOf) && !e.At.After(card.AsOf) && DayOf(before.AsOf).Equal(DayOf(card.AsOf)) {
				total += e.Cents
			}
		}
		if (e.Kind == Spend || e.Kind == CostPaid) && e.Account != Partner && e.Account != Savings && !logged[e.ID] {
			if snap, ok := latest[e.Account]; ok && e.At.After(snap.AsOf) {
				total += e.Cents
			}
		}
		switch e.Kind {
		case PayLands:
			// Less than expected, after the last balance, and not yet written down.
			marked := slices.ContainsFunc(s.happened(), func(m Event) bool { return m.Kind == MarkReceived && m.PayOn.Equal(e.PayOn) })
			if snap, ok := latest[Chequing]; ok && !marked && e.At.After(snap.AsOf) {
				total += max(0, s.expected(e.PayOn)-e.Cents)
			}
		case Log:
			// A mistyped amount or date can hide money, and nothing shows it.
			ref, ok := byID[e.Ref]
			if !ok {
				continue
			}
			if e.Cents != 0 {
				total += max(e.Cents-ref.Cents, ref.Cents-e.Cents)
			}
			// Entered the same day, before the reading, by date alone, for money
			// that had not left: it looks like a purchase the balance includes.
			if snap, ok := latest[ref.Account]; ok && e.Ahead && e.DayOnly && ref.At.After(snap.AsOf) &&
				!e.At.After(snap.AsOf) && DayOf(e.At).Equal(DayOf(snap.AsOf)) {
				total += ref.Cents
			}
			if s.misdated(e, ref) {
				total += max(e.Cents, ref.Cents)
			}
		case MarkPaid:
			// A new price nobody wrote down, on money not yet in a balance.
			if p, ok := s.paid(e.Cost, e.Due); ok && p.Cents > e.Cents {
				total += p.Cents - e.Cents
			}
		}
	}
	if s.Config.EditUnrecorded {
		books := s
		books.Config.NewRule = nil
		for _, payOn := range s.PayDates(s.Horizon()) {
			total += max(0, s.setAside(payOn, s.expected(payOn))-books.setAside(payOn, s.expected(payOn)))
		}
	}
	return total
}

// misdated reports whether a transaction carries a day nobody meant.
func (s Scenario) misdated(log, ref Event) bool {
	want := ref.At
	if ref.Kind == CostPaid {
		if c, ok := s.Cost(ref.Cost); ok {
			want = logDate(c, ref.Due, ref.At)
		}
	}
	return !DayOf(log.When).Equal(DayOf(want))
}

// Exact reports whether complete records settle every question of what is
// already in a balance. Otherwise the answer may only err low: balances taken at
// different moments, or a transaction dated on the balance day, already in it,
// but typed in afterwards. (Day-only marks on the balance day count too.)
func (s Scenario) Exact() bool {
	if !s.Recoverable() {
		return false
	}
	latest := s.Records().Latest()
	asOf := latest[Chequing].AsOf
	for _, snap := range latest {
		if !snap.AsOf.Equal(asOf) {
			return false
		}
	}
	// A closed card: a chequing balance from the closing afternoon already
	// shows the payoff, and an older one needs the card's balance of that moment.
	if card := s.Config.ClosedCard; s.Closed(card) {
		closing := At(s.Config.ClosedOn, 12)
		last := s.Records().Closed
		switch {
		case DayOf(asOf).Equal(s.Config.ClosedOn) && !asOf.Before(closing):
			return false
		case !DayOf(asOf).After(s.Config.ClosedOn) && asOf.Before(closing) && (last == nil || !last.AsOf.Equal(asOf)):
			return false
		}
	}
	happened := map[int]time.Time{}
	for _, e := range s.Events {
		happened[e.ID] = e.At
	}
	for _, e := range s.happened() {
		switch e.Kind {
		case Log:
			at, ok := happened[e.Ref]
			if ok && DayOf(e.When).Equal(DayOf(asOf)) && e.At.After(asOf) && !at.After(asOf) {
				return false
			}
			// Logged ahead by its date alone, nothing says whether it had left.
			if ok && e.Ahead && e.DayOnly && DayOf(e.When).Equal(DayOf(asOf)) {
				return false
			}
		case MarkReceived, MarkMoved, MarkPaid:
			if e.DayOnly && DayOf(e.When).Equal(DayOf(asOf)) {
				return false
			}
		}
	}
	return true
}

// Recoverable reports whether complete records can give the true figures at all.
// A card payment between two balances cannot be seen by anyone, and a pay that
// is late cannot be told apart from one that was never marked.
func (s Scenario) Recoverable() bool {
	latest := s.Records().Latest()
	open := 3
	if s.Closed(s.Config.ClosedCard) {
		open = 2
	}
	if len(latest) < open {
		return false
	}
	first, last := s.Now, time.Time{}
	for _, snap := range latest {
		if snap.AsOf.Before(first) {
			first = snap.AsOf
		}
		if snap.AsOf.After(last) {
			last = snap.AsOf
		}
	}
	for _, e := range s.happened() {
		if e.Kind == CardPayment && e.At.After(first) && !e.At.After(last) {
			return false
		}
	}
	for _, d := range s.PayDates(s.Today()) {
		// Saying it is waiting, after the chequing balance, settles a late pay.
		if _, ok := s.landed(d); !ok && d.Before(s.Today()) && !s.saidWaiting(d, latest[Chequing].AsOf) {
			return false
		}
	}
	return true
}
