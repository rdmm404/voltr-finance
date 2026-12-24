package restclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"rdmm404/voltr-finance/internal/api"
)

func cashQuery(userID int64) url.Values {
	return url.Values{"userId": []string{strconv.FormatInt(userID, 10)}}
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

func (c *Client) UpdateCashSettings(ctx context.Context, input api.UpdateCashSettingsRequest) (api.CashSettings, error) {
	return send[api.CashSettings](ctx, c, http.MethodPatch, api.CashSettingsPath, nil, input)
}

func (c *Client) SetCheckpoint(ctx context.Context, input api.SetCheckpointRequest) (api.Checkpoint, error) {
	return send[api.Checkpoint](ctx, c, http.MethodPost, api.CashCheckpointsPath, nil, input)
}

func (c *Client) ListAccounts(ctx context.Context, userID int64) ([]api.AccountWithBalance, error) {
	return send[[]api.AccountWithBalance](ctx, c, http.MethodGet, api.CashAccountsPath, cashQuery(userID), nil)
}

func (c *Client) CreateAccount(ctx context.Context, input api.CreateAccountRequest) (api.Account, error) {
	return send[api.Account](ctx, c, http.MethodPost, api.CashAccountsPath, nil, input)
}

func (c *Client) RenameAccount(ctx context.Context, input api.RenameAccountRequest) (api.Account, error) {
	return send[api.Account](ctx, c, http.MethodPatch, api.CashAccountsPath, nil, input)
}

func (c *Client) CloseAccount(ctx context.Context, input api.CloseAccountRequest) (api.Account, error) {
	return send[api.Account](ctx, c, http.MethodPost, api.CashAccountClosePath, nil, input)
}

func (c *Client) RecordBalances(ctx context.Context, input api.RecordBalancesRequest) (api.RecordedBalances, error) {
	return send[api.RecordedBalances](ctx, c, http.MethodPost, api.CashBalancesPath, nil, input)
}

func (c *Client) ListBalances(ctx context.Context, userID int64, account string) (api.BalanceHistory, error) {
	query := cashQuery(userID)
	query.Set("account", account)
	return send[api.BalanceHistory](ctx, c, http.MethodGet, api.CashBalancesPath, query, nil)
}

func (c *Client) ListPaySources(ctx context.Context, userID int64) ([]api.PaySource, error) {
	return send[[]api.PaySource](ctx, c, http.MethodGet, api.CashPaySourcesPath, cashQuery(userID), nil)
}

func (c *Client) CreatePaySource(ctx context.Context, input api.CreatePaySourceRequest) (api.PaySource, error) {
	return send[api.PaySource](ctx, c, http.MethodPost, api.CashPaySourcesPath, nil, input)
}

func (c *Client) UpdatePaySource(ctx context.Context, input api.UpdatePaySourceRequest) (api.PaySource, error) {
	return send[api.PaySource](ctx, c, http.MethodPatch, api.CashPaySourcesPath, nil, input)
}

func (c *Client) EndPaySource(ctx context.Context, input api.EndPaySourceRequest) (api.PaySource, error) {
	return send[api.PaySource](ctx, c, http.MethodPost, api.CashPaySourceEndPath, nil, input)
}

// ListPayRules takes an empty source when the user has only one.
func (c *Client) ListPayRules(ctx context.Context, userID int64, source string) ([]api.PayRule, error) {
	query := cashQuery(userID)
	if source != "" {
		query.Set("source", source)
	}
	return send[[]api.PayRule](ctx, c, http.MethodGet, api.CashPayRulesPath, query, nil)
}

func (c *Client) CreatePayRule(ctx context.Context, input api.CreatePayRuleRequest) (api.PayRule, error) {
	return send[api.PayRule](ctx, c, http.MethodPost, api.CashPayRulesPath, nil, input)
}

func (c *Client) EndPayRule(ctx context.Context, input api.EndPayRuleRequest) (api.EndedPayRule, error) {
	return send[api.EndedPayRule](ctx, c, http.MethodPost, api.CashPayRuleEndPath, nil, input)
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

func (c *Client) ListPays(ctx context.Context, input api.ListPaysQuery) ([]api.Pay, error) {
	query := cashQuery(input.UserID)
	for name, value := range map[string]string{"source": input.Source, "from": input.From, "to": input.To} {
		if value != "" {
			query.Set(name, value)
		}
	}
	return send[[]api.Pay](ctx, c, http.MethodGet, api.CashPaysPath, query, nil)
}

func (c *Client) LoadPaySchedule(ctx context.Context, input api.LoadPayScheduleRequest) (api.LoadedPaySchedule, error) {
	return send[api.LoadedPaySchedule](ctx, c, http.MethodPost, api.CashPaySchedulePath, nil, input)
}

func (c *Client) ReceivePay(ctx context.Context, input api.ReceivePayRequest) (api.Pay, error) {
	return send[api.Pay](ctx, c, http.MethodPost, api.CashPayReceivePath, nil, input)
}

func (c *Client) WaitForPay(ctx context.Context, input api.PayRequest) (api.Pay, error) {
	return send[api.Pay](ctx, c, http.MethodPost, api.CashPayWaitingPath, nil, input)
}

func (c *Client) UndoReceivePay(ctx context.Context, input api.PayRequest) (api.Pay, error) {
	return send[api.Pay](ctx, c, http.MethodPost, api.CashPayUndoPath, nil, input)
}

func (c *Client) ChooseSetAside(ctx context.Context, input api.SetAsideRequest) (api.Pay, error) {
	return send[api.Pay](ctx, c, http.MethodPost, api.CashPaySetAsidePath, nil, input)
}

func (c *Client) MarkSetAsideMoved(ctx context.Context, input api.SetAsideMovedRequest) (api.Pay, error) {
	return send[api.Pay](ctx, c, http.MethodPost, api.CashPayMovedPath, nil, input)
}

func (c *Client) ListPlannedCosts(ctx context.Context, userID int64) ([]api.PlannedCost, error) {
	return send[[]api.PlannedCost](ctx, c, http.MethodGet, api.CashCostsPath, cashQuery(userID), nil)
}

func (c *Client) CreatePlannedCost(ctx context.Context, input api.CreatePlannedCostRequest) (api.PlannedCost, error) {
	return send[api.PlannedCost](ctx, c, http.MethodPost, api.CashCostsPath, nil, input)
}

func (c *Client) UpdatePlannedCost(ctx context.Context, input api.UpdatePlannedCostRequest) (api.PlannedCost, error) {
	return send[api.PlannedCost](ctx, c, http.MethodPatch, api.CashCostsPath, nil, input)
}

func (c *Client) EndPlannedCost(ctx context.Context, input api.EndPlannedCostRequest) (api.PlannedCost, error) {
	return send[api.PlannedCost](ctx, c, http.MethodPost, api.CashCostEndPath, nil, input)
}

// ListUpcomingCosts takes an empty date for the server's default range.
func (c *Client) ListUpcomingCosts(ctx context.Context, userID int64, to string) ([]api.Occurrence, error) {
	query := cashQuery(userID)
	if to != "" {
		query.Set("to", to)
	}
	return send[[]api.Occurrence](ctx, c, http.MethodGet, api.CashCostUpcomingPath, query, nil)
}

func (c *Client) PayOccurrence(ctx context.Context, input api.PayOccurrenceRequest) (api.Occurrence, error) {
	return send[api.Occurrence](ctx, c, http.MethodPost, api.CashCostPayPath, nil, input)
}

func (c *Client) SkipOccurrence(ctx context.Context, input api.OccurrenceRequest) (api.Occurrence, error) {
	return send[api.Occurrence](ctx, c, http.MethodPost, api.CashCostSkipPath, nil, input)
}

func (c *Client) ChangeOccurrence(ctx context.Context, input api.ChangeOccurrenceRequest) (api.Occurrence, error) {
	return send[api.Occurrence](ctx, c, http.MethodPost, api.CashCostChangePath, nil, input)
}

func (c *Client) LinkTransaction(ctx context.Context, input api.LinkTransactionRequest) (api.Occurrence, error) {
	return send[api.Occurrence](ctx, c, http.MethodPost, api.CashCostLinkPath, nil, input)
}

func (c *Client) UndoOccurrence(ctx context.Context, input api.OccurrenceRequest) (api.Occurrence, error) {
	return send[api.Occurrence](ctx, c, http.MethodPost, api.CashCostUndoPath, nil, input)
}
