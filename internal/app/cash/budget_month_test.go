package cash

import (
	"slices"
	"testing"
)

// stocked is December 20 with 200 of January's food bought on card A, at most
// once.
func stocked(bought bool) *world {
	w := base()
	if bought {
		w.spend("2026-12-20", 200, food, ptr(household))
		w.on(cardAID).BudgetMonth = "2027-01-01"
		w.Transactions[len(w.Transactions)-1].At = at("2026-12-20", 14)
	}
	return w
}

func lineSpent(t *testing.T, p Position, name string) int64 {
	t.Helper()
	for _, l := range p.BudgetLines {
		if l.Line == name {
			return l.SpentCents / 100
		}
	}
	t.Fatalf("no line %s", name)
	return 0
}

func TestBuyingAheadCountsInItsMonthAndOnTheCardNow(t *testing.T) {
	before, after := stocked(false).position("2026-12-22"), stocked(true).position("2026-12-22")
	if got := lineSpent(t, after, "Food"); got != 350 {
		t.Fatalf("December's food = %d", got)
	}
	if owed := after.Totals.CardsCents - before.Totals.CardsCents; owed != dollars(200) {
		t.Fatalf("the card owes %d more", owed)
	}
	if after.Limit.MonthCents != before.Limit.MonthCents-dollars(200) {
		t.Fatalf("the month went from %d to %d", before.Limit.MonthCents, after.Limit.MonthCents)
	}
	// January spends 200 less, so once its card bill is paid nothing has changed.
	last := func(p Position) int64 { return p.Projection.Days[len(p.Projection.Days)-1].BalanceCents }
	if last(after) != last(before) {
		t.Fatalf("the projection ends at %d, not %d", last(after), last(before))
	}

	w := stocked(true)
	w.opened("2026-12-19", 5000, 500, 300)
	w.CompleteThrough = "2027-01-02"
	p := w.position("2027-01-02")
	if got := lineSpent(t, p, "Food"); got != 200 {
		t.Fatalf("January's food = %d", got)
	}
	for _, x := range p.Unmapped {
		t.Fatalf("outside the budget in January: %+v", x)
	}
}

func TestNextMonthsLeftoverKnowsWhatIsBought(t *testing.T) {
	left := func(bought bool) int64 {
		c := newCalculation(stocked(bought).Snapshot, at("2026-12-20", 15))
		c.run()
		return *c.leftNextMonth()
	}
	if got := left(true) - left(false); got != dollars(200) {
		t.Fatalf("left over changed by %d", got)
	}
}

func TestAMonthGivenByHandWinsOverTheBills(t *testing.T) {
	w := rentWorld()
	id := w.spend("2026-12-31", 2000, rent, ptr(household))
	w.on(chequingID).Description = "Rent"
	c := newCalculation(w.Snapshot, at("2026-12-31", 15))
	c.run()
	if got := c.budgetMonth(w.Transactions[len(w.Transactions)-1]); got != "2027-01-01" || c.pays[id] == nil {
		t.Fatalf("the bill's month = %s", got)
	}
	w.Transactions[len(w.Transactions)-1].BudgetMonth = "2026-12-01"
	c = newCalculation(w.Snapshot, at("2026-12-31", 15))
	c.run()
	if got := c.budgetMonth(w.Transactions[len(w.Transactions)-1]); got != "2026-12-01" || c.pays[id] == nil {
		t.Fatalf("the given month = %s", got)
	}
}

func TestMatchMonthOfAHouseholdsBills(t *testing.T) {
	const partner int64 = 2
	w := rentWorld()
	w.Transactions = nil
	w.Costs = append(w.Costs, PlannedCost{ID: 2, UserID: partner, Name: "Internet", Kind: Bill, AmountCents: dollars(80), FirstDueOn: "2027-01-02",
		Every: &Every{1, Months}, CategoryID: ptr(fun), HouseholdID: ptr(household)})
	w.Costs[0].UserID = me
	named := func(date Date, amount, category int64, name string) int64 {
		id := w.spend(date, amount, category, ptr(household))
		w.Transactions[len(w.Transactions)-1].Description = name
		return id
	}
	byName := named("2026-12-31", 2000, rent, "Rent")
	named("2026-12-30", 75, food, "shopping")
	internet := named("2026-12-30", 80, fun, "Internet")
	linked := named("2027-02-09", 2000, rent, "e-transfer")
	w.paid(0, "2027-01-31", linked)

	jan := MatchMonth(w.Costs, w.Transactions, "2027-01-01", "2027-02-28", ptr(household), nil)
	wantExcluded := []int64{byName, internet, linked}
	if !slices.Equal(jan.RecurringTransactionIDs, wantExcluded) {
		t.Fatalf("excluded=%v want %v", jan.RecurringTransactionIDs, wantExcluded)
	}
	if len(jan.Bills) != 2 || jan.Bills[0].Name != "Rent" || jan.Bills[0].PaidCents != dollars(2000) || jan.Bills[1].Name != "Internet" || jan.Bills[1].PaidCents != dollars(80) {
		t.Fatalf("jan bills=%+v", jan.Bills)
	}
	feb := MatchMonth(w.Costs, w.Transactions, "2027-02-01", "2027-03-31", ptr(household), nil)
	if len(feb.Bills) != 2 || feb.Bills[0].Name != "Rent" || feb.Bills[0].PaidCents != dollars(2000) || feb.Bills[1].Name != "Internet" || feb.Bills[1].PaidCents != 0 {
		t.Fatalf("feb bills=%+v", feb.Bills)
	}
}

func TestNextMonthsLeftoverCountsRentOnce(t *testing.T) {
	left := func(change func(*world)) int64 {
		w := base()
		w.Budgets[0].Lines = w.Budgets[0].Lines[1:] // Rent is a recurring bill, not a manual line
		change(w)
		c := newCalculation(w.Snapshot, at("2026-12-20", 15))
		c.run()
		return *c.leftNextMonth()
	}
	bill := func(w *world, due Date, offset int) {
		w.Costs = []PlannedCost{{ID: 1, Name: "Rent", Kind: Bill, AmountCents: dollars(2000), FirstDueOn: due, Every: &Every{1, Months},
			CategoryID: ptr(rent), HouseholdID: ptr(household), BudgetMonthOffset: offset}}
	}
	// Pays of 5000, manual budgets of 1100, and one rent of 2000.
	const want = 5000 - 1100 - 2000
	for name, change := range map[string]func(*world){
		"due in its month":   func(w *world) { bill(w, "2026-12-01", 0) },
		"due the day before": func(w *world) { bill(w, "2026-12-31", 1) },
		"moved into its month": func(w *world) {
			bill(w, "2026-12-31", 1)
			w.Costs[0].EndsOn = "2026-12-31"
			w.Costs[0].Occurrences = []Occurrence{{DueOn: "2026-12-31", MovedTo: "2027-01-02", Status: Expected}}
		},
	} {
		if got := left(change); got != dollars(want) {
			t.Errorf("%s: %d, want %d", name, got/100, want)
		}
	}
	// Paid before its month began, it takes nothing from that month's pay.
	if got := left(func(w *world) {
		bill(w, "2027-01-01", 0)
		w.paid(0, "2027-01-01", w.spend("2026-12-20", 2000, rent, ptr(household)))
		w.on(chequingID)
	}); got != dollars(want+2000) {
		t.Errorf("paid early: %d", got/100)
	}
}
