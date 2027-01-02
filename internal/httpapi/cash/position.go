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
	households, ok := h.queryHouseholds(w, request, userID)
	if !ok {
		return
	}
	withDays, err := httpapi.QueryBool(request, "projection", false)
	if err != nil {
		httpapi.WriteValidationError(w, err.Error())
		return
	}
	ctx := request.Context()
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

// queryHouseholds reads the households whose budgets count, all of them the user's.
func (h *Handler) queryHouseholds(w http.ResponseWriter, request *http.Request, userID int64) ([]int64, bool) {
	households := []int64{}
	for _, value := range request.URL.Query()["householdId"] {
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil || id < 1 {
			httpapi.WriteValidationError(w, "householdId must be a positive integer")
			return nil, false
		}
		households = append(households, id)
	}
	if err := h.requireMember(request.Context(), userID, households); err != nil {
		h.support.Fail(w, request, err)
		return nil, false
	}
	return households, true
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
	for _, bill := range item.SavedForBills {
		needAccounts = needAccounts || bill.AccountID != nil
	}
	if needAccounts {
		// Listed rather than taken from the position: a cost may be paid by a closed account.
		items, err := h.service.ListAccounts(ctx, userID)
		if err != nil {
			return result, err
		}
		result.accounts = appcash.Names(items)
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
			Cost: n.costs[v.PlannedCostID], TransactionID: v.TransactionID, HouseholdID: v.HouseholdID, Budget: v.Budget, Date: string(v.Date), Days: v.Days, Amount: noticeMoney(v.AmountCents),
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

func noticeMoney(cents int64) string {
	if cents == 0 {
		return ""
	}
	return money(cents)
}

func (n names) savedBill(item appcash.SavedBill) api.SavedBill {
	return api.SavedBill{
		Name: item.Name, DueOn: string(item.DueOn), Amount: money(item.AmountCents), Account: n.account(item.AccountID),
		InChequing: item.InChequing, Saved: money(item.SavedCents), Held: money(item.HeldCents), Counted: item.Counted,
	}
}

// month is a day's YYYY-MM.
func month(d appcash.Date) string { return string(d)[:min(7, len(d))] }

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
		Accounts:                    make([]api.AccountStatus, 0, len(item.Accounts)),
		TransactionsCompleteThrough: string(item.CompleteThrough),
		Pays:                        make([]api.CashPay, 0, len(item.Pays)),
		PlannedCosts:                make([]api.CashCostItem, 0, len(item.Costs)),
		BudgetLines:                 make([]api.CashBudgetLine, 0, len(item.BudgetLines)),
		Unassigned:                  transactions(item.Unassigned),
		Unmapped:                    transactions(item.Unmapped),
		SavedForBills:               make([]api.SavedBill, 0, len(item.SavedForBills)),
		ChequingBreakdown:           make([]api.ChequingUse, 0, len(item.Breakdown)),
		SuggestedTransfers:          make([]api.SuggestedTransfer, 0, len(item.Transfers)),
		Settings:                    settings(item.Settings),
	}
	// A position that needs an update carries no results, whatever it computed.
	if item.Status == appcash.StatusOK {
		left := money(item.BudgetLeftCents)
		result.BudgetLeft = &left
		result.Totals = &api.CashTotals{
			Chequing: money(t.ChequingCents), PayThisMonth: money(t.PayThisMonthCents), PayAfterMonthEnd: money(t.PayAfterMonthEndCents),
			Cards: money(t.CardsCents), Unassigned: money(t.UnassignedCents),
			UnspentBudget: money(t.UnspentCents),
			PlannedCosts:  money(t.CostsCents), SavedForBills: money(t.SavedForBillsCents), Cushion: money(t.CushionCents), Savings: money(t.SavingsCents),
		}
		result.UnbudgetedCash, result.FreeToSpend = optionalMoney(item.UnbudgetedCents), optionalMoney(item.FreeCents)
		if l := item.Limit; l != nil {
			result.Limit = &api.CashLimit{
				By: string(l.By), Date: string(l.Date), ThisMonth: money(l.MonthCents), LowestPoint: money(l.LowestCents),
				LowestOn: string(l.LowestOn), From: string(l.From),
			}
		}
		if p := item.Projection; p != nil {
			projection := &api.CashProjection{Days: make([]api.CashDay, 0, len(p.Days)), Lowest: day(p.Lowest), CardPayments: make([]api.CashCardPayment, 0, len(p.Payments))}
			for _, v := range p.Days {
				projection.Days = append(projection.Days, day(v))
			}
			for _, v := range p.Payments {
				projection.CardPayments = append(projection.CardPayments, api.CashCardPayment{Account: v.Account, Date: string(v.Date), Amount: money(v.AmountCents)})
			}
			result.Projection = projection
		}
	}
	plain := make([]appcash.Account, 0, len(item.Accounts))
	for _, v := range item.Accounts {
		plain = append(plain, v.Account)
	}
	compare := inOrder(plain)
	accounts := slices.SortedStableFunc(slices.Values(item.Accounts), func(a, b appcash.AccountState) int { return compare(a.Account, b.Account) })
	for _, v := range accounts {
		result.Accounts = append(result.Accounts, accountStatus(v, item.Today))
	}
	for _, v := range item.SavedForBills {
		result.SavedForBills = append(result.SavedForBills, n.savedBill(v))
	}
	for _, v := range item.Breakdown {
		result.ChequingBreakdown = append(result.ChequingBreakdown, api.ChequingUse{Kind: string(v.Kind), Label: v.Label, Amount: money(v.AmountCents)})
	}
	for _, v := range item.Transfers {
		result.SuggestedTransfers = append(result.SuggestedTransfers, api.SuggestedTransfer{From: v.From, To: v.To, Amount: money(v.AmountCents), Costs: v.Costs, Back: v.Back})
	}
	orderNotices(result.Reasons, result.Accounts)
	orderNotices(result.Warnings, result.Accounts)
	for _, v := range item.Pays {
		result.Pays = append(result.Pays, api.CashPay{
			PaySourceID: v.IncomeSourceID, Source: v.Source, PayOn: string(v.PayOn), Date: string(v.Date), Amount: money(v.AmountCents),
			Received: v.Received, State: string(v.State), Counted: money(v.CountedCents), Waiting: v.Waiting,
		})
	}
	for _, v := range item.Costs {
		cost := api.CashCostItem{
			CostID: v.PlannedCostID, Name: v.Name, Kind: string(v.Kind), DueOn: string(v.DueOn), Date: string(v.Date), Amount: money(v.AmountCents), Status: string(v.Status),
			Paid: money(v.PaidCents), PaidOn: string(v.PaidOn), FromAccount: n.account(v.PaidFromAccountID), TransactionIDs: v.TransactionIDs, Matched: v.Matched, MoreComing: v.MoreComing,
			Rough: v.Varies, FromSavings: v.FromSavings, Counted: money(v.CountedCents),
		}
		if v.CoveredByBudgetCents != 0 {
			cost.CoveredByBudget = money(v.CoveredByBudgetCents)
		}
		result.PlannedCosts = append(result.PlannedCosts, cost)
	}
	for _, v := range item.BudgetLines {
		result.BudgetLines = append(result.BudgetLines, api.CashBudgetLine{
			HouseholdID: v.HouseholdID, Budget: v.Budget, Line: v.Line, Allocation: money(v.AllocationCents),
			Spent: money(v.SpentCents), Unspent: money(v.UnspentCents),
		})
	}
	return result
}
