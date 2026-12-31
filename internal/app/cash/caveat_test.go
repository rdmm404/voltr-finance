package cash

import "testing"

func TestCaveatNeverContradictsItsMessage(t *testing.T) {
	p := Position{Today: "2026-12-20"}
	for code, want := range map[Code]string{
		CodeSetAsideUnsure:    "the figure may be too high",
		CodeAssumedPayment:    "the figure may be too high",
		CodeSameDay:           "May be low: the figure may be too high",
		CodeNoAccount:         "May be low: the figure may be too high",
		CodeCardPaymentMissed: "May be low: the figure may be too high",
		CodePayMayHaveLanded:  "May be high: the figure may be too high",
		CodeOpeningDay:        "May be high: the figure may be too high",
		CodeOverdueCost:       "",
		CodeLowBeforePayment:  "",
	} {
		if got := p.Caveat(Notice{Code: code, Message: "the figure may be too high"}); got != want {
			t.Errorf("%s: %q, want %q", code, got, want)
		}
	}
}

func TestADifferenceSaysWhichWay(t *testing.T) {
	p := Position{Accounts: []AccountState{{Account: Account{ID: 1, Kind: Chequing}}, {Account: Account{ID: 2, Kind: Card}}, {Account: Account{ID: 3, Kind: Savings}}}}
	for _, tc := range []struct {
		account, cents int64
		want           string
	}{{1, 5, "low"}, {1, -5, "high"}, {2, 5, "high"}, {2, -5, "low"}, {3, 5, ""}} {
		if got := p.Direction(Notice{Code: CodeDifference, AccountID: tc.account, AmountCents: tc.cents}); got != tc.want {
			t.Errorf("%+v: %q", tc, got)
		}
	}
}
