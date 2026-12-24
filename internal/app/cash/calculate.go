package cash

import (
	"fmt"
	"slices"
	"time"
)

const (
	projectionDays = 42
	// matchDays is how close to its due date a transaction of the same amount
	// looks like a cost's payment.
	matchDays = 5
	// matchPercent keeps unrelated spending in a shared category from asking.
	matchPercent = 20
	// landedDays is how far ahead a jump in chequing is read as a pay come early.
	landedDays = 7
)

// Calculate derives the position from a snapshot. It reads nothing else.
//
// Three rules carry it:
//   - a balance includes what happened before it was taken. When only a day is
//     known and it is the balance's day, the reading with the lower answer wins;
//   - nothing is marked paid or received by guessing: a likely match asks;
//   - money is subtracted once. A budget line holds a cost planned in it, so only
//     the uncovered rest is a planned cost.
func Calculate(snapshot Snapshot, now time.Time) Position {
	c := newCalculation(snapshot, now)
	c.balances()
	c.checkpoint()
	c.budgetLines()
	c.pay()
	c.costs()
	c.transactions()
	c.results()
	// Added last: nothing else treats a closed card as an account.
	c.p.Accounts = append(slices.Clip(c.p.Accounts), c.owed...)
	return c.p
}

type calculation struct {
	in       Snapshot
	now      time.Time
	today    Date
	monthEnd Date
	horizon  Date
	until    Date // how far ahead anything is listed or projected
	p        Position

	chequing *Balance
	// owed are closed cards still subtracted; they are listed with the accounts.
	owed []AccountState
	// oldest is the earliest chequing or card balance: which account paid a
	// transaction is unknown.
	oldest  *Balance
	paydays []Date // paydays that have happened

	lines []*line
	// accounted transactions are already in the paying account's balance.
	accounted map[int64]bool
	used      map[int64]bool // transactions that are some cost's payment
	events    []DayBalance   // projected movements
}

type line struct {
	LineItem
	categories []int64
	covered    int64 // held for unpaid costs; still part of unspent
}

func newCalculation(in Snapshot, now time.Time) *calculation {
	today := DateOf(now)
	c := &calculation{
		in: in, now: now, today: today, monthEnd: today.MonthEnd(),
		accounted: map[int64]bool{}, used: map[int64]bool{},
	}
	c.horizon = max(c.monthEnd, today.AddDays(in.Settings.HorizonDays))
	c.until = max(c.horizon, today.AddDays(projectionDays-1))
	c.p = Position{
		Status: StatusOK, Reasons: []Notice{}, Warnings: []Notice{}, Today: today, Horizon: c.horizon,
		Accounts: nonNil(in.Accounts), CompleteThrough: in.CompleteThrough, Settings: in.Settings,
		Pays: []PayItem{}, SetAsides: []SetAsideItem{}, Costs: []CostItem{}, BudgetLines: []LineItem{},
		LoggedSince: []Transaction{}, Unmapped: []Transaction{},
	}
	c.p.Totals.CushionCents = in.Settings.CushionCents
	return c
}

func (c *calculation) need(n Notice, format string, args ...any) {
	n.Message = fmt.Sprintf(format, args...)
	c.p.Status = StatusNeedsUpdate
	c.p.Reasons = append(c.p.Reasons, n)
}

func (c *calculation) warn(n Notice, format string, args ...any) {
	n.Message = fmt.Sprintf(format, args...)
	c.p.Warnings = append(c.p.Warnings, n)
}

// ---- balances ----

func (c *calculation) balances() {
	hasChequing := false
	for _, a := range c.p.Accounts {
		balance := a.Balance
		if balance != nil && balance.AsOf.After(c.now) {
			balance = nil
		}
		if a.Kind == Savings || a.Kind == Investment {
			if balance != nil {
				c.p.Totals.SavingsCents += balance.AmountCents
			}
			continue
		}
		hasChequing = hasChequing || a.Kind == Chequing
		if balance == nil {
			c.need(Notice{Code: CodeMissingBalance, AccountID: a.ID}, "record a balance for %s", a.Name)
			continue
		}
		day := DateOf(balance.AsOf)
		if age := DaysBetween(day, c.today); age > c.in.Settings.MaxAgeDays {
			c.need(Notice{Code: CodeStaleBalance, AccountID: a.ID, Date: day, Days: age},
				"record a new balance for %s: the last one is from %s", a.Name, day)
		}
		if c.oldest == nil || balance.AsOf.Before(c.oldest.AsOf) {
			c.oldest = balance
		}
		if a.Kind == Chequing {
			c.chequing = balance
			c.p.Totals.ChequingCents += balance.AmountCents
		} else {
			c.p.Totals.CardsCents += balance.AmountCents
		}
	}
	if !hasChequing {
		c.need(Notice{Code: CodeNoChequing}, "add a chequing account and record its balance")
	}
	c.balancesApart()
	c.closedCards()
}

// closedCards keeps a closed card's last debt until a chequing balance from a
// later day shows what paid it off.
func (c *calculation) closedCards() {
	if c.chequing == nil {
		return
	}
	for _, a := range c.in.ClosedCards {
		if a.Balance == nil || a.Balance.AmountCents <= 0 || DateOf(c.chequing.AsOf) > a.ClosedOn {
			continue
		}
		c.p.Totals.CardsCents += a.Balance.AmountCents
		c.owed = append(c.owed, a)
		// While its debt counts, so does what was bought on it since that reading.
		if a.Balance.AsOf.Before(c.oldest.AsOf) {
			c.oldest = a.Balance
		}
		day := DateOf(a.Balance.AsOf)
		c.warn(Notice{Code: CodeCardClosed, AccountID: a.ID, Date: a.ClosedOn},
			"%s was closed on %s and its balance from %s is still subtracted: purchases on it after that may not be logged, so the figure may be too high. Record chequing again",
			a.Name, a.ClosedOn, day)
	}
}

// balancesApart warns when money could have moved between the snapshots.
func (c *calculation) balancesApart() {
	if c.chequing == nil {
		return
	}
	for _, a := range c.p.Accounts {
		if a.Kind != Card || a.Balance == nil || a.Balance.AsOf.After(c.now) {
			continue
		}
		gap := DaysBetween(DateOf(c.chequing.AsOf), DateOf(a.Balance.AsOf))
		// A card paid between the two snapshots reads high only if the card is the later one.
		if gap != 0 || a.Balance.AsOf.After(c.chequing.AsOf) {
			c.warn(Notice{Code: CodeBalancesApart, AccountID: a.ID, Date: DateOf(a.Balance.AsOf), Days: max(gap, -gap)},
				"%s and chequing were not recorded together (%d days apart): record them at the same time", a.Name, max(gap, -gap))
		}
	}
}

// includes reports whether a balance already shows something that happened on a
// day, at an instant if known. tie is true when only the day was known and it is
// the balance's day, so ifTied was used.
func includes(balance *Balance, on Date, at *time.Time, ifTied bool) (in, tie bool) {
	if balance == nil {
		return false, false
	}
	if at != nil {
		return !at.After(balance.AsOf), false
	}
	day := DateOf(balance.AsOf)
	if on == day {
		return ifTied, true
	}
	return on < day, false
}

func (c *calculation) checkpoint() {
	through := c.in.CompleteThrough
	switch {
	case through == "":
		c.need(Notice{Code: CodeTransactionsUnknown}, "enter your transactions and say which date they are complete through")
	case DaysBetween(through, c.today) > c.in.Settings.MaxAgeDays:
		c.need(Notice{Code: CodeTransactionsUnknown, Date: through, Days: DaysBetween(through, c.today)},
			"transactions are complete only through %s: enter the rest and move that date", through)
	}
}

// ---- budget lines ----

func (c *calculation) budgetLines() {
	month := c.today.MonthStart()
	for _, budget := range c.in.Budgets {
		if budget.Missing {
			about := Notice{Code: CodeMissingBudget, Date: month, Budget: budget.Name}
			if budget.HouseholdID != nil {
				about.HouseholdID = *budget.HouseholdID
			}
			c.need(about, "create the %s budget for %s", budget.Name, month[:7])
			continue
		}
		var mapped []int64
		for _, l := range budget.Lines {
			mapped = append(mapped, l.CategoryIDs...)
			item := &line{
				LineItem:   LineItem{HouseholdID: budget.HouseholdID, Budget: budget.Name, Line: l.Name, AllocationCents: l.AllocationCents},
				categories: l.CategoryIDs,
			}
			for _, t := range c.in.Transactions {
				if c.ownedBy(t, budget.HouseholdID) && t.CategoryID != nil && slices.Contains(l.CategoryIDs, *t.CategoryID) &&
					DateOf(t.At).MonthStart() == month {
					item.SpentCents += t.AmountCents
				}
			}
			c.lines = append(c.lines, item)
		}
		for _, t := range c.in.Transactions {
			if c.ownedBy(t, budget.HouseholdID) && DateOf(t.At).MonthStart() == month &&
				(t.CategoryID == nil || !slices.Contains(mapped, *t.CategoryID)) {
				c.p.Unmapped = append(c.p.Unmapped, t)
			}
		}
	}
	if len(c.in.Budgets) == 0 {
		c.need(Notice{Code: CodeMissingBudget, Date: month}, "create a budget for %s", month[:7])
	}
}

// ownedBy follows the budget report: a household's spending, or personal spending of the user.
func (c *calculation) ownedBy(t Transaction, household *int64) bool {
	return sameID(t.HouseholdID, household) && (household != nil || t.AuthorID == c.in.UserID)
}

func (c *calculation) lineFor(household, category *int64) *line {
	for _, l := range c.lines {
		if sameID(l.HouseholdID, household) && slices.Contains(l.categories, *category) {
			return l
		}
	}
	return nil
}

func (l *line) room() int64 {
	return max(l.AllocationCents-l.SpentCents-l.PaidUnloggedCents-l.covered, 0)
}

// ---- pay and set-asides ----

func (c *calculation) pay() {
	for _, source := range c.in.Sources {
		from := c.today.AddMonths(-2)
		for _, rule := range source.Rules {
			from = min(from, rule.StartsOn)
		}
		ordinal, month := 0, Date("")
		for _, pay := range pays(source, from, c.until) {
			if pay.PayOn.MonthStart() != month {
				month, ordinal = pay.PayOn.MonthStart(), 0
			}
			ordinal++
			if !pay.beforeAnchor {
				c.onePay(source, pay.Paycheque, ordinal)
			}
		}
	}
}

func (c *calculation) onePay(source IncomeSource, pay Paycheque, ordinal int) {
	item := PayItem{IncomeSourceID: source.ID, Source: source.Name, PayOn: pay.PayOn, Date: pay.PayOn, AmountCents: source.AmountCents, State: PayUnknown}
	if pay.ExpectedCents != nil {
		item.AmountCents = *pay.ExpectedCents
	}
	about := Notice{IncomeSourceID: source.ID, Date: pay.PayOn}
	chequingDay := Date("")
	if c.chequing != nil {
		chequingDay = DateOf(c.chequing.AsOf)
	}

	if pay.ReceivedOn != "" {
		item.Received, item.Date = true, pay.ReceivedOn
		if pay.ReceivedCents != nil {
			item.AmountCents = *pay.ReceivedCents
		}
		c.paydays = append(c.paydays, item.Date)
		in, tie := includes(c.chequing, pay.ReceivedOn, pay.ReceivedAt, true)
		switch {
		case c.chequing == nil:
		case in:
			item.State = PayInBalance
			if tie {
				about.Code, about.AccountID = CodeSameDay, c.accountID(Chequing)
				c.warn(about, "%s pay arrived the day of the chequing balance and is taken to be in it: record the balance again to be sure", source.Name)
			}
		default:
			item.State, item.CountedCents = PayComing, item.AmountCents
			about.Code, about.AccountID = CodePaydaySinceBalance, c.accountID(Chequing)
			c.need(about, "%s paid on %s, after the chequing balance: record a new one", source.Name, item.Date)
		}
	} else {
		// A waiting mark speaks for today, and only about a balance it has seen.
		marked := pay.WaitingAsOf != nil && pay.PayOn <= c.today
		waiting := marked && c.chequing != nil && DateOf(*pay.WaitingAsOf) == c.today &&
			!pay.WaitingAsOf.Before(c.chequing.AsOf) && !pay.WaitingAsOf.After(c.now)
		if pay.PayOn < c.today && !waiting {
			c.paydays = append(c.paydays, pay.PayOn)
		}
		switch {
		case c.chequing == nil:
		case waiting:
			c.waitingPay(source, &item, about)
		case marked:
			about.Code = CodeConfirmPay
			c.need(about, "the %s pay due %s had not landed on %s: mark it received, or say again that it is waiting", source.Name, pay.PayOn, DateOf(*pay.WaitingAsOf))
		case pay.PayOn < chequingDay:
			item.State = PayAssumed
		case pay.PayOn == chequingDay:
			about.Code = CodeConfirmPay
			c.need(about, "did the %s pay due %s arrive before the chequing balance was taken? Mark it received or record the balance again", source.Name, pay.PayOn)
		case pay.PayOn < c.today:
			about.Code = CodePaydaySinceBalance
			c.need(about, "%s was due to pay on %s: record the receipt and a new chequing balance", source.Name, pay.PayOn)
		default:
			item.State = PayComing
			if pay.PayOn <= c.monthEnd {
				item.CountedCents = item.AmountCents
			}
			if pay.PayOn <= c.until {
				c.project(pay.PayOn, item.AmountCents)
			}
			if DaysBetween(chequingDay, pay.PayOn) <= 2 || c.looksLanded(source, item) {
				about.Code = CodePayMayHaveLanded
				c.warn(about, "if the %s pay due %s has already landed, mark it received or it is counted twice", source.Name, pay.PayOn)
			}
		}
	}

	switch {
	case item.Date <= c.monthEnd:
		c.p.Totals.PayThisMonthCents += item.CountedCents
	case item.State == PayComing && item.Date <= c.horizon:
		c.p.Totals.PayAfterMonthEndCents += item.AmountCents // information only
	}
	if item.Date <= c.until && (item.CountedCents != 0 || item.State == PayUnknown || item.Date >= c.today.MonthStart()) {
		c.p.Pays = append(c.p.Pays, item)
	}
	c.setAside(source, pay, ordinal, item)
}

// waitingPay counts a due pay as still coming. It is expected today, except on
// the month's last day: then it may only land next month, so it is not counted.
func (c *calculation) waitingPay(source IncomeSource, item *PayItem, about Notice) {
	item.State, item.Waiting, item.Date = PayComing, true, c.today
	next := c.today.AddDays(1)
	outcome := "is counted as still coming"
	if c.today == c.monthEnd {
		item.Date = next
		outcome = "may land next month, so it is not counted in this one"
	} else {
		item.CountedCents = item.AmountCents
	}
	c.project(next, item.AmountCents)
	about.Code = CodePayWaiting
	c.warn(about, "the %s pay due %s has not landed and %s", source.Name, item.PayOn, outcome)
}

// looksLanded reports whether chequing rose by about this pay since the balance
// before, beyond what recorded receipts explain, with the pay due within a week.
func (c *calculation) looksLanded(source IncomeSource, item PayItem) bool {
	if DaysBetween(c.today, item.PayOn) > landedDays {
		return false
	}
	var previous *Balance
	for _, a := range c.p.Accounts {
		if a.Kind == Chequing {
			previous = a.Previous
		}
	}
	if previous == nil {
		return false
	}
	rise := c.chequing.AmountCents - previous.AmountCents
	for _, other := range c.in.Sources {
		for _, pay := range other.Paycheques {
			if pay.ReceivedCents != nil && pay.ReceivedOn > DateOf(previous.AsOf) && pay.ReceivedOn <= DateOf(c.chequing.AsOf) {
				rise -= *pay.ReceivedCents
			}
		}
	}
	return rise*10 >= item.AmountCents*6
}

func (c *calculation) setAside(source IncomeSource, pay Paycheque, ordinal int, of PayItem) {
	amount := setAsideAmount(source, pay, ordinal, of.AmountCents)
	if amount == 0 {
		return
	}
	item := SetAsideItem{IncomeSourceID: source.ID, Source: source.Name, PayOn: pay.PayOn, AmountCents: amount, MovedOn: pay.MovedOn}
	switch {
	case pay.MovedOn != "":
		in, tie := includes(c.chequing, pay.MovedOn, pay.MovedAt, false)
		if !in {
			// It has left chequing, so it is gone whatever pay it came from.
			item.CountedCents = amount
			c.p.Totals.SetAsideCents += amount
			c.project(c.today, -amount)
		}
		if tie {
			c.warn(Notice{Code: CodeSameDay, IncomeSourceID: source.ID, Date: pay.MovedOn, AccountID: c.accountID(Chequing)},
				"money was set aside the day of the chequing balance and is taken not to be out of it yet: record the balance again")
		}
	case of.Date <= c.monthEnd:
		item.CountedCents = amount
		c.p.Totals.SetAsideCents += amount
		c.project(max(of.Date, c.today), -amount)
	case of.Date <= c.until:
		if of.Date <= c.horizon {
			c.p.Totals.SetAsideAfterMonthEndCents += amount // information only
		}
		c.project(of.Date, -amount)
	default:
		return
	}
	// How much of an unmarked pay is set aside can depend on what it came to.
	if item.CountedCents != 0 && of.State == PayAssumed && setAsideAmount(source, pay, ordinal, of.AmountCents+1) > amount {
		c.warn(Notice{Code: CodeSetAsideUnsure, IncomeSourceID: source.ID, Date: pay.PayOn},
			"the set-aside from the %s pay due %s uses the expected amount, so free to spend may be too high: mark it received with its amount", source.Name, pay.PayOn)
	}
	if item.CountedCents != 0 || of.Date >= c.today.MonthStart() {
		c.p.SetAsides = append(c.p.SetAsides, item)
	}
}

// setAsideAmount is the one-off choice for a pay, else what the rules add up to,
// never more than the pay.
func setAsideAmount(source IncomeSource, pay Paycheque, ordinal int, payCents int64) int64 {
	if pay.SetAsideCents != nil {
		return *pay.SetAsideCents
	}
	var amount int64
	for _, rule := range source.Rules {
		if (rule.PayOfMonth != nil && *rule.PayOfMonth != ordinal) || pay.PayOn < rule.StartsOn || (rule.EndsOn != "" && pay.PayOn > rule.EndsOn) {
			continue
		}
		share := payCents
		if rule.AmountCents != nil {
			share = *rule.AmountCents
		}
		amount = min(amount+share, payCents)
	}
	return amount
}

// setAsideFor is setAsideAmount for a caller that has not numbered the pays.
func setAsideFor(source IncomeSource, pay Paycheque) int64 {
	ordinal := 1
	for _, other := range pays(source, pay.PayOn, pay.PayOn) {
		if other.PayOn.MonthStart() == pay.PayOn.MonthStart() && other.PayOn < pay.PayOn {
			ordinal++
		}
	}
	amount := source.AmountCents
	switch {
	case pay.ReceivedCents != nil:
		amount = *pay.ReceivedCents
	case pay.ExpectedCents != nil:
		amount = *pay.ExpectedCents
	}
	return setAsideAmount(source, pay, ordinal, amount)
}

func (c *calculation) accountID(kind AccountKind) int64 {
	for _, a := range c.p.Accounts {
		if a.Kind == kind {
			return a.ID
		}
	}
	return 0
}

// ---- planned costs ----

type due struct {
	cost        PlannedCost
	o           Occurrence
	item        CostItem
	budgetMonth Date // empty when no budget plans for it
	payer       *Account
	named       bool // a person said what paid
	payment     *Transaction
	auto        bool // payment was matched here, not linked by a person
}

func (c *calculation) dues() []*due {
	var dues []*due
	for _, cost := range c.in.Costs {
		for _, o := range occurrences(cost, c.until) {
			d := &due{cost: cost, o: o, item: CostItem{
				PlannedCostID: cost.ID, Name: cost.Name, DueOn: o.DueOn, Date: o.DueOn, AmountCents: cost.AmountCents,
				Status: o.Status, PaidOn: o.PaidOn, TransactionID: o.TransactionID, Confidence: cost.Confidence,
			}}
			if o.MovedTo != "" {
				d.item.Date = o.MovedTo
			}
			if o.AmountCents != nil {
				d.item.AmountCents = *o.AmountCents
			}
			if cost.CategoryID != nil {
				d.budgetMonth = o.DueOn.AddMonths(cost.BudgetMonthOffset)
			}
			payer := o.PaidFromAccountID
			if payer == nil {
				payer = cost.PaidFromAccountID
			}
			d.named = payer != nil
			for i, a := range c.p.Accounts {
				if (payer != nil && a.ID == *payer) || (payer == nil && a.Kind == Chequing) {
					d.payer = &c.p.Accounts[i].Account
				}
			}
			d.item.PaidFromAccountID = payer
			d.item.FromSavings = d.payer != nil && (d.payer.Kind == Savings || d.payer.Kind == Investment)
			dues = append(dues, d)
		}
	}
	slices.SortStableFunc(dues, func(a, b *due) int { return compareDates(a.item.Date, b.item.Date) })
	return dues
}

func (c *calculation) costs() {
	dues := c.dues()
	c.link(dues)
	// Paid costs release budget room before unpaid ones claim what is left.
	for _, d := range dues {
		if d.o.Status == Paid {
			c.paid(d)
		}
	}
	for _, d := range dues {
		if d.o.Status == Expected {
			c.unpaid(d)
		}
		if d.item.CountedCents != 0 || d.o.Status == Expected || d.item.Date >= c.today.MonthStart() {
			c.p.Costs = append(c.p.Costs, d.item)
		}
	}
}

// link attaches the transactions a person linked, then those that exactly fit a
// cost already marked paid. One the balances cannot show is only taken near the
// payment: further off it is more likely another purchase of the same amount.
func (c *calculation) link(dues []*due) {
	for _, d := range dues {
		if d.o.Status == Paid && d.o.TransactionID != nil {
			for i, t := range c.in.Transactions {
				if t.ID == *d.o.TransactionID {
					d.payment, c.used[t.ID] = &c.in.Transactions[i], true
				}
			}
		}
	}
	for _, d := range dues {
		if d.o.Status != Paid || d.payment != nil || d.budgetMonth == "" {
			continue
		}
		// Only a lone candidate is taken: of two, either could be another purchase.
		var found []int
		for i, t := range c.in.Transactions {
			if !c.used[t.ID] && t.AmountCents == d.item.AmountCents && c.budgetedAs(t, d) &&
				(!c.afterBalances(t) || distance(DateOf(t.At), d.o.PaidOn) <= matchDays) {
				found = append(found, i)
			}
		}
		if len(found) == 1 {
			t := &c.in.Transactions[found[0]]
			d.payment, d.auto, c.used[t.ID] = t, true, true
			d.item.TransactionID = &t.ID
		}
	}
}

func distance(a, b Date) int {
	n := DaysBetween(a, b)
	return max(n, -n)
}

func (c *calculation) budgetedAs(t Transaction, d *due) bool {
	return d.budgetMonth != "" && t.CategoryID != nil && *t.CategoryID == *d.cost.CategoryID &&
		c.ownedBy(t, d.cost.HouseholdID) && DateOf(t.At).MonthStart() == d.budgetMonth
}

// likely returns an unclaimed transaction that looks like this cost's payment:
// the same amount near the date, or one in the planned budget line and month.
// For the latter the amount must be within tolerance percent, if that is not zero.
func (c *calculation) likely(d *due, near Date, tolerance int64) *Transaction {
	for i, t := range c.in.Transactions {
		if c.used[t.ID] || (t.AuthorID != c.in.UserID && t.HouseholdID == nil) {
			continue
		}
		off := t.AmountCents - d.item.AmountCents
		inLine := c.budgetedAs(t, d) && (tolerance == 0 || max(off, -off)*100 <= d.item.AmountCents*tolerance)
		if inLine || (t.AmountCents == d.item.AmountCents && distance(DateOf(t.At), near) <= matchDays) {
			return &c.in.Transactions[i]
		}
	}
	return nil
}

// afterBalances reports whether the balances cannot show a transaction yet.
func (c *calculation) afterBalances(t Transaction) bool {
	if c.oldest == nil || t.AuthorID != c.in.UserID {
		return false
	}
	asOf := c.oldest.AsOf
	day, cutoff := DateOf(t.At), DateOf(asOf)
	switch {
	case day != cutoff:
		return day > cutoff
	case !dayOnly(t.At):
		// Its time says whether it had happened; one entered after the reading
		// is counted anyway.
		return t.At.After(asOf) || t.RecordedAt.After(asOf)
	}
	// A day alone does not say. What was entered that day before the reading is
	// in it. What was entered after it is not, and nor is what was entered on an
	// earlier day, since it was logged ahead and may not have left yet.
	return t.RecordedAt.After(asOf) || DateOf(t.RecordedAt) < cutoff
}

// mayNotShow reports whether a transaction is dated after the balances, or by day
// only on their day. A cost paid ahead of its budget month is the exception the
// caller makes: its transaction is dated in that month.
func (c *calculation) mayNotShow(t Transaction) bool {
	day, cutoff := DateOf(t.At), DateOf(c.oldest.AsOf)
	return day > cutoff || (day == cutoff && (dayOnly(t.At) || t.At.After(c.oldest.AsOf)))
}

func (c *calculation) paid(d *due) {
	var balance *Balance
	if d.payer != nil {
		for _, a := range c.p.Accounts {
			if a.ID == d.payer.ID {
				balance = a.Balance
			}
		}
	}
	in, tie := includes(balance, d.o.PaidOn, d.o.PaidAt, false)
	// Savings never count. A closed account has no balance to show a payment, so
	// only a later chequing balance proves the money is already gone.
	closed := d.named && d.payer == nil
	if closed {
		in, _ = includes(c.chequing, d.o.PaidOn, d.o.PaidAt, false)
		tie = false
	}
	if d.item.FromSavings {
		in, tie = true, false
	}
	about := Notice{PlannedCostID: d.cost.ID, Date: d.o.DueOn}
	if d.payer != nil {
		about.AccountID = d.payer.ID
	}
	if tie {
		about.Code = CodeSameDay
		c.warn(about, "%s was paid the day of the %s balance and is taken not to be in it: record that balance again, or give the time", d.cost.Name, d.payer.Name)
	}
	if closed && !in {
		about.Code = CodePaidFromClosed
		c.warn(about, "%s was paid from a closed account after the last chequing balance, so it is still subtracted: record chequing again", d.cost.Name)
	}
	if in && !d.named {
		c.payerUnknown(d, about)
	}

	gone := func(amount int64) {
		d.item.CountedCents = amount
		c.p.Totals.PaidSinceCents += amount
		c.project(c.today, -amount)
	}
	if d.payment != nil {
		switch {
		case in && d.auto && c.afterBalances(*d.payment) && c.mayNotShow(*d.payment) && d.budgetMonth <= d.o.PaidOn:
			// It may be another purchase the balance lacks: keep subtracting it.
			about.Code, about.TransactionID = CodePossibleDuplicate, d.payment.ID
			c.warn(about, "%s is marked paid and a transaction that may be its payment is subtracted too: link them if they are the same", d.cost.Name)
		case in:
			c.accounted[d.payment.ID] = true
			// Money from savings does not use up a budget line either.
			if t := *d.payment; d.item.FromSavings && d.budgetMonth == c.today.MonthStart() && c.budgetedAs(t, d) {
				if l := c.lineFor(d.cost.HouseholdID, d.cost.CategoryID); l != nil {
					l.SpentCents -= t.AmountCents
				}
			}
			// Only a guess has taken it out of what was logged since.
			if t := *d.payment; d.auto && c.afterBalances(t) && c.mayNotShow(t) {
				about.Code, about.TransactionID = CodeAssumedPayment, t.ID
				c.warn(about, "the %s purchase of %d.%02d is taken to be the %s payment, so the figure may be too high if it is not: link it to confirm",
					DateOf(t.At).Time().Format("Jan 2"), t.AmountCents/100, t.AmountCents%100, d.cost.Name)
			}
		case !c.afterBalances(*d.payment):
			gone(d.payment.AmountCents)
		}
		return
	}
	if !in {
		gone(d.item.AmountCents)
	}
	// An unlinked transaction that may be this payment keeps the line as it is,
	// which can only lower the answer.
	// Any amount counts here: asking for a link can only lower the answer.
	if t := c.likely(d, d.o.PaidOn, 0); t != nil {
		about.Code, about.TransactionID = CodePossibleDuplicate, t.ID
		c.warn(about, "%s is marked paid and a logged transaction looks like it: link them or it may be subtracted twice", d.cost.Name)
		return
	}
	if d.budgetMonth == c.today.MonthStart() && !d.item.FromSavings {
		if l := c.lineFor(d.cost.HouseholdID, d.cost.CategoryID); l != nil {
			l.PaidUnloggedCents += min(l.room(), d.item.AmountCents)
		}
	}
}

// payerUnknown warns when a payment assumed to be from chequing would be missing
// from a card balance had a card made it.
func (c *calculation) payerUnknown(d *due, about Notice) {
	for _, a := range c.p.Accounts {
		if a.Kind == Card && a.Balance != nil && d.o.PaidOn > DateOf(a.Balance.AsOf) {
			about.Code, about.AccountID = CodePaidAccountUnknown, a.ID
			c.warn(about, "%s is taken to be paid from chequing: if a card paid it, say so", d.cost.Name)
			return
		}
	}
}

func (c *calculation) unpaid(d *due) {
	about := Notice{PlannedCostID: d.cost.ID, Date: d.o.DueOn}
	switch t := c.likely(d, d.item.Date, matchPercent); {
	case t != nil && d.item.Date <= c.today && !d.item.FromSavings:
		about.Code, about.TransactionID = CodeConfirmPayment, t.ID
		c.need(about, "has %s (due %s) been paid? The transaction of %s looks like it", d.cost.Name, d.item.Date, DateOf(t.At))
	case t != nil && t.AmountCents == d.item.AmountCents && c.afterBalances(*t):
		about.Code, about.TransactionID = CodeMayBePaid, t.ID
		c.warn(about, "a logged transaction looks like %s: if it is that payment, mark it paid", d.cost.Name)
	}
	if d.item.Date < c.today {
		about.Code, about.TransactionID = CodeOverdueCost, 0
		c.warn(about, "%s was due %s and is still marked unpaid", d.cost.Name, d.item.Date)
	}

	if d.item.FromSavings {
		return
	}
	rest := d.item.AmountCents
	if d.budgetMonth == c.today.MonthStart() {
		if l := c.lineFor(d.cost.HouseholdID, d.cost.CategoryID); l != nil {
			d.item.CoveredByBudgetCents = min(l.room(), rest)
			l.covered += d.item.CoveredByBudgetCents
			// The projection pays it on its date, not spread with the line.
			rest -= d.item.CoveredByBudgetCents
		}
	}
	if d.item.Date <= c.horizon {
		d.item.CountedCents = rest
		c.p.Totals.CostsCents += rest
	}
	if d.item.Date <= c.until {
		c.project(max(d.item.Date, c.today), -d.item.AmountCents)
	}
}

// ---- transactions and results ----

func (c *calculation) transactions() {
	sameDay := int64(0)
	for _, t := range c.in.Transactions {
		if !c.afterBalances(t) || c.accounted[t.ID] {
			continue
		}
		c.p.LoggedSince = append(c.p.LoggedSince, t)
		c.p.Totals.LoggedSinceCents += t.AmountCents
		if DateOf(t.At) == DateOf(c.oldest.AsOf) {
			sameDay += t.AmountCents
		}
		if t.AmountCents < 0 {
			c.warn(Notice{Code: CodeCreditSinceBalance, TransactionID: t.ID, Date: DateOf(t.At)},
				"money received is logged after the balances: if it is pay, record it as received instead")
		}
	}
	if sameDay != 0 {
		c.warn(Notice{Code: CodeSameDay, Date: DateOf(c.oldest.AsOf)},
			"transactions entered after the balance on its own day are subtracted again: record the balances again to be sure")
	}
}

func (c *calculation) results() {
	var unspent, left int64
	for _, l := range c.lines {
		l.UnspentCents = max(l.AllocationCents-l.SpentCents-l.PaidUnloggedCents, 0)
		unspent += l.UnspentCents
		left += max(l.AllocationCents-l.SpentCents, 0)
		c.p.BudgetLines = append(c.p.BudgetLines, l.LineItem)
	}
	for _, t := range c.p.Unmapped {
		left -= t.AmountCents
	}
	c.p.BudgetLeftCents = left
	t := &c.p.Totals
	t.UnspentCents = unspent
	// Cards are checked last, once every payday is known.
	c.paydaySince()
	if c.p.Status != StatusOK {
		return
	}
	wiggle := t.ChequingCents + t.PayThisMonthCents - t.CardsCents - t.LoggedSinceCents - t.PaidSinceCents - t.UnspentCents - t.SetAsideCents
	free := wiggle - t.CostsCents - t.CushionCents
	c.p.WiggleCents, c.p.FreeCents = &wiggle, &free
	c.p.Projection = c.projection()
}

// paydaySince asks for a card balance again when pay has come since it was taken.
func (c *calculation) paydaySince() {
	for _, a := range c.p.Accounts {
		if a.Kind != Card || a.Balance == nil {
			continue
		}
		day := DateOf(a.Balance.AsOf)
		if len(c.paydays) > 0 && slices.Max(c.paydays) > day {
			c.need(Notice{Code: CodePaydaySinceBalance, AccountID: a.ID, Date: slices.Max(c.paydays)},
				"record a new balance for %s: there has been a payday since %s", a.Name, day)
		}
	}
}

func (c *calculation) project(date Date, cents int64) {
	c.events = append(c.events, DayBalance{Date: date, BalanceCents: cents})
}

// projection walks chequing forward. Cards are paid today, this month's unspent
// money is spent evenly over the rest of it, and later months repeat its budget.
func (c *calculation) projection() *Projection {
	t := c.p.Totals
	// Pays, set-asides, costs and payments already gone are events.
	balance := t.ChequingCents - t.CardsCents - t.LoggedSinceCents
	moves := map[Date]int64{}
	for _, e := range c.events {
		moves[e.Date] += e.BalanceCents
	}
	end := c.today.AddDays(projectionDays - 1)
	for month := c.today.MonthStart(); month <= end; month = month.AddMonths(1) {
		var total int64
		if month == c.today.MonthStart() {
			for _, l := range c.lines {
				total += l.UnspentCents - l.covered
			}
		} else {
			for _, l := range c.linesOf(month) {
				total += max(l.AllocationCents-c.plannedIn(month, l), 0)
			}
		}
		first := max(month, c.today)
		days := int64(DaysBetween(first, month.MonthEnd()) + 1)
		for n := range days {
			moves[first.AddDays(int(n))] -= total*(n+1)/days - total*n/days
		}
	}
	out := &Projection{Days: make([]DayBalance, 0, projectionDays)}
	for n := range projectionDays {
		day := c.today.AddDays(n)
		balance += moves[day]
		out.Days = append(out.Days, DayBalance{Date: day, BalanceCents: balance})
		if n == 0 || balance < out.Lowest.BalanceCents {
			out.Lowest = out.Days[n]
		}
	}
	return out
}

// linesOf are a later month's lines: next month's own budgets where they exist,
// else this month's repeated.
func (c *calculation) linesOf(month Date) []*line {
	if month != c.today.AddMonths(1) {
		return c.lines
	}
	var lines []*line
	made := func(household *int64) bool {
		return slices.ContainsFunc(c.in.NextBudgets, func(b Budget) bool { return sameID(b.HouseholdID, household) })
	}
	for _, l := range c.lines {
		if !made(l.HouseholdID) {
			lines = append(lines, l)
		}
	}
	for _, budget := range c.in.NextBudgets {
		for _, l := range budget.Lines {
			lines = append(lines, &line{
				LineItem:   LineItem{HouseholdID: budget.HouseholdID, AllocationCents: l.AllocationCents},
				categories: l.CategoryIDs,
			})
		}
	}
	return lines
}

// plannedIn is the part of a later month's line that dated costs already spend.
func (c *calculation) plannedIn(month Date, l *line) int64 {
	var total int64
	for _, d := range c.p.Costs {
		for _, cost := range c.in.Costs {
			if cost.ID == d.PlannedCostID && d.Status != Skipped && cost.CategoryID != nil &&
				d.DueOn.AddMonths(cost.BudgetMonthOffset) == month &&
				sameID(cost.HouseholdID, l.HouseholdID) && slices.Contains(l.categories, *cost.CategoryID) {
				total += d.AmountCents
			}
		}
	}
	return total
}

func sameID(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func nonNil[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}
