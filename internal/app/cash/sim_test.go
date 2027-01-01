// The randomised simulator of the cash position. It keeps the truth of a made-up
// household in simtest, shows Calculate only what was written down, and checks
// the properties below whenever the answer is ok.
//
//	SIM_SEEDS=200000 go test -run Sim -v ./internal/app/cash                long run
//	SIM_FOR=50s SIM_FIRST=1000000 go test -run Sim -v ./internal/app/cash   long, by time
//	SIM_SEED=123 go test -run Sim -v ./internal/app/cash                    one seed
package cash_test

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"rdmm404/voltr-finance/internal/app/cash"
	"rdmm404/voltr-finance/internal/app/cash/simtest"
)

const (
	me, partner, household = int64(1), int64(2), int64(9)
)

var accountIDs = map[string]int64{simtest.Chequing: 1, simtest.CardA: 2, simtest.CardB: 3, simtest.Savings: 4}

func ptr[T any](v T) *T { return &v }

func day(t time.Time) cash.Date {
	if t.IsZero() {
		return ""
	}
	return cash.Date(t.Format(time.DateOnly))
}

func on(t time.Time) cash.Date { return day(simtest.DayOf(t)) }

// written is when a record says something happened: noon if it has only the day.
func written(e simtest.Event) time.Time {
	if e.Rec.DayOnly {
		return cash.Noon(on(e.At))
	}
	return e.At
}

func owner(category int) *int64 {
	if category == simtest.Rent || category == simtest.Food || category == simtest.Bills {
		return ptr(household)
	}
	return nil
}

func category(c int) *int64 {
	if c == simtest.NoCategory {
		return nil
	}
	return ptr(int64(100 + c))
}

// snapshot turns what was written down into the implementation's models.
func snapshot(s simtest.Scenario) cash.Snapshot {
	cfg := s.Config
	today := s.Today()
	out := cash.Snapshot{UserID: me, CompleteThrough: day(today),
		Settings: cash.Settings{CushionCents: cfg.Cushion, UpcomingCostsDays: cfg.UpcomingCostsDays, TransactionsStaleAfterDays: 3, BankCheckEveryDays: 14, AutoSaveMinIntervalMonths: 3, AutoSaveMinCents: 100_00}}

	for _, name := range append([]string{simtest.Chequing, simtest.Savings}, s.Cards()...) {
		a := cash.AccountState{Account: cash.Account{ID: accountIDs[name], Name: name, Kind: cash.Card, PaymentDay: cfg.PaymentDays[name]}}
		switch name {
		case simtest.Chequing:
			a.Kind = cash.Chequing
		case simtest.Savings:
			a.Kind = cash.Savings
		}
		read := func(id int, kind cash.ReadingKind, at time.Time) {
			a.Readings = append(a.Readings, cash.Reading{ID: int64(id), AccountID: a.ID, Kind: kind, AmountCents: s.Balance(name, at), AsOf: at, RecordedAt: at})
		}
		read(0, cash.Opening, cfg.Opened)
		for _, e := range s.Happened() {
			if e.Kind == simtest.BankCheck {
				read(e.ID, cash.Check, e.At)
			}
		}
		out.Accounts = append(out.Accounts, a)
	}

	for _, c := range cfg.Costs {
		if c.HasPocket() {
			id := int64(100 + c.ID)
			out.Accounts = append(out.Accounts, cash.AccountState{
				Account:  cash.Account{ID: id, Name: c.Name, Kind: cash.Pocket, ParentID: ptr(int64(1)), Parent: simtest.Chequing},
				Readings: []cash.Reading{{ID: 1<<31 + id, AccountID: id, Kind: cash.Opening, AsOf: cfg.Opened, RecordedAt: cfg.Opened}},
			})
		}
	}
	accountIDs := accountIDs
	if cfg.Pocket {
		const pocketID = 5
		accountIDs = maps.Clone(accountIDs)
		accountIDs[simtest.Savings] = pocketID
		out.Accounts = append(out.Accounts, cash.AccountState{
			Account:  cash.Account{ID: pocketID, Name: "pocket", Kind: cash.Pocket, ParentID: ptr(int64(4)), Parent: simtest.Savings},
			Readings: []cash.Reading{{ID: 1 << 30, AccountID: pocketID, Kind: cash.Opening, AsOf: cfg.Opened, RecordedAt: cfg.Opened}},
		})
		if held := cfg.Opening[simtest.Savings]; held > 0 {
			start := cfg.Opened.Add(time.Minute)
			out.Transfers = append(out.Transfers, cash.Transfer{ID: 1 << 30, FromAccountID: 4, ToAccountID: pocketID, AmountCents: held, At: start, RecordedAt: start})
		}
	}

	source := cash.IncomeSource{ID: 1, Name: "Pay", Frequency: cash.Biweekly, AnchorOn: day(cfg.PayAnchor), FixedNetCents: ptr(cfg.PayCents)}
	switch cfg.PayEvery {
	case 7:
		source.Frequency = cash.Weekly
	case 0:
		source.Frequency = cash.Monthly
	}
	pays := map[cash.Date]*cash.Paycheque{}
	pay := func(due time.Time) *cash.Paycheque {
		d := day(due)
		if pays[d] == nil {
			pays[d] = &cash.Paycheque{ID: int64(len(pays) + 1), PayOn: d, Origin: cash.OriginManual}
		}
		return pays[d]
	}
	for _, due := range s.Waiting {
		pay(due).WaitingAsOf = ptr(s.Now)
	}

	paid := map[int][]cash.Occurrence{}
	for _, e := range s.Happened() {
		if !s.Known(e) {
			continue
		}
		cents := cmp.Or(e.Rec.Cents, e.Cents)
		switch e.Kind {
		case simtest.PayLands:
			p := pay(e.Due)
			p.ReceivedAt, p.ReceivedCents = ptr(written(e)), &cents
		case simtest.PocketMove:
			t := cash.Transfer{ID: int64(e.ID), FromAccountID: 1, ToAccountID: int64(100 + e.Cost), AmountCents: cents, At: written(e), RecordedAt: e.Rec.At}
			if cents < 0 {
				t.FromAccountID, t.ToAccountID, t.AmountCents = t.ToAccountID, t.FromAccountID, -cents
			}
			if !e.Due.IsZero() {
				t.PaychequeID = ptr(int64(1))
			}
			out.Transfers = append(out.Transfers, t)
		case simtest.Transfer:
			if e.At.After(cfg.Opened) {
				out.Transfers = append(out.Transfers, cash.Transfer{ID: int64(e.ID), FromAccountID: accountIDs[e.Account], ToAccountID: accountIDs[e.To],
					AmountCents: cents, At: written(e), RecordedAt: e.Rec.At})
			}
		case simtest.Spend, simtest.CostPaid:
			at, dayOnly := s.Dated(e)
			if dayOnly {
				hour := 12
				if cfg.Midnight {
					hour = 0
				}
				d := simtest.DayOf(at)
				at = time.Date(d.Year(), d.Month(), d.Day(), hour, 0, 0, 0, simtest.Toronto)
			}
			t := cash.Transaction{ID: int64(e.ID), AuthorID: me, HouseholdID: owner(e.Category), CategoryID: category(e.Category),
				AmountCents: cents, At: at, BudgetMonth: day(e.For), RecordedAt: e.Rec.At, Description: "shopping"}
			account := cmp.Or(e.Rec.Account, e.Account)
			switch {
			case account == simtest.Partner:
				t.AuthorID = partner
			case !e.Rec.NoAccount && e.At.After(cfg.Opened):
				t.AccountID = ptr(accountIDs[account])
			}
			if e.Kind == simtest.CostPaid {
				c := s.Cost(e.Cost)
				switch {
				case !e.Rec.Unnamed && c.Repeats():
					t.Description = strings.ToUpper(c.Name) + " 0042 payment"
				case !c.Repeats() && !e.Rec.Unmarked:
					paid[c.ID] = append(paid[c.ID], cash.Occurrence{DueOn: day(e.Due), Status: cash.Expected, Payments: []int64{t.ID}})
				}
			}
			out.Transactions = append(out.Transactions, t)
		}
	}
	for _, p := range pays {
		source.Paycheques = append(source.Paycheques, *p)
	}
	slices.SortFunc(source.Paycheques, func(a, b cash.Paycheque) int { return cmp.Compare(a.PayOn, b.PayOn) })
	out.Sources = []cash.IncomeSource{source}

	for _, c := range cfg.Costs {
		cost := cash.PlannedCost{ID: int64(c.ID), Name: c.Name, Kind: cash.OneOff, AmountCents: c.Cents, Varies: !c.Exact, FirstDueOn: day(c.FirstDue),
			CategoryID: category(c.Category), HouseholdID: owner(c.Category), BudgetMonthOffset: c.Offset,
			EndsOn: day(c.EndsOn), CreatedOn: on(cfg.Opened), Occurrences: paid[c.ID]}
		switch {
		case c.Every > 0:
			cost.Kind, cost.Every = cash.Bill, &cash.Every{Count: c.Every, Unit: cash.Months}
		case c.Weeks > 0:
			cost.Kind, cost.Every = cash.Bill, &cash.Every{Count: c.Weeks, Unit: cash.Weeks}
		}
		if c.PaidFrom != simtest.Chequing {
			cost.PaidFromAccountID = ptr(int64(map[string]int64{simtest.CardA: 2, simtest.CardB: 3, simtest.Savings: 4}[c.PaidFrom]))
			if c.PaidFrom == simtest.Savings && cfg.Pocket {
				cost.PocketID = ptr(accountIDs[simtest.Savings])
			}
		}
		if c.HasPocket() {
			cost.PocketID = ptr(int64(100 + c.ID))
		}
		touch := func(due time.Time, o cash.Occurrence) {
			o.DueOn = day(due)
			if !slices.ContainsFunc(cost.Occurrences, func(x cash.Occurrence) bool { return x.DueOn == o.DueOn }) {
				cost.Occurrences = append(cost.Occurrences, o)
			}
		}
		for _, due := range c.Skipped {
			touch(due, cash.Occurrence{Status: cash.Skipped})
		}
		for due, to := range c.Moved {
			touch(due, cash.Occurrence{Status: cash.Expected, MovedTo: day(to)})
		}
		out.Costs = append(out.Costs, cost)
	}

	budgets := func(month time.Time) []cash.Budget {
		both := []cash.Budget{{HouseholdID: ptr(household), Name: "household"}, {Name: "personal"}}
		for i, l := range cfg.Lines {
			b := &both[1]
			if l.Household {
				b = &both[0]
			}
			bills := s.BillsIn(l, month)
			b.Lines = append(b.Lines, cash.BudgetLine{ID: int64(i + 1), Name: fmt.Sprint(l.Category), AllocationCents: l.Hand + bills,
				RecurringCents: bills, CategoryIDs: []int64{*category(l.Category)}})
		}
		return both
	}
	month := simtest.MonthStart(today)
	out.Budgets = budgets(month)
	if cfg.NextBudget {
		out.NextBudgets = budgets(month.AddDate(0, 1, 0))
	}
	return out
}

func ok(p cash.Position) bool { return p.Status == cash.StatusOK }

func calculate(s simtest.Scenario) cash.Position { return cash.Calculate(snapshot(s), s.Now) }

func dollars(c int64) string { return fmt.Sprintf("%.2f", float64(c)/100) }

func codes(p cash.Position) []string {
	var out []string
	for _, n := range slices.Concat(p.Reasons, p.Warnings) {
		out = append(out, string(n.Code))
	}
	slices.Sort(out)
	return out
}

func answer(p cash.Position, truth simtest.Figures) string {
	t, l := p.Totals, p.Limit
	return fmt.Sprintf("got   unbudgeted %s month %s lowest %s on %s from %s; warnings %v\ntruth unbudgeted %s month %s lowest %s on %s from %s\n"+
		"got   chq %s cards %s pay %s unspent %s costs %s saved %s unassigned %s\ntruth chq %s cards %s pay %s unspent %s costs %s saved %s",
		dollars(*p.UnbudgetedCents), dollars(l.MonthCents), dollars(l.LowestCents), l.LowestOn, l.From, codes(p),
		dollars(truth.Unbudgeted), dollars(truth.Month), dollars(truth.Lowest), day(truth.LowestOn), day(truth.From),
		dollars(t.ChequingCents), dollars(t.CardsCents), dollars(t.PayThisMonthCents), dollars(t.UnspentCents), dollars(t.CostsCents), dollars(t.SavedForBillsCents), dollars(t.UnassignedCents),
		dollars(truth.Chequing), dollars(truth.Cards), dollars(truth.PayComing), dollars(truth.Unspent), dollars(truth.Costs), dollars(truth.Saved))
}

// With complete books the answer is the truth, and the bank agrees.
func complete(s simtest.Scenario) string {
	p := calculate(s)
	if len(s.Broken()) > 0 || !ok(p) {
		return ""
	}
	truth := s.Truth()
	if *p.UnbudgetedCents != truth.Unbudgeted || p.Limit.MonthCents != truth.Month || p.Limit.LowestCents != truth.Lowest ||
		*p.FreeCents != truth.Free || p.Limit.From != day(truth.From) || p.Totals.ChequingCents != truth.Chequing || p.Totals.CardsCents != truth.Cards {
		return answer(p, truth)
	}
	if slices.Contains(codes(p), string(cash.CodeDifference)) {
		return "the books are right and still differ from the bank\n" + answer(p, truth)
	}
	return ""
}

// The list of where chequing is going adds up to chequing, and moving money to
// savings as suggested never lowers what is free.
func explains(s simtest.Scenario) string {
	in := snapshot(s)
	p := cash.Calculate(in, s.Now)
	if !ok(p) {
		return ""
	}
	var total int64
	for _, use := range p.Breakdown {
		total += use.AmountCents
		if use.AmountCents < 0 && !slices.Contains([]cash.UseKind{cash.UsePay, cash.UseCard, cash.UseFree}, use.Kind) {
			return fmt.Sprintf("%s takes %s", use.Label, dollars(use.AmountCents))
		}
	}
	if total != p.Totals.ChequingCents {
		return fmt.Sprintf("the list adds up to %s, not %s: %+v", dollars(total), dollars(p.Totals.ChequingCents), p.Breakdown)
	}
	for i, t := range p.Transfers {
		in.Transfers = append(slices.Clone(in.Transfers), cash.Transfer{ID: 1<<41 + int64(i), FromAccountID: t.FromAccountID, ToAccountID: t.ToAccountID, AmountCents: t.AmountCents, At: s.Now, RecordedAt: s.Now})
	}
	if len(p.Transfers) == 0 {
		return ""
	}
	q := cash.Calculate(in, s.Now)
	if ok(q) && (*q.FreeCents < *p.FreeCents || len(q.Transfers) > len(p.Transfers)) {
		return fmt.Sprintf("free %s became %s after %+v, then %+v", dollars(*p.FreeCents), dollars(*q.FreeCents), p.Transfers, q.Transfers)
	}
	return ""
}

// With a mistake in the books, a figure above the truth comes with a warning
// that says it may be high, by enough, unless nothing could have shown it.
func explained(s simtest.Scenario) string {
	p := calculate(s)
	if !ok(p) {
		return ""
	}
	truth, allowed, warned := s.Truth(), s.Unknowable()+s.OnCheckDay(), false
	for _, n := range p.Warnings {
		if p.Direction(n) != "high" {
			continue
		}
		warned = true
		switch n.Code {
		case cash.CodeDifference, cash.CodeOpeningDay:
			allowed += max(n.AmountCents, -n.AmountCents)
		default:
			for _, e := range s.Happened() {
				if e.Kind == simtest.PayLands && day(e.Due) == n.Date {
					allowed += e.Cents
				}
			}
			allowed += s.Config.PayCents
		}
	}
	free := truth.Free
	if warned && p.Limit.From != day(truth.From) {
		// A few cents owed or not decide which payment is next, and so from when
		// the lowest point counts.
		free = max(truth.Month, *p.FreeCents)
	}
	// A bill that a logged charge may have paid still holds its part of the line,
	// and that may leave chequing later than everyday spending would. It moves
	// the lowest point only, by no more than that part. Paid in the month after
	// the one it is budgeted in, it is on the wrong line until it is linked:
	// unbudgeted cash is higher by what the plan still holds for it.
	later, held := int64(0), int64(0)
	for _, n := range p.Warnings {
		// Spending logged too high is taken from its line instead, and that part
		// of the line may leave chequing later than the purchase did.
		if n.Code == cash.CodeDifference && p.Limit.By == cash.LowestPoint {
			later += max(n.AmountCents, -n.AmountCents)
		}
		// Money put in a cost's pocket after it was paid is taken to be for the date
		// that was paid, while nobody has linked the payment.
		if (n.Code == cash.CodeOverdueCost || n.Code == cash.CodeMayBePaid) && p.Limit.By == cash.LowestPoint {
			paid := false
			for _, e := range s.Happened() {
				if int64(e.Cost) == n.PlannedCostID {
					paid = paid || (e.Kind == simtest.CostPaid && (e.Rec.Unmarked || e.Rec.Unnamed))
					if paid && e.Kind == simtest.PocketMove {
						later += max(e.Cents, 0)
					}
				}
			}
		}
		for _, cost := range p.Costs {
			if n.Code == cash.CodeMayBePaid && n.PlannedCostID == cost.PlannedCostID && n.Date == cost.DueOn {
				held += cost.CountedCents
				if p.Limit.By == cash.LowestPoint {
					later += cost.CoveredByBudgetCents
				}
			}
		}
	}
	if *p.UnbudgetedCents <= truth.Unbudgeted+allowed+held && *p.FreeCents <= free+allowed+later {
		return ""
	}
	return answer(p, truth) + "\nallowed above the truth: " + dollars(allowed)
}

// After spending all of free to spend, free to spend is zero and chequing never
// falls below the cushion from the next card payment on.
func spendable(s simtest.Scenario) string {
	in := snapshot(s)
	p := cash.Calculate(in, s.Now)
	if !ok(p) || *p.FreeCents <= 0 {
		return ""
	}
	// On the card paid next, or from chequing without one.
	account, soonest := int64(1), cash.Date("9999-12-31")
	for _, payment := range p.Projection.Payments {
		if payment.Date < soonest && payment.Date > p.Today {
			account, soonest = payment.AccountID, payment.Date
		}
	}
	in.Transactions = append(slices.Clone(in.Transactions), cash.Transaction{ID: 1 << 40, AuthorID: me, AccountID: &account, AmountCents: *p.FreeCents, At: s.Now, RecordedAt: s.Now})
	q := cash.Calculate(in, s.Now)
	if !ok(q) {
		return ""
	}
	for _, d := range q.Projection.Days {
		if d.Date >= p.Limit.From && d.BalanceCents < s.Config.Cushion {
			return fmt.Sprintf("spending %s leaves %s on %s\n%s", dollars(*p.FreeCents), dollars(d.BalanceCents), d.Date, answer(p, s.Truth()))
		}
	}
	if *q.FreeCents < 0 {
		return fmt.Sprintf("spending %s leaves %s free\n%s", dollars(*p.FreeCents), dollars(*q.FreeCents), answer(p, s.Truth()))
	}
	return ""
}

// Accepting every difference at a check made now makes every balance the bank's.
func accepted(s simtest.Scenario) string {
	if s.Now.Sub(s.Config.Opened) < 48*time.Hour {
		return ""
	}
	s.Events = append(slices.Clone(s.Events), simtest.Event{ID: 1 << 20, Kind: simtest.BankCheck, At: s.Now})
	in := snapshot(s)
	cash.Settle(&in, s.Now)
	for i := range in.Accounts {
		a := &in.Accounts[i]
		last := &a.Readings[len(a.Readings)-1]
		last.AdjustmentCents = ptr(a.DifferenceCents)
	}
	cash.Settle(&in, s.Now)
	for _, a := range in.Accounts {
		if a.Kind == cash.Pocket {
			continue
		}
		if a.DifferenceCents != 0 {
			return fmt.Sprintf("%s still differs by %s", a.Name, dollars(a.DifferenceCents))
		}
		// What is known only by today's day may still be on its way.
		var either int64
		for _, e := range s.Happened() {
			at, _ := s.Dated(e)
			if s.Known(e) && (simtest.DayOf(at).Equal(s.Today()) || at.After(s.Now)) {
				either += max(e.Cents, -e.Cents) + max(e.Rec.Cents, -e.Rec.Cents)
			}
		}
		if off := a.Balance.AmountCents - s.Balance(a.Name, s.Now); max(off, -off) > either {
			return fmt.Sprintf("%s is %s and the bank says %s", a.Name, dollars(a.Balance.AmountCents), dollars(s.Balance(a.Name, s.Now)))
		}
	}
	return ""
}

// A date is a date: noon or midnight, the answer and its notices are the same.
func dateOnly(s simtest.Scenario) string {
	describe := func(p cash.Position) string {
		if !ok(p) {
			return fmt.Sprint(p.Status, codes(p))
		}
		return fmt.Sprint(*p.UnbudgetedCents, *p.FreeCents, codes(p))
	}
	other := s
	other.Config.Midnight = !s.Config.Midnight
	if x, y := describe(calculate(s)), describe(calculate(other)); x != y {
		return x + "\n" + y
	}
	return ""
}

// Correcting one record moves the month's figures by no more than it explains.
func noJump(s simtest.Scenario) string {
	broken := s.Broken()
	p := calculate(s)
	if len(broken) == 0 || !ok(p) {
		return ""
	}
	e := broken[0]
	after := s
	after.Events = slices.Clone(s.Events)
	for i := range after.Events {
		if after.Events[i].ID == e.ID {
			after.Events[i].Rec = simtest.Record{At: e.At}
		}
	}
	q := calculate(after)
	if !ok(q) {
		return ""
	}
	// Both sides of the entry, and a planned cost released by it.
	bound := max(e.Cents, -e.Cents) + max(e.Rec.Cents, -e.Rec.Cents) + s.Cost(e.Cost).Cents
	if e.Kind == simtest.PayLands {
		bound += s.Config.PayCents
	}
	moved, month := *q.UnbudgetedCents-*p.UnbudgetedCents, q.Limit.MonthCents-p.Limit.MonthCents
	if max(moved, -moved) <= bound && max(month, -month) <= bound {
		return ""
	}
	return fmt.Sprintf("correcting #%d explains %s\nbefore: %s\nafter:  %s", e.ID, dollars(bound), answer(p, s.Truth()), answer(q, after.Truth()))
}

var properties = []struct {
	name string
	run  func(simtest.Scenario) string
}{
	{"complete books are exact", complete},
	{"the list adds up to chequing", explains},
	{"a high answer says so", explained},
	{"all of it can be spent", spendable},
	{"an accepted difference settles the account", accepted},
	{"midnight reads as noon", dateOnly},
	{"one correction, bounded change", noJump},
}

type tally struct {
	sync.Mutex
	asked, answered map[string]int
	reasons, seen   map[string]int
	broke           map[string]int
	limits          map[cash.LimitKind]int
	smallest        map[string]string
	size            map[string]int
}

func (a *tally) try(seed uint64) {
	for kind, s := range map[string]simtest.Scenario{"complete": simtest.Generate(seed), "partial": simtest.Faulty(seed)} {
		p := calculate(s)
		a.Lock()
		a.asked[kind]++
		if ok(p) {
			a.answered[kind]++
			a.limits[p.Limit.By]++
		}
		for _, n := range p.Reasons {
			a.reasons[string(n.Code)]++
		}
		for _, n := range p.Warnings {
			a.seen[string(n.Code)]++
		}
		a.Unlock()
		for _, property := range properties {
			if property.run(s) == "" {
				continue
			}
			a.Lock()
			a.broke[property.name]++
			shrink := a.broke[property.name] <= 6
			a.Unlock()
			if !shrink {
				continue
			}
			small := simtest.Shrink(s, func(c simtest.Scenario) bool { return property.run(c) != "" })
			a.Lock()
			if n := len(small.Events); a.smallest[property.name] == "" || n < a.size[property.name] {
				a.size[property.name] = n
				a.smallest[property.name] = fmt.Sprintf("(seed %d)\n%s%s", seed, small, property.run(small))
			}
			a.Unlock()
		}
	}
}

func TestSim(t *testing.T) {
	number := func(name string, otherwise uint64) uint64 {
		if v, err := strconv.ParseUint(os.Getenv(name), 10, 64); err == nil {
			return v
		}
		return otherwise
	}
	first, count := number("SIM_FIRST", 0), number("SIM_SEEDS", 1500)
	if one := os.Getenv("SIM_SEED"); one != "" {
		first, count = number("SIM_SEED", 0), 1
	}
	var stop time.Time
	if v, err := time.ParseDuration(os.Getenv("SIM_FOR")); err == nil {
		count, stop = 1<<62, time.Now().Add(v)
	}
	all := &tally{asked: map[string]int{}, answered: map[string]int{}, reasons: map[string]int{}, seen: map[string]int{},
		broke: map[string]int{}, limits: map[cash.LimitKind]int{}, smallest: map[string]string{}, size: map[string]int{}}
	// Half the CPUs: other work shares the machine.
	shards := uint64(max(1, runtime.NumCPU()/2))
	var wait sync.WaitGroup
	for shard := range shards {
		wait.Go(func() {
			for n := shard; n < count && (stop.IsZero() || time.Now().Before(stop)); n += shards {
				all.try(first + n)
			}
		})
	}
	wait.Wait()

	t.Logf("%d seeds from %d; ok answers: complete %d/%d, partial %d/%d", all.asked["complete"], first,
		all.answered["complete"], all.asked["complete"], all.answered["partial"], all.asked["partial"])
	t.Logf("blocked by %v", all.reasons)
	t.Logf("warned of %v", all.seen)
	t.Logf("limited by %v", all.limits)
	for name, text := range all.smallest {
		t.Errorf("%q broke %d time(s), smallest %s\n", name, all.broke[name], text)
	}
	// A calculation that never answers would satisfy everything above.
	if all.asked["complete"] > 100 {
		for kind, tenths := range map[string]int{"complete": 8, "partial": 6} {
			if all.answered[kind]*10 < all.asked[kind]*tenths {
				t.Errorf("only %d of %d %s scenarios got an answer: the properties are hardly exercised", all.answered[kind], all.asked[kind], kind)
			}
		}
	}
}
