package restclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"rdmm404/voltr-finance/internal/api"
)

func cashQuery(userID int64) url.Values {
	return url.Values{"userId": []string{strconv.FormatInt(userID, 10)}}
}

func replaceDate(pattern string, id int64, date string) string {
	return strings.Replace(replace(pattern, "{id}", id), "{date}", url.PathEscape(date), 1)
}

// send performs a request and decodes its response.
func send[T any](ctx context.Context, c *Client, method, path string, query url.Values, input any) (T, error) {
	var response T
	err := c.do(ctx, method, path, query, input, &response)
	return response, err
}

func (c *Client) GetCashSettings(ctx context.Context, userID int64) (api.CashSettings, error) {
	return send[api.CashSettings](ctx, c, http.MethodGet, api.CashSettingsPath, cashQuery(userID), nil)
}

func (c *Client) UpdateCashSettings(ctx context.Context, userID int64, input api.UpdateCashSettingsRequest) (api.CashSettings, error) {
	return send[api.CashSettings](ctx, c, http.MethodPatch, api.CashSettingsPath, cashQuery(userID), input)
}

func (c *Client) SetCheckpoint(ctx context.Context, userID int64, input api.SetCheckpointRequest) (api.Checkpoint, error) {
	return send[api.Checkpoint](ctx, c, http.MethodPost, api.CashCheckpointsPath, cashQuery(userID), input)
}

func (c *Client) ListAccounts(ctx context.Context, userID int64) ([]api.AccountStatus, error) {
	return send[[]api.AccountStatus](ctx, c, http.MethodGet, api.CashAccountsPath, cashQuery(userID), nil)
}

func (c *Client) CreateAccount(ctx context.Context, userID int64, input api.CreateAccountRequest) (api.AccountStatus, error) {
	return send[api.AccountStatus](ctx, c, http.MethodPost, api.CashAccountsPath, cashQuery(userID), input)
}

func (c *Client) UpdateAccount(ctx context.Context, userID, accountID int64, input api.UpdateAccountRequest) (api.Account, error) {
	return send[api.Account](ctx, c, http.MethodPatch, replace(api.CashAccountPath, "{id}", accountID), cashQuery(userID), input)
}

func (c *Client) CloseAccount(ctx context.Context, userID, accountID int64, input api.CloseAccountRequest) (api.Account, error) {
	return send[api.Account](ctx, c, http.MethodPost, replace(api.CashAccountClosePath, "{id}", accountID), cashQuery(userID), input)
}

func (c *Client) CheckAccounts(ctx context.Context, userID int64, input api.CheckAccountsRequest) ([]api.CheckedAccount, error) {
	return send[[]api.CheckedAccount](ctx, c, http.MethodPost, api.CashAccountChecksPath, cashQuery(userID), input)
}

func (c *Client) AcceptDifference(ctx context.Context, userID, accountID int64, input api.AcceptDifferenceRequest) (api.AccountStatus, error) {
	return send[api.AccountStatus](ctx, c, http.MethodPost, replace(api.CashAccountAcceptPath, "{id}", accountID), cashQuery(userID), input)
}

func (c *Client) GetAccountHistory(ctx context.Context, userID, accountID int64) (api.AccountHistory, error) {
	return send[api.AccountHistory](ctx, c, http.MethodGet, replace(api.CashAccountHistoryPath, "{id}", accountID), cashQuery(userID), nil)
}

// ListTransfers takes a nil accountID for all accounts.
func (c *Client) ListTransfers(ctx context.Context, userID int64, accountID *int64) ([]api.Transfer, error) {
	query := cashQuery(userID)
	setInt64(query, "accountId", accountID)
	return send[[]api.Transfer](ctx, c, http.MethodGet, api.CashTransfersPath, query, nil)
}

func (c *Client) CreateTransfer(ctx context.Context, userID int64, input api.CreateTransferRequest) (api.AddedTransfer, error) {
	return send[api.AddedTransfer](ctx, c, http.MethodPost, api.CashTransfersPath, cashQuery(userID), input)
}

func (c *Client) DeleteTransfer(ctx context.Context, userID, transferID int64) (api.DeletedTransfer, error) {
	return send[api.DeletedTransfer](ctx, c, http.MethodDelete, replace(api.CashTransferPath, "{id}", transferID), cashQuery(userID), nil)
}

func (c *Client) ListRecurring(ctx context.Context, userID int64, householdIDs []int64) (api.RecurringPayments, error) {
	query := cashQuery(userID)
	for _, id := range householdIDs {
		query.Add("householdId", strconv.FormatInt(id, 10))
	}
	return send[api.RecurringPayments](ctx, c, http.MethodGet, api.CashRecurringPath, query, nil)
}

func (c *Client) SuggestRecurring(ctx context.Context, userID int64) ([]api.SuggestedPayment, error) {
	return send[[]api.SuggestedPayment](ctx, c, http.MethodGet, api.CashSuggestionsPath, cashQuery(userID), nil)
}

func (c *Client) ListPaySources(ctx context.Context, userID int64) ([]api.PaySource, error) {
	return send[[]api.PaySource](ctx, c, http.MethodGet, api.CashPaySourcesPath, cashQuery(userID), nil)
}

func (c *Client) CreatePaySource(ctx context.Context, userID int64, input api.CreatePaySourceRequest) (api.PaySource, error) {
	return send[api.PaySource](ctx, c, http.MethodPost, api.CashPaySourcesPath, cashQuery(userID), input)
}

func (c *Client) UpdatePaySource(ctx context.Context, userID, sourceID int64, input api.UpdatePaySourceRequest) (api.PaySource, error) {
	return send[api.PaySource](ctx, c, http.MethodPatch, replace(api.CashPaySourcePath, "{id}", sourceID), cashQuery(userID), input)
}

func (c *Client) EndPaySource(ctx context.Context, userID, sourceID int64, input api.EndPaySourceRequest) (api.PaySource, error) {
	return send[api.PaySource](ctx, c, http.MethodPost, replace(api.CashPaySourceEndPath, "{id}", sourceID), cashQuery(userID), input)
}

func (c *Client) GetCashPosition(ctx context.Context, userID int64, householdIDs []int64, projection bool) (api.CashPosition, error) {
	query := cashQuery(userID)
	for _, id := range householdIDs {
		query.Add("householdId", strconv.FormatInt(id, 10))
	}
	if projection {
		query.Set("projection", "true")
	}
	return send[api.CashPosition](ctx, c, http.MethodGet, api.CashPositionPath, query, nil)
}

func (c *Client) GetPayroll(ctx context.Context, userID, sourceID int64) (api.Payroll, error) {
	return send[api.Payroll](ctx, c, http.MethodGet, replace(api.CashPaySourcePayrollPath, "{id}", sourceID), cashQuery(userID), nil)
}

func (c *Client) UpdatePayroll(ctx context.Context, userID, sourceID int64, input api.UpdatePayrollRequest) (api.Payroll, error) {
	return send[api.Payroll](ctx, c, http.MethodPatch, replace(api.CashPaySourcePayrollPath, "{id}", sourceID), cashQuery(userID), input)
}

func (c *Client) ListPays(ctx context.Context, input api.ListPaysQuery) ([]api.Pay, error) {
	query := cashQuery(input.UserID)
	setInt64(query, "paySourceId", input.PaySourceID)
	if input.From != "" {
		query.Set("from", input.From)
	}
	if input.To != "" {
		query.Set("to", input.To)
	}
	return send[[]api.Pay](ctx, c, http.MethodGet, api.CashPaysPath, query, nil)
}

func (c *Client) LoadPaySchedule(ctx context.Context, userID, sourceID int64, input api.LoadPayScheduleRequest) (api.LoadedPaySchedule, error) {
	return send[api.LoadedPaySchedule](ctx, c, http.MethodPost, replace(api.CashPaySourceSchedulePath, "{id}", sourceID), cashQuery(userID), input)
}

func (c *Client) ReceivePay(ctx context.Context, userID, sourceID int64, date string, input api.ReceivePayRequest) (api.Pay, error) {
	return send[api.Pay](ctx, c, http.MethodPost, replaceDate(api.CashPayReceivePath, sourceID, date), cashQuery(userID), input)
}

func (c *Client) WaitForPay(ctx context.Context, userID, sourceID int64, date string) (api.Pay, error) {
	return send[api.Pay](ctx, c, http.MethodPost, replaceDate(api.CashPayWaitingPath, sourceID, date), cashQuery(userID), nil)
}

func (c *Client) UndoReceivePay(ctx context.Context, userID, sourceID int64, date string) (api.Pay, error) {
	return send[api.Pay](ctx, c, http.MethodPost, replaceDate(api.CashPayUndoPath, sourceID, date), cashQuery(userID), nil)
}

func (c *Client) ListPlannedCosts(ctx context.Context, userID int64) ([]api.PlannedCost, error) {
	return send[[]api.PlannedCost](ctx, c, http.MethodGet, api.CashCostsPath, cashQuery(userID), nil)
}

func (c *Client) CreatePlannedCost(ctx context.Context, userID int64, input api.CreatePlannedCostRequest) (api.PlannedCost, error) {
	return send[api.PlannedCost](ctx, c, http.MethodPost, api.CashCostsPath, cashQuery(userID), input)
}

func (c *Client) UpdatePlannedCost(ctx context.Context, userID, costID int64, input api.UpdatePlannedCostRequest) (api.PlannedCost, error) {
	return send[api.PlannedCost](ctx, c, http.MethodPatch, replace(api.CashCostPath, "{id}", costID), cashQuery(userID), input)
}

func (c *Client) EndPlannedCost(ctx context.Context, userID, costID int64, input api.EndPlannedCostRequest) (api.PlannedCost, error) {
	return send[api.PlannedCost](ctx, c, http.MethodPost, replace(api.CashCostEndPath, "{id}", costID), cashQuery(userID), input)
}

// ListUpcomingCosts takes an empty date for the server's default range.
func (c *Client) ListUpcomingCosts(ctx context.Context, input api.ListUpcomingCostsQuery) ([]api.Occurrence, error) {
	query := cashQuery(input.UserID)
	setInt64(query, "costId", input.CostID)
	if input.To != "" {
		query.Set("to", input.To)
	}
	return send[[]api.Occurrence](ctx, c, http.MethodGet, api.CashCostUpcomingPath, query, nil)
}

func (c *Client) SkipOccurrence(ctx context.Context, userID, costID int64, date string) (api.Occurrence, error) {
	return send[api.Occurrence](ctx, c, http.MethodPost, replaceDate(api.CashCostSkipPath, costID, date), cashQuery(userID), nil)
}

func (c *Client) ChangeOccurrence(ctx context.Context, userID, costID int64, date string, input api.ChangeOccurrenceRequest) (api.Occurrence, error) {
	return send[api.Occurrence](ctx, c, http.MethodPost, replaceDate(api.CashCostChangePath, costID, date), cashQuery(userID), input)
}

func (c *Client) LinkTransaction(ctx context.Context, userID, costID int64, date string, input api.LinkTransactionRequest) (api.Occurrence, error) {
	return send[api.Occurrence](ctx, c, http.MethodPost, replaceDate(api.CashCostLinkPath, costID, date), cashQuery(userID), input)
}

func (c *Client) UnlinkTransaction(ctx context.Context, userID, costID int64, date string, input api.UnlinkTransactionRequest) (api.Occurrence, error) {
	return send[api.Occurrence](ctx, c, http.MethodPost, replaceDate(api.CashCostUnlinkPath, costID, date), cashQuery(userID), input)
}

func (c *Client) UndoOccurrence(ctx context.Context, userID, costID int64, date string) (api.Occurrence, error) {
	return send[api.Occurrence](ctx, c, http.MethodPost, replaceDate(api.CashCostUndoPath, costID, date), cashQuery(userID), nil)
}
