package cash

import "testing"

func TestCaveatNeverContradictsItsMessage(t *testing.T) {
	p := Position{Today: "2026-12-20"}
	for code, want := range map[Code]string{
		CodeCardClosed:       "the figure may be too high",
		CodeSetAsideUnsure:   "the figure may be too high",
		CodeAssumedPayment:   "the figure may be too high",
		CodeSameDay:          "May be low: the figure may be too high",
		CodePayMayHaveLanded: "May be high: the figure may be too high",
		CodeOverdueCost:      "",
	} {
		if got := p.Caveat(Notice{Code: code, Message: "the figure may be too high"}); got != want {
			t.Errorf("%s: %q, want %q", code, got, want)
		}
	}
}
