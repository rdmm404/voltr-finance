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
	int64Ptr := func(v int64) *int64 { return &v }
	tests := []struct {
		method, path, response string
		call                   func(*Client) error
	}{
		{http.MethodGet, "/v1/cash/position?householdId=2&householdId=3&userId=1", `{}`, func(c *Client) error { return drop(c.GetCashPosition(ctx, 1, []int64{2, 3}, false)) }},
		{http.MethodGet, "/v1/cash/settings?userId=1", `{}`, func(c *Client) error { return drop(c.GetCashSettings(ctx, 1)) }},
		{http.MethodPatch, "/v1/cash/settings?userId=1", `{}`, func(c *Client) error { return drop(c.UpdateCashSettings(ctx, 1, api.UpdateCashSettingsRequest{})) }},
		{http.MethodPost, "/v1/cash/checkpoints?userId=1", `{}`, func(c *Client) error { return drop(c.SetCheckpoint(ctx, 1, api.SetCheckpointRequest{})) }},
		{http.MethodGet, "/v1/cash/accounts?userId=1", `[]`, func(c *Client) error { return drop(c.ListAccounts(ctx, 1)) }},
		{http.MethodPost, "/v1/cash/accounts?userId=1", `{}`, func(c *Client) error { return drop(c.CreateAccount(ctx, 1, api.CreateAccountRequest{})) }},
		{http.MethodPatch, "/v1/cash/accounts/5?userId=1", `{}`, func(c *Client) error { return drop(c.UpdateAccount(ctx, 1, 5, api.UpdateAccountRequest{})) }},
		{http.MethodPost, "/v1/cash/accounts/5/close?userId=1", `{}`, func(c *Client) error { return drop(c.CloseAccount(ctx, 1, 5, api.CloseAccountRequest{})) }},
		{http.MethodPost, "/v1/cash/accounts/5/accept?userId=1", `{}`, func(c *Client) error { return drop(c.AcceptDifference(ctx, 1, 5, api.AcceptDifferenceRequest{})) }},
		{http.MethodGet, "/v1/cash/accounts/5/history?userId=1", `{}`, func(c *Client) error { return drop(c.GetAccountHistory(ctx, 1, 5)) }},
		{http.MethodPost, "/v1/cash/account-checks?userId=1", `[]`, func(c *Client) error { return drop(c.CheckAccounts(ctx, 1, api.CheckAccountsRequest{})) }},
		{http.MethodGet, "/v1/cash/transfers?accountId=5&userId=1", `[]`, func(c *Client) error { return drop(c.ListTransfers(ctx, 1, int64Ptr(5))) }},
		{http.MethodPost, "/v1/cash/transfers?userId=1", `{}`, func(c *Client) error { return drop(c.CreateTransfer(ctx, 1, api.CreateTransferRequest{})) }},
		{http.MethodDelete, "/v1/cash/transfers/9?userId=1", `{}`, func(c *Client) error { return drop(c.DeleteTransfer(ctx, 1, 9)) }},
		{http.MethodGet, "/v1/cash/recurring?householdId=2&userId=1", `{}`, func(c *Client) error { return drop(c.ListRecurring(ctx, 1, []int64{2})) }},
		{http.MethodGet, "/v1/cash/recurring/suggestions?userId=1", `[]`, func(c *Client) error { return drop(c.SuggestRecurring(ctx, 1)) }},
		{http.MethodGet, "/v1/cash/pay-sources?userId=1", `[]`, func(c *Client) error { return drop(c.ListPaySources(ctx, 1)) }},
		{http.MethodPost, "/v1/cash/pay-sources?userId=1", `{}`, func(c *Client) error { return drop(c.CreatePaySource(ctx, 1, api.CreatePaySourceRequest{})) }},
		{http.MethodPatch, "/v1/cash/pay-sources/7?userId=1", `{}`, func(c *Client) error { return drop(c.UpdatePaySource(ctx, 1, 7, api.UpdatePaySourceRequest{})) }},
		{http.MethodPost, "/v1/cash/pay-sources/7/end?userId=1", `{}`, func(c *Client) error { return drop(c.EndPaySource(ctx, 1, 7, api.EndPaySourceRequest{})) }},
		{http.MethodGet, "/v1/cash/pay-sources/7/payroll?userId=1", `{}`, func(c *Client) error { return drop(c.GetPayroll(ctx, 1, 7)) }},
		{http.MethodPatch, "/v1/cash/pay-sources/7/payroll?userId=1", `{}`, func(c *Client) error { return drop(c.UpdatePayroll(ctx, 1, 7, api.UpdatePayrollRequest{})) }},
		{http.MethodPost, "/v1/cash/pay-sources/7/schedule?userId=1", `{}`, func(c *Client) error { return drop(c.LoadPaySchedule(ctx, 1, 7, api.LoadPayScheduleRequest{})) }},
		{http.MethodGet, "/v1/cash/pays?from=2026-01-01&paySourceId=7&userId=1", `[]`, func(c *Client) error {
			return drop(c.ListPays(ctx, api.ListPaysQuery{UserID: 1, PaySourceID: int64Ptr(7), From: "2026-01-01"}))
		}},
		{http.MethodPost, "/v1/cash/pay-sources/7/pays/2026-03-06/receive?userId=1", `{}`, func(c *Client) error {
			return drop(c.ReceivePay(ctx, 1, 7, "2026-03-06", api.ReceivePayRequest{}))
		}},
		{http.MethodPost, "/v1/cash/pay-sources/7/pays/2026-03-06/waiting?userId=1", `{}`, func(c *Client) error {
			return drop(c.WaitForPay(ctx, 1, 7, "2026-03-06"))
		}},
		{http.MethodPost, "/v1/cash/pay-sources/7/pays/2026-03-06/undo?userId=1", `{}`, func(c *Client) error {
			return drop(c.UndoReceivePay(ctx, 1, 7, "2026-03-06"))
		}},
		{http.MethodGet, "/v1/cash/costs?userId=1", `[]`, func(c *Client) error { return drop(c.ListPlannedCosts(ctx, 1)) }},
		{http.MethodPost, "/v1/cash/costs?userId=1", `{}`, func(c *Client) error { return drop(c.CreatePlannedCost(ctx, 1, api.CreatePlannedCostRequest{})) }},
		{http.MethodPatch, "/v1/cash/costs/12?userId=1", `{}`, func(c *Client) error { return drop(c.UpdatePlannedCost(ctx, 1, 12, api.UpdatePlannedCostRequest{})) }},
		{http.MethodPost, "/v1/cash/costs/12/end?userId=1", `{}`, func(c *Client) error { return drop(c.EndPlannedCost(ctx, 1, 12, api.EndPlannedCostRequest{})) }},
		{http.MethodGet, "/v1/cash/costs/upcoming?costId=12&userId=1", `[]`, func(c *Client) error {
			return drop(c.ListUpcomingCosts(ctx, api.ListUpcomingCostsQuery{UserID: 1, CostID: int64Ptr(12)}))
		}},
		{http.MethodPost, "/v1/cash/costs/12/occurrences/2026-04-01/skip?userId=1", `{}`, func(c *Client) error {
			return drop(c.SkipOccurrence(ctx, 1, 12, "2026-04-01"))
		}},
		{http.MethodPost, "/v1/cash/costs/12/occurrences/2026-04-01/change?userId=1", `{}`, func(c *Client) error {
			return drop(c.ChangeOccurrence(ctx, 1, 12, "2026-04-01", api.ChangeOccurrenceRequest{}))
		}},
		{http.MethodPost, "/v1/cash/costs/12/occurrences/2026-04-01/link?userId=1", `{}`, func(c *Client) error {
			return drop(c.LinkTransaction(ctx, 1, 12, "2026-04-01", api.LinkTransactionRequest{}))
		}},
		{http.MethodPost, "/v1/cash/costs/12/occurrences/2026-04-01/unlink?userId=1", `{}`, func(c *Client) error {
			return drop(c.UnlinkTransaction(ctx, 1, 12, "2026-04-01", api.UnlinkTransactionRequest{}))
		}},
		{http.MethodPost, "/v1/cash/costs/12/occurrences/2026-04-01/undo?userId=1", `{}`, func(c *Client) error {
			return drop(c.UndoOccurrence(ctx, 1, 12, "2026-04-01"))
		}},
	}
	for _, test := range tests {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				if request.Method != test.method || request.URL.RequestURI() != test.path {
					t.Errorf("request = %s %s, want %s %s", request.Method, request.URL.RequestURI(), test.method, test.path)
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
