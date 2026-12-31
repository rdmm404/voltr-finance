package restclient

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"rdmm404/voltr-finance/internal/api"
)

func TestCashMethods(t *testing.T) {
	ctx := context.Background()
	drop := func(_ any, err error) error { return err }
	tests := []struct {
		method, path, response string
		call                   func(*Client) error
	}{
		{http.MethodGet, "/v1/cash/position?householdId=2&householdId=3&userId=1", `{}`, func(c *Client) error { return drop(c.GetCashPosition(ctx, 1, []int64{2, 3}, false)) }},
		{http.MethodGet, "/v1/cash/settings?userId=1", `{}`, func(c *Client) error { return drop(c.GetCashSettings(ctx, 1)) }},
		{http.MethodPatch, "/v1/cash/settings", `{}`, func(c *Client) error { return drop(c.UpdateCashSettings(ctx, api.UpdateCashSettingsRequest{})) }},
		{http.MethodPost, "/v1/cash/checkpoints", `{}`, func(c *Client) error { return drop(c.SetCheckpoint(ctx, api.SetCheckpointRequest{})) }},
		{http.MethodGet, "/v1/cash/accounts?userId=1", `[]`, func(c *Client) error { return drop(c.ListAccounts(ctx, 1)) }},
		{http.MethodPost, "/v1/cash/accounts", `{}`, func(c *Client) error { return drop(c.CreateAccount(ctx, api.CreateAccountRequest{})) }},
		{http.MethodPatch, "/v1/cash/accounts", `{}`, func(c *Client) error { return drop(c.UpdateAccount(ctx, api.UpdateAccountRequest{})) }},
		{http.MethodPost, "/v1/cash/accounts/close", `{}`, func(c *Client) error { return drop(c.CloseAccount(ctx, api.CloseAccountRequest{})) }},
		{http.MethodPost, "/v1/cash/accounts/check", `[]`, func(c *Client) error { return drop(c.CheckAccounts(ctx, api.CheckAccountsRequest{})) }},
		{http.MethodPost, "/v1/cash/accounts/accept", `{}`, func(c *Client) error { return drop(c.AcceptDifference(ctx, api.AcceptDifferenceRequest{})) }},
		{http.MethodGet, "/v1/cash/accounts/history?account=TD+Visa&userId=1", `{}`, func(c *Client) error { return drop(c.GetAccountHistory(ctx, 1, "TD Visa")) }},
		{http.MethodGet, "/v1/cash/transfers?account=main&userId=1", `[]`, func(c *Client) error { return drop(c.ListTransfers(ctx, 1, "main")) }},
		{http.MethodPost, "/v1/cash/transfers", `{}`, func(c *Client) error { return drop(c.CreateTransfer(ctx, api.CreateTransferRequest{})) }},
		{http.MethodPost, "/v1/cash/transfers/delete", `{}`, func(c *Client) error { return drop(c.DeleteTransfer(ctx, api.DeleteTransferRequest{})) }},
		{http.MethodGet, "/v1/cash/recurring?householdId=2&userId=1", `{}`, func(c *Client) error { return drop(c.ListRecurring(ctx, 1, []int64{2})) }},
		{http.MethodGet, "/v1/cash/recurring/suggestions?userId=1", `[]`, func(c *Client) error { return drop(c.SuggestRecurring(ctx, 1)) }},
		{http.MethodGet, "/v1/cash/pay-sources?userId=1", `[]`, func(c *Client) error { return drop(c.ListPaySources(ctx, 1)) }},
		{http.MethodPost, "/v1/cash/pay-sources", `{}`, func(c *Client) error { return drop(c.CreatePaySource(ctx, api.CreatePaySourceRequest{})) }},
		{http.MethodPatch, "/v1/cash/pay-sources", `{}`, func(c *Client) error { return drop(c.UpdatePaySource(ctx, api.UpdatePaySourceRequest{})) }},
		{http.MethodPost, "/v1/cash/pay-sources/end", `{}`, func(c *Client) error { return drop(c.EndPaySource(ctx, api.EndPaySourceRequest{})) }},
		{http.MethodGet, "/v1/cash/pay-rules?userId=1", `[]`, func(c *Client) error { return drop(c.ListPayRules(ctx, 1, "")) }},
		{http.MethodPost, "/v1/cash/pay-rules", `{}`, func(c *Client) error { return drop(c.CreatePayRule(ctx, api.CreatePayRuleRequest{})) }},
		{http.MethodPost, "/v1/cash/pay-rules/end", `{}`, func(c *Client) error { return drop(c.EndPayRule(ctx, api.EndPayRuleRequest{})) }},
		{http.MethodGet, "/v1/cash/pays?from=2026-01-01&userId=1", `[]`, func(c *Client) error {
			return drop(c.ListPays(ctx, api.ListPaysQuery{UserID: 1, From: "2026-01-01"}))
		}},
		{http.MethodPost, "/v1/cash/pays/schedule", `{}`, func(c *Client) error { return drop(c.LoadPaySchedule(ctx, api.LoadPayScheduleRequest{})) }},
		{http.MethodPost, "/v1/cash/pays/receive", `{}`, func(c *Client) error { return drop(c.ReceivePay(ctx, api.ReceivePayRequest{})) }},
		{http.MethodPost, "/v1/cash/pays/waiting", `{}`, func(c *Client) error { return drop(c.WaitForPay(ctx, api.PayRequest{})) }},
		{http.MethodPost, "/v1/cash/pays/undo", `{}`, func(c *Client) error { return drop(c.UndoReceivePay(ctx, api.PayRequest{})) }},
		{http.MethodPost, "/v1/cash/pays/set-aside", `{}`, func(c *Client) error { return drop(c.ChooseSetAside(ctx, api.SetAsideRequest{})) }},
		{http.MethodPost, "/v1/cash/pays/moved", `{}`, func(c *Client) error { return drop(c.MarkSetAsideMoved(ctx, api.SetAsideMovedRequest{})) }},
		{http.MethodGet, "/v1/cash/costs?userId=1", `[]`, func(c *Client) error { return drop(c.ListPlannedCosts(ctx, 1)) }},
		{http.MethodPost, "/v1/cash/costs", `{}`, func(c *Client) error { return drop(c.CreatePlannedCost(ctx, api.CreatePlannedCostRequest{})) }},
		{http.MethodPatch, "/v1/cash/costs", `{}`, func(c *Client) error { return drop(c.UpdatePlannedCost(ctx, api.UpdatePlannedCostRequest{})) }},
		{http.MethodPost, "/v1/cash/costs/end", `{}`, func(c *Client) error { return drop(c.EndPlannedCost(ctx, api.EndPlannedCostRequest{})) }},
		{http.MethodGet, "/v1/cash/costs/upcoming?userId=1", `[]`, func(c *Client) error { return drop(c.ListUpcomingCosts(ctx, 1, "")) }},
		{http.MethodPost, "/v1/cash/costs/pay", `{}`, func(c *Client) error { return drop(c.PayOccurrence(ctx, api.PayOccurrenceRequest{})) }},
		{http.MethodPost, "/v1/cash/costs/skip", `{}`, func(c *Client) error { return drop(c.SkipOccurrence(ctx, api.OccurrenceRequest{})) }},
		{http.MethodPost, "/v1/cash/costs/change", `{}`, func(c *Client) error { return drop(c.ChangeOccurrence(ctx, api.ChangeOccurrenceRequest{})) }},
		{http.MethodPost, "/v1/cash/costs/link", `{}`, func(c *Client) error { return drop(c.LinkTransaction(ctx, api.LinkTransactionRequest{})) }},
		{http.MethodPost, "/v1/cash/costs/undo", `{}`, func(c *Client) error { return drop(c.UndoOccurrence(ctx, api.OccurrenceRequest{})) }},
	}
	for _, test := range tests {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				if request.Method != test.method || request.URL.RequestURI() != test.path {
					t.Errorf("request = %s %s", request.Method, request.URL.RequestURI())
				}
				_, _ = io.WriteString(w, test.response)
			}))
			defer server.Close()
			client, _ := New(Config{BaseURL: server.URL, APIKey: "key"})
			if err := test.call(client); err != nil {
				t.Fatal(err)
			}
		})
	}
}
