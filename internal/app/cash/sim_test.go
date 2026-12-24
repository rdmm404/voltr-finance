// The randomised simulator of the cash position. It keeps the truth of a made-up
// household in simtest, shows Calculate only what was written down, and checks
// three properties whenever the answer is ok.
//
//	SIM_SEEDS=200000 go test -run Sim -v ./internal/app/cash   long run
//	SIM_FOR=4m SIM_FIRST=1000000 go test -run Sim -v ./internal/app/cash   long, by time
//	SIM_SEED=123     go test -run Sim -v ./internal/app/cash   one seed
//	SIM_OFF=split,dayonly,late,pay,partner,horizon,schedule,freq,moves,ends,closed,waiting,savings,ahead,replaced,midnight
//	switches hazards off; SIM_OFF=extras drops the last ten
package cash_test

import (
	"fmt"
	"maps"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"rdmm404/voltr-finance/internal/app/cash"
	"rdmm404/voltr-finance/internal/app/cash/simtest"
)

const (
	me, partner, household = int64(1), int64(2), int64(9)
	preStoryTransaction    = int64(1_000_000)
)

var accountIDs = map[string]int64{simtest.Chequing: 1, simtest.CardA: 2, simtest.CardB: 3, simtest.Savings: 4}

// replacedID is a closed chequing account, so the snapshot does not have it.
const replacedID = 99

func ptr[T any](v T) *T { return &v }

func day(t time.Time) cash.Date {
	if t.IsZero() {
		return ""
	}
	return cash.Date(t.Format(time.DateOnly))
}

func instant(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func category(c int) *int64 {
	if c == simtest.NoCategory {
		return nil
	}
	return ptr(int64(100 + c))
}

func home(is bool) *int64 {
	if !is {
		return nil
	}
	return ptr(household)
}

// snapshot turns what was written down into the implementation's models.
func snapshot(s simtest.Scenario) cash.Snapshot {
	cfg, records := s.Config, s.Records()
	out := cash.Snapshot{UserID: me,
		Settings: cash.Settings{CushionCents: cfg.Cushion, HorizonDays: cfg.HorizonDays, MaxAgeDays: 3}}

	latest := records.Latest()
	for _, name := range []string{simtest.Chequing, simtest.CardA, simtest.CardB} {
		kind := cash.Card
		if name == simtest.Chequing {
			kind = cash.Chequing
		}
		if s.Closed(name) {
			continue
		}
		state := cash.AccountState{Account: cash.Account{ID: accountIDs[name], Name: name, Kind: kind}}
		if b, ok := latest[name]; ok {
			state.Balance = &cash.Balance{AccountID: state.ID, AmountCents: b.Cents, AsOf: b.AsOf, Source: "manual"}
			for _, older := range records.Snapshots {
				if older.Account == name && older.AsOf.Before(b.AsOf) && (state.Previous == nil || older.AsOf.After(state.Previous.AsOf)) {
					state.Previous = &cash.Balance{AccountID: state.ID, AmountCents: older.Cents, AsOf: older.AsOf, Source: "manual"}
				}
			}
		}
		out.Accounts = append(out.Accounts, state)
	}

	if slices.ContainsFunc(cfg.Costs, func(c simtest.Cost) bool { return c.PaidFrom == simtest.Savings }) {
		out.Accounts = append(out.Accounts, cash.AccountState{Account: cash.Account{ID: accountIDs[simtest.Savings], Name: simtest.Savings, Kind: cash.Savings}})
	}

	if b := records.Closed; b != nil {
		id := accountIDs[b.Account]
		out.ClosedCards = []cash.AccountState{{Account: cash.Account{ID: id, Name: b.Account, Kind: cash.Card, ClosedOn: day(cfg.ClosedOn)},
			Balance: &cash.Balance{AccountID: id, AmountCents: b.Cents, AsOf: b.AsOf, Source: "manual"}}}
	}

	var checked time.Time
	for _, c := range records.Checkpoints {
		if !c.RecordedAt.Before(checked) {
			checked, out.CompleteThrough = c.RecordedAt, day(c.Through)
		}
	}

	source := cash.IncomeSource{ID: 1, Name: "Pay", Frequency: cash.Biweekly, AnchorOn: day(cfg.PayAnchor), AmountCents: cfg.PayCents,
		EndsOn: day(cfg.PayEnds), SecondDay: cfg.SecondDay}
	switch cfg.Frequency {
	case "semimonthly":
		source.Frequency = cash.Semimonthly
	case "monthly":
		source.Frequency = cash.Monthly
	}
	rows := map[cash.Date]*cash.Paycheque{}
	row := func(on time.Time) *cash.Paycheque {
		d := day(on)
		if rows[d] == nil {
			rows[d] = &cash.Paycheque{ID: int64(len(rows) + 1), PayOn: d, Origin: cash.OriginManual}
		}
		return rows[d]
	}
	for _, x := range cfg.Schedule {
		p := row(x.Real)
		p.Origin = cash.OriginSchedule
		if x.Cents != 0 {
			p.ExpectedCents = ptr(x.Cents)
		}
	}
	for _, m := range records.Waiting {
		row(m.PayOn).WaitingAsOf = ptr(m.RecordedAt)
	}
	for _, m := range records.Received {
		p := row(m.PayOn)
		p.ReceivedOn, p.ReceivedAt, p.ReceivedCents = day(m.On), instant(m.At), ptr(m.Cents)
	}
	for _, m := range records.Moved {
		p := row(m.PayOn)
		p.MovedOn, p.MovedAt = day(m.On), instant(m.At)
	}
	for _, m := range records.Choices {
		row(m.PayOn).SetAsideCents = ptr(m.Cents)
	}
	for _, p := range rows {
		source.Paycheques = append(source.Paycheques, *p)
	}
	slices.SortFunc(source.Paycheques, func(a, b cash.Paycheque) int { return strings.Compare(string(a.PayOn), string(b.PayOn)) })
	if r := cfg.Rule; r != nil {
		rule := cash.SetAsideRule{ID: 1, StartsOn: day(r.StartsOn)}
		if r.PayOfMonth > 0 {
			rule.PayOfMonth = ptr(r.PayOfMonth)
		}
		if r.Cents > 0 {
			rule.AmountCents = ptr(r.Cents)
		}
		source.Rules = []cash.SetAsideRule{rule}
		if n := cfg.NewRule; n != nil && !cfg.EditUnrecorded {
			source.Rules[0].EndsOn = day(n.StartsOn.AddDate(0, 0, -1))
			edited := cash.SetAsideRule{ID: 2, StartsOn: day(n.StartsOn)}
			if n.PayOfMonth > 0 {
				edited.PayOfMonth = ptr(n.PayOfMonth)
			}
			if n.Cents > 0 {
				edited.AmountCents = ptr(n.Cents)
			}
			source.Rules = append(source.Rules, edited)
		}
	}
	out.Sources = []cash.IncomeSource{source}

	for _, c := range cfg.Costs {
		cost := cash.PlannedCost{ID: int64(c.ID), Name: c.Name, AmountCents: c.Cents, FirstDueOn: day(c.FirstDue),
			CategoryID: category(c.Category), HouseholdID: home(c.Household), BudgetMonthOffset: c.MonthOffset, Confidence: cash.Confirmed,
			EndsOn: day(c.EndsOn)}
		if c.EveryMonths > 0 {
			cost.EveryMonths = ptr(c.EveryMonths)
		}
		if c.PaidFrom != "" && c.PaidFrom != simtest.Chequing {
			cost.PaidFromAccountID = ptr(accountIDs[c.PaidFrom])
		}
		if c.ID == cfg.Replaced {
			cost.PaidFromAccountID = ptr(int64(replacedID))
		}
		for _, p := range records.Paid {
			if p.Cost != c.ID {
				continue
			}
			o := cash.Occurrence{DueOn: day(p.Due), Status: cash.Paid, PaidOn: day(p.On), PaidAt: instant(p.At), AmountCents: ptr(p.Cents)}
			if p.Account != "" {
				o.PaidFromAccountID = ptr(accountIDs[p.Account])
			}
			if p.Txn != 0 {
				o.TransactionID = ptr(int64(p.Txn))
			}
			cost.Occurrences = append(cost.Occurrences, o)
		}
		for _, p := range records.Skipped {
			if p.Cost == c.ID && !slices.ContainsFunc(cost.Occurrences, func(o cash.Occurrence) bool { return o.DueOn == day(p.Due) }) {
				cost.Occurrences = append(cost.Occurrences, cash.Occurrence{DueOn: day(p.Due), Status: cash.Skipped})
			}
		}
		for _, e := range s.Events {
			if e.Kind != simtest.Move || e.Cost != c.ID || e.At.After(s.Now) {
				continue
			}
			i := slices.IndexFunc(cost.Occurrences, func(o cash.Occurrence) bool { return o.DueOn == day(e.Due) })
			if i < 0 {
				i = len(cost.Occurrences)
				cost.Occurrences = append(cost.Occurrences, cash.Occurrence{DueOn: day(e.Due), Status: cash.Expected})
			}
			cost.Occurrences[i].MovedTo = day(e.PayOn)
		}
		out.Costs = append(out.Costs, cost)
	}

	budgets := []cash.Budget{{HouseholdID: ptr(household), Name: "household"}, {Name: "personal"}}
	for i, l := range cfg.Lines {
		b := &budgets[1]
		if l.Household {
			b = &budgets[0]
		}
		b.Lines = append(b.Lines, cash.BudgetLine{ID: int64(i + 1), Name: l.Name, AllocationCents: l.Cents, CategoryIDs: []int64{*category(l.Category)}})
	}
	if cfg.NoBudget {
		for i := range budgets {
			budgets[i].Missing, budgets[i].Lines = true, nil
		}
	}
	out.Budgets = budgets
	if !cfg.NoBudget {
		out.NextBudgets = budgets
	}

	for _, t := range records.Transactions {
		txn := cash.Transaction{ID: int64(t.ID), AuthorID: me, HouseholdID: home(t.House), CategoryID: category(t.Category),
			AmountCents: t.Cents, At: t.At, RecordedAt: t.LoggedAt}
		if t.ID < 0 {
			txn.ID = preStoryTransaction
		}
		if t.Partner {
			txn.AuthorID = partner
		}
		out.Transactions = append(out.Transactions, txn)
	}
	slices.SortFunc(out.Transactions, func(a, b cash.Transaction) int {
		if c := a.At.Compare(b.At); c != 0 {
			return c
		}
		return int(a.ID - b.ID)
	})
	return out
}

func calculate(s simtest.Scenario) (p cash.Position, crashed string) {
	defer func() {
		if r := recover(); r != nil {
			crashed = fmt.Sprint("Calculate panicked: ", r)
		}
	}()
	return cash.Calculate(snapshot(s), s.Now), ""
}

func money(c int64) string { return fmt.Sprintf("%.2f", float64(c)/100) }

func answer(p cash.Position, truth simtest.Figures) string {
	var notes []string
	for _, n := range p.Warnings {
		notes = append(notes, string(n.Code))
	}
	t := p.Totals
	return fmt.Sprintf("got   wiggle %s free %s  warnings %v\ntruth wiggle %s free %s\n"+
		"got   chq %s pay %s/%s cards %s since %s paidSince %s unspent %s aside %s/%s costs %s\n"+
		"truth chq %s pay %s/%s cards %s                  unspent %s aside %s/%s costs %s",
		money(*p.WiggleCents), money(*p.FreeCents), notes, money(truth.Wiggle), money(truth.Free),
		money(t.ChequingCents), money(t.PayThisMonthCents), money(t.PayAfterMonthEndCents), money(t.CardsCents), money(t.LoggedSinceCents),
		money(t.PaidSinceCents), money(t.UnspentCents), money(t.SetAsideCents), money(t.SetAsideAfterMonthEndCents), money(t.CostsCents),
		money(truth.Chequing), money(truth.PayComing), money(truth.PayLater), money(truth.Cards), money(truth.Unspent),
		money(truth.SetAside), money(truth.SetAsideLater), money(truth.Obligations))
}

func ok(p cash.Position) bool {
	return p.Status == cash.StatusOK && p.WiggleCents != nil && p.FreeCents != nil
}

// A check returns why a scenario breaks its property, or "".
type check struct {
	name string
	run  func(simtest.Scenario) string
}

// Property 1: with everything recorded, the answer is the truth.
func complete(s simtest.Scenario) string {
	if len(s.Missing()) != 0 || !s.Exact() {
		return ""
	}
	p, crashed := calculate(s)
	if crashed != "" || !ok(p) {
		return crashed
	}
	truth := s.Truth()
	if *p.WiggleCents == truth.Wiggle && *p.FreeCents == truth.Free {
		return ""
	}
	return answer(p, truth)
}

// A date is a date: noon or midnight, the answer and its notices are the same.
func dateOnly(s simtest.Scenario) string {
	if !s.Config.Midnight {
		return ""
	}
	noon := s
	noon.Config.Midnight = false
	a, crashedA := calculate(s)
	b, crashedB := calculate(noon)
	describe := func(p cash.Position) string {
		var codes []string
		for _, n := range slices.Concat(p.Reasons, p.Warnings) {
			codes = append(codes, string(n.Code))
		}
		slices.Sort(codes)
		if !ok(p) {
			return fmt.Sprintf("%s %v", p.Status, codes)
		}
		return fmt.Sprintf("wiggle %s free %s %v", money(*p.WiggleCents), money(*p.FreeCents), codes)
	}
	if crashedA+crashedB != "" {
		return crashedA + crashedB
	}
	if x, y := describe(a), describe(b); x != y {
		return "midnight: " + x + "\nnoon:     " + y
	}
	return ""
}

// Property 2: with something missing, needs_update, a warning, or err low.
func neverHigh(s simtest.Scenario) string {
	p, crashed := calculate(s)
	if crashed != "" || !ok(p) || len(p.Warnings) > 0 {
		return crashed
	}
	truth, allowed := s.Truth(), s.Unknowable()
	if *p.WiggleCents <= truth.Wiggle+allowed && *p.FreeCents <= truth.Free+allowed {
		return ""
	}
	return answer(p, truth) + "\nunknowable spending allowed: " + money(allowed)
}

// Property 3: one more record moves the answer by no more than it explains.
func noJump(s simtest.Scenario, record simtest.Event) string {
	after := s
	after.Events = append(slices.Clone(s.Events), record)
	a, crashedA := calculate(s)
	b, crashedB := calculate(after)
	if crashedA+crashedB != "" || !ok(a) || !ok(b) {
		return crashedA + crashedB
	}
	bound := s.Explains(record)
	wiggle, free := *b.WiggleCents-*a.WiggleCents, *b.FreeCents-*a.FreeCents
	// What the books held for a set-aside can differ from what was moved, when
	// the pay or the rule is not up to date in them.
	if record.Kind == simtest.MarkMoved {
		for _, item := range a.SetAsides {
			if item.PayOn == day(record.PayOn) {
				bound = max(bound, item.AmountCents)
			}
		}
	}
	freeBound := bound
	// A payment that was logged but not marked is subtracted twice (low). Marking
	// it releases the planned cost as well as settling the transaction.
	if record.Kind == simtest.MarkPaid && (record.Link || slices.ContainsFunc(b.Costs, func(x cash.CostItem) bool {
		return x.PlannedCostID == int64(record.Cost) && x.DueOn == day(record.Due) && x.TransactionID != nil
	})) {
		c, _ := s.Cost(record.Cost)
		freeBound += c.Cents
	}
	if max(wiggle, -wiggle) <= bound && max(free, -free) <= freeBound {
		return ""
	}
	return fmt.Sprintf("after also recording: %s\nwiggle moved %s and free %s, but the record only explains %s\nbefore: %s\nafter:  %s",
		record, money(wiggle), money(free), money(bound), answer(a, s.Truth()), answer(b, after.Truth()))
}

// A category-less payment left unlinked may be subtracted twice: it must say so.
func unlinkedWarns(s simtest.Scenario) string {
	p, crashed := calculate(s)
	if crashed != "" || !ok(p) {
		return crashed
	}
	for i, e := range s.Events {
		c, found := s.Cost(e.Cost)
		if e.Kind != simtest.MarkPaid || e.Link || !found || c.Category != simtest.NoCategory || e.At.After(s.Now) {
			continue
		}
		linked := s
		linked.Events = slices.Clone(s.Events)
		linked.Events[i].Link = true
		q, crashed := calculate(linked)
		if crashed != "" || !ok(q) || (*q.WiggleCents <= *p.WiggleCents && *q.FreeCents <= *p.FreeCents) {
			continue
		}
		if !slices.ContainsFunc(p.Warnings, func(n cash.Notice) bool { return n.Code == cash.CodePossibleDuplicate }) {
			return "linking the payment raises the answer, but nothing warned\n" + answer(p, s.Truth())
		}
	}
	return ""
}

// Stricter than property 2: a warning excuses a high answer only if it says the
// answer may be high, and "that pay may have landed" only by that pay.
func explained(s simtest.Scenario) string {
	p, crashed := calculate(s)
	if crashed != "" || !ok(p) || len(p.Warnings) == 0 {
		return crashed
	}
	truth, allowed := s.Truth(), s.Unknowable()
	for _, n := range p.Warnings {
		switch n.Code {
		case cash.CodeBalancesApart, cash.CodePaidAccountUnknown, cash.CodeCreditSinceBalance:
			return ""
		case cash.CodeSetAsideUnsure:
			// Only what the pay brought beyond the expected amount.
			for _, e := range s.Events {
				if e.Kind == simtest.PayLands && day(e.PayOn) == n.Date {
					for _, pay := range p.Pays {
						if pay.PayOn == n.Date {
							allowed += max(0, e.Cents-pay.AmountCents)
						}
					}
				}
			}
		case cash.CodeAssumedPayment:
			// The purchase taken to be the payment may not be it.
			for _, t := range s.Records().Transactions {
				if int64(t.ID) == n.TransactionID {
					allowed += t.Cents
				}
			}
		case cash.CodePayMayHaveLanded:
			// What is counted twice is what the pay really brought.
			for _, pay := range p.Pays {
				if pay.PayOn != n.Date {
					continue
				}
				brought := pay.AmountCents
				for _, e := range s.Events {
					if e.Kind == simtest.PayLands && day(e.PayOn) == n.Date {
						brought = max(brought, e.Cents)
					}
				}
				allowed += brought
			}
		}
	}
	if *p.WiggleCents <= truth.Wiggle+allowed && *p.FreeCents <= truth.Free+allowed {
		return ""
	}
	return answer(p, truth) + "\nallowed above the truth: " + money(allowed)
}

type failure struct {
	property string
	seed     uint64
	s        simtest.Scenario
	detail   string
}

// signature groups failures that shrank to the same shape.
func (f failure) signature() string {
	var kinds []string
	for _, e := range f.s.Events {
		if e.At.After(f.s.Now) {
			continue
		}
		kind := string(e.Kind)
		if e.DayOnly {
			kind += " (day only)"
		}
		if e.Link {
			kind += " (linked)"
		}
		kinds = append(kinds, kind)
	}
	slices.Sort(kinds)
	p, _ := calculate(f.s)
	var warnings []string
	for _, n := range p.Warnings {
		warnings = append(warnings, string(n.Code))
	}
	slices.Sort(warnings)
	return f.property + ": " + strings.Join(slices.Compact(kinds), ", ") + " | " + strings.Join(slices.Compact(warnings), ",")
}

func hazards() simtest.Hazards {
	h := simtest.AllHazards
	for _, off := range strings.Split(os.Getenv("SIM_OFF"), ",") {
		switch off {
		case "split":
			h.SplitBalances = false
		case "dayonly":
			h.DayOnly = false
		case "late":
			h.Late = false
		case "pay":
			h.EarlyLatePay = false
		case "partner":
			h.Partner = false
		case "horizon":
			h.Horizon = false
		case "schedule":
			h.Schedule = false
		case "freq":
			h.Frequencies = false
		case "moves":
			h.Moves = false
		case "ends":
			h.Ends = false
		case "closed":
			h.Closed = false
		case "waiting":
			h.Waiting = false
		case "savings":
			h.Savings = false
		case "ahead":
			h.Ahead = false
		case "replaced":
			h.Replaced = false
		case "midnight":
			h.Midnight = false
		case "extras":
			h.Schedule, h.Frequencies, h.Moves, h.Ends, h.Closed, h.Waiting = false, false, false, false, false, false
			h.Savings, h.Ahead, h.Replaced, h.Midnight = false, false, false, false
		}
	}
	return h
}

// tally is what one shard of seeds found.
type tally struct {
	found                          map[string]failure
	hits, shrunk                   map[string]int
	asked, answered                map[string]int
	faults, faultsOK, faultsWarned map[string]int
	features, featuresOK           map[string]int
	blocked                        map[cash.Code]int
	seeds                          uint64
}

func newTally() *tally {
	return &tally{found: map[string]failure{}, hits: map[string]int{}, shrunk: map[string]int{}, asked: map[string]int{},
		answered: map[string]int{}, faults: map[string]int{}, faultsOK: map[string]int{}, faultsWarned: map[string]int{},
		blocked: map[cash.Code]int{}, features: map[string]int{}, featuresOK: map[string]int{}}
}

func add[K comparable](into, from map[K]int) {
	for k, v := range from {
		into[k] += v
	}
}

func (a *tally) keep(f failure) {
	key := f.signature()
	if old, seen := a.found[key]; !seen || len(f.s.Events) < len(old.s.Events) {
		a.found[key] = f
	}
}

func (a *tally) merge(b *tally) {
	for _, f := range b.found {
		a.keep(f)
	}
	add(a.hits, b.hits)
	add(a.asked, b.asked)
	add(a.answered, b.answered)
	add(a.faults, b.faults)
	add(a.faultsOK, b.faultsOK)
	add(a.faultsWarned, b.faultsWarned)
	add(a.blocked, b.blocked)
	add(a.features, b.features)
	add(a.featuresOK, b.featuresOK)
	a.seeds += b.seeds
}

// report shrinks a failing scenario and keeps the smallest of its shape.
func (a *tally) report(long bool, property string, seed uint64, s simtest.Scenario, fails func(simtest.Scenario) string) {
	a.hits[property]++
	// Shrinking is the slow part: the short run does it once per property and
	// shard, the long one a few times for each mix of faults.
	bucket, limit := property, 1
	if long {
		bucket, limit = property+strings.Join(s.Faults, "+"), 3
	}
	if a.shrunk[bucket]++; a.shrunk[bucket] > limit {
		return
	}
	small := simtest.Shrink(s, func(c simtest.Scenario) bool { return fails(c) != "" })
	a.keep(failure{property: property, seed: seed, s: small, detail: fails(small)})
}

func (a *tally) ask(kind string, s simtest.Scenario) (cash.Position, bool) {
	a.asked[kind]++
	p, _ := calculate(s)
	for _, feature := range s.Features() {
		a.features[feature]++
		if ok(p) {
			a.featuresOK[feature]++
		}
	}
	if ok(p) {
		a.answered[kind]++
		return p, true
	}
	for _, reason := range p.Reasons {
		a.blocked[reason.Code]++
	}
	return p, false
}

// try runs every property on one seed.
func (a *tally) try(seed uint64, h simtest.Hazards, long bool) {
	a.seeds++
	hold := func(s simtest.Scenario) {
		for _, c := range []check{{"never high without a warning", neverHigh}, {"midnight reads as noon", dateOnly}, {"unlinked payment warns", unlinkedWarns}, {"never higher than its warnings explain", explained}} {
			if c.run(s) != "" {
				a.report(long, c.name, seed, s, c.run)
			}
		}
		if missing := s.Missing(); len(missing) > 0 {
			record := missing[int(seed%uint64(len(missing)))]
			jump := func(s simtest.Scenario) string { return noJump(s, record) }
			if jump(s) != "" {
				a.report(long, "one record, bounded change", seed, s, jump)
			}
		}
	}
	raw := simtest.Generate(seed, h)
	full := raw.Complete(seed)
	if full.Exact() {
		a.ask("complete", full)
	}
	if complete(full) != "" {
		a.report(long, "complete books are exact", seed, full, complete)
	}
	hold(full)
	hold(raw)

	partial := simtest.Faulty(seed, h)
	p, got := a.ask("partial", partial)
	for _, fault := range partial.Faults {
		a.faults[fault]++
		if got {
			a.faultsOK[fault]++
			if len(p.Warnings) > 0 {
				a.faultsWarned[fault]++
			}
		}
	}
	hold(partial)
}

func TestSim(t *testing.T) {
	first, count := uint64(0), uint64(1000)
	long := false
	if v, err := strconv.ParseUint(os.Getenv("SIM_SEEDS"), 10, 64); err == nil {
		count, long = v, true
	}
	if v, err := strconv.ParseUint(os.Getenv("SIM_FIRST"), 10, 64); err == nil {
		first = v
	}
	if v, err := strconv.ParseUint(os.Getenv("SIM_SEED"), 10, 64); err == nil {
		first, count = v, 1
	}
	var stop time.Time
	if v, err := time.ParseDuration(os.Getenv("SIM_FOR")); err == nil {
		long, count, stop = true, 1<<62, time.Now().Add(v)
	}
	h := hazards()

	// Half the CPUs: other work shares the machine.
	shards := uint64(max(1, runtime.NumCPU()/2))
	tallies := make([]*tally, shards)
	t.Run("shards", func(t *testing.T) {
		for shard := range shards {
			tallies[shard] = newTally()
			t.Run(strconv.FormatUint(shard, 10), func(t *testing.T) {
				t.Parallel()
				for n := shard; n < count && (stop.IsZero() || time.Now().Before(stop)); n += shards {
					tallies[shard].try(first+n, h, long)
				}
			})
		}
	})
	all := newTally()
	for _, part := range tallies {
		all.merge(part)
	}

	t.Logf("%d seeds from %d on %d shards; ok answers: complete %d/%d, partial %d/%d", all.seeds, first, shards,
		all.answered["complete"], all.asked["complete"], all.answered["partial"], all.asked["partial"])
	t.Logf("reasons when blocked: %v", all.blocked)
	for _, k := range simtest.FaultKinds {
		t.Logf("  %-32s in %6d partial, ok %6d (with a warning %6d)", k.Name, all.faults[k.Name], all.faultsOK[k.Name], all.faultsWarned[k.Name])
	}
	for _, name := range slices.Sorted(maps.Keys(all.features)) {
		t.Logf("  %-32s in %6d asked, ok %6d", name, all.features[name], all.featuresOK[name])
	}
	keys := make([]string, 0, len(all.found))
	for k := range all.found {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		if n := len(all.found[a].s.Events) - len(all.found[b].s.Events); n != 0 {
			return n
		}
		return strings.Compare(a, b)
	})
	shown := 12
	if v, err := strconv.Atoi(os.Getenv("SIM_SHOW")); err == nil {
		shown = v
	}
	for i, k := range keys {
		if i == shown {
			t.Errorf("%d more distinct shapes not shown", len(keys)-i)
			break
		}
		f := all.found[k]
		t.Errorf("%s (seed %d)\n%s%s\n", f.property, f.seed, f.s, f.detail)
	}
	for property, n := range all.hits {
		t.Errorf("%q broke %d time(s)", property, n)
	}
	// A calculation that never answers would satisfy everything above.
	if all.seeds > 100 {
		for kind, tenths := range map[string]int{"complete": 8, "partial": 6} {
			if all.answered[kind]*10 < all.asked[kind]*tenths {
				t.Errorf("only %d of %d %s scenarios got an answer: the properties are hardly exercised", all.answered[kind], all.asked[kind], kind)
			}
		}
	}
}
