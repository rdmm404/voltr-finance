package cash

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"rdmm404/voltr-finance/internal/api"
	appcash "rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	apphouseholds "rdmm404/voltr-finance/internal/app/households"
	"rdmm404/voltr-finance/internal/httpapi"
)

func (h *Handler) position(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	households := []int64{}
	for _, value := range request.URL.Query()["householdId"] {
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil || id < 1 {
			httpapi.WriteValidationError(w, "householdId must be a positive integer")
			return
		}
		households = append(households, id)
	}
	withDays, err := httpapi.QueryBool(request, "projection", false)
	if err != nil {
		httpapi.WriteValidationError(w, err.Error())
		return
	}
	ctx := request.Context()
	if err := h.requireMember(ctx, userID, households); err != nil {
		h.support.Fail(w, request, err)
		return
	}
	item, err := h.service.Position(ctx, userID, households, h.now())
	if err != nil {
		h.support.Fail(w, request, err)
		return
	}
	names, err := h.names(ctx, userID, item)
	result := position(item, names)
	if result.Projection != nil && !withDays {
		result.Projection.Days = nil
	}
	h.reply(w, request, http.StatusOK, result, err)
}

// requireMember keeps a position within the user's own households; the service
// counts whatever it is given.
func (h *Handler) requireMember(ctx context.Context, userID int64, households []int64) error {
	for _, id := range households {
		users, err := h.households.ListUsers(ctx, id)
		if err != nil && !apperrors.IsKind(err, apperrors.KindNotFound) {
			return err
		}
		if !slices.ContainsFunc(users, func(u apphouseholds.User) bool { return u.ID == userID }) {
			return apperrors.NotFound(appcash.CodeNotFound, fmt.Sprintf("user %d is not in household %d", userID, id), nil)
		}
	}
	return nil
}

type names struct {
	accounts, sources, costs map[int64]string
}

// names resolves the ids a position refers to, reading only what it must.
func (h *Handler) names(ctx context.Context, userID int64, item appcash.Position) (names, error) {
	result := names{accounts: map[int64]string{}, sources: map[int64]string{}, costs: map[int64]string{}}
	needAccounts, needSources, needCosts := false, false, false
	for _, notice := range append(append([]appcash.Notice{}, item.Reasons...), item.Warnings...) {
		needAccounts = needAccounts || notice.AccountID != 0
		needSources = needSources || notice.IncomeSourceID != 0
		needCosts = needCosts || notice.PlannedCostID != 0
	}
	for _, cost := range item.Costs {
		needAccounts = needAccounts || cost.PaidFromAccountID != nil
	}
	if needAccounts {
		// Listed rather than taken from the position: a cost may be paid by a closed account.
		items, err := h.service.ListAccounts(ctx, userID)
		if err != nil {
			return result, err
		}
		for _, v := range items {
			result.accounts[v.ID] = v.Name
		}
	}
	if needSources {
		items, err := h.service.ListIncomeSources(ctx, userID)
		if err != nil {
			return result, err
		}
		for _, v := range items {
			result.sources[v.ID] = v.Name
		}
	}
	if needCosts {
		items, err := h.service.ListPlannedCosts(ctx, userID)
		if err != nil {
			return result, err
		}
		for _, v := range items {
			result.costs[v.ID] = v.Name
		}
	}
	return result, nil
}

func (n names) account(id *int64) string {
	if id == nil {
		return ""
	}
	return n.accounts[*id]
}

func (n names) notices(items []appcash.Notice) []api.CashNotice {
	result := make([]api.CashNotice, 0, len(items))
	for _, v := range items {
		result = append(result, api.CashNotice{
			Code: string(v.Code), Message: v.Message, Account: n.accounts[v.AccountID], PaySource: n.sources[v.IncomeSourceID],
			Cost: n.costs[v.PlannedCostID], TransactionID: v.TransactionID, HouseholdID: v.HouseholdID, Budget: v.Budget, Date: string(v.Date), Days: v.Days,
		})
	}
	return result
}

func optionalMoney(cents *int64) *string {
	if cents == nil {
		return nil
	}
	value := money(*cents)
	return &value
}

func cashBalance(b appcash.Balance, today appcash.Date) *api.CashBalance {
	return &api.CashBalance{Amount: money(b.AmountCents), AsOf: b.AsOf, AgeDays: appcash.DaysBetween(appcash.DateOf(b.AsOf), today)}
}

func transactions(items []appcash.Transaction) []api.CashTxn {
	result := make([]api.CashTxn, 0, len(items))
	for _, v := range items {
		result = append(result, api.CashTxn{ID: v.ID, Date: v.At, Amount: money(v.AmountCents), Description: v.Description})
	}
	return result
}

func day(item appcash.DayBalance) api.CashDay {
	return api.CashDay{Date: string(item.Date), Balance: money(item.BalanceCents)}
}

func position(item appcash.Position, n names) api.CashPosition {
	t := item.Totals
	result := api.CashPosition{
		Status: string(item.Status), Today: string(item.Today), Horizon: string(item.Horizon),
		Reasons: n.notices(item.Reasons), Warnings: n.notices(item.Warnings),
		Accounts:                    make([]api.CashAccount, 0, len(item.Accounts)),
		TransactionsCompleteThrough: string(item.CompleteThrough),
		Pays:                        make([]api.CashPay, 0, len(item.Pays)),
		SetAsides:                   make([]api.CashSetAside, 0, len(item.SetAsides)),
		PlannedCosts:                make([]api.CashCostItem, 0, len(item.Costs)),
		BudgetLines:                 make([]api.CashBudgetLine, 0, len(item.BudgetLines)),
		LoggedSince:                 transactions(item.LoggedSince),
		Unmapped:                    transactions(item.Unmapped),
		Settings:                    settings(item.Settings),
	}
	// A position that needs an update carries no results, whatever it computed.
	if item.Status == appcash.StatusOK {
		left := money(item.BudgetLeftCents)
		result.BudgetLeft = &left
		result.Totals = &api.CashTotals{
			Chequing: money(t.ChequingCents), PayThisMonth: money(t.PayThisMonthCents), PayAfterMonthEnd: money(t.PayAfterMonthEndCents),
			Cards: money(t.CardsCents), LoggedSince: money(t.LoggedSinceCents), PaidSince: money(t.PaidSinceCents),
			UnspentBudget: money(t.UnspentCents), SetAside: money(t.SetAsideCents), SetAsideAfterMonthEnd: money(t.SetAsideAfterMonthEndCents),
			PlannedCosts: money(t.CostsCents), Cushion: money(t.CushionCents), Savings: money(t.SavingsCents),
		}
		result.WiggleRoom, result.FreeToSpend = optionalMoney(item.WiggleCents), optionalMoney(item.FreeCents)
		if p := item.Projection; p != nil {
			projection := &api.CashProjection{Days: make([]api.CashDay, 0, len(p.Days)), Lowest: day(p.Lowest)}
			for _, v := range p.Days {
				projection.Days = append(projection.Days, day(v))
			}
			result.Projection = projection
		}
	}
	accounts := slices.SortedStableFunc(slices.Values(item.Accounts), func(a, b appcash.AccountState) int { return compareAccounts(a.Account, b.Account) })
	for _, v := range accounts {
		account := api.CashAccount{Name: v.Name, Kind: string(v.Kind), ClosedOn: string(v.ClosedOn)}
		if b := v.Balance; b != nil {
			account.Balance = cashBalance(*b, item.Today)
		}
		result.Accounts = append(result.Accounts, account)
	}
	orderNotices(result.Reasons, result.Accounts)
	orderNotices(result.Warnings, result.Accounts)
	for _, v := range item.Pays {
		result.Pays = append(result.Pays, api.CashPay{
			Source: v.Source, PayOn: string(v.PayOn), Date: string(v.Date), Amount: money(v.AmountCents),
			Received: v.Received, State: string(v.State), Counted: money(v.CountedCents), Waiting: v.Waiting,
		})
	}
	for _, v := range item.SetAsides {
		result.SetAsides = append(result.SetAsides, api.CashSetAside{
			Source: v.Source, PayOn: string(v.PayOn), Amount: money(v.AmountCents), MovedOn: string(v.MovedOn), Counted: money(v.CountedCents),
		})
	}
	for _, v := range item.Costs {
		result.PlannedCosts = append(result.PlannedCosts, api.CashCostItem{
			Name: v.Name, DueOn: string(v.DueOn), Date: string(v.Date), Amount: money(v.AmountCents), Status: string(v.Status),
			PaidOn: string(v.PaidOn), FromAccount: n.account(v.PaidFromAccountID), TransactionID: v.TransactionID,
			Confidence: string(v.Confidence), FromSavings: v.FromSavings, CoveredByBudget: money(v.CoveredByBudgetCents), Counted: money(v.CountedCents),
		})
	}
	for _, v := range item.BudgetLines {
		result.BudgetLines = append(result.BudgetLines, api.CashBudgetLine{
			HouseholdID: v.HouseholdID, Budget: v.Budget, Line: v.Line, Allocation: money(v.AllocationCents),
			Spent: money(v.SpentCents), PaidUnlogged: money(v.PaidUnloggedCents), Unspent: money(v.UnspentCents),
		})
	}
	return result
}
