package cash

import (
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
		w.Costs[0].Saving = postponed(w.Costs[0], m, start, on, dollars(3000), how)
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
	bill := PlannedCost{FirstDueOn: "2027-06-10", Every: &Every{1, Years}, CreatedOn: "2026-07-01", Saving: Saving{PausedFrom: "2027-02-01", PausedUntil: "2027-03-01"}}
	// The next year's saving starts in June, and February of next year is not
	// the February that was postponed.
	start := bill.saveStart("2028-06-10")
	if got := bill.putBy("2028-02-01", start, "2028-06-10", dollars(1200)); start != "2027-06-01" || got != dollars(900) {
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
	if got := left(func(w *world) { w.Costs[0].Saving = Saving{PausedFrom: "2026-12-01", PausedUntil: "2027-01-01"} }); got != dollars(5000-3100-600) {
		t.Fatalf("postponed: %d", got)
	}
	// Spread over the nine months left, each has a little more.
	if got := left(func(w *world) { w.Costs[0].Saving = Saving{From: "2027-01-01"} }); got != dollars(5000-3100)-dollars(3000)/9 {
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
