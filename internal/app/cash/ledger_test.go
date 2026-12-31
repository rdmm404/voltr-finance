package cash

import (
	"slices"
	"testing"
	"time"
)

func (w *world) settled(day Date) *world {
	Settle(&w.Snapshot, at(day, 23))
	return w
}

func (w *world) wantBalance(t *testing.T, account, want, difference int64) {
	t.Helper()
	a := w.account(account)
	if a.Balance == nil || a.Balance.AmountCents != dollars(want) || a.DifferenceCents != dollars(difference) {
		t.Fatalf("%s: balance=%+v difference=%d, want %d and %d", a.Name, a.Balance, a.DifferenceCents, dollars(want), dollars(difference))
	}
}

func TestBalancesFollowWhatIsLogged(t *testing.T) {
	w := base()
	w.spend("2026-12-21", 40, food, ptr(household))
	w.on(chequingID)
	w.spend("2026-12-21", 60, shopping, nil)
	w.on(cardAID)
	w.spend("2026-12-22", -15, shopping, nil) // a refund
	w.on(cardAID)
	w.transfer("2026-12-22", chequingID, cardBID, 300)
	w.transfer("2026-12-22", chequingID, savingsID, 1000)
	w.settled("2026-12-22")
	w.wantBalance(t, chequingID, 5000-40-300-1000, 0)
	w.wantBalance(t, cardAID, 500+60-15, 0)
	w.wantBalance(t, cardBID, 0, 0)
	w.wantBalance(t, savingsID, 10000, 0)
	if n := w.account(cardAID).SinceCheck; n != 2 {
		t.Fatalf("transactions since the opening = %d", n)
	}
	// Paying a card is no spending: neither figure moves.
	paid := w.position("2026-12-22")
	w.Transfers = nil
	unpaid := w.position("2026-12-22")
	if *paid.UnbudgetedCents != *unpaid.UnbudgetedCents-dollars(1000) || paid.Totals.UnspentCents != unpaid.Totals.UnspentCents {
		t.Fatalf("paid %+v\nunpaid %+v", paid.Totals, unpaid.Totals)
	}
}

func TestACheckReportsWhatIsMissing(t *testing.T) {
	w := base()
	w.read(cardAID, Check, at("2026-12-22", 9), 545)
	w.settled("2026-12-22").wantBalance(t, cardAID, 500, 45)
	p := w.position("2026-12-22")
	wantOK(t, p, 6290, 4790) // logged figures, not the bank's
	wantWarning(t, p, CodeDifference)
	for _, n := range p.Warnings {
		if n.Code == CodeDifference && (p.Direction(n) != "high" || n.AmountCents != dollars(45) || n.AccountID != cardAID) {
			t.Fatalf("notice=%+v direction=%s", n, p.Direction(n))
		}
	}

	t.Run("logging it clears the difference", func(t *testing.T) {
		later := *w
		later.spend("2026-12-21", 45, shopping, nil)
		later.on(cardAID)
		later.settled("2026-12-22").wantBalance(t, cardAID, 545, 0)
	})
	t.Run("accepting it moves the balance", func(t *testing.T) {
		readings := w.account(cardAID).Readings
		readings[1].AdjustmentCents = ptr(dollars(45))
		w.settled("2026-12-22").wantBalance(t, cardAID, 545, 0)
		wantOK(t, w.position("2026-12-22"), 6245, 4745)
		// Found out after all: the acceptance shows as too much, not lost.
		w.spend("2026-12-21", 45, shopping, nil)
		w.on(cardAID)
		w.settled("2026-12-22").wantBalance(t, cardAID, 590, -45)
	})
}

// What is known only by the check's own day may be on either side of it.
func TestADayAloneOnACheckIsNoDifference(t *testing.T) {
	for _, bank := range []int64{5000, 4970} {
		w := base()
		w.read(chequingID, Check, at("2026-12-22", 9), bank)
		w.spend("2026-12-22", 30, shopping, nil) // the day alone
		w.on(chequingID)
		w.settled("2026-12-22").wantBalance(t, chequingID, 4970, 0)
		// With a time there is only one side.
		w.on(chequingID).At = at("2026-12-22", 15)
		w.settled("2026-12-22").wantBalance(t, chequingID, 4970, bank-5000)
	}
}

// Rent of the 31st is logged under the 1st, the month it is budgeted in.
func TestACheckBetweenRentLeavingAndItsDate(t *testing.T) {
	for name, mark := range map[string]bool{"recognised by name": false, "marked paid": true} {
		w := rentWorld().newMonth()
		w.CompleteThrough = "2027-01-02"
		id := w.spend("2027-01-01", 2000, rent, ptr(household))
		w.on(chequingID).Description = "Rent"
		if mark {
			w.Costs[0].Occurrences = []Occurrence{{DueOn: "2026-12-31", Status: Paid, PaidOn: "2026-12-31", TransactionID: &id}}
		}
		w.read(chequingID, Check, at("2026-12-31", 20), 3000)
		w.settled("2027-01-02")
		if a := w.account(chequingID); a.Balance.AmountCents != dollars(3000) || a.DifferenceCents != 0 {
			t.Fatalf("%s: %+v difference %d", name, a.Balance, a.DifferenceCents)
		}
	}
}

func TestInvestmentsKeepTheirTypedValue(t *testing.T) {
	const fund = 5
	w := base()
	w.Accounts = append(w.Accounts, AccountState{Account: Account{ID: fund, Name: "fund", Kind: Investment}})
	w.read(fund, Value, at("2026-12-10", 12), 2000)
	w.read(fund, Value, at("2026-12-21", 12), 2100)
	w.transfer("2026-12-15", chequingID, fund, 500) // in the second value already
	w.settled("2026-12-22").wantBalance(t, fund, 2100, 0)
	w.transfer("2026-12-22", chequingID, fund, 200)
	w.settled("2026-12-22").wantBalance(t, fund, 2300, 0)
	if p := w.position("2026-12-22"); p.Totals.SavingsCents != dollars(9000+2300) {
		t.Fatalf("totals=%+v", p.Totals)
	}
}

func TestAMarkAtMidnightOrNoonIsOnlyItsDay(t *testing.T) {
	s := NewService(nil, func() time.Time { return at("2026-12-22", 15) })
	for _, hour := range []int{0, 12} {
		on, instant, err := s.mark(When{At: at("2026-12-20", hour)})
		if err != nil || on != "2026-12-20" || instant != nil {
			t.Fatalf("%dh: %s %v %v", hour, on, instant, err)
		}
	}
	if _, instant, _ := s.mark(When{At: at("2026-12-20", 13)}); instant == nil {
		t.Fatal("a given time was dropped")
	}
}

// Whatever a cost paid from savings does, free to spend stays.
func TestCostPaidFromSavingsTouchesNothing(t *testing.T) {
	w := base()
	without := w.position("2026-12-22")
	same := func(when string) {
		t.Helper()
		p := w.position("2026-12-22")
		wantOK(t, p, *without.UnbudgetedCents/100, *without.FreeCents/100)
		if !slices.Equal(p.Projection.Days, without.Projection.Days) {
			t.Fatalf("%s: the projection moved", when)
		}
		if len(p.Costs) != 1 || !p.Costs[0].FromSavings || p.Costs[0].CountedCents != 0 {
			t.Fatalf("%s: costs = %+v", when, p.Costs)
		}
	}
	w.Costs = []PlannedCost{{ID: 1, Name: "trip", AmountCents: dollars(6000), FirstDueOn: "2026-12-28",
		PaidFromAccountID: ptr(savingsID), CategoryID: ptr(fun), HouseholdID: ptr(household)}}
	same("unpaid")
	w.Costs[0].Occurrences = []Occurrence{{DueOn: "2026-12-28", Status: Paid, PaidOn: "2026-12-22"}}
	same("paid")
	log := w.spend("2026-12-22", 6000, fun, ptr(household))
	w.on(savingsID)
	w.Costs[0].Occurrences[0].TransactionID = &log
	same("paid and linked")
	w.settled("2026-12-22").wantBalance(t, savingsID, 3000, 0)
}

// Two of the household's purchases of one amount: neither is taken for the payment.
func TestTwoCandidatesAreNotLinked(t *testing.T) {
	w := base()
	w.Costs = []PlannedCost{{ID: 1, Name: "club", AmountCents: dollars(50), FirstDueOn: "2026-12-21", CategoryID: ptr(shopping),
		Occurrences: []Occurrence{{DueOn: "2026-12-21", Status: Paid, PaidOn: "2026-12-21"}}}}
	w.spend("2026-12-21", 50, shopping, nil)
	w.on(cardAID)
	p := w.position("2026-12-22")
	wantWarning(t, p, CodeAssumedPayment)
	wantOK(t, p, 6240, 4740)
	w.spend("2026-12-21", 50, shopping, nil)
	w.on(cardAID)
	p = w.position("2026-12-22")
	if p.Costs[0].TransactionID != nil {
		t.Fatalf("costs=%+v", p.Costs)
	}
	wantWarning(t, p, CodePossibleDuplicate)
	wantOK(t, p, 6140, 4640) // the mark and both purchases: low, and it says so
	if direction := p.Direction(Notice{Code: CodePossibleDuplicate}); direction != "low" {
		t.Fatal(direction)
	}
}
