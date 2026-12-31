package cash

import (
	"fmt"
	"slices"
	"strings"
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
// Four rules carry it:
//   - an account holds its opening balance and everything recorded on it since;
//   - when a record can be read two ways, the reading with the lower answer wins
//     or a warning says so;
//   - a bill or subscription is paid when a transaction of its name, amount and
//     date says so. Any other likely match only asks;
//   - money is subtracted once. A budget line holds a cost planned in it, so only
//     the uncovered rest is a planned cost.
func Calculate(snapshot Snapshot, now time.Time) Position {
	c := newCalculation(snapshot, now)
	c.match()
	c.settle()
	c.accounts()
	c.checkpoint()
	c.budgetLines()
	c.pay()
	c.costs()
	c.unassigned()
	c.savings()
	c.results()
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

	dues  []*due
	used  map[int64]bool    // transactions that are some cost's payment
	moves map[int64][]entry // by account

	lines  []*line
	events []movement // projected
}

type line struct {
	LineItem
	categories []int64
	covered    int64 // held for unpaid costs; still part of unspent
}

// movement is money expected to leave or reach an account.
type movement struct {
	on    Date
	card  int64 // charged to this card; zero is chequing
	cents int64 // added to chequing, or to what the card owes
}

func newCalculation(in Snapshot, now time.Time) *calculation {
	today := DateOf(now)
	c := &calculation{in: in, now: now, today: today, monthEnd: today.MonthEnd(), used: map[int64]bool{}}
	c.horizon = max(c.monthEnd, today.AddDays(in.Settings.HorizonDays))
	c.until = max(c.horizon, today.AddDays(projectionDays-1))
	c.p = Position{
		Status: StatusOK, Reasons: []Notice{}, Warnings: []Notice{}, Today: today, Horizon: c.horizon,
		Accounts: nonNil(slices.Clone(in.Accounts)), CompleteThrough: in.CompleteThrough, Settings: in.Settings,
		Pays: []PayItem{}, SetAsides: []SetAsideItem{}, Costs: []CostItem{}, BudgetLines: []LineItem{},
		Unmapped: []Transaction{}, Unassigned: []Transaction{}, SavedForBills: []SavedBill{},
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
		if about.Days > c.in.Settings.CheckDays {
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

// tracked is the day the first of chequing and the cards was opened: from then
// on, spending has to name an account.
func (c *calculation) tracked() Date {
	first := Date("")
	for _, a := range c.p.Accounts {
		if o := a.Opening(); o != nil && a.spends() && (first == "" || DateOf(o.AsOf) < first) {
			first = DateOf(o.AsOf)
		}
	}
	return first
}

// unassigned takes off the user's spending that names no account. Money that
// came in without one is not added.
func (c *calculation) unassigned() {
	first := c.tracked()
	if first == "" {
		return
	}
	claimed := map[int64]bool{}
	for _, d := range c.dues {
		if d.o.Status == Paid && d.payment != nil && d.payer != nil && d.movesMoney(c.in.UserID) {
			claimed[d.payment.ID] = true // counted where the cost was paid from
		}
	}
	var onOpening int64
	for _, t := range c.in.Transactions {
		if t.AuthorID != c.in.UserID || t.AccountID != nil || claimed[t.ID] {
			continue
		}
		switch day := DateOf(t.At); {
		case day == first && t.AmountCents > 0:
			for _, a := range c.p.Accounts {
				if o := a.Opening(); o != nil && DateOf(o.AsOf) == day && t.RecordedAt.After(o.RecordedAt) {
					onOpening += t.AmountCents
					break
				}
			}
		case day > first:
			c.p.Unassigned = append(c.p.Unassigned, t)
			c.p.Totals.UnassignedCents += max(t.AmountCents, 0)
		}
	}
	if n := len(c.p.Unassigned); n > 0 {
		c.warn(Notice{Code: CodeNoAccount, AmountCents: c.p.Totals.UnassignedCents},
			"%d of your transactions name no account, so their spending (%s) is taken off: say which account each used", n, money(c.p.Totals.UnassignedCents))
	}
	if onOpening > 0 {
		c.warn(Notice{Code: CodeOpeningDay, Date: first, AmountCents: onOpening},
			"%s logged for %s names no account and is taken to be in the opening balance: name the account if it came after", money(onOpening), first)
	}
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
				LineItem: LineItem{HouseholdID: budget.HouseholdID, Budget: budget.Name, Line: l.Name,
					AllocationCents: l.AllocationCents, RecurringCents: l.RecurringCents},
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

// ownedBy follows the budget report: a household's spending, or personal spending
// of the user. What savings paid for did not use up a line.
func (c *calculation) ownedBy(t Transaction, household *int64) bool {
	if a := c.account(t.AccountID); a != nil && !a.spends() {
		return false
	}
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
	opened := Date("")
	if a := c.chequing(); a != nil && a.Balance != nil {
		opened = DateOf(a.Opening().AsOf)
	}

	if pay.ReceivedOn != "" {
		item.Received, item.Date = true, pay.ReceivedOn
		if pay.ReceivedCents != nil {
			item.AmountCents = *pay.ReceivedCents
		}
		if opened != "" {
			item.State = PayInBalance
		}
		if t := c.credit(item.Date, item.AmountCents); t != nil && pay.ReceivedOn >= opened {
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

func (c *calculation) setAside(source IncomeSource, pay Paycheque, ordinal int, of PayItem) {
	amount := setAsideAmount(source, pay, ordinal, of.AmountCents)
	if amount == 0 {
		return
	}
	item := SetAsideItem{IncomeSourceID: source.ID, Source: source.Name, PayOn: pay.PayOn, AmountCents: amount, MovedOn: pay.MovedOn}
	// What a transfer took has already left chequing.
	left := max(amount-pay.MovedCents, 0)
	leaves := max(of.Date, c.today)
	if of.Waiting {
		leaves = c.today.AddDays(1) // when the pay is expected
	}
	switch {
	case of.Date <= c.monthEnd:
		item.CountedCents = left
		c.p.Totals.SetAsideCents += left
		c.project(leaves, -left)
	case of.Date <= c.until:
		if of.Date <= c.horizon {
			c.p.Totals.SetAsideAfterMonthEndCents += left // information only
		}
		c.project(leaves, -left)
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

// ---- planned costs ----

type due struct {
	cost        PlannedCost
	o           Occurrence
	item        CostItem
	budgetMonth Date     // empty when no budget plans for it
	payer       *Account // nil when what was named is closed
	payment     *Transaction
	// guessed is a payment picked here by its amount, not linked by a person or
	// recognised by name.
	guessed bool
}

func (c *calculation) listDues() []*due {
	var dues []*due
	for _, cost := range c.in.Costs {
		for _, o := range occurrences(cost, c.until) {
			d := &due{cost: cost, o: o, item: CostItem{
				PlannedCostID: cost.ID, Name: cost.Name, Kind: cost.Kind, DueOn: o.DueOn, Date: o.DueOn, AmountCents: amountOf(cost, o),
				Status: o.Status, PaidOn: o.PaidOn, TransactionID: o.TransactionID, Varies: cost.Varies,
			}}
			if o.MovedTo != "" {
				d.item.Date = o.MovedTo
			}
			if cost.CategoryID != nil {
				d.budgetMonth = o.DueOn.AddMonths(cost.BudgetMonthOffset)
			}
			payer := o.PaidFromAccountID
			if payer == nil {
				payer = cost.PaidFromAccountID
			}
			d.item.PaidFromAccountID = payer
			account := c.account(payer)
			if payer == nil {
				account = c.chequing()
			}
			if account != nil {
				d.payer = &account.Account
				d.item.FromSavings = !account.spends()
			}
			dues = append(dues, d)
		}
	}
	slices.SortStableFunc(dues, func(a, b *due) int { return compareDates(a.item.Date, b.item.Date) })
	return dues
}

// match finds the transactions behind the costs: those a person linked, then for
// bills and subscriptions those of the same name, then for what is marked paid
// the one transaction of exactly its amount.
func (c *calculation) match() {
	c.dues = c.listDues()
	take := func(d *due, i int) {
		t := &c.in.Transactions[i]
		d.payment, c.used[t.ID] = t, true
		d.item.TransactionID = &t.ID
	}
	for _, d := range c.dues {
		if d.o.Status == Paid && d.o.TransactionID != nil {
			for i, t := range c.in.Transactions {
				if t.ID == *d.o.TransactionID {
					take(d, i)
				}
			}
		}
	}
	for _, d := range c.dues {
		if !d.cost.Repeats() || d.payment != nil || d.o.Status == Skipped {
			continue
		}
		best := -1
		for i, t := range c.in.Transactions {
			if c.used[t.ID] || !c.sharesCost(t, d.cost) || !calledIt(d.cost, t) ||
				distance(DateOf(t.At), d.item.Date) > matchDays || !within(t.AmountCents, d.item.AmountCents, matchPercent) {
				continue
			}
			if best < 0 || distance(DateOf(t.At), d.item.Date) < distance(DateOf(c.in.Transactions[best].At), d.item.Date) {
				best = i
			}
		}
		if best < 0 {
			continue
		}
		take(d, best)
		d.item.Matched = true
		if d.o.Status == Expected {
			d.item.Status, d.item.PaidOn = Paid, DateOf(d.payment.At)
		}
	}
	for _, d := range c.dues {
		if d.o.Status != Paid || d.payment != nil {
			continue
		}
		// Only a lone candidate is taken: of two, either could be another purchase.
		var found []int
		for i, t := range c.in.Transactions {
			if !c.used[t.ID] && t.AmountCents == d.item.AmountCents && c.budgetedAs(t, d) && distance(DateOf(t.At), d.o.PaidOn) <= matchDays {
				found = append(found, i)
			}
		}
		if len(found) == 1 {
			take(d, found[0])
			d.guessed = true
		}
	}
}

// sharesCost reports whether a transaction could pay a cost: the user's own, or
// for a household's cost, any of that household's.
func (c *calculation) sharesCost(t Transaction, cost PlannedCost) bool {
	return t.AuthorID == c.in.UserID || (cost.HouseholdID != nil && sameID(t.HouseholdID, cost.HouseholdID))
}

func (c *calculation) costs() {
	// Paid costs release budget room before unpaid ones claim what is left.
	for _, d := range c.dues {
		if d.o.Status == Paid {
			c.paid(d)
		}
	}
	for _, d := range c.dues {
		if d.item.Status == Expected {
			c.unpaid(d)
		}
		if d.item.CountedCents != 0 || d.item.Status == Expected || d.item.Date >= c.today.MonthStart() {
			c.p.Costs = append(c.p.Costs, d.item)
		}
	}
	for _, cost := range c.in.Costs {
		if cost.Repeats() {
			c.charges(cost)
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
		inLine := c.budgetedAs(t, d) && (tolerance == 0 || within(t.AmountCents, d.item.AmountCents, tolerance))
		if inLine || (t.AmountCents == d.item.AmountCents && distance(DateOf(t.At), near) <= matchDays) {
			return &c.in.Transactions[i]
		}
	}
	return nil
}

// paid settles what a cost someone marked paid did to its budget line. The money
// itself is in the account's balance.
func (c *calculation) paid(d *due) {
	about := Notice{PlannedCostID: d.cost.ID, Date: d.o.DueOn}
	line := (*line)(nil)
	if d.budgetMonth == c.today.MonthStart() {
		line = c.lineFor(d.cost.HouseholdID, d.cost.CategoryID)
	}
	if t := d.payment; t != nil {
		// Money from savings does not use up a budget line.
		if d.item.FromSavings && t.AccountID == nil && line != nil && c.budgetedAs(*t, d) {
			line.SpentCents -= t.AmountCents
		}
		if d.guessed && d.o.PaidOn >= c.tracked() {
			about.Code, about.TransactionID = CodeAssumedPayment, t.ID
			c.warn(about, "the %s purchase of %s is taken to be the %s payment, so the figure may be too high if it is not: link it to confirm",
				DateOf(t.At).Time().Format("Jan 2"), money(t.AmountCents), d.cost.Name)
		}
		return
	}
	// An unlinked transaction that may be this payment keeps the line as it is,
	// which can only lower the answer, so any amount counts here.
	if t := c.likely(d, d.o.PaidOn, 0); t != nil {
		about.Code, about.TransactionID = CodePossibleDuplicate, t.ID
		c.warn(about, "%s is marked paid and a logged transaction looks like it: link them or it may be subtracted twice", d.cost.Name)
		return
	}
	if line != nil && !d.item.FromSavings {
		line.PaidUnloggedCents += min(line.room(), d.item.AmountCents)
	}
}

func (c *calculation) unpaid(d *due) {
	about := Notice{PlannedCostID: d.cost.ID, Date: d.o.DueOn}
	t := c.likely(d, d.item.Date, matchPercent)
	if d.cost.Repeats() {
		if d.item.Date <= c.today {
			c.unmatched(d, t, about)
		}
	} else {
		switch {
		case t != nil && d.item.Date <= c.today && !d.item.FromSavings:
			about.Code, about.TransactionID = CodeConfirmPayment, t.ID
			c.need(about, "has %s (due %s) been paid? The transaction of %s looks like it", d.cost.Name, d.item.Date, DateOf(t.At))
		case t != nil && t.AmountCents == d.item.AmountCents:
			about.Code, about.TransactionID = CodeMayBePaid, t.ID
			c.warn(about, "a logged transaction looks like %s: if it is that payment, mark it paid", d.cost.Name)
		}
		if d.item.Date < c.today {
			about.Code, about.TransactionID = CodeOverdueCost, 0
			c.warn(about, "%s was due %s and is still marked unpaid", d.cost.Name, d.item.Date)
		}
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
		on := max(d.item.Date, c.today)
		if d.payer != nil && d.payer.Kind == Card {
			c.events = append(c.events, movement{on: on, card: d.payer.ID, cents: d.item.AmountCents})
		} else {
			c.project(on, -d.item.AmountCents)
		}
	}
}

// unmatched explains a bill or subscription whose day has come with no payment
// recognised.
func (c *calculation) unmatched(d *due, t *Transaction, about Notice) {
	for i, x := range c.in.Transactions {
		if !c.used[x.ID] && c.sharesCost(x, d.cost) && calledIt(d.cost, x) && distance(DateOf(x.At), d.item.Date) <= matchDays {
			t = &c.in.Transactions[i]
			break
		}
	}
	switch {
	case t != nil:
		about.Code, about.TransactionID = CodeMayBePaid, t.ID
		c.warn(about, "the %s charge of %s may be %s, due %s at %s: mark it paid with that transaction if it is",
			DateOf(t.At).Time().Format("Jan 2"), money(t.AmountCents), d.cost.Name, d.item.Date, money(d.item.AmountCents))
	case c.isLate(d):
		about.Code = CodeOverdueCost
		c.warn(about, "%s was due %s and no payment is logged", d.cost.Name, d.item.Date)
	}
}

// charges points out what the logged payments of a bill or subscription say
// about its price and its end. It changes neither.
func (c *calculation) charges(cost PlannedCost) {
	var last *due
	for _, d := range c.dues {
		if d.cost.ID == cost.ID && d.payment != nil {
			last = d
		}
	}
	if last != nil && !cost.Varies && last.o.AmountCents == nil {
		if t := last.payment; t.AmountCents != cost.PriceOn(last.o.DueOn) && t.AmountCents != cost.PriceOn(c.today) {
			c.warn(Notice{Code: CodePriceChanged, PlannedCostID: cost.ID, TransactionID: t.ID, Date: last.o.DueOn, AmountCents: t.AmountCents},
				"%s charged %s on %s, not %s: change its price if this is the new one", cost.Name, money(t.AmountCents), DateOf(t.At), money(cost.PriceOn(last.o.DueOn)))
		}
	}
	if cost.EndsOn == "" || cost.EndsOn >= c.today ||
		slices.ContainsFunc(c.in.Costs, func(x PlannedCost) bool {
			return x.ID != cost.ID && x.Repeats() && x.EndsOn == "" && strings.EqualFold(x.Name, cost.Name)
		}) {
		return
	}
	for _, t := range c.in.Transactions {
		if on := DateOf(t.At); on > cost.EndsOn && DaysBetween(on, c.today) <= 31 && t.AmountCents > 0 && !c.used[t.ID] && c.sharesCost(t, cost) && calledIt(cost, t) {
			c.warn(Notice{Code: CodeChargedAfterEnd, PlannedCostID: cost.ID, TransactionID: t.ID, Date: on, AmountCents: t.AmountCents},
				"%s ended on %s but charged %s on %s", cost.Name, cost.EndsOn, money(t.AmountCents), on)
			return
		}
	}
}

// ---- results ----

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
	if c.p.Status != StatusOK {
		return
	}
	unbudgeted := t.ChequingCents + t.PayThisMonthCents - t.CardsCents - t.UnassignedCents - t.UnspentCents - t.SetAsideCents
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
		held := t.CushionCents
		for _, bill := range c.p.SavedForBills {
			if bill.DueOn > day.Date {
				held += bill.SavedCents
			}
		}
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
		if t.ToAccountID == a.ID && t.On > previous {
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
				total += max(l.AllocationCents-l.RecurringCents-c.plannedIn(month, l), 0) + c.sharedIn(month, l)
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
