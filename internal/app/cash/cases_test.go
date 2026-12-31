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
	w.Settings = Settings{CushionCents: dollars(1500), HorizonDays: 14, MaxAgeDays: 3, CheckDays: 14, SaveFromMonths: 3}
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
	w.Sources = []IncomeSource{{ID: 1, Name: "job", Frequency: Biweekly, AnchorOn: "2026-12-11", AmountCents: dollars(2500),
		Paycheques: []Paycheque{{PayOn: "2026-12-11", Origin: OriginManual, ReceivedOn: "2026-12-11", ReceivedCents: ptr(dollars(2500))}}}}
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
	w.Transfers = append(w.Transfers, Transfer{ID: w.nextID, FromAccountID: from, ToAccountID: to, AmountCents: dollars(amount), On: date, RecordedAt: at(date, 13)})
}

func (w *world) received(payOn Date, amount int64) {
	w.Sources[0].Paycheques = append(w.Sources[0].Paycheques, Paycheque{PayOn: payOn, Origin: OriginManual, ReceivedOn: payOn, ReceivedCents: ptr(dollars(amount))})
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

func wantOK(t *testing.T, p Position, unbudgeted, free int64) {
	t.Helper()
	if p.Status != StatusOK {
		t.Fatalf("status=%s reasons=%+v", p.Status, p.Reasons)
	}
	if *p.UnbudgetedCents != dollars(unbudgeted) || *p.FreeCents != dollars(free) {
		t.Fatalf("unbudgeted=%d free=%d, want %d %d\ntotals=%+v limit=%+v", *p.UnbudgetedCents/100, *p.FreeCents/100, unbudgeted, free, p.Totals, p.Limit)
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
	w.Sources = []IncomeSource{{ID: 1, Name: "job", Frequency: Biweekly, AnchorOn: "2026-12-02", AmountCents: dollars(2500)}}
	return w
}

const allUnspent = 2000 + 600 + 300 + 100 + 100

func TestCase07SetAside(t *testing.T) {
	const unbudgeted = 5000 + 7500 - 800 - allUnspent
	third := []SetAsideRule{{ID: 1, PayOfMonth: ptr(3), StartsOn: "2026-12-01"}}

	t.Run("a: no rule", func(t *testing.T) {
		p := threePays().position("2026-12-01")
		wantOK(t, p, unbudgeted, unbudgeted-1500)
		if len(p.Pays) != 3 || p.Totals.SetAsideCents != 0 {
			t.Fatalf("pays=%+v setAside=%d", p.Pays, p.Totals.SetAsideCents)
		}
	})
	t.Run("b: third pay goes to savings", func(t *testing.T) {
		w := threePays()
		w.Sources[0].Rules = third
		wantOK(t, w.position("2026-12-01"), unbudgeted-2500, unbudgeted-2500-1500)
	})
	t.Run("c: one-off 700", func(t *testing.T) {
		w := threePays()
		w.Sources[0].Paycheques = []Paycheque{{PayOn: "2026-12-16", Origin: OriginManual, SetAsideCents: ptr(dollars(700))}}
		wantOK(t, w.position("2026-12-01"), unbudgeted-700, unbudgeted-700-1500)
	})
	t.Run("d: not this time", func(t *testing.T) {
		w := threePays()
		w.Sources[0].Rules = third
		w.Sources[0].Paycheques = []Paycheque{{PayOn: "2026-12-30", Origin: OriginManual, SetAsideCents: ptr(int64(0))}}
		wantOK(t, w.position("2026-12-01"), unbudgeted, unbudgeted-1500)
	})
	t.Run("every pay plus the third is capped at the pay", func(t *testing.T) {
		w := threePays()
		w.Sources[0].Rules = append([]SetAsideRule{{ID: 2, AmountCents: ptr(dollars(100)), StartsOn: "2026-12-01"}}, third...)
		wantOK(t, w.position("2026-12-01"), unbudgeted-2700, unbudgeted-2700-1500)
	})
	// moved is the third pay received on the 30th with a transfer after it.
	moved := func(amount int64) Position {
		w := threePays()
		w.Sources[0].Rules = third
		for _, day := range []Date{"2026-12-02", "2026-12-16", "2026-12-30"} {
			w.received(day, 2500)
		}
		if amount > 0 {
			w.transfer("2026-12-30", chequingID, savingsID, amount)
			last := &w.Sources[0].Paycheques[2]
			last.TransferID, last.MovedOn, last.MovedCents = &w.nextID, "2026-12-30", dollars(amount)
		}
		for _, account := range []int64{chequingID, cardAID, cardBID} {
			w.read(account, Check, at("2026-12-31", 9), 0)
		}
		w.CompleteThrough = "2026-12-31"
		return w.position("2026-12-31")
	}
	t.Run("moving the money changes nothing, all of it or a part", func(t *testing.T) {
		for amount, left := range map[int64]int64{0: 2500, 1000: 1500, 2500: 0} {
			p := moved(amount)
			wantOK(t, p, unbudgeted-2500, unbudgeted-2500-1500)
			if p.Totals.SetAsideCents != dollars(left) || p.Totals.ChequingCents != dollars(5000+7500-amount) {
				t.Fatalf("moved %d: totals=%+v", amount, p.Totals)
			}
		}
	})
	t.Run("unmoved money stays reserved however long", func(t *testing.T) {
		w := threePays()
		w.Sources[0].Rules = third
		w.opened("2027-05-20", 9000, 500, 300)
		w.CompleteThrough = "2027-05-20"
		p := w.position("2027-05-20")
		var reserved int64
		for _, s := range p.SetAsides {
			reserved += s.CountedCents
		}
		// December 30 was the only third pay so far.
		if reserved != dollars(2500) {
			t.Fatalf("reserved=%d %+v", reserved, p.SetAsides)
		}
	})
	t.Run("a pay after month end and its set-aside are information only", func(t *testing.T) {
		w := base()
		w.Sources[0].Rules = []SetAsideRule{{ID: 1, AmountCents: ptr(dollars(200)), StartsOn: "2026-12-26"}}
		w.opened("2026-12-28", 5000, 500, 300)
		w.CompleteThrough = "2026-12-28"
		w.Sources[0].Paycheques = append(w.Sources[0].Paycheques, Paycheque{PayOn: "2026-12-25", Origin: OriginManual,
			ReceivedOn: "2026-12-25", ReceivedCents: ptr(dollars(2500))})
		// Horizon reaches January 11: the January 8 pay and its 200.
		p := w.position("2026-12-28")
		wantOK(t, p, 5000-800-410, 5000-800-410-1500)
		if p.Totals.PayAfterMonthEndCents != dollars(2500) || p.Totals.SetAsideAfterMonthEndCents != dollars(200) {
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
	marked := func() *world {
		w := rentWorld()
		w.Costs[0].Occurrences = []Occurrence{{DueOn: "2026-12-31", Status: Paid, PaidOn: "2026-12-31"}}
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
	t.Run("Dec 31 marked paid", func(t *testing.T) {
		p := marked().position("2026-12-31")
		wantOK(t, p, before-2000-december, lowest)
		if p.Totals.ChequingCents != dollars(3000) {
			t.Fatalf("totals=%+v", p.Totals)
		}
	})
	// From January 1 December's unspent money is free, and the rent of January
	// 31 is within the horizon.
	const free = before - 2000 - january - 2000 - 1500
	t.Run("Jan 1 marked paid, not logged: line released", func(t *testing.T) {
		p := marked().newMonth().position("2027-01-01")
		wantOK(t, p, before-2000-january, free)
		if l := p.BudgetLines[0]; l.PaidUnloggedCents != dollars(2000) || l.UnspentCents != 0 {
			t.Fatalf("rent line=%+v", l)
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
	t.Run("marked paid and logged: once", func(t *testing.T) {
		w, h := marked().newMonth(), household
		w.spend("2027-01-01", 2000, rent, &h)
		w.on(chequingID)
		wantOK(t, w.position("2027-01-02"), before-2000-january, free)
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
		w.Costs = []PlannedCost{{ID: 1, Name: "festival", AmountCents: dollars(400), FirstDueOn: "2027-01-20"}}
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
		w.Settings.HorizonDays = 30
		wantOK(t, w.position("2026-12-22"), 6290, 4390)
	})
	paidByCard := func() *world {
		w := cost()
		w.Costs[0].PaidFromAccountID = ptr(cardAID)
		w.Costs[0].Occurrences = []Occurrence{{DueOn: "2027-01-20", Status: Paid, PaidOn: "2026-12-21"}}
		return w
	}
	t.Run("marked paid by card, not logged", func(t *testing.T) {
		wantOK(t, paidByCard().position("2026-12-22"), 5890, 4390)
	})
	t.Run("and logged on the card, linked", func(t *testing.T) {
		w := paidByCard()
		id := w.spend("2026-12-21", 400, shopping, nil)
		w.on(cardAID)
		w.Costs[0].Occurrences[0].TransactionID = &id
		wantOK(t, w.position("2026-12-22"), 5890, 4390)
	})
	t.Run("logged but not linked: errs low and says so", func(t *testing.T) {
		w := paidByCard()
		w.spend("2026-12-21", 400, shopping, nil)
		w.on(cardAID)
		p := w.position("2026-12-22")
		wantOK(t, p, 5490, 3990)
		wantWarning(t, p, CodePossibleDuplicate)
	})
	t.Run("paid from savings", func(t *testing.T) {
		w := cost()
		w.Settings.HorizonDays = 30
		w.Costs[0].Occurrences = []Occurrence{{DueOn: "2027-01-20", Status: Paid, PaidOn: "2026-12-21", PaidFromAccountID: ptr(savingsID)}}
		wantOK(t, w.position("2026-12-22"), 6290, 4790)
	})
}

func TestCase10PaySchedule(t *testing.T) {
	// Six loaded dates, one a day early for a holiday; the pattern fills in after.
	source := IncomeSource{Frequency: Biweekly, AnchorOn: "2026-12-11", AmountCents: dollars(2500)}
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
			ReceivedOn: "2026-12-24", ReceivedAt: ptr(at("2026-12-24", 9)), ReceivedCents: ptr(dollars(2450))})
		// Not added again on its own day or after it.
		wantOK(t, w.position("2026-12-24"), 5000+2450-800-410, 4740)
		wantOK(t, w.position("2026-12-26"), 5000+2450-800-410, 4740)
	})
	t.Run("the day of the opening, time unknown: in it, and said", func(t *testing.T) {
		w := base()
		w.Sources[0].Paycheques = append(w.Sources[0].Paycheques, Paycheque{PayOn: "2026-12-25", Origin: OriginManual,
			ReceivedOn: "2026-12-20", ReceivedCents: ptr(dollars(2450))})
		p := w.position("2026-12-22")
		wantOK(t, p, 5000-800-410, 5000-800-410-1500)
		wantWarning(t, p, CodeSameDay)
		w.Sources[0].Paycheques[1].ReceivedAt = ptr(at("2026-12-20", 15))
		p = w.position("2026-12-22")
		wantOK(t, p, 5000+2450-800-410, 4740)
		wantNoWarning(t, p, CodeSameDay)
	})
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
		ReceivedOn: "2026-12-23", ReceivedCents: ptr(dollars(2500))})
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

func TestAutoLinkLeavesLaterPurchasesAlone(t *testing.T) {
	w := base()
	w.Costs = []PlannedCost{{ID: 1, Name: "club", AmountCents: dollars(50), FirstDueOn: "2026-12-12",
		CategoryID:  ptr(shopping),
		Occurrences: []Occurrence{{DueOn: "2026-12-12", Status: Paid, PaidOn: "2026-12-12"}}}}
	// Nine days after the payment: another purchase.
	w.spend("2026-12-21", 50, shopping, nil)
	w.on(cardAID)
	p := w.position("2026-12-22")
	wantOK(t, p, 6240, 4740)
	wantWarning(t, p, CodePossibleDuplicate)
}

func TestPaidByAClosedAccount(t *testing.T) {
	w := base()
	w.Costs = []PlannedCost{{ID: 1, Name: "old", AmountCents: dollars(50), FirstDueOn: "2026-12-12",
		Occurrences: []Occurrence{{DueOn: "2026-12-12", Status: Paid, PaidOn: "2026-12-12", PaidFromAccountID: ptr(int64(99))}}}}
	wantOK(t, w.position("2026-12-22"), 6290, 4790)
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
		{DueOn: "2027-03-31", Status: Paid, PaidOn: "2027-03-31"},           // history survives the end
		{DueOn: "2027-04-30", Status: Expected, AmountCents: ptr(int64(1))}, // an unpaid row does not
	}
	all := occurrences(cost, "2027-04-30")
	if len(all) != 3 || all[0].MovedTo != "2027-02-05" || all[2].DueOn != "2027-03-31" {
		t.Fatalf("occurrences=%+v", all)
	}
}

func TestPayOfMonthCountsDatesBeforeTheAnchor(t *testing.T) {
	w := threePays()
	w.Sources[0].AnchorOn = "2026-12-30"
	w.Sources[0].Rules = []SetAsideRule{{ID: 1, PayOfMonth: ptr(3), StartsOn: "2026-12-01"}}
	p := w.position("2026-12-01")
	if p.Totals.SetAsideCents != dollars(2500) {
		t.Fatalf("setAsides=%+v", p.SetAsides)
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
	w.Costs = []PlannedCost{{ID: 1, Name: "Course", AmountCents: dollars(5000), FirstDueOn: "2027-01-07"}}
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
	w.Sources = []IncomeSource{{ID: 1, Name: "job", Frequency: Biweekly, AnchorOn: "2027-01-03", AmountCents: dollars(2500)}}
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

func TestUnmarkedWholePaySetAsideWarns(t *testing.T) {
	w := base()
	w.Sources[0].Rules = []SetAsideRule{{ID: 1, StartsOn: "2026-12-01"}}
	w.Sources[0].Paycheques = nil // due the 11th, before the balances
	wantWarning(t, w.position("2026-12-22"), CodeSetAsideUnsure)

	// A fixed share does not depend on what the pay came to.
	w.Sources[0].Rules[0].AmountCents = ptr(dollars(100))
	if p := w.position("2026-12-22"); has(p.Warnings, CodeSetAsideUnsure, "") {
		t.Fatalf("warnings=%+v", p.Warnings)
	}
}
