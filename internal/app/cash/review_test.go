package cash

import (
	"slices"
	"testing"
)

// A cost paid from savings or investments never touches free to spend or the
// projection, paid or not.
func TestCostPaidFromSavingsTouchesNothing(t *testing.T) {
	w := base()
	without := w.position("2026-12-22")
	same := func(when string) {
		t.Helper()
		p := w.position("2026-12-22")
		wantOK(t, p, *without.WiggleCents/100, *without.FreeCents/100)
		if !slices.EqualFunc(p.Projection.Days, without.Projection.Days, func(a, b DayBalance) bool { return a == b }) {
			t.Fatalf("%s: the projection moved", when)
		}
		if len(p.Costs) != 1 || !p.Costs[0].FromSavings || p.Costs[0].CountedCents != 0 {
			t.Fatalf("%s: costs = %+v", when, p.Costs)
		}
	}
	w.Costs = []PlannedCost{{ID: 1, Name: "trip", AmountCents: dollars(6000), FirstDueOn: "2026-12-28",
		PaidFromAccountID: ptr(savingsID), CategoryID: ptr(fun), HouseholdID: ptr(household), Confidence: Confirmed}}
	same("unpaid")
	w.Costs[0].Occurrences = []Occurrence{{DueOn: "2026-12-28", Status: Paid, PaidOn: "2026-12-22"}}
	same("paid")

	// Its own logged transaction uses up neither chequing nor the budget line.
	log := w.spend("2026-12-22", 6000, fun, ptr(household))
	w.Costs[0].Occurrences[0].TransactionID = &log
	same("paid and linked")
}

func TestSpendLoggedAheadForTodayIsStillSubtracted(t *testing.T) {
	w := base()
	// Read at 09:00, before today's spend leaves.
	for account, amount := range map[int64]int64{chequingID: 5000, cardAID: 500, cardBID: 300} {
		w.balanceAt(account, at("2026-12-22", 9), amount)
	}
	w.CompleteThrough = "2026-12-22"
	before := w.position("2026-12-22")
	// Dated today by day alone, so noon, and entered yesterday.
	id := w.spend("2026-12-22", 100, health, nil)
	w.Transactions[len(w.Transactions)-1].At = at("2026-12-22", 12)
	w.Transactions[len(w.Transactions)-1].RecordedAt = at("2026-12-21", 18)
	p := w.position("2026-12-22")
	if *p.FreeCents != *before.FreeCents || len(p.LoggedSince) != 1 || p.LoggedSince[0].ID != id {
		t.Fatalf("free %d -> %d, loggedSince=%+v", *before.FreeCents, *p.FreeCents, p.LoggedSince)
	}
	wantWarning(t, p, CodeSameDay)
}

func TestPaidFromAClosedAccountNeedsALaterChequingBalance(t *testing.T) {
	w := base() // chequing recorded on the 20th
	const old int64 = 77
	w.Costs = []PlannedCost{{ID: 1, Name: "insurance", AmountCents: dollars(400), FirstDueOn: "2026-12-22",
		PaidFromAccountID: ptr(old), Confidence: Confirmed}}
	unpaid := w.position("2026-12-22")
	paidOn := func(on Date) Position {
		w.Costs[0].Occurrences = []Occurrence{{DueOn: "2026-12-22", Status: Paid, PaidOn: on}}
		return w.position("2026-12-22")
	}
	// Paid on the balance's day or after it: nothing recorded shows it.
	for _, on := range []Date{"2026-12-22", "2026-12-20"} {
		p := paidOn(on)
		wantOK(t, p, *unpaid.WiggleCents/100-400, *unpaid.FreeCents/100)
		wantWarning(t, p, CodePaidFromClosed)
	}
	p := paidOn("2026-12-19")
	wantOK(t, p, *unpaid.WiggleCents/100, *unpaid.FreeCents/100+400)
	if has(p.Warnings, CodePaidFromClosed, "") {
		t.Fatalf("warnings = %+v", p.Warnings)
	}
}

// Card B owes 125 on the 18th, 70 more is bought on it and logged, chequing is
// recorded, then B is paid off from chequing and closed.
func TestPurchasesOnAClosedCardStayCounted(t *testing.T) {
	w := base()
	owed := w.Accounts[2]
	owed.ClosedOn = "2026-12-21"
	owed.Balance = &Balance{AccountID: cardBID, AmountCents: dollars(125), AsOf: at("2026-12-18", 12)}
	w.Accounts = slices.Delete(w.Accounts, 2, 3)
	w.ClosedCards = []AccountState{owed}
	bought := w.spend("2026-12-19", 70, shopping, nil)
	p := w.position("2026-12-22")
	wantOK(t, p, 6290+300-125-70, 4790+300-125-70)
	wantWarning(t, p, CodeCardClosed)
	if len(p.LoggedSince) != 1 || p.LoggedSince[0].ID != bought {
		t.Fatalf("loggedSince = %+v", p.LoggedSince)
	}
}
