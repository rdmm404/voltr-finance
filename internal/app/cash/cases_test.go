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
	nextID int64
}

// base is the case book's setup, seen around December 20.
func base() *world {
	w := &world{}
	h := household
	w.UserID = me
	w.Settings = Settings{CushionCents: dollars(1500), HorizonDays: 14, MaxAgeDays: 3}
	w.CompleteThrough = "2026-12-20"
	for _, a := range []Account{
		{ID: chequingID, Name: "chequing", Kind: Chequing}, {ID: cardAID, Name: "card A", Kind: Card},
		{ID: cardBID, Name: "card B", Kind: Card}, {ID: savingsID, Name: "savings", Kind: Savings},
	} {
		w.Accounts = append(w.Accounts, AccountState{Account: a})
	}
	w.balances("2026-12-20", 5000, 500, 300)
	w.balance(savingsID, "2026-12-20", 9000)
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

func (w *world) balanceAt(account int64, instant time.Time, amount int64) {
	for i := range w.Accounts {
		if w.Accounts[i].ID == account {
			w.Accounts[i].Balance = &Balance{AccountID: account, AmountCents: dollars(amount), AsOf: instant, Source: "manual"}
		}
	}
}

func (w *world) balance(account int64, date Date, amount int64) {
	w.balanceAt(account, at(date, 12), amount)
}

// balances records chequing and both cards together at noon.
func (w *world) balances(date Date, chequing, cardA, cardB int64) {
	w.balance(chequingID, date, chequing)
	w.balance(cardAID, date, cardA)
	w.balance(cardBID, date, cardB)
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

func wantOK(t *testing.T, p Position, wiggle, free int64) {
	t.Helper()
	if p.Status != StatusOK {
		t.Fatalf("status=%s reasons=%+v", p.Status, p.Reasons)
	}
	if *p.WiggleCents != dollars(wiggle) || *p.FreeCents != dollars(free) {
		t.Fatalf("wiggle=%d free=%d, want %d %d\ntotals=%+v", *p.WiggleCents/100, *p.FreeCents/100, wiggle, free, p.Totals)
	}
}

func wantNeeds(t *testing.T, p Position, code Code, mentions string) {
	t.Helper()
	if p.Status != StatusNeedsUpdate || p.WiggleCents != nil || p.FreeCents != nil || p.Projection != nil {
		t.Fatalf("status=%s wiggle=%v free=%v, want needs_update with no results", p.Status, p.WiggleCents, p.FreeCents)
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
	w.Costs = []PlannedCost{{ID: 1, Name: "January rent", AmountCents: dollars(2000), FirstDueOn: "2026-12-31", Confidence: Confirmed}}
	return w
}

func TestCase02Obligation(t *testing.T) {
	wantOK(t, janRent(base()).position("2026-12-22"), 6290, 2790)
}

func TestCase03LoggedSinceBalances(t *testing.T) {
	w, h := base(), household
	w.spend("2026-12-21", 60, food, &h)
	w.spend("2026-12-21", 45, shopping, nil)
	wantOK(t, w.position("2026-12-22"), 6245, 4745)
}

func TestSameDayTransaction(t *testing.T) {
	w := base()
	w.spend("2026-12-20", 25, shopping, nil) // entered before the balance: in it
	wantOK(t, w.position("2026-12-22"), 6290, 4790)
	w.Transactions[len(w.Transactions)-1].RecordedAt = at("2026-12-20", 18)
	p := w.position("2026-12-22")
	wantOK(t, p, 6265, 4765)
	wantWarning(t, p, CodeSameDay)
}

func TestCase04Stale(t *testing.T) {
	wantNeeds(t, base().position("2026-12-24"), CodeStaleBalance, "chequing")

	w := base()
	w.balances("2026-12-24", 5000, 500, 300)
	w.CompleteThrough = "2026-12-24"
	p := w.position("2026-12-26")
	wantNeeds(t, p, CodePaydaySinceBalance, "2026-12-25")
	for _, reason := range p.Reasons {
		if reason.Code != CodePaydaySinceBalance {
			t.Fatalf("only the payday should block: %+v", p.Reasons)
		}
	}
	// On the payday itself it is still coming, and may already have landed.
	p = w.position("2026-12-25")
	wantOK(t, p, 5000+2500-800-410, 4790)
	wantWarning(t, p, CodePayMayHaveLanded)
}

func TestCase05Missing(t *testing.T) {
	w := base()
	w.Accounts[2].Balance = nil
	wantNeeds(t, w.position("2026-12-22"), CodeMissingBalance, "card B")

	w = base()
	w.balance(cardBID, "2026-12-20", 0)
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
	w.balances("2026-12-01", 5000, 500, 300)
	w.CompleteThrough = "2026-12-01"
	w.Transactions = nil
	w.Sources = []IncomeSource{{ID: 1, Name: "job", Frequency: Biweekly, AnchorOn: "2026-12-02", AmountCents: dollars(2500)}}
	return w
}

const allUnspent = 2000 + 600 + 300 + 100 + 100

func TestCase07SetAside(t *testing.T) {
	const wiggle = 5000 + 7500 - 800 - allUnspent
	third := []SetAsideRule{{ID: 1, PayOfMonth: ptr(3), StartsOn: "2026-12-01"}}

	t.Run("a: no rule", func(t *testing.T) {
		p := threePays().position("2026-12-01")
		wantOK(t, p, wiggle, wiggle-1500)
		if len(p.Pays) != 3 || p.Totals.SetAsideCents != 0 {
			t.Fatalf("pays=%+v setAside=%d", p.Pays, p.Totals.SetAsideCents)
		}
	})
	t.Run("b: third pay goes to savings", func(t *testing.T) {
		w := threePays()
		w.Sources[0].Rules = third
		wantOK(t, w.position("2026-12-01"), wiggle-2500, wiggle-2500-1500)
	})
	t.Run("c: one-off 700", func(t *testing.T) {
		w := threePays()
		w.Sources[0].Paycheques = []Paycheque{{PayOn: "2026-12-16", Origin: OriginManual, SetAsideCents: ptr(dollars(700))}}
		wantOK(t, w.position("2026-12-01"), wiggle-700, wiggle-700-1500)
	})
	t.Run("d: not this time", func(t *testing.T) {
		w := threePays()
		w.Sources[0].Rules = third
		w.Sources[0].Paycheques = []Paycheque{{PayOn: "2026-12-30", Origin: OriginManual, SetAsideCents: ptr(int64(0))}}
		wantOK(t, w.position("2026-12-01"), wiggle, wiggle-1500)
	})
	t.Run("every pay plus the third is capped at the pay", func(t *testing.T) {
		w := threePays()
		w.Sources[0].Rules = append([]SetAsideRule{{ID: 2, AmountCents: ptr(dollars(100)), StartsOn: "2026-12-01"}}, third...)
		wantOK(t, w.position("2026-12-01"), wiggle-2700, wiggle-2700-1500)
	})
	moved := func(balanceDay Date, chequing int64) *world {
		w := threePays()
		w.Sources[0].Rules = third
		w.Sources[0].Paycheques = []Paycheque{{PayOn: "2026-12-30", Origin: OriginManual,
			ReceivedOn: "2026-12-30", ReceivedCents: ptr(dollars(2500)), MovedOn: "2026-12-30"}}
		w.balances(balanceDay, chequing, 500, 300)
		w.CompleteThrough = "2026-12-31"
		return w
	}
	t.Run("moved money is not subtracted again", func(t *testing.T) {
		wantOK(t, moved("2026-12-31", 5000).position("2026-12-31"), 5000-800-allUnspent, 5000-800-allUnspent-1500)
	})
	t.Run("moved the day of the balance, time unknown: lower reading", func(t *testing.T) {
		p := moved("2026-12-30", 7500).position("2026-12-31")
		// Pay is taken to be in the balance, the transfer not yet out of it.
		wantOK(t, p, 7500-800-allUnspent-2500, 7500-800-allUnspent-2500-1500)
		wantWarning(t, p, CodeSameDay)
	})
	t.Run("an exact time settles it", func(t *testing.T) {
		w := moved("2026-12-30", 5000)
		w.Sources[0].Paycheques[0].ReceivedAt = ptr(at("2026-12-30", 8))
		w.Sources[0].Paycheques[0].MovedAt = ptr(at("2026-12-30", 9))
		p := w.position("2026-12-31")
		wantOK(t, p, 5000-800-allUnspent, 5000-800-allUnspent-1500)
		if len(p.Warnings) != 0 {
			t.Fatalf("warnings=%+v", p.Warnings)
		}
	})
	t.Run("unmoved money stays reserved however long", func(t *testing.T) {
		w := threePays()
		w.Sources[0].Rules = third
		w.balances("2027-05-20", 9000, 500, 300)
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
		w.balances("2026-12-28", 5000, 500, 300)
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

// rentWorld is December 30: December's rent is spent, January's is planned in
// January's budget.
func rentWorld() *world {
	w := base()
	w.Sources = nil
	w.balances("2026-12-30", 5000, 500, 300)
	w.CompleteThrough = "2026-12-30"
	w.Costs = []PlannedCost{{ID: 1, Name: "Rent", AmountCents: dollars(2000), FirstDueOn: "2026-12-31", EveryMonths: ptr(1),
		CategoryID: ptr(rent), HouseholdID: ptr(household), BudgetMonthOffset: 1, Confidence: Confirmed}}
	// A horizon inside January would reach the next month's rent.
	w.Settings.HorizonDays = 14
	return w
}

// newMonth drops December's spending: January has the same lines, nothing spent.
func (w *world) newMonth() *world {
	w.Transactions = nil
	return w
}

func paidRent() *world {
	w := rentWorld()
	w.Costs[0].Occurrences = []Occurrence{{DueOn: "2026-12-31", Status: Paid, PaidOn: "2026-12-31", PaidAt: ptr(at("2026-12-31", 8))}}
	w.balance(chequingID, "2026-12-31", 3000) // cards were not re-recorded
	w.CompleteThrough = "2026-12-31"
	return w
}

func TestCase08EarlyRent(t *testing.T) {
	const december = 410
	const january = 600 + 300 + 100 + 100 // January's lines besides rent
	const before = 5000 - 800
	const freeDec = before - december - 2000 - 1500
	// From January 1 the horizon is the month end, so the rent that leaves on
	// January 31 is owed as well.
	const freeJan = before - 2000 - january - 1500 - 2000

	t.Run("Dec 30 unpaid", func(t *testing.T) {
		wantOK(t, rentWorld().position("2026-12-30"), before-december, freeDec)
	})
	t.Run("Dec 31 paid", func(t *testing.T) {
		wantOK(t, paidRent().position("2026-12-31"), before-2000-december, freeDec)
	})
	t.Run("Jan 1 paid, not logged: line released", func(t *testing.T) {
		p := paidRent().newMonth().position("2027-01-01")
		wantOK(t, p, before-2000-january, freeJan)
		if l := p.BudgetLines[0]; l.PaidUnloggedCents != dollars(2000) || l.UnspentCents != 0 {
			t.Fatalf("rent line=%+v", l)
		}
	})
	t.Run("Jan 2 logged: linked automatically", func(t *testing.T) {
		w, h := paidRent().newMonth(), household
		w.spend("2027-01-01", 2000, rent, &h)
		p := w.position("2027-01-02")
		wantOK(t, p, before-2000-january, freeJan)
		if len(p.LoggedSince) != 0 || p.BudgetLines[0].SpentCents != dollars(2000) || p.BudgetLines[0].PaidUnloggedCents != 0 {
			t.Fatalf("logged=%+v costs=%+v", p.LoggedSince, p.Costs)
		}
	})
	t.Run("logged ahead on Dec 31", func(t *testing.T) {
		w, h := paidRent(), household
		w.spend("2027-01-01", 2000, rent, &h)
		wantOK(t, w.position("2026-12-31"), before-2000-december, freeDec)
	})
	t.Run("paid, chequing not re-recorded", func(t *testing.T) {
		w := rentWorld()
		w.Costs[0].Occurrences = paidRent().Costs[0].Occurrences
		p := w.position("2026-12-31")
		wantOK(t, p, before-december-2000, freeDec)
		if p.Totals.PaidSinceCents != dollars(2000) {
			t.Fatalf("totals=%+v", p.Totals)
		}
	})
	t.Run("Jan 1 unpaid: in the line, not an obligation", func(t *testing.T) {
		w := rentWorld().newMonth()
		w.balances("2027-01-01", 5000, 500, 300)
		w.CompleteThrough = "2027-01-01"
		p := w.position("2027-01-01")
		wantOK(t, p, before-2000-january, freeJan)
		// Only the January 31 rent is an obligation.
		if p.Totals.CostsCents != dollars(2000) || p.Totals.UnspentCents != dollars(2000+january) || p.Costs[0].CoveredByBudgetCents != dollars(2000) {
			t.Fatalf("totals=%+v costs=%+v", p.Totals, p.Costs)
		}
		wantWarning(t, p, CodeOverdueCost)
	})
	t.Run("logged but not marked paid: ask", func(t *testing.T) {
		w, h := rentWorld(), household
		w.spend("2027-01-01", 2000, rent, &h)
		wantNeeds(t, w.position("2026-12-31"), CodeConfirmPayment, "Rent")
		// Before it is due the answer only errs low.
		p := w.position("2026-12-30")
		wantOK(t, p, before-december-2000, freeDec-2000)
		wantWarning(t, p, CodeMayBePaid)
	})
}

func TestCase09UnbudgetedCost(t *testing.T) {
	cost := func() *world {
		w := base()
		w.Costs = []PlannedCost{{ID: 1, Name: "festival", AmountCents: dollars(400), FirstDueOn: "2027-01-20", Confidence: Rough}}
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
		w.spend("2026-12-21", 400, shopping, nil)
		return w
	}
	t.Run("paid by card, card balance newer", func(t *testing.T) {
		w := paidByCard()
		w.balances("2026-12-22", 5000, 900, 300)
		wantOK(t, w.position("2026-12-22"), 5890, 4390)
	})
	t.Run("linked, balances older", func(t *testing.T) {
		w := paidByCard()
		id := w.Transactions[len(w.Transactions)-1].ID
		w.Costs[0].Occurrences[0].TransactionID = &id
		wantOK(t, w.position("2026-12-22"), 5890, 4390)
	})
	t.Run("not linked, balances older: errs low and says so", func(t *testing.T) {
		p := paidByCard().position("2026-12-22")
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
		w.balances("2026-12-24", 7450, 500, 300)
		w.CompleteThrough = "2026-12-24"
		w.Sources[0].Paycheques = append(w.Sources[0].Paycheques, Paycheque{PayOn: "2026-12-25", Origin: OriginManual,
			ReceivedOn: "2026-12-24", ReceivedAt: ptr(at("2026-12-24", 9)), ReceivedCents: ptr(dollars(2450))})
		// Already in the balance: not added again, on the day or after it.
		wantOK(t, w.position("2026-12-24"), 7450-800-410, 4740)
		wantOK(t, w.position("2026-12-26"), 7450-800-410, 4740)
	})
	t.Run("landed after the balance: ask for a new one", func(t *testing.T) {
		w := base()
		w.Sources[0].Paycheques = append(w.Sources[0].Paycheques, Paycheque{PayOn: "2026-12-25", Origin: OriginManual,
			ReceivedOn: "2026-12-22", ReceivedCents: ptr(dollars(2450))})
		wantNeeds(t, w.position("2026-12-22"), CodePaydaySinceBalance, "2026-12-22")
	})
}

func TestCase11MonthEdge(t *testing.T) {
	w, h := base(), household
	w.Transactions = nil
	w.balances("2026-12-31", 5000, 500, 300)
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

func TestCase12BalanceOnPayday(t *testing.T) {
	w := base()
	w.balances("2026-12-25", 7500, 500, 300)
	w.CompleteThrough = "2026-12-25"
	wantNeeds(t, w.position("2026-12-25"), CodeConfirmPay, "2026-12-25")

	w.Sources[0].Paycheques = append(w.Sources[0].Paycheques, Paycheque{PayOn: "2026-12-25", Origin: OriginManual,
		ReceivedOn: "2026-12-25", ReceivedCents: ptr(dollars(2500))})
	p := w.position("2026-12-25")
	wantOK(t, p, 7500-800-410, 4790)
	wantWarning(t, p, CodeSameDay)
}

func TestMatchingNeverMarksPaid(t *testing.T) {
	w := base()
	w.Costs = []PlannedCost{{ID: 1, Name: "insurance", AmountCents: dollars(90), FirstDueOn: "2026-12-19", Confidence: Confirmed}}
	wantNeeds(t, w.position("2026-12-22"), CodeConfirmPayment, "insurance") // the 90 of shopping on the 18th
	w.Costs[0].Occurrences = []Occurrence{{DueOn: "2026-12-19", Status: Skipped}}
	wantOK(t, w.position("2026-12-22"), 6290, 4790)
}

func TestAutoLinkLeavesLaterPurchasesAlone(t *testing.T) {
	w := base()
	w.Costs = []PlannedCost{{ID: 1, Name: "club", AmountCents: dollars(50), FirstDueOn: "2026-12-12",
		CategoryID: ptr(shopping), Confidence: Confirmed,
		Occurrences: []Occurrence{{DueOn: "2026-12-12", Status: Paid, PaidOn: "2026-12-12"}}}}
	// Nine days after the payment, and not in any balance: another purchase.
	w.spend("2026-12-21", 50, shopping, nil)
	p := w.position("2026-12-22")
	wantOK(t, p, 6240, 4740)
	wantWarning(t, p, CodePossibleDuplicate)
}

func TestPaidByAClosedAccount(t *testing.T) {
	w := base()
	w.Costs = []PlannedCost{{ID: 1, Name: "old", AmountCents: dollars(50), FirstDueOn: "2026-12-12", Confidence: Confirmed,
		Occurrences: []Occurrence{{DueOn: "2026-12-12", Status: Paid, PaidOn: "2026-12-12", PaidFromAccountID: ptr(int64(99))}}}}
	wantOK(t, w.position("2026-12-22"), 6290, 4790)
}

func TestSharedLineKeepsTheRest(t *testing.T) {
	w := base()
	w.Transactions = w.Transactions[1:] // rent not paid yet: 2000 of room
	w.Budgets[0].Lines[0].AllocationCents = dollars(2300)
	w.Costs = []PlannedCost{{ID: 1, Name: "Rent", AmountCents: dollars(2000), FirstDueOn: "2026-12-28",
		CategoryID: ptr(rent), HouseholdID: ptr(household), Confidence: Confirmed}}
	p := w.position("2026-12-22")
	wantOK(t, p, 6290-2300, 4790-2300)

	t.Run("a cost the line cannot cover is an obligation for the rest", func(t *testing.T) {
		w.Costs[0].AmountCents = dollars(2400)
		p := w.position("2026-12-22")
		wantOK(t, p, 6290-2300, 4790-2300-100)
	})
}

func TestRecurringCostsDeriveFromTheRule(t *testing.T) {
	cost := PlannedCost{FirstDueOn: "2027-01-31", EveryMonths: ptr(1)}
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

func TestWarnings(t *testing.T) {
	w := base()
	w.balanceAt(cardAID, at("2026-12-20", 18), 500) // the card after chequing
	p := w.position("2026-12-22")
	wantOK(t, p, 6290, 4790)
	wantWarning(t, p, CodeBalancesApart)

	w = base()
	w.spend("2026-12-21", -50, shopping, nil)
	wantWarning(t, w.position("2026-12-22"), CodeCreditSinceBalance)

	// Paid without saying by what, newer than a card balance.
	w = janRent(base())
	w.balance(chequingID, "2026-12-22", 3000)
	w.Costs[0].Occurrences = []Occurrence{{DueOn: "2026-12-31", Status: Paid, PaidOn: "2026-12-21"}}
	wantWarning(t, w.position("2026-12-22"), CodePaidAccountUnknown)
}

func TestProjection(t *testing.T) {
	p := janRent(base()).position("2026-12-22").Projection
	if len(p.Days) != 42 || p.Days[0].Date != "2026-12-22" {
		t.Fatalf("days=%+v", p.Days)
	}
	// Chequing less cards, less a day's share of the 410.
	if p.Days[0].BalanceCents != dollars(4200)-dollars(410)/10 {
		t.Fatalf("today=%d", p.Days[0].BalanceCents)
	}
	// By month end: the pay and the rent, and all of December's money.
	if got := p.Days[9]; got.Date != "2026-12-31" || got.BalanceCents != dollars(4200+2500-2000-410) {
		t.Fatalf("month end=%+v", got)
	}
	if p.Lowest.BalanceCents > p.Days[0].BalanceCents {
		t.Fatalf("lowest=%+v", p.Lowest)
	}
}

// Month end in 5 days, a pay 3 days into the next month, and next month's rent
// due on the 31st.
func TestNextMonthsPayNeverCounts(t *testing.T) {
	w := rentWorld()
	w.balances("2026-12-26", 5000, 500, 300)
	w.CompleteThrough = "2026-12-26"
	w.Sources = []IncomeSource{{ID: 1, Name: "job", Frequency: Biweekly, AnchorOn: "2027-01-03", AmountCents: dollars(2500)}}
	p := w.position("2026-12-26")
	wantOK(t, p, 4200-410, 4200-410-2000-1500)
	if p.Totals.PayAfterMonthEndCents != dollars(2500) || p.Totals.PayThisMonthCents != 0 || p.Pays[0].CountedCents != 0 {
		t.Fatalf("pays=%+v totals=%+v", p.Pays, p.Totals)
	}
	// The projection still shows it coming.
	i := slices.IndexFunc(p.Projection.Days, func(d DayBalance) bool { return d.Date == "2027-01-03" })
	if rise := p.Projection.Days[i].BalanceCents - p.Projection.Days[i-1].BalanceCents; rise < dollars(2400) {
		t.Fatalf("rise=%d", rise)
	}
}

func TestJumpInChequingLooksLikeAnEarlyPay(t *testing.T) {
	// The December 25 pay is 5 days out: too far for the two-day window.
	early := func(previous int64) *world {
		w := base()
		w.Accounts[0].Previous = &Balance{AccountID: chequingID, AmountCents: dollars(previous), AsOf: at("2026-12-17", 12)}
		return w
	}
	p := early(3500).position("2026-12-20") // up 1500, 60% of 2500
	wantWarning(t, p, CodePayMayHaveLanded)
	for _, w := range []*world{early(3501), base()} {
		if p := w.position("2026-12-20"); has(p.Warnings, CodePayMayHaveLanded, "") {
			t.Fatalf("warnings=%+v", p.Warnings)
		}
	}
	t.Run("a recorded receipt explains the rise", func(t *testing.T) {
		w := early(2500)
		w.Sources = append(w.Sources, IncomeSource{ID: 2, Name: "side", Frequency: Monthly, AnchorOn: "2026-12-18", AmountCents: dollars(2000),
			Paycheques: []Paycheque{{PayOn: "2026-12-18", Origin: OriginManual, ReceivedOn: "2026-12-18", ReceivedCents: ptr(dollars(2000))}}})
		if p := w.position("2026-12-20"); has(p.Warnings, CodePayMayHaveLanded, "") {
			t.Fatalf("warnings=%+v", p.Warnings)
		}
	})
}

func TestSharedCategoryDoesNotBlock(t *testing.T) {
	cost := func(amount int64) *world {
		w := base()
		w.Costs = []PlannedCost{{ID: 1, Name: "club", AmountCents: dollars(amount), FirstDueOn: "2026-12-21",
			CategoryID: ptr(food), HouseholdID: ptr(household), Confidence: Confirmed}}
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

func TestAutoLinkKeepsWhatTheBalanceMayNotShow(t *testing.T) {
	w := base()
	paidAt := at("2026-12-20", 8)
	w.Costs = []PlannedCost{{ID: 1, Name: "club", AmountCents: dollars(50), FirstDueOn: "2026-12-20",
		CategoryID: ptr(shopping), Confidence: Confirmed, PaidFromAccountID: ptr(cardAID),
		Occurrences: []Occurrence{{DueOn: "2026-12-20", Status: Paid, PaidOn: "2026-12-20", PaidAt: &paidAt}}}}
	// Dated by day only on the balance day and entered after it.
	later := w.spend("2026-12-20", 50, shopping, nil)
	w.Transactions[len(w.Transactions)-1].At = at("2026-12-20", 12)
	w.Transactions[len(w.Transactions)-1].RecordedAt = at("2026-12-20", 22)
	p := w.position("2026-12-22")
	if len(p.LoggedSince) != 1 || p.LoggedSince[0].ID != later {
		t.Fatalf("loggedSince=%+v", p.LoggedSince)
	}
	wantWarning(t, p, CodePossibleDuplicate)

	// With a second candidate neither is linked.
	w.spend("2026-12-20", 50, shopping, nil)
	p = w.position("2026-12-22")
	if p.Costs[0].TransactionID != nil || len(p.LoggedSince) != 1 {
		t.Fatalf("costs=%+v loggedSince=%+v", p.Costs, p.LoggedSince)
	}
	wantWarning(t, p, CodePossibleDuplicate)
}

func TestClosedCardStaysUntilChequingIsRecordedAfterIt(t *testing.T) {
	w := base() // chequing recorded on the 20th
	closed := func(on Date, owing int64) Position {
		w.ClosedCards = []AccountState{{Account: Account{ID: 9, Name: "old card", Kind: Card, ClosedOn: on},
			Balance: &Balance{AccountID: 9, AmountCents: dollars(owing), AsOf: at("2026-12-18", 12)}}}
		return w.position("2026-12-22")
	}
	for _, on := range []Date{"2026-12-21", "2026-12-20"} { // the same day does not count
		p := closed(on, 200)
		wantOK(t, p, 6290-200, 4790-200)
		wantWarning(t, p, CodeCardClosed)
		if p.Accounts[len(p.Accounts)-1].Name != "old card" {
			t.Fatalf("accounts=%+v", p.Accounts)
		}
	}
	for _, p := range []Position{closed("2026-12-19", 200), closed("2026-12-21", 0)} {
		wantOK(t, p, 6290, 4790)
		if has(p.Warnings, CodeCardClosed, "") {
			t.Fatalf("warnings=%+v", p.Warnings)
		}
	}
}
