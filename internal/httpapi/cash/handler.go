// Package cash serves the cash use cases.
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
	appcategories "rdmm404/voltr-finance/internal/app/categories"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	apphouseholds "rdmm404/voltr-finance/internal/app/households"
	"rdmm404/voltr-finance/internal/httpapi"
)

type Service interface {
	Settings(context.Context, int64) (appcash.Settings, error)
	ChangeSettings(context.Context, int64, func(*appcash.Settings)) (appcash.Settings, error)
	SetCheckpoint(context.Context, int64, appcash.Date) error
	ListAccounts(context.Context, int64) ([]appcash.Account, error)
	AddAccount(context.Context, int64, string, appcash.AccountKind) (appcash.Account, error)
	RenameAccount(context.Context, int64, appcash.Ref, string) error
	CloseAccount(context.Context, int64, appcash.Ref, appcash.Date) error
	RecordBalances(context.Context, int64, []appcash.BalanceInput, appcash.When, string) error
	ListBalances(context.Context, int64, appcash.Ref) ([]appcash.Balance, error)
	ListIncomeSources(context.Context, int64) ([]appcash.IncomeSource, error)
	AddIncomeSource(context.Context, int64, appcash.IncomeSourceInput) (appcash.IncomeSource, error)
	EditIncomeSource(context.Context, int64, appcash.Ref, appcash.IncomeSourcePatch) error
	EndIncomeSource(context.Context, int64, appcash.Ref, appcash.Date) error
	AddSetAsideRule(context.Context, int64, appcash.Ref, appcash.SetAsideRule) (appcash.SetAsideRule, error)
	EndSetAsideRule(context.Context, int64, int64, appcash.Date) error
	ListSetAsideRules(context.Context, int64, appcash.Ref) ([]appcash.SetAsideRule, error)

	Position(context.Context, int64, []int64, time.Time) (appcash.Position, error)

	ListPaycheques(context.Context, int64, appcash.Ref, appcash.Date, appcash.Date) ([]appcash.Paycheque, error)
	LoadSchedule(context.Context, int64, appcash.Ref, []appcash.ScheduledPay) error
	ReceivePay(context.Context, int64, appcash.Ref, appcash.Date, int64, appcash.When) error
	UndoReceivePay(context.Context, int64, appcash.Ref, appcash.Date) error
	WaitForPay(context.Context, int64, appcash.Ref, appcash.Date) error
	ChooseSetAside(context.Context, int64, appcash.Ref, appcash.Date, *int64) error
	MarkSetAsideMoved(context.Context, int64, appcash.Ref, appcash.Date, *appcash.When) error

	ListPlannedCosts(context.Context, int64) ([]appcash.PlannedCost, error)
	AddPlannedCost(context.Context, int64, appcash.PlannedCostInput) (appcash.PlannedCost, error)
	EditPlannedCost(context.Context, int64, appcash.Ref, appcash.PlannedCostPatch) error
	EndPlannedCost(context.Context, int64, appcash.Ref, appcash.Date) error
	ListOccurrences(context.Context, int64, appcash.Ref, appcash.Date) ([]appcash.Occurrence, error)
	PayOccurrence(context.Context, int64, appcash.Ref, appcash.Date, appcash.Payment) error
	SkipOccurrence(context.Context, int64, appcash.Ref, appcash.Date) error
	ChangeOccurrence(context.Context, int64, appcash.Ref, appcash.Date, appcash.Date, *int64) error
	ResetOccurrence(context.Context, int64, appcash.Ref, appcash.Date) error
	LinkTransaction(context.Context, int64, appcash.Ref, appcash.Date, int64) error
	UndoOccurrence(context.Context, int64, appcash.Ref, appcash.Date) error
}

// Categories resolves the codes planned costs are written and shown with.
type Categories interface {
	List(context.Context, bool) ([]appcategories.Category, error)
}

var _ Service = (*appcash.Service)(nil)

// Households says who belongs to a household whose budget is asked for.
type Households interface {
	ListUsers(context.Context, int64) ([]apphouseholds.User, error)
}

type Handler struct {
	households Households
	service    Service
	categories Categories
	now        func() time.Time
	support    *httpapi.HandlerSupport
}

func New(service Service, categories Categories, households Households, now func() time.Time, support ...*httpapi.HandlerSupport) *Handler {
	return &Handler{service: service, categories: categories, households: households, now: now, support: httpapi.HandlerSupportOrDefault(support...)}
}

func (h *Handler) Register(router *httpapi.Router) {
	router.HandleFunc(http.MethodGet, api.CashSettingsPath, h.getSettings)
	router.HandleFunc(http.MethodPatch, api.CashSettingsPath, h.updateSettings)
	router.HandleFunc(http.MethodPost, api.CashCheckpointsPath, h.setCheckpoint)
	router.HandleFunc(http.MethodGet, api.CashAccountsPath, h.listAccounts)
	router.HandleFunc(http.MethodPost, api.CashAccountsPath, h.addAccount)
	router.HandleFunc(http.MethodPatch, api.CashAccountsPath, h.renameAccount)
	router.HandleFunc(http.MethodPost, api.CashAccountClosePath, h.closeAccount)
	router.HandleFunc(http.MethodGet, api.CashBalancesPath, h.listBalances)
	router.HandleFunc(http.MethodPost, api.CashBalancesPath, h.recordBalances)
	router.HandleFunc(http.MethodGet, api.CashPaySourcesPath, h.listPaySources)
	router.HandleFunc(http.MethodPost, api.CashPaySourcesPath, h.addPaySource)
	router.HandleFunc(http.MethodPatch, api.CashPaySourcesPath, h.updatePaySource)
	router.HandleFunc(http.MethodPost, api.CashPaySourceEndPath, h.endPaySource)
	router.HandleFunc(http.MethodGet, api.CashPayRulesPath, h.listPayRules)
	router.HandleFunc(http.MethodPost, api.CashPayRulesPath, h.addPayRule)
	router.HandleFunc(http.MethodPost, api.CashPayRuleEndPath, h.endPayRule)
	router.HandleFunc(http.MethodGet, api.CashPositionPath, h.position)
	router.HandleFunc(http.MethodGet, api.CashPaysPath, h.listPays)
	router.HandleFunc(http.MethodPost, api.CashPaySchedulePath, h.loadSchedule)
	router.HandleFunc(http.MethodPost, api.CashPayReceivePath, h.receivePay)
	router.HandleFunc(http.MethodPost, api.CashPayUndoPath, h.undoPay)
	router.HandleFunc(http.MethodPost, api.CashPayWaitingPath, h.waitForPay)
	router.HandleFunc(http.MethodPost, api.CashPaySetAsidePath, h.setAside)
	router.HandleFunc(http.MethodPost, api.CashPayMovedPath, h.setAsideMoved)
	router.HandleFunc(http.MethodGet, api.CashCostsPath, h.listCosts)
	router.HandleFunc(http.MethodPost, api.CashCostsPath, h.addCost)
	router.HandleFunc(http.MethodPatch, api.CashCostsPath, h.updateCost)
	router.HandleFunc(http.MethodPost, api.CashCostEndPath, h.endCost)
	router.HandleFunc(http.MethodGet, api.CashCostUpcomingPath, h.upcoming)
	router.HandleFunc(http.MethodPost, api.CashCostPayPath, h.payCost)
	router.HandleFunc(http.MethodPost, api.CashCostSkipPath, h.skipCost)
	router.HandleFunc(http.MethodPost, api.CashCostChangePath, h.changeCost)
	router.HandleFunc(http.MethodPost, api.CashCostLinkPath, h.linkCost)
	router.HandleFunc(http.MethodPost, api.CashCostUndoPath, h.undoCost)
}

// reply writes the value, or the error if there is one.
func (h *Handler) reply(w http.ResponseWriter, request *http.Request, status int, value any, err error) {
	if err != nil {
		h.support.Fail(w, request, err)
		return
	}
	httpapi.WriteJSON(w, status, value)
}

func requireUser(userID int64) error {
	if userID < 1 {
		return apperrors.Validation("userId is required")
	}
	return nil
}

func (h *Handler) queryUser(w http.ResponseWriter, request *http.Request) (int64, bool) {
	userID, err := httpapi.QueryInt64(request, "userId")
	if err != nil {
		httpapi.WriteValidationError(w, err.Error())
		return 0, false
	}
	if userID == nil {
		httpapi.WriteValidationError(w, "userId is required")
		return 0, false
	}
	return *userID, true
}

// body decodes a write and checks who it is for.
func (h *Handler) body(w http.ResponseWriter, request *http.Request, value any, userID *int64) bool {
	if !h.support.Decode(w, request, value) {
		return false
	}
	if err := requireUser(*userID); err != nil {
		h.support.Fail(w, request, err)
		return false
	}
	return true
}

func (h *Handler) today() appcash.Date { return appcash.DateOf(h.now()) }

func date(field, value string) (appcash.Date, error) {
	if value != "" && !appcash.Date(value).Valid() {
		return "", apperrors.Validation(fmt.Sprintf("%s must be a date like 2026-01-31; got %q", field, value))
	}
	return appcash.Date(value), nil
}

func requiredDate(field, value string) (appcash.Date, error) {
	if value == "" {
		return "", apperrors.Validation(field + " is required (YYYY-MM-DD)")
	}
	return date(field, value)
}

// ---- settings and checkpoint ----

func settings(item appcash.Settings) api.CashSettings {
	return api.CashSettings{Cushion: money(item.CushionCents), HorizonDays: item.HorizonDays, MaxAgeDays: item.MaxAgeDays}
}

func (h *Handler) getSettings(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	item, err := h.service.Settings(request.Context(), userID)
	h.reply(w, request, http.StatusOK, settings(item), err)
}

func (h *Handler) updateSettings(w http.ResponseWriter, request *http.Request) {
	var body api.UpdateCashSettingsRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	item, err := h.saveSettings(request.Context(), body)
	h.reply(w, request, http.StatusOK, settings(item), err)
}

func (h *Handler) saveSettings(ctx context.Context, body api.UpdateCashSettingsRequest) (appcash.Settings, error) {
	if body.Cushion == nil && body.HorizonDays == nil && body.MaxAgeDays == nil {
		return appcash.Settings{}, apperrors.Validation("give at least one of cushion, horizonDays or maxAgeDays")
	}
	var cushion int64
	if body.Cushion != nil {
		var err error
		if cushion, err = parseMoney("cushion", *body.Cushion); err != nil {
			return appcash.Settings{}, err
		}
	}
	return h.service.ChangeSettings(ctx, body.UserID, func(item *appcash.Settings) {
		if body.Cushion != nil {
			item.CushionCents = cushion
		}
		if body.HorizonDays != nil {
			item.HorizonDays = *body.HorizonDays
		}
		if body.MaxAgeDays != nil {
			item.MaxAgeDays = *body.MaxAgeDays
		}
	})
}

func (h *Handler) setCheckpoint(w http.ResponseWriter, request *http.Request) {
	var body api.SetCheckpointRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	through, err := requiredDate("completeThrough", body.CompleteThrough)
	if err == nil {
		err = h.service.SetCheckpoint(request.Context(), body.UserID, through)
	}
	h.reply(w, request, http.StatusCreated, api.Checkpoint{CompleteThrough: string(through)}, err)
}

// ---- accounts and balances ----

func account(item appcash.Account) api.Account {
	return api.Account{ID: item.ID, Name: item.Name, Kind: string(item.Kind), ClosedOn: string(item.ClosedOn)}
}

func findAccount(items []appcash.Account, name string) (appcash.Account, bool) {
	for _, item := range items {
		if strings.EqualFold(item.Name, strings.TrimSpace(name)) {
			return item, true
		}
	}
	return appcash.Account{}, false
}

// unknownAccount replaces "account was not found" with the names that would work.
func (h *Handler) unknownAccount(ctx context.Context, userID int64, err error, names ...string) error {
	if apperrors.CodeOf(err) != appcash.CodeNotFound {
		return err
	}
	items, listErr := h.accounts(ctx, userID)
	if listErr != nil {
		return err
	}
	known := make([]string, 0, len(items))
	for _, item := range items {
		if item.ClosedOn == "" {
			known = append(known, item.Name)
		}
	}
	for _, name := range names {
		if _, ok := findAccount(items, name); !ok {
			return notFoundAmong("account", name, known)
		}
	}
	return err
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
	slices.SortStableFunc(items, compareAccounts)
	return items, err
}

// accountNamed reads an account back after a write.
func (h *Handler) accountNamed(ctx context.Context, userID int64, name string) (api.Account, error) {
	items, err := h.service.ListAccounts(ctx, userID)
	if err != nil {
		return api.Account{}, err
	}
	item, ok := findAccount(items, name)
	if !ok {
		return api.Account{}, apperrors.Internal(fmt.Errorf("account missing after write"))
	}
	return account(item), nil
}

func (h *Handler) listAccounts(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	result, err := h.listing(request.Context(), userID)
	h.reply(w, request, http.StatusOK, result, err)
}

// listing is every account with its latest balance.
func (h *Handler) listing(ctx context.Context, userID int64) ([]api.AccountWithBalance, error) {
	items, err := h.accounts(ctx, userID)
	if err != nil {
		return nil, err
	}
	result := make([]api.AccountWithBalance, 0, len(items))
	for _, item := range items {
		entry := api.AccountWithBalance{Account: account(item)}
		balances, err := h.service.ListBalances(ctx, userID, appcash.Ref{ID: item.ID})
		if err != nil {
			return nil, err
		}
		if len(balances) > 0 {
			entry.Balance = cashBalance(balances[0], h.today())
		}
		result = append(result, entry)
	}
	return result, nil
}

func (h *Handler) addAccount(w http.ResponseWriter, request *http.Request) {
	var body api.CreateAccountRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	item, err := h.service.AddAccount(request.Context(), body.UserID, body.Name, appcash.AccountKind(body.Kind))
	h.reply(w, request, http.StatusCreated, account(item), err)
}

func (h *Handler) renameAccount(w http.ResponseWriter, request *http.Request) {
	var body api.RenameAccountRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	ctx := request.Context()
	var result api.Account
	err := h.service.RenameAccount(ctx, body.UserID, appcash.Ref{Name: body.Account}, body.Name)
	if err == nil {
		result, err = h.accountNamed(ctx, body.UserID, body.Name)
	} else {
		err = h.unknownAccount(ctx, body.UserID, err, body.Account)
	}
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) closeAccount(w http.ResponseWriter, request *http.Request) {
	var body api.CloseAccountRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	ctx := request.Context()
	var result api.Account
	on, err := date("closedOn", body.ClosedOn)
	if err == nil {
		err = h.service.CloseAccount(ctx, body.UserID, appcash.Ref{Name: body.Account}, on)
		if err != nil {
			err = h.unknownAccount(ctx, body.UserID, err, body.Account)
		} else {
			result, err = h.accountNamed(ctx, body.UserID, body.Account)
		}
	}
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) recordBalances(w http.ResponseWriter, request *http.Request) {
	var body api.RecordBalancesRequest
	if !h.body(w, request, &body, &body.UserID) {
		return
	}
	result, err := h.record(request.Context(), body)
	h.reply(w, request, http.StatusCreated, result, err)
}

func (h *Handler) record(ctx context.Context, body api.RecordBalancesRequest) (api.RecordedBalances, error) {
	// The instant is fixed here so the response can repeat exactly what was stored.
	result := api.RecordedBalances{AsOf: h.now(), Balances: []api.BalanceEntry{}}
	if body.AsOf != nil {
		result.AsOf = *body.AsOf
		// A bare date is read as that day's noon, or as now while it is still today.
		if day, ok := httpapi.BareDate(*body.AsOf); ok {
			result.AsOf = appcash.Noon(day)
			if day == h.today() {
				result.AsOf = h.now()
			}
		}
	}
	inputs := make([]appcash.BalanceInput, 0, len(body.Balances))
	names := make([]string, 0, len(body.Balances))
	for _, entry := range body.Balances {
		cents, err := parseMoney("amount for "+entry.Account, entry.Amount)
		if err != nil {
			return result, err
		}
		inputs = append(inputs, appcash.BalanceInput{Account: appcash.Ref{Name: entry.Account}, AmountCents: cents})
		names = append(names, entry.Account)
		result.Balances = append(result.Balances, api.BalanceEntry{Account: entry.Account, Amount: money(cents)})
	}
	if err := h.service.RecordBalances(ctx, body.UserID, inputs, appcash.When{At: result.AsOf}, "manual"); err != nil {
		return result, h.unknownAccount(ctx, body.UserID, err, names...)
	}
	items, err := h.service.ListAccounts(ctx, body.UserID)
	if err != nil {
		return result, err
	}
	for i := range result.Balances {
		if item, ok := findAccount(items, result.Balances[i].Account); ok {
			result.Balances[i].Account = item.Name
		}
	}
	return result, nil
}

func (h *Handler) listBalances(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	ctx := request.Context()
	name := request.URL.Query().Get("account")
	if name == "" {
		httpapi.WriteValidationError(w, "account is required")
		return
	}
	items, err := h.service.ListBalances(ctx, userID, appcash.Ref{Name: name})
	if err != nil {
		h.support.Fail(w, request, h.unknownAccount(ctx, userID, err, name))
		return
	}
	result := api.BalanceHistory{Account: name, Balances: make([]api.BalanceRecord, 0, len(items))}
	for _, item := range items {
		result.Balances = append(result.Balances, api.BalanceRecord{Amount: money(item.AmountCents), AsOf: item.AsOf, Source: item.Source})
	}
	httpapi.WriteJSON(w, http.StatusOK, result)
}

// when builds a mark's time, keeping "that day" and "that instant" apart.
func when(on string, at *time.Time) (appcash.When, error) {
	if on != "" && at != nil {
		return appcash.When{}, apperrors.Validation("give on (a day) or at (an exact time), not both")
	}
	day, err := date("on", on)
	result := appcash.When{On: day}
	if at != nil {
		if bare, ok := httpapi.BareDate(*at); ok {
			result.On = bare
		} else {
			result.At = *at
		}
	}
	return result, err
}
