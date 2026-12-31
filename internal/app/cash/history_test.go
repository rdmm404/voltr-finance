package cash

import "testing"

func TestBalanceOnADay(t *testing.T) {
	w := base()
	w.spend("2026-12-22", 30, shopping, nil)
	w.on(chequingID)
	w.CompleteThrough = "2026-12-23"
	for day, want := range map[Date]int64{"2026-12-21": 5000, "2026-12-22": 4970, "2026-12-23": 4970} {
		if got, ok := BalanceOn(w.Snapshot, chequingID, day, at("2026-12-25", 9)); !ok || got != dollars(want) {
			t.Errorf("%s: %d %v", day, got, ok)
		}
	}
	for _, day := range []Date{"2026-12-19", "2026-12-24"} { // before the opening; not logged that far
		if got, ok := BalanceOn(w.Snapshot, chequingID, day, at("2026-12-25", 9)); ok {
			t.Errorf("%s: %d is not known", day, got)
		}
	}
}
