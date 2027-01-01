package cash

import (
	"math/rand/v2"
	"slices"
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
	w.Costs[0].PocketID, w.Costs[0].PaidFromAccountID = &pocket, &parent
	if amount > 0 {
		w.transfer("2026-12-21", savingsID, pocketID, amount)
	}
	return w
}

// inChequing saves up for the first cost in a pocket of chequing that got an
// amount last month.
func (w *world) inChequing(amount int64) *world {
	w.pocket(pocketID, "trip", amount)
	w.Costs[0].PocketID = ptr(pocketID)
	return w
}

// pocket opens one in chequing, with an amount from last month.
func (w *world) pocket(id int64, name string, amount int64) {
	opening := w.account(chequingID).Opening().AsOf
	w.Accounts = append(w.Accounts, AccountState{Account: Account{ID: id, Name: name, Kind: Pocket, ParentID: ptr(chequingID), Parent: "chequing"},
		Readings: []Reading{{ID: 900 + id, AccountID: id, Kind: Opening, AsOf: opening, RecordedAt: opening}}})
	if amount > 0 {
		w.transfer("2026-11-28", chequingID, id, amount)
	}
}

// fill puts in the pockets what a pay would.
func (w *world) fill(today Date) []Transfer {
	c := newCalculation(w.Snapshot, at(today, 15))
	c.match()
	c.settle()
	out := c.fills()
	for _, t := range out {
		w.nextID++
		t.ID, t.At, t.PaychequeID = w.nextID, Noon(today), ptr(int64(1))
		w.Transfers = append(w.Transfers, t)
	}
	return out
}

// now is the first thing saved up for on a day.
func (w *world) now(today Date) SavedBill {
	bills := w.position(today).SavedForBills
	if len(bills) == 0 {
		return SavedBill{}
	}
	return bills[0]
}

func TestAOneOffIsSavedForAShareAMonth(t *testing.T) {
	w := tripWorld() // no pocket yet
	wantOK(t, w.position("2026-12-22"), 6290, 4790-300)
	w = tripWorld().inChequing(0)
	wantOK(t, w.position("2026-12-22"), 6290, 4790-300)
	if filled := w.fill("2026-12-22"); len(filled) != 1 || filled[0].AmountCents != dollars(300) {
		t.Fatalf("%+v", filled)
	}
	p := w.position("2026-12-22")
	wantOK(t, p, 6290, 4790-300)
	if b := p.SavedForBills[0]; b.SavedCents != dollars(300) || b.HeldCents != 0 {
		t.Fatalf("%+v", b)
	}
	if again := w.fill("2026-12-22"); len(again) != 0 {
		t.Fatalf("filled twice: %+v", again)
	}
	// Nine months for the other 2700, then the last one takes what is left.
	for _, month := range []Date{"2027-01-05", "2027-02-05", "2027-03-05", "2027-04-05", "2027-05-05", "2027-06-05", "2027-07-05", "2027-08-05", "2027-09-05"} {
		w.account(chequingID).Readings[0].AmountCents += dollars(1000)
		if filled := w.fill(month); len(filled) != 1 || filled[0].AmountCents != dollars(300) {
			t.Fatalf("%s: %+v", month, filled)
		}
	}
	w.Costs[0].PocketID, w.Transfers, w.Costs[0].SaveUp = nil, nil, ptr(false)
	w.opened("2026-12-20", 5000, 500, 300)
	w.Accounts = w.Accounts[:4]
	wantOK(t, w.position("2026-12-22"), 6290, 4790)
}

// Insurance of 600 due June 10, from January on.
func insurance() *world {
	w := base()
	w.open(chequingID, at("2027-01-01", 9), 2000)
	w.Costs = []PlannedCost{{ID: 1, Name: "Insurance", Kind: Bill, AmountCents: dollars(600), FirstDueOn: "2027-06-10", Every: &Every{1, Years}, CreatedOn: "2027-01-02"}}
	w.pocket(pocketID, "Insurance", 0)
	w.Costs[0].PocketID = ptr(pocketID)
	return w
}

func (w *world) side(today Date) PocketSide {
	c := newCalculation(w.Snapshot, at(today, 15))
	c.run()
	return c.side(pocketID)
}

func wantSide(t *testing.T, s PocketSide, in, hold, next int64) {
	t.Helper()
	if s.InCents != in || s.HeldCents != hold || s.ShareCents != next {
		t.Fatalf("in the pocket %d, held %d, next month %d; want %d, %d, %d", s.InCents, s.HeldCents, s.ShareCents, in, hold, next)
	}
}

func TestTakingMoneyBackOutOfAPocket(t *testing.T) {
	w := insurance()
	wantSide(t, w.side("2027-01-05"), 0, 12000, 12000)
	w.fill("2027-01-08")
	wantSide(t, w.side("2027-01-08"), 12000, 0, 12000)
	w.fill("2027-02-05")
	w.transfer("2027-02-06", pocketID, chequingID, 70) // save 50 this month
	wantSide(t, w.side("2027-02-06"), 17000, 0, 14333)
	if more := w.fill("2027-02-19"); len(more) != 0 {
		t.Fatalf("the second pay undid it: %+v", more)
	}
	w.fill("2027-03-05")
	wantSide(t, w.side("2027-03-05"), 31333, 0, 14333)
	w.fill("2027-04-02")
	w.transfer("2027-04-10", pocketID, chequingID, 300)
	wantSide(t, w.side("2027-04-10"), 15666, 0, 44334)
	// In the last month taking money out frees nothing.
	w.fill("2027-05-07")
	w.transfer("2027-05-08", pocketID, chequingID, 100)
	wantSide(t, w.side("2027-05-08"), 50000, 10000, 5000) // for the year after
}

func TestMoreIsPutIn(t *testing.T) {
	w := insurance()
	w.fill("2027-01-08")
	w.transfer("2027-01-09", chequingID, pocketID, 80)
	wantSide(t, w.side("2027-01-09"), 20000, 0, 10000)
}

func TestAPayThatComesUpShortIsFinishedByTheNext(t *testing.T) {
	w := base()
	w.open(chequingID, at("2027-01-01", 9), 150)
	w.Costs = []PlannedCost{
		{ID: 1, Name: "Trip", Kind: OneOff, AmountCents: dollars(1200), FirstDueOn: "2027-11-15", CreatedOn: "2027-01-02", PocketID: ptr(pocketID)},
		{ID: 2, Name: "Insurance", Kind: OneOff, AmountCents: dollars(300), FirstDueOn: "2027-06-10", CreatedOn: "2027-01-02", PocketID: ptr(pocketID + 1)},
	}
	w.pocket(pocketID, "Trip", 0)
	w.pocket(pocketID+1, "Insurance", 0)
	filled := w.fill("2027-01-08")
	if len(filled) != 2 || filled[0].ToAccountID != pocketID+1 || filled[0].AmountCents != dollars(60) || filled[1].AmountCents != dollars(90) {
		t.Fatalf("%+v", filled)
	}
	wantSide(t, w.side("2027-01-08"), 9000, 3000, 12000)
	w.spend("2027-01-15", -500, shopping, nil)
	w.on(chequingID)
	if filled = w.fill("2027-01-22"); len(filled) != 1 || filled[0].AmountCents != dollars(30) {
		t.Fatalf("%+v", filled)
	}
	wantSide(t, w.side("2027-01-22"), 12000, 0, 12000)
}

// bare is a world with nothing but chequing and a month already filled.
func bare(chequing int64) *world {
	w := insurance()
	w.Accounts = slices.DeleteFunc(w.Accounts, func(a AccountState) bool { return a.Kind == Card })
	w.open(chequingID, at("2027-01-01", 9), chequing)
	w.Settings.CushionCents, w.Sources, w.Transactions = 0, nil, nil
	w.Budgets = []Budget{{Name: "U"}}
	w.CompleteThrough = "2027-04-20"
	return w
}

func (w *world) saw(t *testing.T, free int64) Position {
	t.Helper()
	w.read(chequingID, Check, at("2027-04-20", 9), 0)
	w.Accounts[0].Readings[1].AdjustmentCents = nil
	p := w.position("2027-04-20")
	if p.FreeCents == nil || *p.FreeCents != dollars(free) {
		t.Fatalf("free to spend %v, want %d; reasons %+v totals %+v", p.FreeCents, dollars(free), p.Reasons, p.Totals)
	}
	return p
}

func (p Position) pocket(id int64) AccountState {
	return p.Accounts[slices.IndexFunc(p.Accounts, func(a AccountState) bool { return a.ID == id })]
}

func TestOverspendingComesOutOfThePockets(t *testing.T) {
	w := bare(480)
	w.Costs[0].PocketID = ptr(pocketID)
	w.transfer("2027-04-02", chequingID, pocketID, 480)
	w.Transfers[0].PaychequeID = ptr(int64(1))
	w.saw(t, 0)
	w.spend("2027-04-10", 300, shopping, nil)
	w.on(chequingID).Description = "car repair"
	p := w.saw(t, -300)
	if a := p.pocket(pocketID); a.Balance.AmountCents != dollars(180) || a.ShortCents != dollars(300) || p.pocket(chequingID).unassigned() != 0 {
		t.Fatalf("%+v", a)
	}
	if !has(p.Warnings, CodePocketsShort, "since $300.00 for car repair on Apr 10, so $300.00 of Insurance is missing") {
		t.Fatalf("%+v", p.Warnings)
	}
	// Deleting it puts everything back by itself.
	spent := w.Transactions
	w.Transactions = nil
	if a := w.saw(t, 0).pocket(pocketID); a.Balance.AmountCents != dollars(480) || a.ShortCents != 0 {
		t.Fatalf("%+v", a)
	}
	w.Transactions = spent

	// Accepting it frees nothing and spreads it over the months left.
	w.transfer("2027-04-10", pocketID, chequingID, 300)
	w.Transfers[1].Notes = Overspent
	p = w.saw(t, 0)
	wantNoWarning(t, p, CodePocketsShort)
	wantNoWarning(t, p, CodePocketGaveTooMuch)
	wantSide(t, w.side("2027-04-20"), 18000, 0, 42000)
	w.Transactions[0].AmountCents = dollars(100)
	if p = w.saw(t, 200); !has(p.Warnings, CodePocketGaveTooMuch, "Insurance gave up $200.00") {
		t.Fatalf("%+v", p.Warnings)
	}
	w.transfer("2027-04-12", chequingID, pocketID, 200)
	wantNoWarning(t, w.saw(t, 0), CodePocketGaveTooMuch)
}

func TestSpendingOnACardLeavesThePocketsUntilItIsPaid(t *testing.T) {
	w := insurance()
	w.open(chequingID, at("2027-01-01", 9), 480)
	w.Settings.CushionCents, w.Sources, w.Transactions, w.Budgets = 0, nil, nil, []Budget{{Name: "U"}}
	w.open(cardAID, at("2027-01-01", 9), 0)
	w.open(cardBID, at("2027-01-01", 9), 0)
	w.CompleteThrough = "2027-01-10"
	w.transfer("2027-01-02", chequingID, pocketID, 480)
	w.Transfers[0].PaychequeID = ptr(int64(1))
	w.spend("2027-01-05", 300, shopping, nil)
	w.on(cardAID)
	p := w.position("2027-01-10")
	if a := p.pocket(pocketID); a.Balance.AmountCents != dollars(480) || a.ShortCents != 0 || p.FreeCents == nil || *p.FreeCents != -dollars(300) {
		t.Fatalf("%+v free %v %+v", a, p.FreeCents, p.Reasons)
	}
}

func TestTheLatestPocketCoversFirst(t *testing.T) {
	w := bare(1000)
	w.Costs = append(w.Costs, PlannedCost{ID: 2, Name: "Trip", Kind: OneOff, AmountCents: dollars(1000), FirstDueOn: "2027-09-10", CreatedOn: "2027-01-02", PocketID: ptr(pocketID + 1)})
	w.pocket(pocketID+1, "Trip", 0)
	w.transfer("2027-04-02", chequingID, pocketID, 360)
	w.transfer("2027-04-02", chequingID, pocketID+1, 200)
	w.Transfers[0].PaychequeID, w.Transfers[1].PaychequeID = ptr(int64(1)), ptr(int64(1))
	// Both were put in full this month, so nothing more is held.
	w.Costs[0].AmountCents, w.Costs[1].AmountCents = dollars(360), dollars(200)
	w.spend("2027-04-10", 700, shopping, nil)
	w.on(chequingID)
	p := w.saw(t, -260)
	if a, b := p.pocket(pocketID), p.pocket(pocketID+1); a.Balance.AmountCents != dollars(300) || a.ShortCents != dollars(60) || b.Balance.AmountCents != 0 || b.ShortCents != dollars(200) {
		t.Fatalf("%+v %+v", a, b)
	}
	w.Transactions[0].AmountCents = dollars(400)
	p = w.saw(t, 40)
	if a := p.pocket(chequingID); a.PocketCents != dollars(560) || a.unassigned() != dollars(40) {
		t.Fatalf("%+v", a)
	}
	// An overdrawn account has nothing in its pockets.
	w.Transactions[0].AmountCents = dollars(1100)
	if p = w.saw(t, -660); p.pocket(pocketID).Balance.AmountCents != 0 || p.pocket(chequingID).unassigned() != -dollars(100) {
		t.Fatalf("%+v", p.Accounts)
	}
}

func TestPayingACostEmptiesItsPocket(t *testing.T) {
	for name, payer := range map[string]int64{"chequing": chequingID, "a card": cardAID, "the pocket": pocketID} {
		t.Run(name, func(t *testing.T) {
			w := tripWorld().inChequing(0)
			w.Costs[0].FirstDueOn, w.Costs[0].AmountCents = "2026-12-22", dollars(600)
			w.transfer("2026-12-21", chequingID, pocketID, 600)
			before := *w.wantFree(t, 4790-600).FreeCents
			paid := w.spend("2026-12-22", 600, shopping, nil)
			w.on(payer)
			w.paid(0, "2026-12-22", paid)
			p := w.wantFree(t, before/100)
			if a := p.pocket(pocketID); a.Balance.AmountCents != 0 || a.ShortCents != 0 {
				t.Fatalf("%+v", a)
			}
		})
	}
}

func TestAPocketForNothingIsNotFree(t *testing.T) {
	w := base()
	w.pocket(pocketID, "gifts", 0)
	w.transfer("2026-12-21", chequingID, pocketID, 200)
	w.wantFree(t, 4790-200)
	w.spend("2026-12-22", 50, fun, ptr(household))
	w.on(pocketID)
	if a := w.wantFree(t, 4790-200).pocket(pocketID); a.Balance.AmountCents != dollars(150) {
		t.Fatalf("%+v", a)
	}
}

// 360 in the pocket, 100 of groceries and 60 of what the pocket is for.
func TestABalanceHoldsItsPockets(t *testing.T) {
	w := base()
	w.open(chequingID, at("2026-12-20", 12), 1000)
	w.pocket(pocketID, "gifts", 0)
	w.transfer("2026-12-21", chequingID, pocketID, 360)
	w.spend("2026-12-21", 100, food, ptr(household))
	w.on(chequingID)
	w.spend("2026-12-21", 60, shopping, nil)
	w.on(pocketID)
	a := w.position("2026-12-22").pocket(chequingID)
	if a.Balance.AmountCents != dollars(840) || a.PocketCents != dollars(300) || a.unassigned() != dollars(540) {
		t.Fatalf("%+v", a)
	}
}

func TestADepositLowersWhatIsSaved(t *testing.T) {
	w := tripWorld().inChequing(0)
	paid := w.spend("2026-12-21", 200, shopping, nil)
	w.on(chequingID)
	w.paid(0, "2027-10-15", paid)
	if got := w.now("2026-12-22"); got.HeldCents != dollars(280) || got.AmountCents != dollars(2800) {
		t.Fatalf("%+v", got)
	}
}

func TestAPocketHoldsWhatChequingWould(t *testing.T) {
	for name, tc := range map[string]struct{ in, held, suggested int64 }{
		"empty": {0, 300, 300}, "a part is enough for the month": {100, 0, 0}, "all": {300, 0, 0}, "ahead": {900, 0, 0},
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
	w.Costs = append(w.Costs, PlannedCost{ID: 2, Name: "Bike", Kind: OneOff, AmountCents: dollars(400), FirstDueOn: "2027-01-20", CreatedOn: "2026-12-05", PocketID: &pocket})
	p := w.position("2026-12-22")
	if len(p.SavedForBills) != 2 || p.SavedForBills[0].Name != "Bike" || p.SavedForBills[0].HeldCents != 0 || p.SavedForBills[1].SavedCents != dollars(100) || p.SavedForBills[1].HeldCents != 0 {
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

func TestPocketsHaveNoMoreThanTheirAccount(t *testing.T) {
	w := tripWorld().inPocket(9500)
	w.Costs[0].AmountCents, w.Costs[0].FirstDueOn = dollars(9500), "2027-01-15"
	wantWarning(t, w.wantFree(t, 4790-500), CodePocketsShort)
}

func TestSavingsHasToHoldWhatItPaysSoon(t *testing.T) {
	t.Run("a monthly bill", func(t *testing.T) {
		w := tripWorld().inPocket(0)
		w.Costs[0] = PlannedCost{ID: 1, Name: "Bill", Kind: Bill, AmountCents: dollars(500), FirstDueOn: "2026-12-24", Every: &Every{1, Months}, PocketID: ptr(pocketID)}
		w.wantFree(t, 4790-500)
		w.transfer("2026-12-21", savingsID, pocketID, 500)
		w.wantFree(t, 4790)
	})
	t.Run("not saved for", func(t *testing.T) {
		w := tripWorld().inPocket(0)
		w.Costs[0].PocketID = nil
		w.open(savingsID, at("2026-12-20", 12), 0)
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
			switch r.IntN(3) {
			case 1:
				cost.PaidFromAccountID = &savings
			case 2:
				if pocket != savings {
					cost.PocketID = &pocket
				}
			}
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
	w := tripWorld().inChequing(0)
	w.Costs[0].SaveFrom = "2027-04-01"
	wantOK(t, w.position("2026-12-22"), 6290, 4790)
	if early := w.fill("2027-03-05"); len(early) != 0 {
		t.Fatalf("%+v", early)
	}
	// April to September hold a sixth each.
	if first := w.fill("2027-04-05"); len(first) != 1 || first[0].AmountCents != dollars(500) {
		t.Fatalf("%+v", first)
	}
	// A bill that repeats goes back to its own rhythm after that.
	bill := PlannedCost{FirstDueOn: "2027-10-15", Every: &Every{1, Years}, CreatedOn: "2026-12-05", SaveFrom: "2027-04-01"}
	if first, second := bill.saveStart("2027-10-15"), bill.saveStart("2028-10-15"); first != "2027-04-01" || second != "2027-10-01" {
		t.Fatalf("%s %s", first, second)
	}
}

func TestAnOverdrawnSavingsAccountIsFilledFirst(t *testing.T) {
	w := tripWorld().inPocket(0)
	w.open(savingsID, at("2026-12-20", 12), -600)
	w.Costs[0].AmountCents, w.Costs[0].FirstDueOn = dollars(1000), "2027-01-15"
	w.wantFree(t, 4790-1600)
	p := w.position("2026-12-22")
	if len(p.Transfers) != 2 || p.Transfers[0].To != "savings" || p.Transfers[0].AmountCents != dollars(600) || p.Transfers[1].AmountCents != dollars(1000) {
		t.Fatalf("%+v", p.Transfers)
	}
	w.transfer("2026-12-22", chequingID, savingsID, 600)
	w.transfer("2026-12-22", chequingID, pocketID, 1000)
	w.wantFree(t, 4790-1600)
}
