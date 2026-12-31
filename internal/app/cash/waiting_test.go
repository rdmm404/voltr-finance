package cash

import (
	"slices"
	"testing"
	"time"
)

func (w *world) waitingOn(payOn Date, said time.Time) {
	w.Sources[0].Paycheques = append(w.Sources[0].Paycheques, Paycheque{PayOn: payOn, Origin: OriginManual, WaitingAsOf: &said})
}

func TestWaitingPay(t *testing.T) {
	w := base()
	w.CompleteThrough = "2026-12-26"
	wantNeeds(t, w.position("2026-12-26"), CodeConfirmPay, "job")

	w.waitingOn("2026-12-25", at("2026-12-26", 13)) // no new balance needed
	p := w.position("2026-12-26")
	wantOK(t, p, 6290, 4790)
	wantWarning(t, p, CodePayWaiting)
	i := slices.IndexFunc(p.Pays, func(x PayItem) bool { return x.PayOn == "2026-12-25" })
	if due := p.Pays[i]; !due.Waiting || due.State != PayComing || due.CountedCents != dollars(2500) {
		t.Fatalf("pay = %+v", due)
	}
	// It is expected tomorrow, and the next day it has to be asked again.
	if dayOf(t, p, "2026-12-26") != dollars(5000) || dayOf(t, p, "2026-12-27") != dollars(7500) {
		t.Fatalf("days=%+v", p.Projection.Days[:2])
	}
	wantNeeds(t, w.position("2026-12-27"), CodeConfirmPay, "had not landed")
}

func TestWaitingOnTheLastDayIsNotCounted(t *testing.T) {
	w := base()
	w.CompleteThrough = "2026-12-31"
	w.Sources = []IncomeSource{{ID: 1, Name: "job", Frequency: Monthly, AnchorOn: "2026-12-31", AmountCents: dollars(2500)}}
	w.waitingOn("2026-12-31", at("2026-12-31", 13))
	p := w.position("2026-12-31")
	if p.Status != StatusOK || p.Totals.PayThisMonthCents != 0 || p.Totals.PayAfterMonthEndCents != dollars(2500) || p.Pays[0].CountedCents != 0 {
		t.Fatalf("status=%s reasons=%+v totals=%+v pays=%+v", p.Status, p.Reasons, p.Totals, p.Pays)
	}
}

// What is set aside from a pay leaves with it, not before.
func TestSetAsideFromAWaitingPayLeavesWithIt(t *testing.T) {
	w := base()
	w.CompleteThrough = "2026-12-26"
	w.Sources[0].Rules = []SetAsideRule{{ID: 1, StartsOn: "2026-12-20"}} // the whole pay
	w.waitingOn("2026-12-25", at("2026-12-26", 13))
	p := w.position("2026-12-26")
	if dayOf(t, p, "2026-12-26") != dollars(5000) || dayOf(t, p, "2026-12-27") != dollars(5000) {
		t.Fatalf("days=%+v", p.Projection.Days[:2])
	}
}
