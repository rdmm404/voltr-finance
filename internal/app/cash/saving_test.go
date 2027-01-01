package cash

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

const pocketID = int64(50)

// tripWorld saves 3000 for a trip next October from this December: 300 a month.
func tripWorld() *world {
	w := base()
	w.Costs = []PlannedCost{{ID: 1, Name: "Trip", Kind: OneOff, AmountCents: dollars(3000), FirstDueOn: "2027-10-15", CreatedOn: "2026-12-05"}}
	return w
}

// inPocket pays the trip from a pocket of savings that holds an amount.
func (w *world) inPocket(amount int64) *world {
	parent, pocket := savingsID, pocketID
	opening := w.account(savingsID).Opening().AsOf
	w.Accounts = append(w.Accounts, AccountState{Account: Account{ID: pocketID, Name: "trip", Kind: Pocket, ParentID: &parent, Parent: "savings"},
		Readings: []Reading{{ID: 900, AccountID: pocketID, Kind: Opening, AsOf: opening, RecordedAt: opening}}})
	w.Costs[0].PaidFromAccountID = &pocket
	if amount > 0 {
		w.transfer("2026-12-21", savingsID, pocketID, amount)
	}
	return w
}

// saved is what is put by for the trip in a month.
func (w *world) saved(month Date) SavedBill {
	c := newCalculation(w.Snapshot, at("2026-12-22", 15))
	c.match()
	c.settle()
	bills := c.putAside(month, month.MonthEnd())
	if len(bills) != 1 {
		return SavedBill{}
	}
	return bills[0]
}

func TestAOneOffIsSavedForAShareAMonth(t *testing.T) {
	w := tripWorld()
	wantOK(t, w.position("2026-12-22"), 6290, 4790-300)
	for month, want := range map[Date]int64{"2026-12-01": 300, "2027-02-01": 900, "2027-09-01": 3000} {
		if got := w.saved(month); got.TargetCents != dollars(want) || got.SavedCents != dollars(want) {
			t.Errorf("%s: %+v, want %d", month, got, want)
		}
	}
	w.Costs[0].SaveUp = ptr(false)
	wantOK(t, w.position("2026-12-22"), 6290, 4790)
}

func TestADepositLowersWhatIsSaved(t *testing.T) {
	w := tripWorld()
	paid := w.spend("2026-12-21", 200, shopping, nil)
	w.on(chequingID)
	w.paid(0, "2027-10-15", paid)
	if got := w.saved("2026-12-01"); got.TargetCents != dollars(100) || got.AmountCents != dollars(2800) {
		t.Fatalf("%+v", got)
	}
}

func TestAPocketHoldsWhatChequingWould(t *testing.T) {
	for name, tc := range map[string]struct{ in, held, suggested int64 }{
		"empty": {0, 300, 300}, "a part": {100, 200, 200}, "all": {300, 0, 0}, "ahead": {900, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			p := tripWorld().inPocket(tc.in).position("2026-12-22")
			wantOK(t, p, 6290, 4790-tc.held)
			if p.Totals.SavingsCents != dollars(9000) {
				t.Fatalf("savings counted twice: %+v", p.Totals)
			}
			var suggested int64
			for _, move := range p.Transfers {
				suggested += move.AmountCents
				if move.To != "trip" || move.Back {
					t.Fatalf("%+v", move)
				}
			}
			if suggested != dollars(tc.suggested) {
				t.Fatalf("transfers=%+v", p.Transfers)
			}
		})
	}
}

func TestMovingMoneyToThePocketKeepsFreeToSpend(t *testing.T) {
	w := tripWorld().inPocket(0)
	before := w.position("2026-12-22")
	w.transfer("2026-12-22", chequingID, pocketID, 300)
	after := w.position("2026-12-22")
	if *before.FreeCents != *after.FreeCents || len(after.Transfers) != 0 || after.Totals.ChequingCents != dollars(4700) || after.Totals.SavingsCents != dollars(9300) {
		t.Fatalf("free %d then %d, transfers=%+v totals=%+v", *before.FreeCents, *after.FreeCents, after.Transfers, after.Totals)
	}
}

func TestOnlyWhatChequingCanSpareIsSuggested(t *testing.T) {
	w := tripWorld().inPocket(0)
	w.Settings.CushionCents = dollars(4900) // of the 5000 there until the pay of the 25th
	p := w.position("2026-12-22")
	if len(p.Transfers) != 1 || p.Transfers[0].AmountCents != dollars(100) {
		t.Fatalf("%+v", p.Transfers)
	}
}

func TestCostsSharingAPocketAreFilledByDate(t *testing.T) {
	w := tripWorld().inPocket(500)
	pocket := pocketID
	w.Costs = append(w.Costs, PlannedCost{ID: 2, Name: "Bike", Kind: OneOff, AmountCents: dollars(400), FirstDueOn: "2027-01-20", CreatedOn: "2026-12-05", PaidFromAccountID: &pocket})
	p := w.position("2026-12-22")
	if len(p.SavedForBills) != 2 || p.SavedForBills[0].Name != "Bike" || p.SavedForBills[0].SavedCents != 0 || p.SavedForBills[1].AwayCents != dollars(100) || p.SavedForBills[1].SavedCents != dollars(200) {
		t.Fatalf("%+v", p.SavedForBills)
	}
}

func TestChequingIsPaidBackForWhatItPaidOfAPocket(t *testing.T) {
	w := tripWorld().inPocket(3000)
	w.Costs[0].FirstDueOn = "2026-12-22"
	paid := w.spend("2026-12-22", 2800, shopping, nil)
	w.on(cardAID)
	w.paid(0, "2026-12-22", paid).Status = Paid
	p := w.position("2026-12-22")
	if len(p.Transfers) != 1 || !p.Transfers[0].Back || p.Transfers[0].AmountCents != dollars(2800) || p.Transfers[0].To != "chequing" {
		t.Fatalf("%+v", p.Transfers)
	}
	w.transfer("2026-12-22", pocketID, chequingID, 2800)
	if p = w.position("2026-12-22"); len(p.Transfers) != 0 {
		t.Fatalf("after moving it back: %+v", p.Transfers)
	}
}

func TestTheBankSeesAnAccountWithItsPockets(t *testing.T) {
	w := tripWorld().inPocket(600)
	w.transfer("2026-12-21", chequingID, pocketID, 50)
	w.read(savingsID, Check, at("2026-12-22", 9), 9050)
	p := w.position("2026-12-22")
	savings := p.Accounts[slices.IndexFunc(p.Accounts, func(a AccountState) bool { return a.ID == savingsID })]
	if savings.DifferenceCents != 0 || savings.Balance.AmountCents != dollars(9050) || savings.PocketCents != dollars(650) {
		t.Fatalf("%+v", savings)
	}
	// Closing an emptied pocket leaves the account's history as it was.
	w.transfer("2026-12-22", pocketID, savingsID, 650)
	i := slices.IndexFunc(w.Accounts, func(a AccountState) bool { return a.ID == pocketID })
	w.ClosedPockets = []Account{w.Accounts[i].Account}
	w.Accounts = slices.Delete(w.Accounts, i, i+1)
	p = w.position("2026-12-22")
	if savings = p.Accounts[len(p.Accounts)-1]; savings.DifferenceCents != 0 || savings.Balance.AmountCents != dollars(9050) || savings.PocketCents != 0 {
		t.Fatalf("closed: %+v", savings)
	}
}

func TestPocketsCannotHoldMoreThanTheirAccount(t *testing.T) {
	p := tripWorld().inPocket(9500).position("2026-12-22")
	if !slices.ContainsFunc(p.Warnings, func(n Notice) bool { return n.Code == CodePocketsOver && strings.Contains(n.Message, "$500.00") }) {
		t.Fatalf("%+v", p.Warnings)
	}
}

func TestPostponing(t *testing.T) {
	const month, start, on = Date("2027-02-01"), Date("2026-12-01"), Date("2027-10-15")
	w := tripWorld().inPocket(600)
	want := func(name string, targets map[Date]int64) {
		t.Helper()
		for m, target := range targets {
			got := w.saved(m)
			if got.TargetCents/100 != target || got.SavedCents != max(0, got.TargetCents-dollars(600)) {
				t.Errorf("%s, %s: %+v, want %d", name, m, got, target)
			}
		}
	}
	change := func(m Date, how Postpone) {
		w.Costs[0].Saving = postponed(w.Costs[0].savingFor(on), m, start, pending{on: on, dueOn: on, cents: dollars(3000)}, how)
	}
	want("as planned", map[Date]int64{"2027-02-01": 900, "2027-03-01": 1200})
	change(month, Postpone{})
	want("next month catches up", map[Date]int64{"2027-01-01": 600, "2027-02-01": 600, "2027-03-01": 1200, "2027-09-01": 3000})
	change("2027-03-01", Postpone{})
	want("two in a row", map[Date]int64{"2027-02-01": 600, "2027-03-01": 600, "2027-04-01": 1500})
	change("2027-03-01", Postpone{Spread: true}) // 2400 over six months
	want("then spread", map[Date]int64{"2027-03-01": 600, "2027-04-01": 1000, "2027-05-01": 1400, "2027-09-01": 3000})
	change("2027-05-01", Postpone{})
	want("again later", map[Date]int64{"2027-04-01": 1000, "2027-05-01": 1000, "2027-06-01": 1800})
	change("2027-05-01", Postpone{Undo: true})
	want("undone", map[Date]int64{"2027-02-01": 900})
}

func TestPostponingABillEndsWithItsDueDate(t *testing.T) {
	bill := PlannedCost{FirstDueOn: "2027-06-10", Every: &Every{1, Years}, CreatedOn: "2026-07-01", Saving: Saving{For: "2027-06-10", PausedFrom: "2027-02-01", PausedUntil: "2027-03-01"}}
	// The next year's saving starts in June, and February of next year is not
	// the February that was postponed.
	start := bill.saveStart("2028-06-10")
	if got := bill.savingFor("2028-06-10").putBy("2028-02-01", start, "2028-06-10", dollars(1200)); start != "2027-06-01" || got != dollars(900) {
		t.Fatalf("start %s, %d", start, got)
	}
}

func TestNextMonthsLeftoverSeesThePostponedShare(t *testing.T) {
	left := func(change func(*world)) int64 {
		w := tripWorld()
		change(w)
		c := newCalculation(w.Snapshot, at("2026-12-22", 15))
		c.run()
		return *c.leftNextMonth()
	}
	// Pays of Jan 8 and 22, budgets of 3100, and 300 more for the trip.
	if got := left(func(*world) {}); got != dollars(5000-3100-300) {
		t.Fatalf("plan: %d", got)
	}
	if got := left(func(w *world) {
		w.Costs[0].Saving = Saving{For: "2027-10-15", PausedFrom: "2026-12-01", PausedUntil: "2027-01-01"}
	}); got != dollars(5000-3100-600) {
		t.Fatalf("postponed: %d", got)
	}
	// Spread over the nine months left, each has a little more.
	if got := left(func(w *world) { w.Costs[0].Saving = Saving{For: "2027-10-15", From: "2027-01-01"} }); got != dollars(5000-3100)-dollars(3000)/9 {
		t.Fatalf("spread: %d", got)
	}
	// What is due next month was saved for this month.
	if got := left(func(w *world) {
		w.Costs = append(w.Costs, PlannedCost{ID: 2, Name: "Bike", Kind: OneOff, AmountCents: dollars(400), FirstDueOn: "2027-01-20", CreatedOn: "2026-12-05"})
	}); got != dollars(5000-3100-300) {
		t.Fatalf("due next month: %d", got)
	}
}

func TestTheBreakdownNamesEveryPart(t *testing.T) {
	w := tripWorld()
	p := w.position("2026-12-22")
	var total int64
	got := map[UseKind]int64{}
	for _, use := range p.Breakdown {
		total += use.AmountCents
		got[use.Kind] += use.AmountCents
	}
	if total != dollars(5000) || got[UseCard] != dollars(800) || got[UseSaved] != dollars(300) || got[UseCushion] != dollars(1500) ||
		got[UsePay] != -dollars(2500) || got[UseFree] != *p.FreeCents {
		t.Fatalf("total %d: %+v", total, p.Breakdown)
	}
}

func (w *world) free(t *testing.T) int64 {
	t.Helper()
	p := w.position("2026-12-22")
	if p.FreeCents == nil {
		t.Fatalf("no figure: %+v", p.Reasons)
	}
	return *p.FreeCents / 100
}

// wantFree compares free to spend, in dollars, and that the list still adds up.
func (w *world) wantFree(t *testing.T, want int64) Position {
	t.Helper()
	if got := w.free(t); got != want {
		t.Fatalf("free to spend is %d, want %d", got, want)
	}
	p := w.position("2026-12-22")
	var total int64
	for _, use := range p.Breakdown {
		total += use.AmountCents
	}
	if total != p.Totals.ChequingCents {
		t.Fatalf("the list adds up to %d: %+v", total, p.Breakdown)
	}
	return p
}

func TestSayingMoreIsComingKeepsSaving(t *testing.T) {
	w := tripWorld()
	w.Costs[0].Occurrences = []Occurrence{{DueOn: "2027-10-15", Status: Open}}
	w.wantFree(t, 4790-300)
}

func TestMovingAPostponedCostCloserSavesAllOfIt(t *testing.T) {
	for name, saving := range map[string]Saving{
		"waiting": {For: "2027-03-15", PausedFrom: "2026-12-01", PausedUntil: "2027-01-01"}, "spread": {For: "2027-03-15", From: "2027-01-01"},
	} {
		t.Run(name, func(t *testing.T) {
			w := tripWorld()
			w.Costs[0].FirstDueOn, w.Costs[0].Saving = "2027-03-15", saving
			w.wantFree(t, 4790)
			w.Costs[0].Occurrences = []Occurrence{{DueOn: "2027-03-15", MovedTo: "2027-01-25", Status: Expected}}
			if p := w.wantFree(t, 4790-3000); p.SavedForBills[0].PausedUntil != "" {
				t.Fatalf("%+v", p.SavedForBills)
			}
		})
	}
}

func TestAnOverdrawnPocketIsNoMoney(t *testing.T) {
	w := tripWorld().inPocket(0)
	w.spend("2026-12-21", 600, shopping, nil)
	w.on(pocketID)
	savings := savingsID
	w.Costs[0].PaidFromAccountID, w.Costs[0].AmountCents, w.Costs[0].FirstDueOn = &savings, dollars(9000), "2027-01-15"
	wantWarning(t, w.wantFree(t, 4790-600), CodePocketOverdrawn)

	// What moves into an overdrawn pocket fills the hole first.
	pocket := pocketID
	w.Costs[0].PaidFromAccountID, w.Costs[0].AmountCents = &pocket, dollars(1000)
	w.wantFree(t, 4790-1600)
	w.transfer("2026-12-22", chequingID, pocketID, 1600)
	w.wantFree(t, 4790-1600)
}

func TestPocketsHaveNoMoreThanTheirAccount(t *testing.T) {
	w := tripWorld().inPocket(9500)
	w.Costs[0].AmountCents, w.Costs[0].FirstDueOn = dollars(9500), "2027-01-15"
	wantWarning(t, w.wantFree(t, 4790-500), CodePocketsOver)
}

func TestSavingsHasToHoldWhatItPaysSoon(t *testing.T) {
	t.Run("a monthly bill", func(t *testing.T) {
		w := tripWorld().inPocket(0)
		w.Costs[0] = PlannedCost{ID: 1, Name: "Bill", Kind: Bill, AmountCents: dollars(500), FirstDueOn: "2026-12-24", Every: &Every{1, Months}, PaidFromAccountID: ptr(pocketID)}
		w.wantFree(t, 4790-500)
		w.transfer("2026-12-21", savingsID, pocketID, 500)
		w.wantFree(t, 4790)
	})
	t.Run("not saved for", func(t *testing.T) {
		w := tripWorld().inPocket(0)
		w.Costs[0].SaveUp, w.Costs[0].FirstDueOn = ptr(false), "2026-12-24"
		w.wantFree(t, 4790-3000)
		w.Costs[0].FirstDueOn = "2027-03-24"
		w.wantFree(t, 4790)
	})
}

func TestSavingForTheNextOneStartsBeforeThisOneIsPaid(t *testing.T) {
	w := base()
	w.Costs = []PlannedCost{{ID: 1, Name: "Water", Kind: Bill, AmountCents: dollars(300), FirstDueOn: "2026-12-22", Every: &Every{3, Months}}}
	w.wantFree(t, 4790-300-100)
	paid := w.spend("2026-12-22", 300, shopping, nil)
	w.on(chequingID)
	w.paid(0, "2026-12-22", paid)
	w.wantFree(t, 4790-300-100)
}

func TestACostInThisMonthsBudgetIsHeldOnce(t *testing.T) {
	w := tripWorld()
	w.Budgets[1].Lines = append(w.Budgets[1].Lines, budgetLine(6, "Trip", 250, 77))
	w.Costs[0].AmountCents, w.Costs[0].FirstDueOn, w.Costs[0].CategoryID = dollars(250), "2026-12-23", ptr(int64(77))
	w.wantFree(t, 4790-250)
	w.Costs[0].Occurrences = []Occurrence{{DueOn: "2026-12-23", MovedTo: "2027-02-23", Status: Expected}}
	if p := w.wantFree(t, 4790-250); slices.ContainsFunc(p.Breakdown, func(u ChequingUse) bool { return u.Kind == UseSaved }) {
		t.Fatalf("%+v", p.Breakdown)
	}
}

func TestATransferDoesNotSpendAPayThatIsStillComing(t *testing.T) {
	w := tripWorld().inPocket(0)
	w.opened("2026-12-20", 100, 0, 0)
	w.Settings.CushionCents = 0
	w.Sources[0].AnchorOn, w.Sources[0].Paycheques = "2026-12-22", nil
	p := w.position("2026-12-22")
	if len(p.Transfers) != 1 || p.Transfers[0].AmountCents != dollars(100) {
		t.Fatalf("%+v", p.Transfers)
	}
}

func TestNextMonthsLeftoverCountsAllThatIsDue(t *testing.T) {
	left := func(w *world, today Date) int64 {
		c := newCalculation(w.Snapshot, at(today, 15))
		c.run()
		return *c.leftNextMonth() / 100
	}
	t.Run("partly paid, with more coming", func(t *testing.T) {
		w := base()
		w.Costs = []PlannedCost{{ID: 1, Name: "Course", Kind: OneOff, AmountCents: dollars(3000), FirstDueOn: "2027-01-20", CreatedOn: "2026-12-05"}}
		part := w.spend("2026-12-21", 100, shopping, nil)
		w.on(chequingID)
		o := w.paid(0, "2027-01-20", part)
		o.Status = Expected
		want := left(w, "2026-12-22")
		w.Costs[0].Occurrences[0].Status = Open
		if got := left(w, "2026-12-22"); got != want {
			t.Fatalf("%d left with more coming, %d without", got, want)
		}
	})
	t.Run("from a pocket, late in the month", func(t *testing.T) {
		w := tripWorld().inPocket(0)
		w.Transfers = nil
		w.opened("2026-12-01", 5000, 500, 300)
		w.CompleteThrough = "2026-12-02"
		w.Costs[0].CreatedOn = "2026-12-01"
		w.Costs[0].SaveUp = ptr(false)
		w.Costs[0].FirstDueOn = "2027-01-05"
		early := left(w, "2026-12-02")
		w.Costs[0].FirstDueOn = "2027-01-28"
		if late := left(w, "2026-12-02"); late != early {
			t.Fatalf("%d left when it is due on the 28th, %d on the 5th", late, early)
		}
	})
}

func TestAPaymentOfSomeoneElsesBillIsNotMine(t *testing.T) {
	w, h := base(), household
	bill := PlannedCost{ID: 1, Name: "Phone", Kind: Bill, AmountCents: dollars(200), FirstDueOn: "2026-12-22", Every: &Every{1, Months}}
	w.Costs = []PlannedCost{bill}
	id := w.spend("2026-12-21", 200, shopping, &h)
	w.on(chequingID).Description = "PHONE"
	theirs := bill
	theirs.ID, theirs.HouseholdID, theirs.Occurrences = 9, &h, []Occurrence{{DueOn: "2026-12-22", Status: Expected, Payments: []int64{id}}}
	w.SharedCosts, w.PaidElsewhere = []PlannedCost{theirs}, []int64{id}
	w.wantFree(t, 4790-200-200)
}

func TestAClosedCostWithAPaymentGoneIsOpenAgain(t *testing.T) {
	w := base()
	w.Costs = []PlannedCost{{ID: 1, Name: "Course", Kind: OneOff, AmountCents: dollars(2000), FirstDueOn: "2026-12-22"}}
	most := w.spend("2026-12-21", 1900, shopping, nil)
	w.on(chequingID)
	rest := w.spend("2026-12-21", 50, shopping, nil)
	w.on(chequingID)
	w.paid(0, "2026-12-22", most, rest).Status = Paid
	w.wantFree(t, 4790-1950)
	w.Transactions = slices.DeleteFunc(w.Transactions, func(x Transaction) bool { return x.ID == most })
	wantWarning(t, w.wantFree(t, 4790-2000), CodePartlyPaid)
}

func TestMoneyBackPaysNothing(t *testing.T) {
	w := base()
	w.Costs = []PlannedCost{{ID: 1, Name: "Power", Kind: Bill, Varies: true, AmountCents: dollars(200), FirstDueOn: "2026-12-22", Every: &Every{1, Months}}}
	id := w.spend("2026-12-21", -20, shopping, nil)
	w.on(chequingID)
	w.paid(0, "2026-12-22", id)
	if free := w.free(t); free > 4790-200+20 {
		t.Fatalf("free to spend is %d", free)
	}
}

func TestADepositInABudgetFreesNothingWhenTheCostMoves(t *testing.T) {
	w := tripWorld()
	w.Budgets[1].Lines = append(w.Budgets[1].Lines, budgetLine(6, "Trip", 600, 77))
	w.Costs[0].AmountCents, w.Costs[0].FirstDueOn, w.Costs[0].CategoryID = dollars(600), "2026-12-23", ptr(int64(77))
	deposit := w.spend("2026-12-21", 300, 77, nil)
	w.on(chequingID)
	o := w.paid(0, "2026-12-23", deposit)
	o.Status = Open
	w.wantFree(t, 4790-600)
	o.MovedTo = "2027-03-23"
	w.wantFree(t, 4790-600)
}

func TestATransferLeavesEnoughForACardDueAfterTodaysPay(t *testing.T) {
	w := tripWorld().inPocket(0)
	w.opened("2026-12-20", 2500, 3000, 0)
	w.account(cardAID).PaymentDay = 23
	w.Settings.CushionCents = 0
	w.Sources[0].AnchorOn, w.Sources[0].Paycheques, w.Sources[0].FixedNetCents = "2026-12-22", nil, ptr(dollars(1000))
	w.Costs[0].AmountCents, w.Costs[0].FirstDueOn = dollars(2500), "2027-01-15"
	// 500 once the pay is in and the card is paid, with 410 of budgets to spend.
	if p := w.position("2026-12-22"); len(p.Transfers) != 1 || p.Transfers[0].AmountCents != dollars(500-410) {
		t.Fatalf("%+v", p.Transfers)
	}
}

func TestABudgetedBillThatSavingsPaysIsHeldOnce(t *testing.T) {
	budgeted := func(savings int64) *world {
		w := base()
		w.open(savingsID, at("2026-12-20", 12), savings)
		l := budgetLine(6, "Insurance", 500, 77)
		l.RecurringCents = dollars(500)
		w.Budgets[1].Lines = append(w.Budgets[1].Lines, l)
		w.Costs = []PlannedCost{{ID: 1, Name: "Insurance", Kind: Bill, AmountCents: dollars(500), FirstDueOn: "2026-12-22", Every: &Every{1, Months}, CategoryID: ptr(int64(77)), PaidFromAccountID: ptr(savingsID)}}
		return w
	}
	budgeted(9000).wantFree(t, 4790)
	budgeted(0).wantFree(t, 4790-500)
	for payer, want := range map[int64]int64{savingsID: 4790, chequingID: 4790 - 500, cardAID: 4790 - 500} {
		w := budgeted(9000)
		paid := w.spend("2026-12-22", 500, 77, nil)
		w.on(payer)
		w.paid(0, "2026-12-22", paid).Status = Paid
		w.wantFree(t, want)
	}
}

func TestAPostponementIsForOneDueDate(t *testing.T) {
	w := tripWorld()
	w.Costs[0].Saving = Saving{For: "2027-10-15", PausedFrom: "2026-12-01", PausedUntil: "2027-01-01"}
	w.wantFree(t, 4790)
	w.Costs[0].FirstDueOn = "2027-09-15" // another due date altogether
	w.wantFree(t, 4790-333-1)
}

// Following a suggestion, whichever it is, never costs free to spend.
func TestNoSuggestionLowersFreeToSpend(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 7))
	var tried int
	for i := range 5000 {
		w := tripWorld().inPocket(0)
		savings, pocket := savingsID, pocketID
		w.Transfers = nil
		w.open(savingsID, at("2026-12-20", 12), int64(r.IntN(50)-10)*100)
		into := int64(1+r.IntN(40)) * 100
		if r.IntN(2) == 0 {
			w.transfer("2026-12-21", savingsID, pocketID, into)
		} else { // savings without pockets
			pocket = savingsID
			w.Accounts = slices.DeleteFunc(w.Accounts, func(a AccountState) bool { return a.ID == pocketID })
		}
		w.Settings.CushionCents = dollars(int64(r.IntN(4)) * 1000)
		if r.IntN(3) == 0 {
			w.spend("2026-12-21", int64(1+r.IntN(40))*100, shopping, nil)
			w.on(pocket)
		}
		w.Costs = nil
		for id := range int64(1 + r.IntN(4)) {
			due := Date("2026-12-22").AddDays(r.IntN(200))
			cost := PlannedCost{ID: id + 1, Name: string(rune('A' + id)), Kind: OneOff, AmountCents: dollars(int64(1+r.IntN(30)) * 100), FirstDueOn: due, CreatedOn: "2026-12-05"}
			cost.PaidFromAccountID = []*int64{nil, &savings, &pocket}[r.IntN(3)]
			w.Costs = append(w.Costs, cost)
			if r.IntN(3) == 0 {
				paid := w.spend("2026-12-21", int64(1+r.IntN(20))*100, shopping, nil)
				w.on([]int64{chequingID, cardAID, savingsID, pocket}[r.IntN(4)])
				w.paid(int(id), due, paid).Status = []OccurrenceStatus{Expected, Open, Paid}[r.IntN(3)]
			}
		}
		before := w.position("2026-12-22")
		if before.FreeCents == nil {
			continue
		}
		for _, move := range before.Transfers {
			tried++
			transfers := slices.Clone(w.Transfers)
			w.transfer("2026-12-22", move.FromAccountID, move.ToAccountID, move.AmountCents/100)
			if after := w.position("2026-12-22"); *after.FreeCents < *before.FreeCents-100 {
				t.Fatalf("case %d: %d to spend, then %d after %+v\ncosts %+v\nheld %+v\nthen %+v", i, *before.FreeCents, *after.FreeCents, move, w.Costs, before.SavedForBills, after.SavedForBills)
			}
			w.Transfers = transfers
		}
	}
	if tried < 500 {
		t.Fatalf("only %d suggestions tried", tried)
	}
}

func TestSavingStartsInTheMonthChosen(t *testing.T) {
	w := tripWorld()
	w.Costs[0].SaveFrom = "2027-04-01"
	wantOK(t, w.position("2026-12-22"), 6290, 4790)
	// April to September hold a sixth each.
	for month, want := range map[Date]int64{"2026-12-01": 0, "2027-03-01": 0, "2027-04-01": 500, "2027-06-01": 1500, "2027-09-01": 3000} {
		if got := w.saved(month); got.TargetCents != dollars(want) {
			t.Errorf("%s: %+v, want %d", month, got, want)
		}
	}
	// A bill that repeats goes back to its own rhythm after that.
	bill := PlannedCost{FirstDueOn: "2027-10-15", Every: &Every{1, Years}, CreatedOn: "2026-12-05", SaveFrom: "2027-04-01"}
	if first, second := bill.saveStart("2027-10-15"), bill.saveStart("2028-10-15"); first != "2027-04-01" || second != "2027-10-01" {
		t.Fatalf("%s %s", first, second)
	}
}

func TestACostOfAnAccountGivenPocketsNeedsOne(t *testing.T) {
	w := tripWorld().inPocket(0)
	wantNoWarning(t, w.position("2026-12-22"), CodePocketNotChosen)
	savings := savingsID
	w.Costs[0].PaidFromAccountID = &savings
	p := w.position("2026-12-22")
	wantWarning(t, p, CodePocketNotChosen)
	for _, move := range p.Transfers {
		if move.ToAccountID == savingsID || move.FromAccountID == savingsID {
			t.Fatalf("a transfer that would be refused: %+v", move)
		}
	}
	w.Costs[0].EndsOn = "2026-12-01"
	wantNoWarning(t, w.position("2026-12-22"), CodePocketNotChosen)
}
