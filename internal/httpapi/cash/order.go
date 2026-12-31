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
	return cmp.Or(cmp.Compare(kindOrder[a.Kind], kindOrder[b.Kind]), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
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
