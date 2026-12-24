package cash

import (
	"slices"
	"testing"
	"time"
)

// payday records the balances on the morning of the December 25 pay.
func payday(balancesOn Date) *world {
	w := base()
	w.balances(balancesOn, 5000, 500, 300)
	w.CompleteThrough = balancesOn
	return w
}

func (w *world) waitingOn(payOn Date, said time.Time) {
	w.Sources[0].Paycheques = append(w.Sources[0].Paycheques, Paycheque{PayOn: payOn, Origin: OriginManual, WaitingAsOf: &said})
}

func TestWaitingPayOnPayday(t *testing.T) {
	w := payday("2026-12-25")
	wantNeeds(t, w.position("2026-12-25"), CodeConfirmPay, "job")

	w.waitingOn("2026-12-25", at("2026-12-25", 13))
	p := w.position("2026-12-25")
	wantOK(t, p, 6290, 4790)
	wantWarning(t, p, CodePayWaiting)
	i := slices.IndexFunc(p.Pays, func(x PayItem) bool { return x.PayOn == "2026-12-25" })
	if due := p.Pays[i]; !due.Waiting || due.State != PayComing || due.CountedCents != dollars(2500) {
		t.Fatalf("pay = %+v", due)
	}

	// The next day it has to be asked again.
	wantNeeds(t, w.position("2026-12-26"), CodeConfirmPay, "had not landed")
}

func TestWaitingSaidBeforeTheBalanceDoesNotCount(t *testing.T) {
	w := payday("2026-12-25") // recorded at noon
	w.waitingOn("2026-12-25", at("2026-12-25", 10))
	wantNeeds(t, w.position("2026-12-25"), CodeConfirmPay, "had not landed")
}

func TestWaitingAfterThePaydayNeedsNoNewBalance(t *testing.T) {
	w := payday("2026-12-24")
	wantNeeds(t, w.position("2026-12-26"), CodePaydaySinceBalance, "job")

	w.waitingOn("2026-12-25", at("2026-12-26", 13))
	wantOK(t, w.position("2026-12-26"), 6290, 4790)
}

func TestWaitingOnTheLastDayIsNotCounted(t *testing.T) {
	w := payday("2026-12-31")
	w.Sources = []IncomeSource{{ID: 1, Name: "job", Frequency: Monthly, AnchorOn: "2026-12-31", AmountCents: dollars(2500)}}
	w.waitingOn("2026-12-31", at("2026-12-31", 13))
	p := w.position("2026-12-31")
	if p.Status != StatusOK || p.Totals.PayThisMonthCents != 0 || p.Totals.PayAfterMonthEndCents != dollars(2500) || p.Pays[0].CountedCents != 0 {
		t.Fatalf("status=%s reasons=%+v totals=%+v pays=%+v", p.Status, p.Reasons, p.Totals, p.Pays)
	}
}

// paidAhead is a cost paid on December 31 out of January's budget, on the
// morning after, with the balances taken on the 31st.
func paidAhead(amount, category int64) *world {
	w := base().newMonth()
	w.Sources = nil
	w.balances("2026-12-31", 5000, 500, 300)
	w.CompleteThrough = "2026-12-31"
	paidAt := at("2026-12-31", 9)
	w.Costs = []PlannedCost{{ID: 1, Name: "Rent", AmountCents: dollars(amount), FirstDueOn: "2026-12-31",
		CategoryID: &category, HouseholdID: ptr(household), BudgetMonthOffset: 1, Confidence: Confirmed,
		Occurrences: []Occurrence{{DueOn: "2026-12-31", Status: Paid, PaidOn: "2026-12-31", PaidAt: &paidAt}}}}
	return w
}

func TestRentLoggedOnTheFirstIsAssumedAndSaid(t *testing.T) {
	w := paidAhead(2000, rent)
	log := w.spend("2027-01-01", 2000, rent, ptr(household))
	p := w.position("2027-01-01")
	wantOK(t, p, 3100, 1600)
	wantWarning(t, p, CodeAssumedPayment)
	want := "the Jan 1 purchase of 2000.00 is taken to be the Rent payment, so the figure may be too high if it is not: link it to confirm"
	for _, warning := range p.Warnings {
		if warning.Code == CodeAssumedPayment && (warning.Message != want || warning.TransactionID != log) {
			t.Fatalf("warning = %+v", warning)
		}
	}

	// Linked by a person: the same figure and nothing to say.
	w.Costs[0].Occurrences[0].TransactionID = &log
	p = w.position("2027-01-01")
	wantOK(t, p, 3100, 1600)
	if has(p.Warnings, CodeAssumedPayment, "") {
		t.Fatalf("warnings = %+v", p.Warnings)
	}
}

// The real payment was logged on the 31st, after the balances, and another
// purchase of the same amount on the 1st is taken for it.
func TestPaymentLoggedInTheOldMonthStillWarns(t *testing.T) {
	w := paidAhead(55, food)
	real := w.spend("2026-12-31", 55, food, ptr(household))
	w.Transactions[0].At, w.Transactions[0].RecordedAt = at("2026-12-31", 12), at("2026-12-31", 22)
	w.spend("2027-01-01", 55, food, ptr(household))
	p := w.position("2027-01-01")
	wantOK(t, p, 1100, -400)
	wantWarning(t, p, CodeAssumedPayment)
	if len(p.LoggedSince) != 1 || p.LoggedSince[0].ID != real {
		t.Fatalf("loggedSince = %+v", p.LoggedSince)
	}
}
