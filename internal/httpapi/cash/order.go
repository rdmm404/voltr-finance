package cash

import (
	"cmp"
	"slices"
	"strings"

	"rdmm404/voltr-finance/internal/api"
	appcash "rdmm404/voltr-finance/internal/app/cash"
)

var kindOrder = map[appcash.AccountKind]int{appcash.Chequing: 0, appcash.Card: 1, appcash.Savings: 2, appcash.Investment: 3}

// compareAccounts is the order accounts are shown in everywhere.
func compareAccounts(a, b appcash.Account) int {
	// A pocket comes after its account.
	rank := func(x appcash.Account) (int, string, string) {
		if x.Kind == appcash.Pocket {
			return kindOrder[appcash.Savings], strings.ToLower(x.Parent), strings.ToLower(x.Name)
		}
		return kindOrder[x.Kind], strings.ToLower(x.Name), ""
	}
	kindA, inA, nameA := rank(a)
	kindB, inB, nameB := rank(b)
	return cmp.Or(cmp.Compare(kindA, kindB), strings.Compare(inA, inB), strings.Compare(nameA, nameB))
}

// orderNotices puts the notices about accounts in account order, leaving every
// other notice where it is.
func orderNotices(notices []api.CashNotice, accounts []api.AccountStatus) {
	rank := func(n api.CashNotice) int {
		return slices.IndexFunc(accounts, func(a api.AccountStatus) bool { return a.Name == n.Account })
	}
	var slots []int
	var about []api.CashNotice
	for i, n := range notices {
		if n.Account != "" {
			slots, about = append(slots, i), append(about, n)
		}
	}
	slices.SortStableFunc(about, func(a, b api.CashNotice) int { return cmp.Compare(rank(a), rank(b)) })
	for i, slot := range slots {
		notices[slot] = about[i]
	}
}
