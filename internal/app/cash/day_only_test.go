package cash

import (
	"fmt"
	"testing"
	"time"
)

// summary is what a person is told: the figures and what is said about them.
func summary(p Position) string {
	out := fmt.Sprintf("%s %+v", p.Status, p.Totals)
	if p.Status == StatusOK {
		out += fmt.Sprintf(" wiggle %d free %d", *p.WiggleCents, *p.FreeCents)
	}
	for _, n := range append(append([]Notice{}, p.Reasons...), p.Warnings...) {
		out += " " + string(n.Code)
	}
	for _, t := range p.LoggedSince {
		out += fmt.Sprintf(" since:%d", t.ID)
	}
	return out
}

// A day alone is logged as midnight or stored as noon, and means the same.
func TestMidnightAndNoonBothMeanOnlyTheDay(t *testing.T) {
	// read is when every balance was taken, entered when the spend was logged.
	spendOn := func(w *world, day Date, amount, category int64, hour int, entered time.Time) int64 {
		id := w.spend(day, amount, category, nil)
		w.Transactions[len(w.Transactions)-1].At = at(day, hour)
		w.Transactions[len(w.Transactions)-1].RecordedAt = entered
		return id
	}
	readAt := func(hour int) *world {
		w := base()
		for account, amount := range map[int64]int64{chequingID: 5000, cardAID: 500, cardBID: 300} {
			w.balanceAt(account, at("2026-12-22", hour), amount)
		}
		w.CompleteThrough = "2026-12-22"
		return w
	}
	paidCost := func(w *world) {
		paidAt := at("2026-12-22", 8)
		w.Costs = []PlannedCost{{ID: 1, Name: "club", AmountCents: dollars(50), FirstDueOn: "2026-12-22",
			CategoryID: ptr(health), Confidence: Confirmed,
			Occurrences: []Occurrence{{DueOn: "2026-12-22", Status: Paid, PaidOn: "2026-12-22", PaidAt: &paidAt}}}}
	}
	for name, scenario := range map[string]struct {
		build   func(hour int) *world
		counted int
	}{
		"logged ahead": {func(hour int) *world {
			w := readAt(9)
			spendOn(w, "2026-12-22", 100, health, hour, at("2026-12-21", 18))
			return w
		}, 1},
		"logged ahead, read after noon": {func(hour int) *world {
			w := readAt(14)
			spendOn(w, "2026-12-22", 100, health, hour, at("2026-12-21", 18))
			return w
		}, 1},
		"entered that day after the reading": {func(hour int) *world {
			w := readAt(9)
			spendOn(w, "2026-12-22", 100, health, hour, at("2026-12-22", 10))
			return w
		}, 1},
		"entered that day before the reading": {func(hour int) *world {
			w := readAt(9)
			spendOn(w, "2026-12-22", 100, health, hour, at("2026-12-22", 7))
			return w
		}, 0},
		"may be a paid cost's payment": {func(hour int) *world {
			w := readAt(9)
			paidCost(w)
			spendOn(w, "2026-12-22", 50, health, hour, at("2026-12-22", 22))
			return w
		}, -1},
		"may be an unpaid cost's payment": {func(hour int) *world {
			w := readAt(9)
			paidCost(w)
			w.Costs[0].Occurrences = nil
			spendOn(w, "2026-12-22", 50, health, hour, at("2026-12-22", 10))
			return w
		}, -1},
	} {
		midnight, noon := scenario.build(0).position("2026-12-22"), scenario.build(12).position("2026-12-22")
		if summary(midnight) != summary(noon) {
			t.Errorf("%s:\nmidnight %s\nnoon     %s", name, summary(midnight), summary(noon))
		}
		if scenario.counted >= 0 && len(noon.LoggedSince) != scenario.counted {
			t.Errorf("%s: logged since = %+v", name, noon.LoggedSince)
		}
	}
}

// A time of day that was given says whether it had happened, whenever it was
// entered.
func TestATimeAfterTheBalanceIsNotInIt(t *testing.T) {
	w := base() // balances read at noon on the 20th
	id := w.spend("2026-12-20", 100, health, nil)
	w.Transactions[len(w.Transactions)-1].At = at("2026-12-20", 17)
	w.Transactions[len(w.Transactions)-1].RecordedAt = at("2026-12-20", 7)
	p := w.position("2026-12-22")
	if len(p.LoggedSince) != 1 || p.LoggedSince[0].ID != id {
		t.Fatalf("loggedSince = %+v", p.LoggedSince)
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

// A 55 phone bill paid and marked at 07h, balances at 09h, and at 15h another 55
// bill on a card, logged by its date alone. It must not pass for the payment,
// however that date was written.
func TestAPurchaseLoggedByDateIsNotTakenForAnEarlierPayment(t *testing.T) {
	var got []string
	for _, hour := range []int{0, 12} {
		w := base().newMonth()
		w.Sources = nil
		for account, amount := range map[int64]int64{chequingID: 5000, cardAID: 500, cardBID: 300} {
			w.balanceAt(account, at("2027-04-01", 9), amount)
		}
		w.CompleteThrough = "2027-04-01"
		w.Budgets = []Budget{{Name: "U", Lines: []BudgetLine{budgetLine(1, "Bills", 55, health)}}}
		paidAt := at("2027-04-01", 7)
		w.Costs = []PlannedCost{{ID: 1, Name: "Phone", AmountCents: dollars(55), FirstDueOn: "2027-04-01",
			CategoryID: ptr(health), Confidence: Confirmed,
			Occurrences: []Occurrence{{DueOn: "2027-04-01", Status: Paid, PaidOn: "2027-04-01", PaidAt: &paidAt}}}}
		w.spend("2027-04-01", 55, health, nil)
		w.Transactions[0].At, w.Transactions[0].RecordedAt = at("2027-04-01", hour), at("2027-04-01", 15)
		p := Calculate(w.Snapshot, at("2027-04-01", 23))
		wantWarning(t, p, CodePossibleDuplicate)
		if len(p.LoggedSince) != 1 {
			t.Fatalf("%dh: loggedSince = %+v", hour, p.LoggedSince)
		}
		got = append(got, summary(p))
	}
	if got[0] != got[1] {
		t.Fatalf("midnight %s\nnoon     %s", got[0], got[1])
	}
}
