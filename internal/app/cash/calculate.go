package cash

import (
	"fmt"
	"slices"
	"time"
)

const (
	projectionDays = 42
	// matchDays is how close to its due date a transaction looks like a cost's
	// payment.
	matchDays = 5
	// matchPercent is how far its amount may be from the one expected.
	matchPercent = 20
	// landedDays is how far ahead money into chequing is read as a pay come early.
	landedDays = 7
)

// Calculate derives the position from a snapshot. It reads nothing else.
//
// Five rules carry it:
//   - an account holds its opening balance and everything recorded on it since;
//   - when a record can be read two ways, the reading with the lower answer wins
//     or a warning says so;
//   - only transactions pay a cost: those a person linked, and for a bill or
//     subscription those of its name, amount and date. Any other likely match
//     only asks;
//   - money for a cost ahead of time is saved up in a pocket. What is not there
//     yet is held in chequing;
//   - money is subtracted once. A budget line holds a cost planned in it, so only
//     the uncovered rest is a planned cost.
func Calculate(snapshot Snapshot, now time.Time) Position {
	c := newCalculation(snapshot, now)
	c.run()
	return c.p
}

func (c *calculation) run() {
	c.match()
	c.settle()
	c.accounts()
	c.checkpoint()
	c.budgetLines()
	c.pay()
	c.costs()
	c.unassigned()
	c.shortfalls()
	c.savings()
	c.results()
}

type calculation struct {
	in       Snapshot
	now      time.Time
	today    Date
	monthEnd Date
	horizon  Date
	until    Date // how far ahead anything is listed or projected
	p        Position

	dues  []*due
	pays  map[int64]*due    // the cost each transaction pays, for those that do
	moves map[int64][]entry // by account

	flows    map[int64][]flow  // by pocket
	recorded map[int64]int64   // what each pocket should hold
	covering map[int64][]int64 // the pockets of an account, in the order they cover it
	short    map[int64]int64   // what chequing has to put back in a savings account
	saved    []*pot            // what is saved up for this month
	loose    []ChequingUse     // what pockets of chequing hold for nothing that is due

	months    map[int64]Date // the budget month of each transaction linked to a cost
	elsewhere map[int64]bool // the transactions linked to someone else's cost

	lines  []*line
	events []movement // projected
}

type line struct {
	LineItem
	categories []int64
	covered    int64 // held for unpaid costs; still part of unspent
	away       int64 // for bills that savings pays, so never spent from here
}

// movement is money expected to leave or reach an account.
type movement struct {
	on    Date
	card  int64 // charged to this card; zero is chequing
	cents int64 // added to chequing, or to what the card owes
}

func newCalculation(in Snapshot, now time.Time) *calculation {
	today := DateOf(now)
	c := &calculation{in: in, now: now, today: today, monthEnd: today.MonthEnd(), pays: map[int64]*due{}, months: map[int64]Date{}, elsewhere: map[int64]bool{}}
	c.horizon = max(c.monthEnd, today.AddDays(in.Settings.UpcomingCostsDays))
	c.until = max(c.horizon, today.AddDays(projectionDays-1))
	c.p = Position{
		Status: StatusOK, Reasons: []Notice{}, Warnings: []Notice{}, Today: today, Horizon: c.horizon,
		Accounts: nonNil(slices.Clone(in.Accounts)), CompleteThrough: in.CompleteThrough, Settings: in.Settings,
		Pays: []PayItem{}, Costs: []CostItem{}, BudgetLines: []LineItem{},
		Unmapped: []Transaction{}, Unassigned: []Transaction{}, SavedForBills: []SavedBill{},
		Breakdown: []ChequingUse{}, Transfers: []SuggestedTransfer{},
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

func money(cents int64) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s$%d.%02d", sign, cents/100, cents%100)
}

// ---- accounts ----

func (c *calculation) accounts() {
	hasChequing := false
	for _, a := range c.p.Accounts {
		about := Notice{AccountID: a.ID}
		hasChequing = hasChequing || a.Kind == Chequing
		if a.Kind == Pocket {
			// Its money is in its account.
			continue
		}
		if a.Balance == nil {
			if a.spends() {
				about.Code = CodeMissingBalance
				c.need(about, "record the opening balance of %s", a.Name)
			}
			continue
		}
		switch a.Kind {
		case Chequing:
			c.p.Totals.ChequingCents += a.Balance.AmountCents
		case Card:
			c.p.Totals.CardsCents += a.Balance.AmountCents
		default:
			c.p.Totals.SavingsCents += a.Balance.AmountCents
		}
		day := DateOf(a.LastCheck.AsOf)
		about.Date, about.Days = day, DaysBetween(day, c.today)
		if about.Days > c.in.Settings.BankCheckEveryDays {
			if a.spends() {
				about.Code = CodeCheckDue
				c.need(about, "compare %s with the bank: the last check was on %s", a.Name, day)
			} else {
				about.Code = CodeCheckSoon
				c.warn(about, "%s was last compared with the bank on %s", a.Name, day)
			}
		}
		if a.DifferenceCents != 0 {
			about.Code, about.AmountCents = CodeDifference, a.DifferenceCents
			more, less := "a deposit or a pay that is not logged", "a purchase or payment that is not logged"
			if a.Kind == Card {
				more, less = "a purchase that is not logged", "a payment or refund that is not logged, or a purchase the bank has not posted yet"
			}
			word, cause := "more", more
			if a.DifferenceCents < 0 {
				word, cause = "less", less
			}
			owed := ""
			if a.Kind == Card {
				owed = " owed"
			}
			c.warn(about, "the bank showed %s %s%s on %s than is logged (%s): look for %s, or accept the difference",
				money(max(a.DifferenceCents, -a.DifferenceCents)), word, owed, a.Name, day, cause)
		}
	}
	if !hasChequing {
		c.need(Notice{Code: CodeNoChequing}, "add a chequing account with its opening balance")
	}
}

// tracked is when the first and the last of chequing and the cards were opened.
// From the first on, spending should name an account; after the last it has to.
func (c *calculation) tracked() (first, last Date) {
	for _, a := range c.p.Accounts {
		o := a.Opening()
		if o == nil || !a.spends() {
			continue
		}
		day := DateOf(o.AsOf)
		if first == "" || day < first {
			first = day
		}
		last = max(last, day)
	}
	return first, last
}

// unassigned takes off the user's spending that names no account. Money that
// came in without one is not added. Until the last account was added, spending
// without one may have used an account that was not here yet, so it is taken to
// be in that account's opening balance.
func (c *calculation) unassigned() {
	first, last := c.tracked()
	if first == "" {
		return
	}
	var inOpening int64
	for _, t := range c.in.Transactions {
		if t.AuthorID != c.in.UserID || t.AccountID != nil {
			continue
		}
		switch day := DateOf(t.At); {
		case day > last:
			c.p.Unassigned = append(c.p.Unassigned, t)
			c.p.Totals.UnassignedCents += max(t.AmountCents, 0)
		case t.AmountCents <= 0:
		case day == first:
			// Logged after the opening was read, it may not be in it.
			for _, a := range c.p.Accounts {
				if o := a.Opening(); o != nil && DateOf(o.AsOf) == day && t.RecordedAt.After(o.RecordedAt) {
					inOpening += t.AmountCents
					break
				}
			}
		case day > first && !c.agreedSince(day):
			inOpening += t.AmountCents
		}
	}
	if n := len(c.p.Unassigned); n > 0 {
		c.warn(Notice{Code: CodeNoAccount, AmountCents: c.p.Totals.UnassignedCents},
			"%d of your transactions name no account, so their spending (%s) is taken off: say which account each used", n, money(c.p.Totals.UnassignedCents))
	}
	if inOpening > 0 {
		c.warn(Notice{Code: CodeOpeningDay, Date: last, AmountCents: inOpening},
			"%s logged up to %s names no account and is taken to be in an opening balance: name the account if it came after", money(inOpening), last)
	}
}

// agreedSince reports that every account open on a day has matched the bank
// since, so nothing spent from one of them that day is missing.
func (c *calculation) agreedSince(day Date) bool {
	for _, a := range c.p.Accounts {
		if o := a.Opening(); o == nil || !a.spends() || DateOf(o.AsOf) > day {
			continue
		}
		if a.LastCheck == nil || a.LastCheck.Kind != Check || DateOf(a.LastCheck.AsOf) <= day || a.DifferenceCents != 0 {
			return false
		}
	}
	return true
}

func (c *calculation) checkpoint() {
	through := c.in.CompleteThrough
	switch {
	case through == "":
		c.need(Notice{Code: CodeTransactionsUnknown}, "enter your transactions and say which date they are complete through")
	case DaysBetween(through, c.today) > c.in.Settings.TransactionsStaleAfterDays:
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
				LineItem: LineItem{HouseholdID: budget.HouseholdID, Budget: budget.Name, Line: l.Name,
					AllocationCents: l.AllocationCents, RecurringCents: l.RecurringCents},
				categories: l.CategoryIDs,
			}
			for _, t := range c.in.Transactions {
				if c.ownedBy(t, budget.HouseholdID) && t.CategoryID != nil && slices.Contains(l.CategoryIDs, *t.CategoryID) && c.budgetMonth(t) == month {
					item.SpentCents += t.AmountCents
				}
			}
			item.away = c.fromSavings(month, item)
			c.lines = append(c.lines, item)
		}
		for _, t := range c.in.Transactions {
			if c.ownedBy(t, budget.HouseholdID) && c.budgetMonth(t) == month &&
				(t.CategoryID == nil || !slices.Contains(mapped, *t.CategoryID)) {
				c.p.Unmapped = append(c.p.Unmapped, t)
			}
		}
	}
	if len(c.in.Budgets) == 0 {
		c.need(Notice{Code: CodeMissingBudget, Date: month}, "create a budget for %s", month[:7])
	}
}

// budgetMonth is the month a transaction counts in: the one a person gave it, for
// a payment the one its cost is budgeted in, else that of its date.
func (c *calculation) budgetMonth(t Transaction) Date {
	if t.BudgetMonth != "" {
		return t.BudgetMonth
	}
	if month := c.costMonth(t.ID); month != "" {
		return month
	}
	return DateOf(t.At).MonthStart()
}

// costMonth is the month the cost that a transaction pays is budgeted in.
func (c *calculation) costMonth(id int64) Date {
	if month := c.months[id]; month != "" {
		return month
	}
	if d := c.pays[id]; d != nil {
		return d.budgetMonth
	}
	return ""
}

// ownedBy follows the budget report: a household's spending, or personal spending
// of the user. What savings or a pocket paid for did not use up a line, unless it
// is a cost paid from its own pocket.
func (c *calculation) ownedBy(t Transaction, household *int64) bool {
	pocket, bank := c.holder(t.AccountID)
	if bank != nil && !bank.spends() {
		return false
	}
	if d := c.pays[t.ID]; pocket != nil && (d == nil || d.cost.PocketID == nil || *d.cost.PocketID != pocket.ID) {
		return false
	}
	if d := c.pays[t.ID]; d != nil && d.item.FromSavings && t.AccountID == nil {
		return false
	}
	return sameID(t.HouseholdID, household) && (household != nil || t.AuthorID == c.in.UserID)
}

// fromSavings is the part of a month's line for bills whose money is in savings. That money is there, or held until it is.
func (c *calculation) fromSavings(month Date, l *line) int64 {
	var total int64
	for _, cost := range c.in.Costs {
		if !cost.Repeats() || !c.away(cost) || cost.CategoryID == nil || !sameID(cost.HouseholdID, l.HouseholdID) || !slices.Contains(l.categories, *cost.CategoryID) {
			continue
		}
		for _, o := range occurrences(cost, month.MonthEnd()) {
			if o.Status == Skipped || o.DueOn.AddMonths(cost.BudgetMonthOffset) != month {
				continue
			}
			cents := amountOf(cost, o)
			if d := c.dueOn(cost, o.DueOn); d != nil {
				for _, t := range d.payments {
					if c.ownedBy(*t, l.HouseholdID) {
						cents -= t.AmountCents // paid from elsewhere, it used the line
					}
				}
			}
			total += max(cents, 0)
		}
	}
	return min(total, l.RecurringCents)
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
	return max(l.AllocationCents-l.away-l.SpentCents-l.covered, 0)
}

// ---- pay ----

func (c *calculation) pay() {
	for _, source := range c.in.Sources {
		for _, pay := range pays(source, c.today.AddMonths(-2), c.until) {
			if !pay.beforeAnchor {
				c.onePay(source, pay)
			}
		}
	}
}

func (c *calculation) onePay(source IncomeSource, pay Payday) {
	item := PayItem{IncomeSourceID: source.ID, Source: source.Name, PayOn: pay.PayOn, Date: pay.PayOn, AmountCents: pay.NetCents, State: PayUnknown}
	about := Notice{IncomeSourceID: source.ID, Date: pay.PayOn}
	opened := Date("")
	if a := c.chequing(); a != nil && a.Balance != nil {
		opened = DateOf(a.Opening().AsOf)
	}

	if on := pay.ReceivedOn(); on != "" {
		item.Received, item.Date = true, on
		if pay.ReceivedCents != nil {
			item.AmountCents = *pay.ReceivedCents
		}
		if opened != "" {
			item.State = PayInBalance
		}
		if t := c.credit(item.Date, item.AmountCents); t != nil && on >= opened {
			about.Code, about.TransactionID = CodePayMayHaveLanded, t.ID
			c.warn(about, "%s logged into chequing on %s looks like the %s pay that is marked received: delete it if it is", money(-t.AmountCents), DateOf(t.At), source.Name)
		}
	} else {
		// A waiting mark speaks for today only.
		marked := pay.WaitingAsOf != nil && pay.PayOn <= c.today
		waiting := marked && DateOf(*pay.WaitingAsOf) == c.today && !pay.WaitingAsOf.After(c.now)
		switch {
		case opened == "":
		case waiting:
			c.waitingPay(source, &item, about)
		case marked:
			about.Code = CodeConfirmPay
			c.need(about, "the %s pay due %s had not landed on %s: mark it received, or say again that it is waiting", source.Name, pay.PayOn, DateOf(*pay.WaitingAsOf))
		case pay.PayOn < opened:
			item.State = PayAssumed
		case pay.PayOn < c.today:
			about.Code = CodeConfirmPay
			c.need(about, "did the %s pay due %s arrive? Mark it received, or say that it is waiting", source.Name, pay.PayOn)
		default:
			item.State = PayComing
			if pay.PayOn <= c.monthEnd {
				item.CountedCents = item.AmountCents
			}
			if pay.PayOn <= c.until {
				c.project(pay.PayOn, item.AmountCents)
			}
			if DaysBetween(opened, pay.PayOn) <= 2 || c.looksLanded(item) {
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

// credit is money logged into chequing around a day that comes to most of a pay.
func (c *calculation) credit(around Date, payCents int64) *Transaction {
	chequing := c.chequing()
	for i, t := range c.in.Transactions {
		if chequing != nil && t.AccountID != nil && *t.AccountID == chequing.ID && mostOf(-t.AmountCents, payCents) && distance(DateOf(t.At), around) <= landedDays {
			return &c.in.Transactions[i]
		}
	}
	return nil
}

func mostOf(cents, pay int64) bool { return cents > 0 && cents*10 >= pay*6 }

// looksLanded reports whether money that could be this pay is already in
// chequing, with the pay due within a week: logged as a transaction, or found by
// a bank check.
func (c *calculation) looksLanded(item PayItem) bool {
	if DaysBetween(c.today, item.PayOn) > landedDays {
		return false
	}
	return c.credit(item.PayOn, item.AmountCents) != nil || mostOf(c.chequing().DifferenceCents, item.AmountCents)
}

// ---- results ----

func (c *calculation) results() {
	var unspent int64
	for _, l := range c.lines {
		l.UnspentCents = max(l.AllocationCents-l.away-l.SpentCents, 0)
		unspent += l.UnspentCents
		c.p.BudgetLines = append(c.p.BudgetLines, l.LineItem)
	}
	c.p.BudgetLeftCents = unspent
	for _, t := range c.p.Unmapped {
		c.p.BudgetLeftCents -= t.AmountCents
	}
	t := &c.p.Totals
	t.UnspentCents = unspent
	if c.p.Status != StatusOK {
		return
	}
	unbudgeted := t.ChequingCents + t.PayThisMonthCents - t.CardsCents - t.UnassignedCents - t.UnspentCents
	projection, from := c.projection()
	limit := Limit{MonthCents: unbudgeted - t.CostsCents - t.SavedForBillsCents - t.CushionCents, From: from}
	low := DayBalance{}
	for _, day := range projection.Days {
		if day.Date < from {
			if day.BalanceCents < t.CushionCents && (low.Date == "" || day.BalanceCents < low.BalanceCents) {
				low = day
			}
			continue
		}
		held := t.CushionCents + c.heldOn(day.Date)
		if spare := day.BalanceCents - held; limit.LowestOn == "" || spare < limit.LowestCents {
			limit.LowestCents, limit.LowestOn = spare, day.Date
		}
	}
	if low.Date != "" {
		c.warn(Notice{Code: CodeLowBeforePayment, Date: low.Date, AmountCents: low.BalanceCents},
			"chequing is expected to drop to %s on %s, before the next card payment: spending less on cards will not change that", money(low.BalanceCents), low.Date)
	}
	free := limit.MonthCents
	limit.By, limit.Date = ThisMonth, c.monthEnd
	if limit.LowestCents < free {
		free, limit.By, limit.Date = limit.LowestCents, LowestPoint, limit.LowestOn
	}
	c.p.UnbudgetedCents, c.p.FreeCents, c.p.Limit, c.p.Projection = &unbudgeted, &free, &limit, projection
	c.breakdown()
	c.transfers()
}

// project adds a movement of chequing.
func (c *calculation) project(on Date, cents int64) {
	c.events = append(c.events, movement{on: on, cents: cents})
}

// nextPayment is the first payment day of a card on or after a day.
func nextPayment(a Account, from Date) Date {
	if date := dayOfMonth(from, a.payDay()); date >= from {
		return date
	}
	return dayOfMonth(from.AddMonths(1), a.payDay())
}

func (a Account) payDay() int {
	if a.PaymentDay == 0 {
		return LastDay
	}
	return a.PaymentDay
}

// missedPayment is a card's last payment day if it went by with money owed and
// no payment logged since the one before.
func (c *calculation) missedPayment(a AccountState) Date {
	last := nextPayment(a.Account, c.today.AddMonths(-1))
	if next := nextPayment(a.Account, last.AddDays(1)); next < c.today {
		last = next
	}
	previous := dayOfMonth(last.AddMonths(-1), a.payDay())
	opening := a.Opening()
	if last >= c.today || DateOf(opening.AsOf) > last {
		return ""
	}
	for _, t := range c.in.Transfers {
		if t.ToAccountID == a.ID && DateOf(t.At) > previous {
			return ""
		}
	}
	owed := opening.AmountCents
	for _, r := range a.Readings {
		if r.AdjustmentCents != nil && DateOf(r.AsOf) <= last {
			owed += *r.AdjustmentCents
		}
	}
	for _, e := range c.moves[a.ID] {
		if e.on <= last {
			owed += e.cents
		}
	}
	if owed <= 0 || a.Balance.AmountCents <= 0 {
		return ""
	}
	return last
}

// projection walks chequing and the cards forward. This month's unspent money is
// spent evenly over the rest of it, on whichever card is paid next, and later
// months repeat its budget. Each card leaves chequing on its payment day. from is
// the first of those: what is spent today cannot leave chequing before it.
func (c *calculation) projection() (projection *Projection, from Date) {
	balance := c.p.Totals.ChequingCents - c.p.Totals.UnassignedCents
	owed := map[int64]int64{}
	var cards []AccountState
	missed := map[int64]bool{}
	for _, a := range c.p.Accounts {
		if a.Kind != Card {
			continue
		}
		cards = append(cards, a)
		owed[a.ID] = a.Balance.AmountCents
		next := nextPayment(a.Account, c.today)
		if day := c.missedPayment(a); day != "" {
			missed[a.ID], next = true, c.today
			c.warn(Notice{Code: CodeCardPaymentMissed, AccountID: a.ID, Date: day, AmountCents: a.Balance.AmountCents},
				"%s was to be paid on %s and no payment is logged, so all it owes is taken to leave chequing today: log the payment as a transfer", a.Name, day)
		}
		if from == "" || next < from {
			from = next
		}
	}
	if from == "" {
		from = c.today // no cards: spending leaves chequing at once
	}

	moves := map[Date][]movement{}
	for _, e := range c.events {
		moves[e.on] = append(moves[e.on], e)
	}
	spend := map[Date]int64{}
	end := c.today.AddDays(projectionDays - 1)
	for month := c.today.MonthStart(); month <= end; month = month.AddMonths(1) {
		var total int64
		if month == c.today.MonthStart() {
			for _, l := range c.lines {
				total += l.UnspentCents - l.covered
			}
		} else {
			for _, l := range c.linesOf(month) {
				total += max(l.AllocationCents-l.RecurringCents-c.plannedIn(month, l)-c.spentAhead(month, l), 0) + c.sharedIn(month, l)
			}
		}
		first := max(month, c.today)
		days := int64(DaysBetween(first, month.MonthEnd()) + 1)
		for n := range days {
			spend[first.AddDays(int(n))] += total*(n+1)/days - total*n/days
		}
	}

	out := &Projection{Days: make([]DayBalance, 0, projectionDays), Payments: []CardPayment{}}
	pay := func(a AccountState, day Date) {
		if owed[a.ID] > 0 {
			out.Payments = append(out.Payments, CardPayment{AccountID: a.ID, Account: a.Name, Date: day, AmountCents: owed[a.ID]})
			balance -= owed[a.ID]
			owed[a.ID] = 0
		}
	}
	for _, a := range cards {
		if missed[a.ID] {
			pay(a, c.today)
		}
	}
	for n := range projectionDays {
		day := c.today.AddDays(n)
		for _, m := range moves[day] {
			if m.card != 0 {
				owed[m.card] += m.cents
			} else {
				balance += m.cents
			}
		}
		if len(cards) == 0 {
			balance -= spend[day]
		} else {
			soonest := slices.MinFunc(cards, func(a, b AccountState) int {
				return compareDates(nextPayment(a.Account, day), nextPayment(b.Account, day))
			})
			owed[soonest.ID] += spend[day]
		}
		for _, a := range cards {
			if nextPayment(a.Account, day) == day {
				pay(a, day)
			}
		}
		out.Days = append(out.Days, DayBalance{Date: day, BalanceCents: balance})
		if n == 0 || balance < out.Lowest.BalanceCents {
			out.Lowest = out.Days[n]
		}
	}
	return out, from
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
				LineItem:   LineItem{HouseholdID: budget.HouseholdID, AllocationCents: l.AllocationCents, RecurringCents: l.RecurringCents},
				categories: l.CategoryIDs,
			})
		}
	}
	return lines
}

// plannedIn is the part of a later month's line that one-off costs already
// spend. Bills and subscriptions have their own part of the line.
func (c *calculation) plannedIn(month Date, l *line) int64 {
	var total int64
	for _, cost := range c.in.Costs {
		if cost.Repeats() || cost.CategoryID == nil || !sameID(cost.HouseholdID, l.HouseholdID) || !slices.Contains(l.categories, *cost.CategoryID) {
			continue
		}
		for _, o := range occurrences(cost, month.MonthEnd()) {
			if o.Status != Skipped && o.DueOn.AddMonths(cost.BudgetMonthOffset) == month {
				total += amountOf(cost, o)
			}
		}
	}
	return total
}

// spentAhead is what was already bought for a later month's line. Payments of its
// costs are left out: those have their own part of the line.
func (c *calculation) spentAhead(month Date, l *line) int64 {
	var total int64
	for _, t := range c.in.Transactions {
		if t.BudgetMonth == month && c.costMonth(t.ID) != month && t.CategoryID != nil && slices.Contains(l.categories, *t.CategoryID) && c.ownedBy(t, l.HouseholdID) {
			total += t.AmountCents
		}
	}
	return total
}

// sharedIn is what other members' bills and subscriptions take from a line in a
// month. Their dates do not matter to the user, so it is spread like the rest.
func (c *calculation) sharedIn(month Date, l *line) int64 {
	var total int64
	for _, cost := range c.in.SharedCosts {
		if sameID(cost.HouseholdID, l.HouseholdID) && cost.CategoryID != nil && slices.Contains(l.categories, *cost.CategoryID) {
			cents, _ := DueIn(cost, month)
			total += cents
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
