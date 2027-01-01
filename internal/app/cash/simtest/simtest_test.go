package simtest

import (
	"testing"
	"time"
)

// The simulator must agree with the proposal's worked example before it judges
// anything.
func TestTruthOfTheBaseCase(t *testing.T) {
	cfg := Config{Opened: At(Day(2026, 12, 20), 12), Cushion: 150000, UpcomingCostsDays: 14,
		Opening:     map[string]int64{Chequing: 500000, CardA: 50000, CardB: 30000},
		PaymentDays: map[string]int{CardA: 31, CardB: 31},
		PayAnchor:   Day(2026, 12, 25), PayEvery: 14, PayCents: 250000,
		Lines: []Line{{Food, true, 41000}},
		Costs: []Cost{{ID: 1, Cents: 200000, FirstDue: Day(2026, 12, 31), Every: 1, Category: Rent, PaidFrom: Chequing, Offset: 1}}}
	s := Scenario{Now: At(Day(2026, 12, 22), 23), Config: cfg}
	f := s.Truth()
	if f.Unspent != 41000 || f.Unbudgeted != 629000 || f.Month != 279000 || !f.From.Equal(Day(2026, 12, 31)) {
		t.Fatalf("%+v", f)
	}
	// Late January: another 5000 of pay, two rents and 820 of food have moved.
	if f.Lowest != 629000-200000-150000 {
		t.Fatalf("%+v", f)
	}
}

func TestTruthOfABillSavedFor(t *testing.T) {
	s := Scenario{Now: At(Day(2027, 3, 10), 20), Config: Config{Opened: At(Day(2027, 1, 5), 12),
		Opening: map[string]int64{Chequing: 500000}, PayAnchor: Day(2027, 1, 1),
		Costs: []Cost{{ID: 1, Cents: 60000, FirstDue: Day(2027, 7, 15), Every: 6, PaidFrom: Chequing}}}}
	// Nothing is in its pocket yet, so March to June carry a fourth each.
	if f := s.Truth(); f.Saved != 15000 || f.Free != 485000 {
		t.Fatalf("%+v", f)
	}
	// With a sixth in since January and since February, March holds another.
	for _, month := range []time.Month{time.January, time.February} {
		s.Events = append(s.Events, Event{Kind: PocketMove, At: At(Day(2027, month, 15), 12), Cost: 1, Cents: 10000, Due: Day(2027, month, 15)})
	}
	if f := s.Truth(); f.Saved != 30000 || f.Free != 470000 {
		t.Fatalf("%+v", f)
	}
}

func TestGeneratedBooksAreComplete(t *testing.T) {
	for seed := range uint64(300) {
		if s := Generate(seed); len(s.Broken()) != 0 {
			t.Fatalf("seed %d: %v", seed, s.Broken())
		}
		if s := Faulty(seed); len(s.Faults) > 0 && s.Faults[0] != SaidNothing && len(s.Broken()) == 0 {
			t.Fatalf("seed %d: %v left nothing broken", seed, s.Faults)
		}
	}
}
