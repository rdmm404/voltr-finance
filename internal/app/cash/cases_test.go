package cash

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// The case book and the numbered rules, with made-up numbers in dollars.

const (
	me        int64 = 1
	household int64 = 10

	rent, food, fun, transit, health, shopping int64 = 1, 2, 3, 4, 5, 6
	chequingID, cardAID, cardBID, savingsID    int64 = 1, 2, 3, 4
)

func dollars(n int64) int64 { return n * 100 }
func ptr[T any](v T) *T     { return &v }

func at(date Date, hour int) time.Time {
	return Noon(date).Add(time.Duration(hour-12) * time.Hour)
}

type world struct {
	Snapshot
	nextID, nextReading int64
}

// base is the case book's setup, seen around December 20.
func base() *world {
	w := &world{}
	h := household
	w.UserID = me
	w.Settings = Settings{CushionCents: dollars(1500), UpcomingCostsDays: 14, TransactionsStaleAfterDays: 3, BankCheckEveryDays: 14, AutoSaveMinIntervalMonths: 3}
	w.CompleteThrough = "2026-12-20"
	for _, a := range []Account{
		{ID: chequingID, Name: "chequing", Kind: Chequing}, {ID: cardAID, Name: "card A", Kind: Card, PaymentDay: LastDay},
		{ID: cardBID, Name: "card B", Kind: Card, PaymentDay: LastDay}, {ID: savingsID, Name: "savings", Kind: Savings},
	} {
		w.Accounts = append(w.Accounts, AccountState{Account: a})
	}
	w.opened("2026-12-20", 5000, 500, 300)
	w.open(savingsID, at("2026-12-20", 12), 9000)
	w.Budgets = []Budget{
		{HouseholdID: &h, Name: "H", Lines: []BudgetLine{budgetLine(1, "Rent", 2000, rent), budgetLine(2, "Food", 600, food), budgetLine(3, "Fun", 300, fun)}},
		{Name: "U", Lines: []BudgetLine{budgetLine(4, "Transit", 100, transit), budgetLine(5, "Health", 100, health)}},
	}
	w.spend("2026-12-01", 2000, rent, &h)
	w.spend("2026-12-05", 350, food, &h)
	w.spend("2026-12-10", 380, fun, &h)
	w.spend("2026-12-15", 40, transit, nil)
	w.spend("2026-12-18", 90, shopping, nil)
	w.Sources = []IncomeSource{{ID: 1, Name: "job", Frequency: Biweekly, AnchorOn: "2026-12-11", FixedNetCents: ptr(dollars(2500)),
		Paycheques: []Paycheque{{PayOn: "2026-12-11", Origin: OriginManual, ReceivedAt: ptr(Noon("2026-12-11")), ReceivedCents: ptr(dollars(2500))}}}}
	return w
}

func budgetLine(id int64, name string, allocation, category int64) BudgetLine {
	return BudgetLine{ID: id, Name: name, AllocationCents: dollars(allocation), CategoryIDs: []int64{category}}
}

// account is one of the world's by id.
func (w *world) account(id int64) *AccountState {
	i := slices.IndexFunc(w.Accounts, func(a AccountState) bool { return a.ID == id })
	return &w.Accounts[i]
}

func (w *world) read(account int64, kind ReadingKind, instant time.Time, amount int64) *Reading {
	a := w.account(account)
	w.nextReading++
	a.Readings = append(a.Readings, Reading{ID: w.nextReading, AccountID: account, Kind: kind, AmountCents: dollars(amount), AsOf: instant, RecordedAt: instant})
	return &a.Readings[len(a.Readings)-1]
}

// open starts an account from a balance, forgetting any it had.
func (w *world) open(account int64, instant time.Time, amount int64) {
	w.account(account).Readings = nil
	w.read(account, Opening, instant, amount)
}

// opened opens chequing and both cards together at noon.
func (w *world) opened(date Date, chequing, cardA, cardB int64) {
	w.open(chequingID, at(date, 12), chequing)
	w.open(cardAID, at(date, 12), cardA)
	w.open(cardBID, at(date, 12), cardB)
}

// on says which account the last transaction used.
func (w *world) on(account int64) *Transaction {
	t := &w.Transactions[len(w.Transactions)-1]
	t.AccountID = &account
	return t
}

func (w *world) transfer(date Date, from, to, amount int64) {
	w.nextID++
	w.Transfers = append(w.Transfers, Transfer{ID: w.nextID, FromAccountID: from, ToAccountID: to, AmountCents: dollars(amount), At: Noon(date), RecordedAt: at(date, 13)})
}

// paid links transactions to a cost's due date.
func (w *world) paid(cost int, due Date, transactions ...int64) *Occurrence {
	c := &w.Costs[cost]
	c.Occurrences = append(c.Occurrences, Occurrence{DueOn: due, Status: Expected, Payments: transactions})
	return &c.Occurrences[len(c.Occurrences)-1]
}

func (w *world) received(payOn Date, amount int64) {
	w.Sources[0].Paycheques = append(w.Sources[0].Paycheques, Paycheque{PayOn: payOn, Origin: OriginManual, ReceivedAt: ptr(Noon(payOn)), ReceivedCents: ptr(dollars(amount))})
}

// spend logs a transaction, recorded the morning of its own date.
func (w *world) spend(date Date, amount, category int64, owner *int64) int64 {
	w.nextID++
	w.Transactions = append(w.Transactions, Transaction{
		ID: w.nextID, AuthorID: me, HouseholdID: owner, CategoryID: &category,
		AmountCents: dollars(amount), At: at(date, 0), RecordedAt: at(date, 9),
	})
	return w.nextID
}

func (w *world) position(today Date) Position { return Calculate(w.Snapshot, at(today, 15)) }

func wantOK(t *testing.T, p Position, unbudgeted, free int64, more ...int64) {
	t.Helper()
	unbudgeted, free = dollars(unbudgeted), dollars(free)
	for _, cents := range more { // on top of both
		unbudgeted, free = unbudgeted+cents, free+cents
	}
	if p.Status != StatusOK {
		t.Fatalf("status=%s reasons=%+v", p.Status, p.Reasons)
	}
	if *p.UnbudgetedCents != unbudgeted || *p.FreeCents != free {
		t.Fatalf("unbudgeted=%d free=%d, want %d %d\ntotals=%+v limit=%+v", *p.UnbudgetedCents/100, *p.FreeCents/100, unbudgeted/100, free/100, p.Totals, p.Limit)
	}
}

func wantNeeds(t *testing.T, p Position, code Code, mentions string) {
	t.Helper()
	if p.Status != StatusNeedsUpdate || p.UnbudgetedCents != nil || p.FreeCents != nil || p.Limit != nil || p.Projection != nil {
		t.Fatalf("status=%s unbudgeted=%v free=%v, want needs_update with no results", p.Status, p.UnbudgetedCents, p.FreeCents)
	}
	if len(p.Accounts) == 0 {
		t.Fatal("inputs must still be returned")
	}
	if !has(p.Reasons, code, mentions) {
		t.Fatalf("no %s reason mentioning %q in %+v", code, mentions, p.Reasons)
	}
}

func has(notices []Notice, code Code, mentions string) bool {
	return slices.ContainsFunc(notices, func(n Notice) bool { return n.Code == code && strings.Contains(n.Message, mentions) })
}

func wantWarning(t *testing.T, p Position, code Code) {
	t.Helper()
	if !has(p.Warnings, code, "") {
		t.Fatalf("no %s warning in %+v", code, p.Warnings)
	}
}

func wantNoWarning(t *testing.T, p Position, code Code) {
	t.Helper()
	if has(p.Warnings, code, "") {
		t.Fatalf("%s warning in %+v", code, p.Warnings)
	}
}

func TestCase01Base(t *testing.T) {
	p := base().position("2026-12-22")
	wantOK(t, p, 6290, 4790)
	if p.Totals.UnspentCents != dollars(410) || p.Totals.PayThisMonthCents != dollars(2500) || p.Totals.CardsCents != dollars(800) ||
		p.Totals.SavingsCents != dollars(9000) || p.Horizon != "2027-01-05" || len(p.Warnings) != 0 {
		t.Fatalf("totals=%+v horizon=%s warnings=%+v", p.Totals, p.Horizon, p.Warnings)
	}
	// 410 unspent less 90 unmapped.
	if p.BudgetLeftCents != dollars(320) || len(p.Unmapped) != 1 {
		t.Fatalf("budgetLeft=%d unmapped=%+v", p.BudgetLeftCents, p.Unmapped)
	}
}

func janRent(w *world) *world {
	w.Costs = []PlannedCost{{ID: 1, Name: "January rent", AmountCents: dollars(2000), FirstDueOn: "2026-12-31"}}
	return w
}

func TestCase02Obligation(t *testing.T) {
	wantOK(t, janRent(base()).position("2026-12-22"), 6290, 2790)
}

func TestCase03SpendingAfterTheOpening(t *testing.T) {
	h := household
	for name, account := range map[string]int64{"card": cardAID, "chequing": chequingID, "none": 0} {
		w := base()
		w.spend("2026-12-21", 60, food, &h)
		if account != 0 {
			w.on(account)
		}
		w.spend("2026-12-21", 45, shopping, nil)
		if account != 0 {
			w.on(account)
		}
		p := w.position("2026-12-22")
		wantOK(t, p, 6245, 4745)
		if account != 0 {
			wantNoWarning(t, p, CodeNoAccount)
			continue
		}
		wantWarning(t, p, CodeNoAccount)
		if p.Totals.UnassignedCents != dollars(105) || len(p.Unassigned) != 2 {
			t.Fatalf("%s: unassigned=%+v", name, p.Unassigned)
		}
	}
}

func TestMoneyInWithoutAnAccountIsNotAdded(t *testing.T) {
	w := base()
	w.spend("2026-12-21", -50, shopping, nil)
	wantOK(t, w.position("2026-12-22"), 6290, 4790)
	w.on(chequingID)
	wantOK(t, w.position("2026-12-22"), 6340, 4840)
}

func TestSpendingOnTheOpeningDay(t *testing.T) {
	w := base()
	w.spend("2026-12-20", 25, shopping, nil) // entered before the opening, at 9
	p := w.position("2026-12-22")
	wantOK(t, p, 6290, 4790)
	wantNoWarning(t, p, CodeOpeningDay)
	// Entered after it, so it may not be in it.
	last := &w.Transactions[len(w.Transactions)-1]
	last.RecordedAt = at("2026-12-20", 18)
	p = w.position("2026-12-22")
	wantOK(t, p, 6290, 4790)
	wantWarning(t, p, CodeOpeningDay)
	// Naming the account says that it came after.
	w.on(cardAID)
	p = w.position("2026-12-22")
	wantOK(t, p, 6265, 4765)
	wantNoWarning(t, p, CodeOpeningDay)
}

// Another member's spending uses up the household's line but not the user's money.
func TestSomeoneElsesSpending(t *testing.T) {
	w, h := base(), household
	w.spend("2026-12-21", 60, food, &h)
	w.Transactions[len(w.Transactions)-1].AuthorID = 2
	wantOK(t, w.position("2026-12-22"), 6350, 4850)
}

func TestCase04BankChecks(t *testing.T) {
	// late is the base on a later day with everything entered.
	late := func(today Date) *world {
		w := base()
		w.Sources = nil
		w.CompleteThrough = today
		return w
	}
	if p := late("2027-01-03").position("2027-01-03"); p.Status != StatusOK {
		t.Fatalf("14 days on: %+v", p.Reasons)
	}
	p := late("2027-01-04").position("2027-01-04")
	for _, name := range []string{"chequing", "card A", "card B"} {
		wantNeeds(t, p, CodeCheckDue, name)
	}
	if has(p.Reasons, "", "savings") {
		t.Fatalf("savings must not block: %+v", p.Reasons)
	}
	w := late("2027-01-04")
	for account, amount := range map[int64]int64{chequingID: 5000, cardAID: 500, cardBID: 300} {
		w.read(account, Check, at("2027-01-04", 10), amount)
	}
	p = w.position("2027-01-04")
	if p.Status != StatusOK {
		t.Fatalf("checked: %+v", p.Reasons)
	}
	wantWarning(t, p, CodeCheckSoon) // savings
	wantNoWarning(t, p, CodeDifference)
}

func TestCase04PassedPayday(t *testing.T) {
	w := base()
	w.CompleteThrough = "2026-12-26"
	p := w.position("2026-12-26")
	wantNeeds(t, p, CodeConfirmPay, "2026-12-25")
	if len(p.Reasons) != 1 {
		t.Fatalf("only the payday should block: %+v", p.Reasons)
	}
	// On the payday itself it is still coming.
	wantOK(t, w.position("2026-12-25"), 6290, 4790)
	// Marked received, it is in chequing, with no new balance.
	w.received("2026-12-25", 2500)
	p = w.position("2026-12-26")
	wantOK(t, p, 6290, 4790)
	if p.Totals.ChequingCents != dollars(7500) || p.Totals.PayThisMonthCents != 0 {
		t.Fatalf("totals=%+v", p.Totals)
	}
}

func TestCase05Missing(t *testing.T) {
	w := base()
	w.account(cardBID).Readings = nil
	wantNeeds(t, w.position("2026-12-22"), CodeMissingBalance, "card B")

	w = base()
	w.open(cardBID, at("2026-12-20", 12), 0)
	wantOK(t, w.position("2026-12-22"), 6590, 5090)

	w = base()
	w.Budgets[1] = Budget{Name: "personal", Missing: true}
	wantNeeds(t, w.position("2026-12-22"), CodeMissingBudget, "personal budget for 2026-12")
	for _, reason := range w.position("2026-12-22").Reasons {
		if reason.Code == CodeMissingBudget && (reason.Budget != "personal" || reason.HouseholdID != 0) {
			t.Errorf("missing budget owner = %q %d", reason.Budget, reason.HouseholdID)
		}
	}

	w = base()
	w.Budgets = nil
	wantNeeds(t, w.position("2026-12-22"), CodeMissingBudget, "2026-12")

	w = base()
	w.Accounts = w.Accounts[1:]
	wantNeeds(t, w.position("2026-12-22"), CodeNoChequing, "chequing")
}

func TestCase06TransactionsIncomplete(t *testing.T) {
	w := base()
	w.CompleteThrough = "2026-12-12"
	wantNeeds(t, w.position("2026-12-22"), CodeTransactionsUnknown, "2026-12-12")
	w.CompleteThrough = ""
	wantNeeds(t, w.position("2026-12-22"), CodeTransactionsUnknown, "complete through")
}

// threePays is a month with paydays on the 2nd, 16th and 30th, seen on the 1st.
func threePays() *world {
	w := base()
	w.opened("2026-12-01", 5000, 500, 300)
	w.CompleteThrough = "2026-12-01"
	w.Transactions = nil
	w.Sources = []IncomeSource{{ID: 1, Name: "job", Frequency: Biweekly, AnchorOn: "2026-12-02", FixedNetCents: ptr(dollars(2500))}}
	return w
}

const allUnspent = 2000 + 600 + 300 + 100 + 100

func TestCase07Pays(t *testing.T) {
	const unbudgeted = 5000 + 7500 - 800 - allUnspent
	t.Run("three in a month", func(t *testing.T) {
		p := threePays().position("2026-12-01")
		wantOK(t, p, unbudgeted, unbudgeted-1500)
		if len(p.Pays) != 3 {
			t.Fatalf("pays=%+v", p.Pays)
		}
	})
	t.Run("one after month end is information only", func(t *testing.T) {
		w := base()
		w.opened("2026-12-28", 5000, 500, 300)
		w.CompleteThrough = "2026-12-28"
		w.received("2026-12-25", 2500)
		// Horizon reaches January 11: the January 8 pay.
		p := w.position("2026-12-28")
		wantOK(t, p, 5000-800-410, 5000-800-410-1500)
		if p.Totals.PayAfterMonthEndCents != dollars(2500) {
			t.Fatalf("totals=%+v", p.Totals)
		}
	})
}

// rentWorld is December 30 with no pay coming: December's rent is spent, and
// January's is planned in January's budget and leaves chequing on the 31st.
func rentWorld() *world {
	w := base()
	w.Sources = nil
	w.opened("2026-12-30", 5000, 500, 300)
	w.CompleteThrough = "2026-12-30"
	w.Budgets[0].Lines[0].RecurringCents = dollars(2000)
	w.Costs = []PlannedCost{{ID: 1, Name: "Rent", Kind: Bill, AmountCents: dollars(2000), FirstDueOn: "2026-12-31", Every: &Every{1, Months},
		CategoryID: ptr(rent), HouseholdID: ptr(household), BudgetMonthOffset: 1}}
	return w
}

// newMonth drops December's spending: January has the same lines, nothing spent.
func (w *world) newMonth() *world {
	w.Transactions = nil
	return w
}

func TestCase08EarlyRent(t *testing.T) {
	const december = 410
	const january = 600 + 300 + 100 + 100 // January's lines besides rent
	const before = 5000 - 800
	// The lowest point is January 31: both rents, December's money and January's
	// have left by then, whichever of them already did.
	const lowest = before - december - 2000 - january - 2000 - 1500
	limit := func(t *testing.T, p Position, by LimitKind, on Date) {
		t.Helper()
		if p.Limit.By != by || p.Limit.Date != on {
			t.Fatalf("limit=%+v", p.Limit)
		}
	}
	paid := func() *world {
		w := rentWorld()
		w.paid(0, "2026-12-31", w.spend("2026-12-31", 2000, rent, ptr(household)))
		w.on(chequingID)
		w.CompleteThrough = "2026-12-31"
		return w
	}

	t.Run("Dec 30 unpaid", func(t *testing.T) {
		p := rentWorld().position("2026-12-30")
		wantOK(t, p, before-december, lowest)
		limit(t, p, LowestPoint, "2027-01-31")
		if p.Limit.MonthCents != dollars(before-december-2000-1500) {
			t.Fatalf("limit=%+v", p.Limit)
		}
	})
	t.Run("Dec 31 paid", func(t *testing.T) {
		p := paid().position("2026-12-31")
		wantOK(t, p, before-2000-december, lowest)
		if p.Totals.ChequingCents != dollars(3000) || p.BudgetLines[0].SpentCents != dollars(2000) {
			t.Fatalf("totals=%+v lines=%+v", p.Totals, p.BudgetLines)
		}
	})
	// From January 1 December's unspent money is free, and the rent of January
	// 31 is within the horizon.
	const free = before - 2000 - january - 2000 - 1500
	t.Run("Jan 1: December's payment is on January's line", func(t *testing.T) {
		p := paid().position("2027-01-01")
		wantOK(t, p, before-2000-january, free)
		if l := p.BudgetLines[0]; l.SpentCents != dollars(2000) || l.UnspentCents != 0 {
			t.Fatalf("rent line=%+v", l)
		}
	})
	t.Run("in two transfers", func(t *testing.T) {
		w, h := rentWorld(), household
		w.CompleteThrough = "2027-01-02"
		first := w.spend("2026-12-31", 1200, rent, &h)
		w.on(chequingID)
		w.paid(0, "2026-12-31", first)
		p := w.position("2027-01-02")
		wantOK(t, p, before-1200-(2000-1200)-january, free)
		wantWarning(t, p, CodePartlyPaid)
		if c := p.Costs[0]; c.Status != Expected || c.PaidCents != dollars(1200) || c.CoveredByBudgetCents != dollars(800) {
			t.Fatalf("costs=%+v", p.Costs)
		}
		second := w.spend("2027-01-01", 800, rent, &h)
		w.on(chequingID)
		w.Costs[0].Occurrences[0].Payments = []int64{first, second}
		p = w.position("2027-01-02")
		wantOK(t, p, before-2000-january, free)
		wantNoWarning(t, p, CodePartlyPaid)
		if len(p.Costs) != 1 || p.Costs[0].DueOn != "2027-01-31" {
			t.Fatalf("costs=%+v", p.Costs) // settled last month's, only the next is left
		}

		t.Run("the second one deleted", func(t *testing.T) {
			w.Transactions = w.Transactions[:len(w.Transactions)-1]
			wantWarning(t, w.position("2027-01-02"), CodePartlyPaid)
		})
		t.Run("closed early", func(t *testing.T) {
			w.Costs[0].Occurrences[0].Status, w.Costs[0].Occurrences[0].Payments = Paid, []int64{first}
			p := w.position("2027-01-02")
			// The 800 is still January's rent money: a budget is not cut by a bill.
			wantOK(t, p, before-1200-800-january, free)
			wantNoWarning(t, p, CodePartlyPaid)
		})
	})
	t.Run("someone else's part leaves their own account", func(t *testing.T) {
		w, h := rentWorld(), household
		w.CompleteThrough = "2027-01-01"
		mine := w.spend("2026-12-31", 1200, rent, &h)
		w.on(chequingID)
		theirs := w.spend("2026-12-31", 800, rent, &h)
		w.Transactions[len(w.Transactions)-1].AuthorID = 99
		w.paid(0, "2026-12-31", mine, theirs)
		p := w.position("2027-01-01")
		wantOK(t, p, before-1200-january, free+800)
		if len(p.Costs) != 1 || p.Totals.ChequingCents != dollars(3800) || p.BudgetLines[0].SpentCents != dollars(2000) {
			t.Fatalf("costs=%+v totals=%+v", p.Costs, p.Totals)
		}
	})
	t.Run("Jan 1 logged from chequing: recognised by name", func(t *testing.T) {
		w, h := rentWorld().newMonth(), household
		w.CompleteThrough = "2027-01-01"
		w.spend("2027-01-01", 2000, rent, &h)
		w.on(chequingID).Description = "RENT january"
		p := w.position("2027-01-02")
		wantOK(t, p, before-2000-january, free)
		if p.BudgetLines[0].SpentCents != dollars(2000) || len(p.Costs) != 1 || p.Costs[0].DueOn != "2027-01-31" {
			t.Fatalf("costs=%+v lines=%+v", p.Costs, p.BudgetLines)
		}
	})
	t.Run("Jan 1 unpaid: in the line, not a planned cost", func(t *testing.T) {
		w := rentWorld().newMonth()
		w.CompleteThrough = "2027-01-01"
		p := w.position("2027-01-01")
		wantOK(t, p, before-2000-january, free)
		if p.Totals.CostsCents != dollars(2000) || p.Totals.UnspentCents != dollars(2000+january) || p.Costs[0].CoveredByBudgetCents != dollars(2000) {
			t.Fatalf("totals=%+v costs=%+v", p.Totals, p.Costs)
		}
	})
}

func TestCase09UnbudgetedCost(t *testing.T) {
	cost := func() *world {
		w := base()
		w.Costs = []PlannedCost{{ID: 1, Name: "festival", AmountCents: dollars(400), FirstDueOn: "2027-01-20", SaveUp: ptr(false)}}
		return w
	}
	t.Run("visible before the horizon reaches it", func(t *testing.T) {
		p := cost().position("2026-12-22")
		wantOK(t, p, 6290, 4790)
		if len(p.Costs) != 1 || p.Costs[0].CountedCents != 0 {
			t.Fatalf("costs=%+v", p.Costs)
		}
	})
	t.Run("counted once it does", func(t *testing.T) {
		w := cost()
		w.Settings.UpcomingCostsDays = 30
		wantOK(t, w.position("2026-12-22"), 6290, 4390)
	})
	byCard := func() (*world, int64) {
		w := cost()
		w.Costs[0].PaidFromAccountID = ptr(cardAID)
		id := w.spend("2026-12-21", 400, shopping, nil)
		w.on(cardAID)
		return w, id
	}
	t.Run("paid by card", func(t *testing.T) {
		w, id := byCard()
		w.paid(0, "2027-01-20", id)
		wantOK(t, w.position("2026-12-22"), 5890, 4390)
	})
	t.Run("logged but not linked: errs low and says so", func(t *testing.T) {
		w, _ := byCard()
		w.Settings.UpcomingCostsDays = 30
		p := w.position("2026-12-22")
		wantOK(t, p, 5890, 3990)
		wantNoWarning(t, p, CodeMayBePaid) // a month early
		w.Costs[0].FirstDueOn = "2026-12-23"
		wantWarning(t, w.position("2026-12-22"), CodeMayBePaid)
	})
	t.Run("paid from savings", func(t *testing.T) {
		w := cost()
		w.Settings.UpcomingCostsDays = 30
		w.paid(0, "2027-01-20", w.spend("2026-12-21", 400, shopping, nil))
		w.on(savingsID)
		wantOK(t, w.position("2026-12-22"), 6290, 4790)
	})
	t.Run("the payment deleted: owed again", func(t *testing.T) {
		w := cost()
		w.Settings.UpcomingCostsDays = 30
		w.paid(0, "2027-01-20", 12345)
		p := w.position("2026-12-22")
		wantOK(t, p, 6290, 4390)
		if p.Costs[0].Status != Expected {
			t.Fatalf("costs=%+v", p.Costs)
		}
	})
}

func TestCase10PaySchedule(t *testing.T) {
	// Six loaded dates, one a day early for a holiday; the pattern fills in after.
	source := IncomeSource{Frequency: Biweekly, AnchorOn: "2026-12-11", FixedNetCents: ptr(dollars(2500))}
	for _, date := range []Date{"2026-12-11", "2026-12-24", "2027-01-08", "2027-01-22", "2027-02-05", "2027-02-19"} {
		source.Paycheques = append(source.Paycheques, Paycheque{PayOn: date, Origin: OriginSchedule, ExpectedCents: ptr(dollars(2600))})
	}
	var dates []string
	for _, pay := range pays(source, "2026-12-01", "2027-03-31") {
		if pay.PayOn >= "2026-12-01" && pay.PayOn <= "2027-03-31" {
			dates = append(dates, string(pay.PayOn))
		}
	}
	want := "2026-12-11 2026-12-24 2027-01-08 2027-01-22 2027-02-05 2027-02-19 2027-03-05 2027-03-19"
	if strings.Join(dates, " ") != want {
		t.Fatalf("dates=%v", dates)
	}

	t.Run("a different amount lands a day early", func(t *testing.T) {
		w := base()
		w.CompleteThrough = "2026-12-24"
		w.Sources[0].Paycheques = append(w.Sources[0].Paycheques, Paycheque{PayOn: "2026-12-25", Origin: OriginManual,
			ReceivedAt: ptr(at("2026-12-24", 9)), ReceivedCents: ptr(dollars(2450))})
		// Not added again on its own day or after it.
		wantOK(t, w.position("2026-12-24"), 5000+2450-800-410, 4740)
		wantOK(t, w.position("2026-12-26"), 5000+2450-800-410, 4740)
	})
	t.Run("the day of the opening, time unknown: in it, and said", func(t *testing.T) {
		w := base()
		w.Sources[0].Paycheques = append(w.Sources[0].Paycheques, Paycheque{PayOn: "2026-12-25", Origin: OriginManual,
			ReceivedAt: ptr(Noon("2026-12-20")), ReceivedCents: ptr(dollars(2450))})
		p := w.position("2026-12-22")
		wantOK(t, p, 5000-800-410, 5000-800-410-1500)
		wantWarning(t, p, CodeSameDay)
		w.Sources[0].Paycheques[1].ReceivedAt = ptr(at("2026-12-20", 15))
		p = w.position("2026-12-22")
		wantOK(t, p, 5000+2450-800-410, 4740)
		wantNoWarning(t, p, CodeSameDay)
	})
}

// A salary gives each pay its own take-home: the raise and the new year's CPP
// and EI change it, an amount given for one pay wins, and received ones keep
// what landed.
func TestPayFromASalary(t *testing.T) {
	w := base()
	w.Sources[0].FixedNetCents = nil
	w.Sources[0].Payroll = Payroll{WithholdingScale: 1, Salaries: []SalaryRate{{EffectiveOn: "2026-01-01", AnnualCents: dollars(95000)}, {EffectiveOn: "2027-01-15", AnnualCents: dollars(104000)}}}
	given := dollars(1234)
	w.Sources[0].Paycheques = append(w.Sources[0].Paycheques, Paycheque{PayOn: "2027-01-22", Origin: OriginSchedule, ExpectedCents: &given})
	p := w.position("2026-12-22")
	wantOK(t, p, 5000-800-410, 5000-800-410-1500, p.Pays[1].AmountCents)
	var got []int64
	for _, pay := range p.Pays {
		got = append(got, pay.AmountCents)
	}
	// December's is above the usual 2631 because CPP and EI are paid up.
	if len(got) != 4 || got[0] != dollars(2500) || got[1] != 294169 || got[2] < 260000 || got[2] > 270000 || got[3] != given {
		t.Fatalf("pays=%v", got)
	}
}

func TestCase11MonthEdge(t *testing.T) {
	w, h := base(), household
	w.Transactions = nil
	w.opened("2026-12-31", 5000, 500, 300)
	w.CompleteThrough = "2026-12-31"
	w.spend("2026-12-31", 100, food, &h)
	w.Transactions[0].At = at("2026-12-31", 21) // 02:00 UTC on January 1
	if p := w.position("2026-12-31"); p.BudgetLines[1].SpentCents != dollars(100) {
		t.Fatalf("food line=%+v", p.BudgetLines[1])
	}
	if p := w.position("2027-01-01"); p.BudgetLines[1].SpentCents != 0 {
		t.Fatalf("January food line=%+v", p.BudgetLines[1])
	}
}

func TestAccountOpenedNearAPayday(t *testing.T) {
	w := base()
	w.opened("2026-12-24", 7500, 500, 300) // the pay may have come early
	w.CompleteThrough = "2026-12-24"
	p := w.position("2026-12-24")
	wantOK(t, p, 7500+2500-800-410, 7500+2500-800-410-1500)
	wantWarning(t, p, CodePayMayHaveLanded)
	// Marked received earlier, it is in the opening balance.
	w.Sources[0].Paycheques = append(w.Sources[0].Paycheques, Paycheque{PayOn: "2026-12-25", Origin: OriginManual,
		ReceivedAt: ptr(Noon("2026-12-23")), ReceivedCents: ptr(dollars(2500))})
	p = w.position("2026-12-24")
	wantOK(t, p, 7500-800-410, 4790)
	wantNoWarning(t, p, CodePayMayHaveLanded)
}

func TestMatchingNeverMarksPaid(t *testing.T) {
	w := base()
	w.Costs = []PlannedCost{{ID: 1, Name: "insurance", AmountCents: dollars(90), FirstDueOn: "2026-12-19"}}
	wantNeeds(t, w.position("2026-12-22"), CodeConfirmPayment, "insurance") // the 90 of shopping on the 18th
	w.Costs[0].Occurrences = []Occurrence{{DueOn: "2026-12-19", Status: Skipped}}
	wantOK(t, w.position("2026-12-22"), 6290, 4790)
}

func TestAmountsThatVary(t *testing.T) {
	bill := func(first int64) (*world, *Occurrence) {
		w := base()
		w.Costs = []PlannedCost{{ID: 1, Name: "power", AmountCents: dollars(100), Varies: true, FirstDueOn: "2026-12-21", Every: &Every{1, Months}}}
		id := w.spend("2026-12-21", first, shopping, nil)
		w.on(chequingID)
		return w, w.paid(0, "2026-12-21", id)
	}
	t.Run("one payment closes it", func(t *testing.T) {
		w, _ := bill(70)
		p := w.position("2026-12-22")
		wantOK(t, p, 6220, 4720)
		if p.Costs[0].Status != Paid {
			t.Fatalf("costs=%+v", p.Costs)
		}
	})
	t.Run("unless more is coming", func(t *testing.T) {
		w, o := bill(70)
		o.Status = Open
		p := w.position("2026-12-22")
		wantOK(t, p, 6220, 4690)
		wantNoWarning(t, p, CodePartlyPaid)
		if c := p.Costs[0]; c.Status != Expected || !c.MoreComing || c.CountedCents != dollars(30) {
			t.Fatalf("costs=%+v", p.Costs)
		}
	})
}

func TestSharedLineKeepsTheRest(t *testing.T) {
	w := base()
	w.Transactions = w.Transactions[1:] // rent not paid yet: 2000 of room
	w.Budgets[0].Lines[0].AllocationCents = dollars(2300)
	w.Costs = []PlannedCost{{ID: 1, Name: "Rent", AmountCents: dollars(2000), FirstDueOn: "2026-12-28",
		CategoryID: ptr(rent), HouseholdID: ptr(household)}}
	p := w.position("2026-12-22")
	wantOK(t, p, 6290-2300, 4790-2300)

	t.Run("a cost the line cannot cover is an obligation for the rest", func(t *testing.T) {
		w.Costs[0].AmountCents = dollars(2400)
		p := w.position("2026-12-22")
		wantOK(t, p, 6290-2300, 4790-2300-100)
	})
}

func TestRecurringCostsDeriveFromTheRule(t *testing.T) {
	cost := PlannedCost{FirstDueOn: "2027-01-31", Every: &Every{1, Months}}
	got := dueDates(cost, "2027-04-30")
	if !slices.Equal(got, []Date{"2027-01-31", "2027-02-28", "2027-03-31", "2027-04-30"}) {
		t.Fatalf("dates=%v", got)
	}
	cost.EndsOn = "2027-02-28"
	if got := dueDates(cost, "2027-04-30"); len(got) != 2 {
		t.Fatalf("dates=%v", got)
	}
	cost.Occurrences = []Occurrence{
		{DueOn: "2027-01-31", Status: Expected, MovedTo: "2027-02-05"},
		{DueOn: "2027-03-31", Status: Expected, Payments: []int64{1}},       // history survives the end
		{DueOn: "2027-04-30", Status: Expected, AmountCents: ptr(int64(1))}, // an unpaid row does not
	}
	all := occurrences(cost, "2027-04-30")
	if len(all) != 3 || all[0].MovedTo != "2027-02-05" || all[2].DueOn != "2027-03-31" {
		t.Fatalf("occurrences=%+v", all)
	}
}

func TestPatterns(t *testing.T) {
	for _, tc := range []struct {
		source IncomeSource
		want   []Date
	}{
		{IncomeSource{Frequency: Monthly, AnchorOn: "2027-01-31"}, []Date{"2027-01-31", "2027-02-28", "2027-03-31"}},
		{IncomeSource{Frequency: Semimonthly, AnchorOn: "2027-01-15", SecondDay: 31},
			[]Date{"2027-01-15", "2027-01-31", "2027-02-15", "2027-02-28", "2027-03-15", "2027-03-31"}},
		{IncomeSource{Frequency: Weekly, AnchorOn: "2027-06-04"},
			[]Date{"2027-01-01", "2027-01-08", "2027-01-15", "2027-01-22", "2027-01-29"}},
	} {
		to := Date("2027-03-31")
		if tc.source.Frequency == Weekly {
			to = "2027-01-31"
		}
		if got := patternDates(tc.source, "2027-01-01", to); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v", tc.source.Frequency, got)
		}
	}
}

func dayOf(t *testing.T, p Position, day Date) int64 {
	t.Helper()
	i := slices.IndexFunc(p.Projection.Days, func(d DayBalance) bool { return d.Date == day })
	if i < 0 {
		t.Fatalf("%s is not projected", day)
	}
	return p.Projection.Days[i].BalanceCents
}

func TestProjection(t *testing.T) {
	p := janRent(base()).position("2026-12-22")
	if len(p.Projection.Days) != 42 || p.Projection.Days[0].Date != "2026-12-22" {
		t.Fatalf("days=%+v", p.Projection.Days)
	}
	// Budgets go on the cards, which leave chequing only on their payment day.
	for day, want := range map[Date]int64{
		"2026-12-22": 5000, "2026-12-25": 7500, "2026-12-30": 7500,
		"2026-12-31": 7500 - 2000 - 800 - 410,
		"2027-01-08": 4290 + 2500, "2027-01-30": 4290 + 5000,
		"2027-01-31": 4290 + 5000 - 3100, // all of January's lines
	} {
		if got := dayOf(t, p, day); got != dollars(want) {
			t.Errorf("%s: %d, want %d", day, got/100, want)
		}
	}
	if p.Limit.From != "2026-12-31" {
		t.Fatalf("limit=%+v", p.Limit)
	}
	var paid int64
	for _, payment := range p.Projection.Payments {
		if payment.Date == "2026-12-31" {
			paid += payment.AmountCents
		}
	}
	if paid != dollars(1210) {
		t.Fatalf("payments=%+v", p.Projection.Payments)
	}
}

func TestCardPaymentDays(t *testing.T) {
	w := base()
	w.account(cardAID).PaymentDay, w.account(cardBID).PaymentDay = 25, 10
	p := w.position("2026-12-22")
	wantOK(t, p, 6290, 4790)
	// Card A is next on the 25th, taking 4 of the 10 days' budget with it; what
	// is bought after goes on card B.
	if p.Limit.From != "2026-12-25" || p.Projection.Payments[0].AmountCents != dollars(500+4*41) {
		t.Fatalf("limit=%+v payments=%+v", p.Limit, p.Projection.Payments)
	}
	if next := p.Projection.Payments[1]; next.Account != "card B" || next.Date != "2027-01-10" || next.AmountCents != dollars(300+6*41+1000) {
		t.Fatalf("second payment=%+v", next) // 10 of 31 days of 3100
	}

	t.Run("February has no 31st", func(t *testing.T) {
		if day := nextPayment(Account{PaymentDay: LastDay}, "2027-02-03"); day != "2027-02-28" {
			t.Fatalf("day=%s", day)
		}
	})
}

func TestLowPointAfterTheNextCardPayment(t *testing.T) {
	w := base()
	w.Costs = []PlannedCost{{ID: 1, Name: "Course", AmountCents: dollars(5000), FirstDueOn: "2027-01-07", SaveUp: ptr(false)}}
	// Out of the month's sum, but chequing holds 6290 until the pay of the 8th.
	p := w.position("2026-12-22")
	wantOK(t, p, 6290, 6290-5000-1500)
	if p.Limit.By != LowestPoint || p.Limit.Date != "2027-01-07" || p.Limit.MonthCents != dollars(4790) {
		t.Fatalf("limit=%+v", p.Limit)
	}
}

func TestLowDayBeforeTheNextCardPayment(t *testing.T) {
	w := base()
	w.Costs = []PlannedCost{{ID: 1, Name: "Course", AmountCents: dollars(4800), FirstDueOn: "2026-12-23"}}
	p := w.position("2026-12-22")
	wantOK(t, p, 6290, 6290-4800-1500)
	if !has(p.Warnings, CodeLowBeforePayment, "$200.00 on 2026-12-23") {
		t.Fatalf("warnings=%+v", p.Warnings)
	}
	if p.Limit.By != ThisMonth {
		t.Fatalf("limit=%+v", p.Limit)
	}
}

func TestMissedCardPayment(t *testing.T) {
	w := base()
	w.Sources = nil
	w.CompleteThrough = "2027-01-02"
	w.newMonth()
	p := w.position("2027-01-02")
	wantWarning(t, p, CodeCardPaymentMissed)
	wantOK(t, p, 5000-800-3100, 5000-800-3100-1500)
	if p.Limit.From != "2027-01-02" || dayOf(t, p, "2027-01-02") != dollars(4200) {
		t.Fatalf("limit=%+v days=%+v", p.Limit, p.Projection.Days[0])
	}
	w.transfer("2026-12-31", chequingID, cardAID, 500)
	w.transfer("2026-12-31", chequingID, cardBID, 300)
	p = w.position("2027-01-02")
	wantNoWarning(t, p, CodeCardPaymentMissed)
	wantOK(t, p, 5000-800-3100, 5000-800-3100-1500)
	if p.Limit.From != "2027-01-31" || p.Totals.CardsCents != 0 {
		t.Fatalf("limit=%+v totals=%+v", p.Limit, p.Totals)
	}
}

func TestWithoutCardsSpendingLeavesAtOnce(t *testing.T) {
	w := base()
	w.Accounts = slices.DeleteFunc(w.Accounts, func(a AccountState) bool { return a.Kind == Card })
	p := w.position("2026-12-22")
	// The day before the pay, after three days of the 410 left over ten.
	wantOK(t, p, 7090, 5000-3*41-1500)
	if p.Limit.LowestOn != "2026-12-24" || p.Limit.From != "2026-12-22" {
		t.Fatalf("limit=%+v", p.Limit)
	}
}

// A pay that lands next month never counts in this month's sum.
func TestNextMonthsPayNeverCounts(t *testing.T) {
	w := base()
	w.opened("2026-12-26", 5000, 500, 300)
	w.CompleteThrough = "2026-12-26"
	w.Sources = []IncomeSource{{ID: 1, Name: "job", Frequency: Biweekly, AnchorOn: "2027-01-03", FixedNetCents: ptr(dollars(2500))}}
	p := w.position("2026-12-26")
	wantOK(t, p, 4200-410, 4200-410-1500)
	if p.Totals.PayAfterMonthEndCents != dollars(2500) || p.Totals.PayThisMonthCents != 0 || p.Pays[0].CountedCents != 0 {
		t.Fatalf("pays=%+v totals=%+v", p.Pays, p.Totals)
	}
	// The projection still shows it coming.
	if rise := dayOf(t, p, "2027-01-03") - dayOf(t, p, "2027-01-02"); rise != dollars(2500) {
		t.Fatalf("rise=%d", rise)
	}
}

func TestMoneyInChequingThatLooksLikeThePay(t *testing.T) {
	logged := func(amount int64) Position {
		w := base()
		w.spend("2026-12-22", -amount, shopping, nil)
		w.on(chequingID)
		return w.position("2026-12-22")
	}
	wantWarning(t, logged(1500), CodePayMayHaveLanded) // 60% of 2500
	wantNoWarning(t, logged(1499), CodePayMayHaveLanded)

	t.Run("found by a bank check", func(t *testing.T) {
		w := base()
		w.read(chequingID, Check, at("2026-12-22", 9), 7500)
		wantWarning(t, w.position("2026-12-22"), CodePayMayHaveLanded)
	})
	t.Run("logged and also marked received", func(t *testing.T) {
		w := base()
		w.CompleteThrough = "2026-12-25"
		w.received("2026-12-25", 2500)
		w.spend("2026-12-25", -2500, shopping, nil)
		w.on(chequingID)
		wantWarning(t, w.position("2026-12-25"), CodePayMayHaveLanded)
	})
}

func TestSharedCategoryDoesNotBlock(t *testing.T) {
	cost := func(amount int64) *world {
		w := base()
		w.Costs = []PlannedCost{{ID: 1, Name: "club", AmountCents: dollars(amount), FirstDueOn: "2026-12-21",
			CategoryID: ptr(food), HouseholdID: ptr(household)}}
		return w
	}
	// Food holds one transaction of 350 this month.
	for _, amount := range []int64{100, 250} {
		if p := cost(amount).position("2026-12-22"); p.Status != StatusOK {
			t.Fatalf("%d: reasons=%+v", amount, p.Reasons)
		}
	}
	for _, amount := range []int64{300, 420} {
		wantNeeds(t, cost(amount).position("2026-12-22"), CodeConfirmPayment, "club")
	}
}

func TestProjectionUsesNextMonthsBudget(t *testing.T) {
	w := base()
	w.Sources = nil
	last := func() int64 {
		p := w.position("2026-12-22")
		return p.Projection.Days[41].BalanceCents
	}
	repeated := last()
	h := household
	// Next month's household budget is 100 smaller than this month's 2900; the
	// personal one is not made yet, so it repeats.
	w.NextBudgets = []Budget{{HouseholdID: &h, Name: "H", Lines: []BudgetLine{budgetLine(9, "All", 2800, food)}}}
	// January 1 to February 1 is inside the 42 days: all of January is spent.
	// Paid from the cards on January 31.
	if got := last() - repeated; got != dollars(100) {
		t.Fatalf("difference=%d", got)
	}
}
