package restclient

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"rdmm404/voltr-finance/internal/api"
)

func TestTransactionMethodsAndQueries(t *testing.T) {
	from := "2026-07-01"
	to := "2026-07-31"
	authorID := int64(8)
	search := "food"
	tests := []struct {
		name, method, path string
		wantBody           string
		call               func(*Client) error
	}{
		{"create", http.MethodPost, "/v1/transactions", `"amount":"19.99"`, func(c *Client) error {
			_, err := c.CreateTransaction(context.Background(), api.CreateTransactionRequest{Amount: "19.99", On: "2026-07-01"})
			return err
		}},
		{"bulk create", http.MethodPost, "/v1/transactions/bulk", "", func(c *Client) error {
			_, err := c.CreateTransactions(context.Background(), api.BulkCreateTransactionsRequest{})
			return err
		}},
		{"get", http.MethodGet, "/v1/transactions/4?includeDeleted=true", "", func(c *Client) error {
			_, err := c.GetTransaction(context.Background(), 4, api.GetTransactionQuery{IncludeDeleted: true})
			return err
		}},
		{"list", http.MethodGet, "/v1/transactions?authorId=8&fromDate=2026-07-01&ids=1&ids=2&includeDeleted=true&limit=25&offset=3&search=food&sort=amount&sortOrder=asc&toDate=2026-07-31", "", func(c *Client) error {
			_, err := c.ListTransactions(context.Background(), api.ListTransactionsQuery{IDs: []int64{1, 2}, AuthorID: &authorID, FromDate: &from, ToDate: &to, Search: &search, Sort: "amount", SortOrder: "asc", Limit: 25, Offset: 3, IncludeDeleted: true})
			return err
		}},
		{"update", http.MethodPatch, "/v1/transactions/4", `{"notes":null}`, func(c *Client) error {
			_, err := c.UpdateTransaction(context.Background(), 4, api.UpdateTransactionRequest{Notes: api.Null[string]()})
			return err
		}},
		{"bulk update", http.MethodPatch, "/v1/transactions/bulk", "", func(c *Client) error {
			_, err := c.UpdateTransactions(context.Background(), api.BulkUpdateTransactionsRequest{})
			return err
		}},
		{"delete", http.MethodDelete, "/v1/transactions", "", func(c *Client) error {
			_, err := c.DeleteTransactions(context.Background(), api.DeleteTransactionsRequest{})
			return err
		}},
		{"restore", http.MethodPost, "/v1/transactions/restore", "", func(c *Client) error {
			_, err := c.RestoreTransactions(context.Background(), api.RestoreTransactionsRequest{})
			return err
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				if request.Method != test.method || request.URL.RequestURI() != test.path {
					t.Errorf("request = %s %s, want %s %s", request.Method, request.URL.RequestURI(), test.method, test.path)
				}
				if test.wantBody != "" {
					raw, _ := io.ReadAll(request.Body)
					if !strings.Contains(string(raw), test.wantBody) {
						t.Errorf("body = %s, want substring %s", string(raw), test.wantBody)
					}
				}
				if test.name == "bulk create" || test.name == "bulk update" || test.name == "delete" || test.name == "restore" {
					_, _ = w.Write([]byte(`{"succeeded":[],"failed":[]}`))
					return
				}
				if test.name == "list" {
					_, _ = w.Write([]byte(`[]`))
					return
				}
				_, _ = w.Write([]byte(`{"id":` + strconv.Itoa(4) + `,"amount":"19.99"}`))
			}))
			defer server.Close()
			client, _ := New(Config{BaseURL: server.URL, APIKey: "key"})
			if err := test.call(client); err != nil {
				t.Fatal(err)
			}
		})
	}
}
