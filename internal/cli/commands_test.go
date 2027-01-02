package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rdmm404/voltr-finance/internal/restclient"
)

func TestHelpNeedsNoClient(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"--help"}, nil, &stdout, &stderr, nil); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, stderr.String())
	}
}

func TestEveryCommandUsesOneAuthenticatedFeatureRequest(t *testing.T) {
	tests := []struct {
		name, method, path string
		args               []string
		input, response    string
		status             int
	}{
		{"transaction create", http.MethodPost, "/v1/transactions", []string{"transactions", "create", "--amount=12.50", "--on=2026-07-01", "--household-id=2", "--author-id=1"}, "", `{}`, 200},
		{"transaction create at", http.MethodPost, "/v1/transactions", []string{"transactions", "create", "--amount=12.50", "--at=2026-07-01T14:30:00-04:00", "--author-id=1"}, "", `{}`, 200},
		{"transaction create credit", http.MethodPost, "/v1/transactions", []string{"transactions", "create", "--amount", "-9.77", "--on=2026-07-01", "--household-id=2", "--author-id=1"}, "", `{}`, 200},
		{"transaction create bulk", http.MethodPost, "/v1/transactions/bulk", []string{"transactions", "create-bulk"}, `{"transactions":[]}`, `{"succeeded":[],"failed":[]}`, 200},
		{"transaction update", http.MethodPatch, "/v1/transactions/1", []string{"transactions", "update", "--id=1", "--amount=13.00"}, "", `{}`, 200},
		{"transaction update credit", http.MethodPatch, "/v1/transactions/1", []string{"transactions", "update", "--id=1", "--amount", "-13.25"}, "", `{}`, 200},
		{"transaction update bulk", http.MethodPatch, "/v1/transactions/bulk", []string{"transactions", "update-bulk"}, `{"transactions":[]}`, `{"succeeded":[],"failed":[]}`, 200},
		{"transaction get", http.MethodGet, "/v1/transactions", []string{"transactions", "get", "--ids=1"}, "", `[]`, 200},
		{"transaction list", http.MethodGet, "/v1/transactions", []string{"transactions", "list", "--from-date=2027-01-01", "--to-date=2027-01-31"}, "", `[]`, 200},
		{"transaction delete", http.MethodDelete, "/v1/transactions", []string{"transactions", "delete", "--ids=1", "--deleted-by-user-id=2"}, "", `{"succeeded":[],"failed":[]}`, 200},
		{"transaction restore", http.MethodPost, "/v1/transactions/restore", []string{"transactions", "restore", "--ids=1", "--restored-by-user-id=2"}, "", `{"succeeded":[],"failed":[]}`, 200},
		{"user create", http.MethodPost, "/v1/users", []string{"users", "create", "--name=Alice"}, "", `{}`, 200},
		{"user update", http.MethodPatch, "/v1/users/1", []string{"users", "update", "--id=1", "--name=Bob"}, "", `{}`, 200},
		{"user get", http.MethodGet, "/v1/users/1", []string{"users", "get", "--id=1"}, "", `{}`, 200},
		{"user resolve by id", http.MethodPost, "/v1/users/resolve", []string{"users", "resolve", "--user-id=1"}, "", `{}`, 200},
		{"user resolve by name", http.MethodPost, "/v1/users/resolve", []string{"users", "resolve", "--name=Alice"}, "", `{}`, 200},
		{"user list", http.MethodGet, "/v1/users", []string{"users", "list"}, "", `[]`, 200},
		{"household get by id", http.MethodGet, "/v1/households/1", []string{"households", "get", "--id=1"}, "", `{}`, 200},
		{"household get by name", http.MethodGet, "/v1/households/resolve", []string{"households", "get", "--name=Home"}, "", `{}`, 200},
		{"household list", http.MethodGet, "/v1/households", []string{"households", "list"}, "", `[]`, 200},
		{"household users", http.MethodGet, "/v1/households/1/users", []string{"households", "users", "--household-id=1"}, "", `[]`, 200},
		{"category create", http.MethodPost, "/v1/categories", []string{"categories", "create", "Food"}, "", `{}`, 200},
		{"category list", http.MethodGet, "/v1/categories", []string{"categories", "list"}, "", `[]`, 200},
		{"category rename", http.MethodPatch, "/v1/categories/food", []string{"categories", "rename", "food", "Groceries"}, "", `{}`, 200},
		{"category deactivate", http.MethodDelete, "/v1/categories/food", []string{"categories", "deactivate", "food"}, "", `{}`, 200},
		{"budget get", http.MethodGet, "/v1/budgets/monthly", []string{"budgets", "get", "--household-id=1", "--month=2026-07"}, "", `{"lines":[]}`, 200},
		{"budget report", http.MethodGet, "/v1/budgets/1/report", []string{"budgets", "report", "1"}, "", `{}`, 200},
		{"budget line add", http.MethodPost, "/v1/budgets/1/lines", []string{"budgets", "lines", "add", "--budget-id=1", "--name=Food", "--amount=100"}, "", `{"categories":[]}`, 200},
		{"budget line update", http.MethodPatch, "/v1/budget-lines/1", []string{"budgets", "lines", "update", "1", "--name=Food"}, "", `{"categories":[]}`, 200},
		{"budget line delete", http.MethodDelete, "/v1/budget-lines/1", []string{"budgets", "lines", "delete", "1"}, "", "", http.StatusNoContent},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				calls++
				if request.Method != test.method || request.URL.Path != test.path {
					t.Errorf("request=%s %s, want %s %s", request.Method, request.URL.Path, test.method, test.path)
				}
				if request.Header.Get("Authorization") != "Bearer test-key" {
					t.Errorf("authorization=%q", request.Header.Get("Authorization"))
				}
				status := test.status
				if status == 0 {
					status = http.StatusOK
				}
				w.WriteHeader(status)
				_, _ = w.Write([]byte(test.response))
			}))
			defer server.Close()
			client, err := restclient.New(restclient.Config{BaseURL: server.URL, APIKey: "test-key"})
			if err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			code := Run(context.Background(), test.args, strings.NewReader(test.input), &stdout, &stderr, client)
			if code != 0 || calls != 1 {
				t.Fatalf("code=%d calls=%d stdout=%s stderr=%s", code, calls, stdout.String(), stderr.String())
			}
		})
	}
}

func TestBudgetCreateAndBulkPartialResultSemantics(t *testing.T) {
	for _, test := range []struct {
		name, path, response string
		args                 []string
		input                string
		wantCode             int
	}{
		{"budget ensure", "/v1/budgets/monthly", `{"lines":[]}`, []string{"budgets", "get", "--household-id=2", "--month=2026-07", "--create"}, "", 0},
		{"bulk partial", "/v1/transactions/bulk", `{"succeeded":[{"index":0,"id":7}],"failed":[{"index":1,"error":{"code":"validation_error","message":"bad input"}}]}`, []string{"transactions", "create-bulk"}, `{"transactions":[]}`, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				if request.URL.Path != test.path || (test.name == "budget ensure" && request.Method != http.MethodPost) {
					t.Errorf("request=%s %s", request.Method, request.URL.Path)
				}
				_, _ = w.Write([]byte(test.response))
			}))
			defer server.Close()
			client, _ := restclient.New(restclient.Config{BaseURL: server.URL, APIKey: "key"})
			var stdout, stderr bytes.Buffer
			if code := Run(context.Background(), test.args, strings.NewReader(test.input), &stdout, &stderr, client); code != test.wantCode {
				t.Fatalf("code=%d want=%d out=%s err=%s", code, test.wantCode, stdout.String(), stderr.String())
			}
			if test.name == "bulk partial" && (!strings.Contains(stdout.String(), `"succeeded"`) || !strings.Contains(stdout.String(), `"failed"`)) {
				t.Fatalf("partial output=%s", stdout.String())
			}
		})
	}
}

func TestExitClassesAPIValidationAndTransport(t *testing.T) {
	for name, err := range map[string]error{
		"validation": &restclient.APIError{StatusCode: 400, Code: "validation_error", Message: "bad input"},
		"transport":  &restclient.TransportError{Operation: "send request", Err: errors.New("offline")},
	} {
		t.Run(name, func(t *testing.T) {
			if got := isExpectedError(err); got != (name == "validation") {
				t.Fatalf("isExpectedError=%v", got)
			}
		})
	}
}

func TestBudgetMonthFlags(t *testing.T) {
	var body string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		sent, _ := io.ReadAll(request.Body)
		body = string(sent)
		_, _ = w.Write([]byte(`{"id":1,"budgetMonth":"2027-01"}`))
	}))
	defer server.Close()
	client, _ := restclient.New(restclient.Config{BaseURL: server.URL, APIKey: "key"})
	for want, args := range map[string][]string{
		`"budgetMonth":"2027-01"`:  {"transactions", "create", "--amount=3.00", "--at=2026-12-26T18:00:00Z", "--author-id=1", "--budget-month=2027-01"},
		`{"budgetMonth":"2027-02"}`: {"transactions", "update", "--id=1", "--budget-month=2027-02"},
		`{"budgetMonth":null}`:     {"transactions", "update", "--id=1", "--clear-budget-month"},
		`{"description":null}`:     {"transactions", "update", "--id=1", "--clear-description"},
		`{"notes":null}`:           {"transactions", "update", "--id=1", "--clear-notes"},
		`{"categoryCode":null}`:    {"transactions", "update", "--id=1", "--clear-category"},
		`{"householdId":null}`:     {"transactions", "update", "--id=1", "--clear-household"},
		`{"account":null}`:         {"transactions", "update", "--id=1", "--clear-account"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(context.Background(), args, strings.NewReader(""), &stdout, &stderr, client); code != 0 || !strings.Contains(body, want) || !strings.Contains(stdout.String(), "2027-01") {
			t.Errorf("%v: code %d, sent %s, %s%s", args, code, body, stdout.String(), stderr.String())
		}
	}

	// Conflicting set + clear or on + at flags fail locally with exit code 2.
	for _, badArgs := range [][]string{
		{"transactions", "create", "--amount=10.00", "--on=2027-01-01", "--at=2027-01-01T12:00:00Z", "--author-id=1"},
		{"transactions", "create", "--amount=10.00", "--author-id=1"},
		{"transactions", "update", "--id=1", "--on=2027-01-01", "--at=2027-01-01T12:00:00Z"},
		{"transactions", "update", "--id=1", "--notes=hi", "--clear-notes"},
		{"transactions", "update", "--id=1", "--description=hi", "--clear-description"},
		{"transactions", "update", "--id=1", "--category=food", "--clear-category"},
		{"transactions", "update", "--id=1", "--household-id=1", "--clear-household"},
		{"transactions", "update", "--id=1", "--account=visa", "--clear-account"},
		{"transactions", "update", "--id=1", "--budget-month=2027-01", "--clear-budget-month"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(context.Background(), badArgs, strings.NewReader(""), &stdout, &stderr, client); code != 2 {
			t.Errorf("bad args %v: code=%d want 2 (stderr=%s)", badArgs, code, stderr.String())
		}
	}
}

func TestUserIDDefaultsAcrossTransactionsAndBudgets(t *testing.T) {
	type captured struct {
		method, uri, body string
	}
	run := func(t *testing.T, envUser string, defaults Defaults, response string, args ...string) (int, []captured, string) {
		t.Helper()
		t.Setenv("VOLTR_USER_ID", envUser)
		var calls []captured
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
			raw, _ := io.ReadAll(request.Body)
			calls = append(calls, captured{method: request.Method, uri: request.URL.RequestURI(), body: string(raw)})
			_, _ = w.Write([]byte(response))
		}))
		defer server.Close()
		client, err := restclient.New(restclient.Config{BaseURL: server.URL, APIKey: "key"})
		if err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		code := Run(context.Background(), args, strings.NewReader(""), &stdout, &stderr, client, defaults)
		return code, calls, stderr.String()
	}

	// transactions create: explicit flag > VOLTR_USER_ID > defaults.userId
	for _, test := range []struct {
		name     string
		envUser  string
		defaults Defaults
		args     []string
		want     string
	}{
		{"config default", "", Defaults{UserID: 4}, []string{"transactions", "create", "--amount=10", "--on=2026-07-01"}, `"author":{"userId":4}`},
		{"env overrides config", "5", Defaults{UserID: 4}, []string{"transactions", "create", "--amount=10", "--on=2026-07-01"}, `"author":{"userId":5}`},
		{"flag overrides env", "5", Defaults{UserID: 4}, []string{"transactions", "create", "--amount=10", "--on=2026-07-01", "--author-id=6"}, `"author":{"userId":6}`},
	} {
		t.Run("create/"+test.name, func(t *testing.T) {
			code, calls, stderr := run(t, test.envUser, test.defaults, `{}`, test.args...)
			if code != 0 || len(calls) != 1 || !strings.Contains(calls[0].body, test.want) {
				t.Fatalf("code=%d calls=%+v stderr=%s want body containing %s", code, calls, stderr, test.want)
			}
		})
	}

	// transactions delete: explicit flag > VOLTR_USER_ID > defaults.userId
	for _, test := range []struct {
		name     string
		envUser  string
		defaults Defaults
		args     []string
		want     string
	}{
		{"config default", "", Defaults{UserID: 4}, []string{"transactions", "delete", "--ids=1"}, `"deletedByUserId":4`},
		{"env overrides config", "5", Defaults{UserID: 4}, []string{"transactions", "delete", "--ids=1"}, `"deletedByUserId":5`},
		{"flag overrides env", "5", Defaults{UserID: 4}, []string{"transactions", "delete", "--ids=1", "--deleted-by-user-id=6"}, `"deletedByUserId":6`},
	} {
		t.Run("delete/"+test.name, func(t *testing.T) {
			code, calls, stderr := run(t, test.envUser, test.defaults, `{"succeeded":[],"failed":[]}`, test.args...)
			if code != 0 || len(calls) != 1 || !strings.Contains(calls[0].body, test.want) {
				t.Fatalf("code=%d calls=%+v stderr=%s want body containing %s", code, calls, stderr, test.want)
			}
		})
	}

	// transactions restore: explicit flag > VOLTR_USER_ID > defaults.userId
	for _, test := range []struct {
		name     string
		envUser  string
		defaults Defaults
		args     []string
		want     string
	}{
		{"config default", "", Defaults{UserID: 4}, []string{"transactions", "restore", "--ids=1"}, `"restoredByUserId":4`},
		{"env overrides config", "5", Defaults{UserID: 4}, []string{"transactions", "restore", "--ids=1"}, `"restoredByUserId":5`},
		{"flag overrides env", "5", Defaults{UserID: 4}, []string{"transactions", "restore", "--ids=1", "--restored-by-user-id=6"}, `"restoredByUserId":6`},
	} {
		t.Run("restore/"+test.name, func(t *testing.T) {
			code, calls, stderr := run(t, test.envUser, test.defaults, `{"succeeded":[],"failed":[]}`, test.args...)
			if code != 0 || len(calls) != 1 || !strings.Contains(calls[0].body, test.want) {
				t.Fatalf("code=%d calls=%+v stderr=%s want body containing %s", code, calls, stderr, test.want)
			}
		})
	}

	// budgets get: falls back to VOLTR_USER_ID / defaults.userId only when neither owner flag is passed
	t.Run("budgets get defaults", func(t *testing.T) {
		code, calls, stderr := run(t, "", Defaults{UserID: 4}, `{"lines":[]}`, "budgets", "get", "--month=2026-07")
		if code != 0 || len(calls) != 1 || calls[0].uri != "/v1/budgets/monthly?month=7&userId=4&year=2026" {
			t.Fatalf("config default: code=%d calls=%+v stderr=%s", code, calls, stderr)
		}
		code, calls, stderr = run(t, "5", Defaults{UserID: 4}, `{"lines":[]}`, "budgets", "get", "--month=2026-07", "--create")
		if code != 0 || len(calls) != 1 || calls[0].method != http.MethodPost || !strings.Contains(calls[0].body, `"userId":5`) || strings.Contains(calls[0].body, `"householdId"`) {
			t.Fatalf("env create default: code=%d calls=%+v stderr=%s", code, calls, stderr)
		}
		// Explicit --household-id must NOT inherit userId from env or config.
		code, calls, stderr = run(t, "5", Defaults{UserID: 4}, `{"lines":[]}`, "budgets", "get", "--household-id=2", "--month=2026-07")
		if code != 0 || len(calls) != 1 || calls[0].uri != "/v1/budgets/monthly?householdId=2&month=7&year=2026" {
			t.Fatalf("explicit household: code=%d calls=%+v stderr=%s", code, calls, stderr)
		}
	})

	// transactions list: omitting --author-id stays unfiltered even when VOLTR_USER_ID and defaults.userId are set.
	t.Run("list does not filter by default user", func(t *testing.T) {
		code, calls, stderr := run(t, "5", Defaults{UserID: 4}, `[]`, "transactions", "list")
		if code != 0 || len(calls) != 1 || strings.Contains(calls[0].uri, "authorId") {
			t.Fatalf("code=%d calls=%+v stderr=%s", code, calls, stderr)
		}
	})

	// Missing user everywhere fails locally with exit code 2 and no HTTP call.
	for _, test := range []struct {
		name string
		args []string
		want string
	}{
		{"create", []string{"transactions", "create", "--amount=10", "--on=2026-07-01"}, "--author-id"},
		{"delete", []string{"transactions", "delete", "--ids=1"}, "--deleted-by-user-id"},
		{"restore", []string{"transactions", "restore", "--ids=1"}, "--restored-by-user-id"},
		{"budgets get", []string{"budgets", "get", "--month=2026-07"}, "--user-id"},
		{"households get both", []string{"households", "get", "--id=1", "--name=Home"}, "exactly one household selector"},
	} {
		t.Run("missing/"+test.name, func(t *testing.T) {
			code, calls, stderr := run(t, "", Defaults{}, `{}`, test.args...)
			if code != 2 || len(calls) != 0 || !strings.Contains(stderr, test.want) {
				t.Fatalf("code=%d calls=%+v stderr=%q want %q", code, calls, stderr, test.want)
			}
		})
	}
}
