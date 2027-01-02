// Package cash serves the cash use cases.
package cash

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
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
	Accounts(context.Context, int64) ([]appcash.AccountState, error)
	AddAccount(context.Context, int64, appcash.AccountInput) (appcash.Account, error)
	EditAccount(context.Context, int64, appcash.Ref, appcash.AccountPatch) (appcash.Account, error)
	CloseAccount(context.Context, int64, appcash.Ref, appcash.Date) (appcash.Account, error)
	CheckAccounts(context.Context, int64, []appcash.ReadingInput, appcash.When, string) ([]appcash.CheckResult, error)
	AcceptDifference(context.Context, int64, appcash.Ref, string, bool) (appcash.AccountState, error)
	ListReadings(context.Context, int64, appcash.Ref) (appcash.Account, []appcash.Reading, error)
	AddTransfer(context.Context, int64, appcash.TransferInput) (appcash.Moved, error)
	ListTransfers(context.Context, int64, *appcash.Ref) ([]appcash.Transfer, error)
	DeleteTransfer(context.Context, int64, int64) error
	ListIncomeSources(context.Context, int64) ([]appcash.IncomeSource, error)
	AddIncomeSource(context.Context, int64, appcash.IncomeSourceInput) (appcash.IncomeSource, error)
	EditIncomeSource(context.Context, int64, appcash.Ref, appcash.IncomeSourcePatch) error
	EndIncomeSource(context.Context, int64, appcash.Ref, appcash.Date) error

	Position(context.Context, int64, []int64, time.Time) (appcash.Position, error)

	EditPayroll(context.Context, int64, appcash.Ref, appcash.PayrollPatch) error
	NextPay(appcash.IncomeSource) *appcash.Payday
	ListPays(context.Context, int64, appcash.Ref, appcash.Date, appcash.Date) ([]appcash.Payday, error)
	LoadSchedule(context.Context, int64, appcash.Ref, []appcash.ScheduledPay) error
	ReceivePay(context.Context, int64, appcash.Ref, appcash.Date, int64, *int64, appcash.When) error
	UndoReceivePay(context.Context, int64, appcash.Ref, appcash.Date) error
	WaitForPay(context.Context, int64, appcash.Ref, appcash.Date) error

	ListPlannedCosts(context.Context, int64) ([]appcash.PlannedCost, error)
	AddPlannedCost(context.Context, int64, appcash.PlannedCostInput) (appcash.PlannedCost, error)
	EditPlannedCost(context.Context, int64, appcash.Ref, appcash.PlannedCostPatch) (appcash.PlannedCost, error)
	EndPlannedCost(context.Context, int64, appcash.Ref, appcash.Date) (appcash.PlannedCost, error)
	Recurring(context.Context, int64, []int64) ([]appcash.RecurringItem, error)
	Suggestions(context.Context, int64) ([]appcash.Suggestion, error)
	Dues(context.Context, int64, *appcash.Ref, appcash.Date) ([]appcash.CostItem, error)
	SkipOccurrence(context.Context, int64, appcash.Ref, appcash.Date) error
	ChangeOccurrence(context.Context, int64, appcash.Ref, appcash.Date, appcash.Date, *int64) error
	ResetOccurrence(context.Context, int64, appcash.Ref, appcash.Date) error
	LinkTransactions(context.Context, int64, appcash.Ref, appcash.Date, appcash.Link) error
	UnlinkTransactions(context.Context, int64, appcash.Ref, appcash.Date, []int64) error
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
	router.HandleFunc(http.MethodPatch, api.CashAccountPath, h.updateAccount)
	router.HandleFunc(http.MethodPost, api.CashAccountClosePath, h.closeAccount)
	router.HandleFunc(http.MethodPost, api.CashAccountAcceptPath, h.acceptDifference)
	router.HandleFunc(http.MethodGet, api.CashAccountHistoryPath, h.accountHistory)
	router.HandleFunc(http.MethodPost, api.CashAccountChecksPath, h.checkAccounts)
	router.HandleFunc(http.MethodGet, api.CashTransfersPath, h.listTransfers)
	router.HandleFunc(http.MethodPost, api.CashTransfersPath, h.addTransfer)
	router.HandleFunc(http.MethodDelete, api.CashTransferPath, h.deleteTransfer)
	router.HandleFunc(http.MethodGet, api.CashRecurringPath, h.recurring)
	router.HandleFunc(http.MethodGet, api.CashSuggestionsPath, h.suggestions)
	router.HandleFunc(http.MethodGet, api.CashPaySourcesPath, h.listPaySources)
	router.HandleFunc(http.MethodPost, api.CashPaySourcesPath, h.addPaySource)
	router.HandleFunc(http.MethodPatch, api.CashPaySourcePath, h.updatePaySource)
	router.HandleFunc(http.MethodPost, api.CashPaySourceEndPath, h.endPaySource)
	router.HandleFunc(http.MethodGet, api.CashPaySourcePayrollPath, h.getPayroll)
	router.HandleFunc(http.MethodPatch, api.CashPaySourcePayrollPath, h.updatePayroll)
	router.HandleFunc(http.MethodPost, api.CashPaySourceSchedulePath, h.loadSchedule)
	router.HandleFunc(http.MethodGet, api.CashPositionPath, h.position)
	router.HandleFunc(http.MethodGet, api.CashPaysPath, h.listPays)
	router.HandleFunc(http.MethodPost, api.CashPayReceivePath, h.receivePay)
	router.HandleFunc(http.MethodPost, api.CashPayUndoPath, h.undoPay)
	router.HandleFunc(http.MethodPost, api.CashPayWaitingPath, h.waitForPay)
	router.HandleFunc(http.MethodGet, api.CashCostsPath, h.listCosts)
	router.HandleFunc(http.MethodPost, api.CashCostsPath, h.addCost)
	router.HandleFunc(http.MethodPatch, api.CashCostPath, h.updateCost)
	router.HandleFunc(http.MethodPost, api.CashCostEndPath, h.endCost)
	router.HandleFunc(http.MethodGet, api.CashCostUpcomingPath, h.upcoming)
	router.HandleFunc(http.MethodPost, api.CashCostSkipPath, h.skipCost)
	router.HandleFunc(http.MethodPost, api.CashCostChangePath, h.changeCost)
	router.HandleFunc(http.MethodPost, api.CashCostLinkPath, h.linkCost)
	router.HandleFunc(http.MethodPost, api.CashCostUnlinkPath, h.unlinkCost)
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

func (h *Handler) pathID(w http.ResponseWriter, request *http.Request) (int64, bool) {
	id, err := httpapi.ParsePathID(request, "id")
	if err != nil {
		httpapi.WriteValidationError(w, err.Error())
		return 0, false
	}
	return id, true
}

func (h *Handler) pathDate(w http.ResponseWriter, request *http.Request) (appcash.Date, bool) {
	day, err := requiredDate("date", request.PathValue("date"))
	if err != nil {
		h.support.Fail(w, request, err)
		return "", false
	}
	return day, true
}

// optionalBody decodes a JSON body when one is present, leaving value untouched on an empty body.
func (h *Handler) optionalBody(w http.ResponseWriter, request *http.Request, value any) bool {
	if request.Body == nil {
		return true
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, request.Body, 1<<20))
	if err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			httpapi.WriteValidationError(w, "request body exceeds 1048576 bytes")
			return false
		}
		httpapi.WriteValidationError(w, "invalid JSON body: "+err.Error())
		return false
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return true
	}
	request.Body = io.NopCloser(bytes.NewReader(raw))
	return h.support.Decode(w, request, value)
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
	return api.CashSettings{
		CushionAmount: money(item.CushionCents), UpcomingCostsDays: item.UpcomingCostsDays, TransactionsStaleAfterDays: item.TransactionsStaleAfterDays,
		BankCheckEveryDays: item.BankCheckEveryDays, AutoSaveMinIntervalMonths: item.AutoSaveMinIntervalMonths, AutoSaveMinAmount: money(item.AutoSaveMinCents),
	}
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
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	var body api.UpdateCashSettingsRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	item, err := h.saveSettings(request.Context(), userID, body)
	h.reply(w, request, http.StatusOK, settings(item), err)
}

func (h *Handler) saveSettings(ctx context.Context, userID int64, body api.UpdateCashSettingsRequest) (appcash.Settings, error) {
	if body == (api.UpdateCashSettingsRequest{}) {
		return appcash.Settings{}, apperrors.Validation("give at least one of cushionAmount, upcomingCostsDays, transactionsStaleAfterDays, bankCheckEveryDays, autoSaveMinIntervalMonths or autoSaveMinAmount")
	}
	var cushion int64
	if body.CushionAmount != nil {
		var err error
		if cushion, err = parseMoney("cushionAmount", *body.CushionAmount); err != nil {
			return appcash.Settings{}, err
		}
	}
	var least int64
	if body.AutoSaveMinAmount != nil {
		var err error
		if least, err = parseMoney("autoSaveMinAmount", *body.AutoSaveMinAmount); err != nil {
			return appcash.Settings{}, err
		}
	}
	return h.service.ChangeSettings(ctx, userID, func(item *appcash.Settings) {
		if body.CushionAmount != nil {
			item.CushionCents = cushion
		}
		if body.UpcomingCostsDays != nil {
			item.UpcomingCostsDays = *body.UpcomingCostsDays
		}
		if body.TransactionsStaleAfterDays != nil {
			item.TransactionsStaleAfterDays = *body.TransactionsStaleAfterDays
		}
		if body.BankCheckEveryDays != nil {
			item.BankCheckEveryDays = *body.BankCheckEveryDays
		}
		if body.AutoSaveMinIntervalMonths != nil {
			item.AutoSaveMinIntervalMonths = *body.AutoSaveMinIntervalMonths
		}
		if body.AutoSaveMinAmount != nil {
			item.AutoSaveMinCents = least
		}
	})
}

func (h *Handler) setCheckpoint(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	var body api.SetCheckpointRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	through, err := requiredDate("completeThrough", body.CompleteThrough)
	if err == nil {
		err = h.service.SetCheckpoint(request.Context(), userID, through)
	}
	h.reply(w, request, http.StatusCreated, api.Checkpoint{CompleteThrough: string(through)}, err)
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
