package simtest

import "testing"

// The simulator must agree with the case book before it judges anything.
func TestTruthOfTheBaseCase(t *testing.T) {
	s := Scenario{Now: At(Day(2026, 12, 22), 23), Config: Config{Start: Day(2026, 12, 1), Cushion: 150000,
		Opening: map[string]int64{Chequing: 500000, CardA: 50000, CardB: 30000}, PayAnchor: Day(2026, 12, 25), PayCents: 250000,
		Lines: []Line{{Cents: 200000, Category: Rent, Household: true}, {Cents: 60000, Category: Food, Household: true},
			{Cents: 30000, Category: Bills, Household: true}, {Cents: 10000, Category: Transit}, {Cents: 10000, Category: Misc + 1}},
		Costs: []Cost{{ID: 1, Cents: 200000, FirstDue: Day(2026, 12, 31), EveryMonths: 1, Category: Rent, Household: true, MonthOffset: 1}}}}
	// Spending already inside the opening balances.
	for i, x := range []struct {
		cents    int64
		category int
		house    bool
	}{{35000, Food, true}, {38000, Bills, true}, {4000, Transit, false}, {9000, Misc, false}} {
		s.Events = append(s.Events, Event{ID: i + 1, Kind: Spend, At: At(Day(2026, 12, 5), 12), Cents: x.cents, Category: x.category, House: x.house, Account: Partner})
	}
	f := s.Truth()
	if f.Unspent != 41000 || f.Wiggle != 629000 || f.Free != 279000 {
		t.Fatalf("%+v", f)
	}
}

func TestGeneratedScenariosAreConsistent(t *testing.T) {
	recoverable := 0
	for seed := range uint64(500) {
		s := Generate(seed, AllHazards).Complete(seed)
		if missing := s.Missing(); len(missing) != 0 {
			t.Fatalf("seed %d still missing %v", seed, missing)
		}
		if s.Recoverable() {
			recoverable++
		}
	}
	if recoverable < 150 {
		t.Fatalf("only %d of 500 scenarios can be checked exactly", recoverable)
	}
}

// The addendum's example: January 1st, rent unpaid or paid but not logged.
func TestTruthOfRentBudgetedThisMonth(t *testing.T) {
	due := Day(2026, 12, 31)
	s := Scenario{Now: At(Day(2027, 1, 1), 23), Config: Config{Start: Day(2026, 12, 1), PayAnchor: Day(2027, 3, 1),
		Opening: map[string]int64{Chequing: 500000},
		Lines:   []Line{{Cents: 200000, Category: Rent, Household: true}},
		Costs:   []Cost{{ID: 1, Cents: 200000, FirstDue: due, Category: Rent, Household: true, MonthOffset: 1}}}}
	if f := s.Truth(); f.Unspent != 200000 || f.Obligations != 0 || f.Wiggle != 300000 {
		t.Fatalf("unpaid: %+v", f)
	}
	s.Config.Lines[0].Cents = 150000
	if f := s.Truth(); f.Unspent != 150000 || f.Obligations != 50000 {
		t.Fatalf("line too small: %+v", f)
	}
	s.Events = []Event{{ID: 1, Kind: CostPaid, At: At(due, 12), Cost: 1, Due: due, Cents: 200000, Category: Rent, House: true, Account: Chequing}}
	if f := s.Truth(); f.Unspent != 0 || f.Obligations != 0 || f.Wiggle != 300000 {
		t.Fatalf("paid: %+v", f)
	}
}

// Addendum 2: month end in five days, a pay three days into next month, and rent
// due on the 31st for next month's budget. Next month's pay counts nowhere.
func TestTruthIgnoresNextMonthsPay(t *testing.T) {
	s := Scenario{Now: At(Day(2027, 3, 26), 23), Config: Config{Start: Day(2027, 3, 1), PayAnchor: Day(2027, 4, 3), PayCents: 250000,
		HorizonDays: 14, Rule: &Rule{Cents: 30000, StartsOn: Day(2027, 3, 1)},
		Opening: map[string]int64{Chequing: 500000},
		Lines:   []Line{{Cents: 200000, Category: Rent, Household: true}},
		Costs:   []Cost{{ID: 1, Cents: 200000, FirstDue: Day(2027, 3, 31), EveryMonths: 1, Category: Rent, Household: true, MonthOffset: 1}}}}
	// March's rent line is already paid for, so only April's rent is owed.
	f := s.Truth()
	if f.Unspent != 0 || f.Wiggle != 500000 || f.Free != 300000 || f.PayLater != 250000 {
		t.Fatalf("%+v", f)
	}
}
