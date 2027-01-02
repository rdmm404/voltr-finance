package cash

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"rdmm404/voltr-finance/internal/api"
	appcash "rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/patch"
	"rdmm404/voltr-finance/internal/httpapi"
)

func account(item appcash.Account) api.Account {
	return api.Account{
		ID: item.ID, Name: item.Name, Kind: string(item.Kind), PaymentDay: item.PaymentDay,
		ClosedOn: string(item.ClosedOn), PocketOf: item.Parent, PocketOfAccountID: item.ParentID,
	}
}

func reading(item appcash.Reading) api.AccountReading {
	return api.AccountReading{
		Kind: string(item.Kind), Amount: money(item.AmountCents), AsOf: item.AsOf,
		Accepted: optionalMoney(item.AdjustmentCents), Reason: item.Reason, Source: item.Source,
	}
}

func accountStatus(item appcash.AccountState, today appcash.Date) api.AccountStatus {
	result := api.AccountStatus{
		Account: account(item.Account), CheckDueOn: string(item.CheckDueOn),
		Difference: money(item.DifferenceCents), TransactionsSinceCheck: item.SinceCheck,
	}
	if item.Balance != nil {
		result.Balance = optionalMoney(&item.Balance.AmountCents)
		if item.PocketCents != 0 {
			rest := money(item.Balance.AmountCents - item.PocketCents)
			result.NotAssigned = &rest
		}
		if item.ShortCents != 0 {
			result.Short = optionalMoney(&item.ShortCents)
		}
	}
	if item.LastCheck != nil {
		last := reading(*item.LastCheck)
		result.LastCheck = &last
		result.DaysSinceCheck = appcash.DaysBetween(appcash.DateOf(item.LastCheck.AsOf), today)
	}
	return result
}

func notFoundAmong(what, name string, known []string) error {
	message := fmt.Sprintf("there is no %s named %q; ", what, name)
	if len(known) == 0 {
		message += "none exist yet, add one first"
	} else {
		message += "use one of: " + strings.Join(known, ", ")
	}
	return apperrors.NotFound(appcash.CodeNotFound, message, nil)
}

// accounts lists accounts in the order they are shown.
func (h *Handler) accounts(ctx context.Context, userID int64) ([]appcash.Account, error) {
	items, err := h.service.ListAccounts(ctx, userID)
	slices.SortStableFunc(items, inOrder(items))
	return items, err
}

func (h *Handler) listAccounts(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	result, err := h.listing(request.Context(), userID)
	h.reply(w, request, http.StatusOK, result, err)
}

// listing is every account with where it stands. Closed ones hold nothing.
func (h *Handler) listing(ctx context.Context, userID int64) ([]api.AccountStatus, error) {
	items, err := h.accounts(ctx, userID)
	if err != nil {
		return nil, err
	}
	states, err := h.service.Accounts(ctx, userID)
	if err != nil {
		return nil, err
	}
	result := make([]api.AccountStatus, 0, len(items))
	for _, item := range items {
		state := appcash.AccountState{Account: item}
		if i := slices.IndexFunc(states, func(s appcash.AccountState) bool { return s.ID == item.ID }); i >= 0 {
			state = states[i]
		}
		result = append(result, accountStatus(state, h.today()))
	}
	return result, nil
}

func (h *Handler) addAccount(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	var body api.CreateAccountRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	result, err := h.createAccount(request.Context(), userID, body)
	h.reply(w, request, http.StatusCreated, result, err)
}

func (h *Handler) createAccount(ctx context.Context, userID int64, body api.CreateAccountRequest) (api.AccountStatus, error) {
	input := appcash.AccountInput{Name: body.Name, Kind: appcash.AccountKind(body.Kind), PaymentDay: body.PaymentDay}
	if body.PocketOfAccountID != nil {
		if *body.PocketOfAccountID < 1 {
			return api.AccountStatus{}, apperrors.Validation("pocketOfAccountId must be a positive integer")
		}
		input.PocketOf = &appcash.Ref{ID: *body.PocketOfAccountID}
	}
	switch {
	case body.Balance != nil:
		cents, err := parseMoney("balance", *body.Balance)
		if err != nil {
			return api.AccountStatus{}, err
		}
		input.OpeningCents, input.OpenedAt = &cents, h.asOf(body.AsOf)
	case body.AsOf != nil:
		return api.AccountStatus{}, apperrors.Validation("asOf says when the balance was read; give the balance too")
	}
	created, err := h.service.AddAccount(ctx, userID, input)
	if err != nil {
		return api.AccountStatus{}, err
	}
	states, err := h.service.Accounts(ctx, userID)
	if err != nil {
		return api.AccountStatus{}, err
	}
	state := appcash.AccountState{Account: created}
	if i := slices.IndexFunc(states, func(s appcash.AccountState) bool { return s.ID == created.ID }); i >= 0 {
		state = states[i]
	}
	return accountStatus(state, h.today()), nil
}

func (h *Handler) updateAccount(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	id, ok := h.pathID(w, request)
	if !ok {
		return
	}
	var body api.UpdateAccountRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	if body.Name == nil && body.PaymentDay == nil {
		h.support.Fail(w, request, apperrors.Validation("give a name, a paymentDay or both"))
		return
	}
	var edit appcash.AccountPatch
	if body.Name != nil {
		edit.Name = patch.Set(*body.Name)
	}
	if body.PaymentDay != nil {
		edit.PaymentDay = patch.Set(*body.PaymentDay)
	}
	item, err := h.service.EditAccount(request.Context(), userID, appcash.Ref{ID: id}, edit)
	h.reply(w, request, http.StatusOK, account(item), err)
}

func (h *Handler) closeAccount(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	id, ok := h.pathID(w, request)
	if !ok {
		return
	}
	var body api.CloseAccountRequest
	if !h.optionalBody(w, request, &body) {
		return
	}
	var item appcash.Account
	on, err := date("closedOn", body.ClosedOn)
	if err == nil {
		item, err = h.service.CloseAccount(request.Context(), userID, appcash.Ref{ID: id}, on)
	}
	h.reply(w, request, http.StatusOK, account(item), err)
}

// asOf is when a balance was read. A bare date is that day's noon, or now while
// it is still today.
func (h *Handler) asOf(at *time.Time) appcash.When {
	if at == nil {
		return appcash.When{At: h.now()}
	}
	if day, ok := httpapi.BareDate(*at); ok {
		if day == h.today() {
			return appcash.When{At: h.now()}
		}
		return appcash.When{At: appcash.Noon(day)}
	}
	return appcash.When{At: *at}
}

func (h *Handler) checkAccounts(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	var body api.CheckAccountsRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	result, err := h.check(request.Context(), userID, body)
	h.reply(w, request, http.StatusCreated, result, err)
}

func (h *Handler) check(ctx context.Context, userID int64, body api.CheckAccountsRequest) ([]api.CheckedAccount, error) {
	inputs := make([]appcash.ReadingInput, 0, len(body.Balances))
	for _, entry := range body.Balances {
		if entry.AccountID < 1 {
			return nil, apperrors.Validation("accountId must be a positive integer")
		}
		cents, err := parseMoney(fmt.Sprintf("amount for account %d", entry.AccountID), entry.Amount)
		if err != nil {
			return nil, err
		}
		inputs = append(inputs, appcash.ReadingInput{Account: appcash.Ref{ID: entry.AccountID}, AmountCents: cents})
	}
	items, err := h.service.CheckAccounts(ctx, userID, inputs, h.asOf(body.AsOf), "manual")
	if err != nil {
		return nil, err
	}
	result := make([]api.CheckedAccount, 0, len(items))
	for _, item := range items {
		result = append(result, api.CheckedAccount{Result: string(item.Kind), AccountStatus: accountStatus(item.Account, h.today())})
	}
	return result, nil
}

func (h *Handler) acceptDifference(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	id, ok := h.pathID(w, request)
	if !ok {
		return
	}
	var body api.AcceptDifferenceRequest
	if !h.optionalBody(w, request, &body) {
		return
	}
	item, err := h.service.AcceptDifference(request.Context(), userID, appcash.Ref{ID: id}, body.Reason, body.Undo)
	h.reply(w, request, http.StatusOK, accountStatus(item, h.today()), err)
}

func (h *Handler) accountHistory(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	id, ok := h.pathID(w, request)
	if !ok {
		return
	}
	account, items, err := h.service.ListReadings(request.Context(), userID, appcash.Ref{ID: id})
	if err != nil {
		h.support.Fail(w, request, err)
		return
	}
	result := api.AccountHistory{AccountID: account.ID, Account: account.FullName(), Readings: make([]api.AccountReading, 0, len(items))}
	for _, item := range items {
		result.Readings = append(result.Readings, reading(item))
	}
	httpapi.WriteJSON(w, http.StatusOK, result)
}

// ---- transfers ----

func transfer(item appcash.Transfer, accounts map[int64]string) api.Transfer {
	return api.Transfer{
		ID: item.ID, FromAccountID: item.FromAccountID, ToAccountID: item.ToAccountID,
		From: accounts[item.FromAccountID], To: accounts[item.ToAccountID], Amount: money(item.AmountCents),
		On: string(appcash.DateOf(item.At)), At: appcash.Exact(item.At), Notes: item.Notes,
	}
}

func (h *Handler) accountNames(ctx context.Context, userID int64) (map[int64]string, error) {
	items, err := h.service.ListAccounts(ctx, userID)
	return appcash.Names(items), err
}

func (h *Handler) listTransfers(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	accountID, err := httpapi.QueryInt64(request, "accountId")
	if err != nil {
		httpapi.WriteValidationError(w, err.Error())
		return
	}
	ctx := request.Context()
	var ref *appcash.Ref
	if accountID != nil {
		ref = &appcash.Ref{ID: *accountID}
	}
	items, err := h.service.ListTransfers(ctx, userID, ref)
	if err != nil {
		h.support.Fail(w, request, err)
		return
	}
	names, err := h.accountNames(ctx, userID)
	result := make([]api.Transfer, 0, len(items))
	for _, item := range items {
		result = append(result, transfer(item, names))
	}
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) addTransfer(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	var body api.CreateTransferRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	result, err := h.createTransfer(request.Context(), userID, body)
	status := http.StatusCreated
	if body.Preview {
		status = http.StatusOK
	}
	h.reply(w, request, status, result, err)
}

func (h *Handler) createTransfer(ctx context.Context, userID int64, body api.CreateTransferRequest) (api.AddedTransfer, error) {
	if body.FromAccountID < 1 {
		return api.AddedTransfer{}, apperrors.Validation("fromAccountId must be a positive integer")
	}
	if body.ToAccountID < 1 {
		return api.AddedTransfer{}, apperrors.Validation("toAccountId must be a positive integer")
	}
	if err := h.requireMember(ctx, userID, body.HouseholdIDs); err != nil {
		return api.AddedTransfer{}, err
	}
	cents, err := parseMoney("amount", body.Amount)
	if err != nil {
		return api.AddedTransfer{}, err
	}
	at, err := when(body.On, body.At)
	if err != nil {
		return api.AddedTransfer{}, err
	}
	item, err := h.service.AddTransfer(ctx, userID, appcash.TransferInput{
		From: appcash.Ref{ID: body.FromAccountID}, To: appcash.Ref{ID: body.ToAccountID}, AmountCents: cents, When: at, Notes: body.Notes,
		HouseholdIDs: body.HouseholdIDs, Preview: body.Preview,
	})
	if err != nil {
		return api.AddedTransfer{}, err
	}
	names, err := h.accountNames(ctx, userID)
	result := api.AddedTransfer{Transfer: transfer(item.Transfer, names), Logged: item.Saved}
	if e := item.Effect; e != nil {
		result.Pocket = &api.PocketEffect{PocketID: e.PocketID, Name: names[e.PocketID], NextMonth: month(e.Next), Before: pocketSide(e.Before), After: pocketSide(e.After)}
	}
	return result, err
}

func pocketSide(s appcash.PocketSide) api.PocketSide {
	return api.PocketSide{
		In: money(s.InCents), Held: money(s.HeldCents), NextShare: money(s.ShareCents),
		FreeToSpend: optionalMoney(s.FreeCents), NextMonthLeft: optionalMoney(s.LeftCents),
	}
}

func (h *Handler) deleteTransfer(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	id, ok := h.pathID(w, request)
	if !ok {
		return
	}
	err := h.service.DeleteTransfer(request.Context(), userID, id)
	h.reply(w, request, http.StatusOK, api.DeletedTransfer{ID: id}, err)
}
