package cli

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rdmm404/voltr-finance/internal/restclient"
)

type sent struct {
	method, uri, body string
}

// runCash runs a command against a server that answers every call with response.
func runCash(t *testing.T, response, stdin string, defaults Defaults, args ...string) (int, []sent, string) {
	t.Helper()
	var calls []sent
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		calls = append(calls, sent{request.Method, request.URL.RequestURI(), strings.TrimSpace(string(body))})
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(server.Close)
	client, err := restclient.New(restclient.Config{BaseURL: server.URL, APIKey: "key"})
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), args, strings.NewReader(stdin), &stdout, &stderr, client, defaults)
	return code, calls, stderr.String()
}

func TestCashCommandsSendWhatWasAsked(t *testing.T) {
	t.Setenv("VOLTR_USER_ID", "")
	t.Setenv("VOLTR_HOUSEHOLD_ID", "")
	defaults := Defaults{UserID: 1}
	for name, test := range map[string]struct {
		args      []string
		stdin     string
		response  string
		method    string
		uri, body string
	}{
		"projection":          {args: []string{"cash", "position", "--projection"}, response: `{}`, method: "GET", uri: "/v1/cash/position?projection=true&userId=1"},
		"settings":            {args: []string{"cash", "settings"}, response: `{}`, method: "GET", uri: "/v1/cash/settings?userId=1"},
		"settings user":       {args: []string{"cash", "settings", "--user-id", "4"}, response: `{}`, method: "GET", uri: "/v1/cash/settings?userId=4"},
		"settings set":        {args: []string{"cash", "settings", "set", "--cushion", "500"}, response: `{}`, method: "PATCH", uri: "/v1/cash/settings", body: `{"userId":1,"cushion":"500"}`},
		"reviewed":            {args: []string{"cash", "reviewed", "--through", "2026-03-09"}, response: `{}`, method: "POST", uri: "/v1/cash/checkpoints", body: `{"userId":1,"completeThrough":"2026-03-09"}`},
		"settings check days": {args: []string{"cash", "settings", "set", "--check-days", "7", "--save-from-months", "6"}, response: `{}`, method: "PATCH", uri: "/v1/cash/settings", body: `{"userId":1,"checkDays":7,"saveFromMonths":6}`},
		"account add": {
			args: []string{"accounts", "add", "TD Visa", "--kind", "card", "--balance", "12.50", "--payment-day", "28"}, response: `{}`, method: "POST", uri: "/v1/cash/accounts",
			body: `{"userId":1,"name":"TD Visa","kind":"card","paymentDay":28,"balance":"12.50"}`,
		},
		"account edit":    {args: []string{"accounts", "edit", "visa", "--payment-day", "31"}, response: `{}`, method: "PATCH", uri: "/v1/cash/accounts", body: `{"userId":1,"account":"visa","paymentDay":31}`},
		"account accept":  {args: []string{"accounts", "accept", "visa", "--reason", "a fee"}, response: `{}`, method: "POST", uri: "/v1/cash/accounts/accept", body: `{"userId":1,"account":"visa","reason":"a fee"}`},
		"account undo":    {args: []string{"accounts", "accept", "visa", "--undo"}, response: `{}`, method: "POST", uri: "/v1/cash/accounts/accept", body: `{"userId":1,"account":"visa","undo":true}`},
		"account history": {args: []string{"accounts", "history", "TD Visa"}, response: `{}`, method: "GET", uri: "/v1/cash/accounts/history?account=TD+Visa&userId=1"},
		"transfer add": {
			args: []string{"transfers", "add", "300", "--from", "chequing", "--to", "visa", "--on", "2026-03-31", "--notes", "march"}, response: `{}`, method: "POST", uri: "/v1/cash/transfers",
			body: `{"userId":1,"from":"chequing","to":"visa","amount":"300","on":"2026-03-31","notes":"march"}`,
		},
		"transfer list":   {args: []string{"transfers", "list", "--account", "visa"}, response: `[]`, method: "GET", uri: "/v1/cash/transfers?account=visa&userId=1"},
		"transfer delete": {args: []string{"transfers", "delete", "4"}, response: `{}`, method: "POST", uri: "/v1/cash/transfers/delete", body: `{"userId":1,"id":4}`},
		"recurring add": {
			args:     []string{"recurring", "add", "Phone", "--subscription", "--amount", "55", "--due", "2026-03-15", "--every", "month", "--category", "phone", "--personal", "--from-account", "visa", "--statement-name", "TELCO", "--already-in-budget"},
			response: `{}`, method: "POST", uri: "/v1/cash/costs",
			body: `{"userId":1,"name":"Phone","kind":"subscription","amount":"55","firstDueOn":"2026-03-15","every":{"count":1,"unit":"month"},"category":"phone","fromAccount":"visa","statementNames":["TELCO"],"alreadyInBudget":true}`,
		},
		"recurring rough": {
			args:     []string{"recurring", "add", "Hydro", "--amount", "90", "--rough", "--due", "2026-03-15", "--every", "3 months", "--no-save-up"},
			response: `{}`, method: "POST", uri: "/v1/cash/costs",
			body: `{"userId":1,"name":"Hydro","kind":"bill","amount":"90","rough":true,"firstDueOn":"2026-03-15","every":{"count":3,"unit":"month"},"saveUp":false}`,
		},
		"recurring price":   {args: []string{"recurring", "price", "Phone", "60", "--from", "2026-04-01"}, response: `{}`, method: "PATCH", uri: "/v1/cash/costs", body: `{"userId":1,"cost":"Phone","amount":"60","priceFrom":"2026-04-01"}`},
		"recurring list":    {args: []string{"recurring", "list"}, response: `{}`, method: "GET", uri: "/v1/cash/recurring?userId=1"},
		"recurring suggest": {args: []string{"recurring", "suggest"}, response: `[]`, method: "GET", uri: "/v1/cash/recurring/suggestions?userId=1"},
		"recurring end":     {args: []string{"recurring", "end", "Phone", "--last", "2026-05-15"}, response: `{}`, method: "POST", uri: "/v1/cash/costs/end", body: `{"userId":1,"cost":"Phone","lastOn":"2026-05-15"}`},
		"balances": {
			args: []string{"accounts", "check", "chequing=1200.50", "TD Visa=-3", "--as-of", "2026-03-09T18:00:00-04:00"}, response: `[]`, method: "POST", uri: "/v1/cash/accounts/check",
			body: `{"userId":1,"balances":[{"account":"chequing","amount":"1200.50"},{"account":"TD Visa","amount":"-3"}],"asOf":"2026-03-09T18:00:00-04:00"}`,
		},
		"receive on a day": {
			args: []string{"pay", "receive", "2026-03-06", "--amount", "10", "--on", "2026-03-06"}, response: `{}`, method: "POST", uri: "/v1/cash/pays/receive",
			body: `{"userId":1,"payOn":"2026-03-06","amount":"10","on":"2026-03-06"}`,
		},
		"moved at a time": {
			args: []string{"pay", "moved", "2026-03-06", "--at", "2026-03-06T09:00:00Z", "--to", "buffer"}, response: `{}`, method: "POST", uri: "/v1/cash/pays/moved",
			body: `{"userId":1,"payOn":"2026-03-06","to":"buffer","at":"2026-03-06T09:00:00Z"}`,
		},
		"set aside none": {args: []string{"pay", "set-aside", "2026-03-06", "--none"}, response: `{}`, method: "POST", uri: "/v1/cash/pays/set-aside", body: `{"userId":1,"payOn":"2026-03-06","amount":"0"}`},
		"load csv": {
			args: []string{"pay", "load"}, stdin: "date,amount\n2026-04-02, 2100\n2026-04-17\n", response: `{}`, method: "POST", uri: "/v1/cash/pays/schedule",
			body: `{"userId":1,"pays":[{"date":"2026-04-02","amount":"2100"},{"date":"2026-04-17"}]}`,
		},
		"load json": {
			args: []string{"pay", "load", "--source", "Job"}, stdin: `[{"date":"2026-04-02"}]`, response: `{}`, method: "POST", uri: "/v1/cash/pays/schedule",
			body: `{"userId":1,"source":"Job","pays":[{"date":"2026-04-02"}]}`,
		},
		"cost pay": {
			args: []string{"costs", "pay", "Bike tax", "2026-03-31", "--on", "2026-03-30", "--from-account", "visa", "--transaction-id", "9"}, response: `{}`, method: "POST", uri: "/v1/cash/costs/pay",
			body: `{"userId":1,"cost":"Bike tax","dueOn":"2026-03-31","on":"2026-03-30","fromAccount":"visa","transactionId":9}`,
		},
		"cost change": {args: []string{"costs", "change", "rent", "2026-04-01", "--to", "2026-04-03"}, response: `{}`, method: "POST", uri: "/v1/cash/costs/change", body: `{"userId":1,"cost":"rent","dueOn":"2026-04-01","movedTo":"2026-04-03"}`},
		"cost add":    {args: []string{"costs", "add", "Bike tax", "--amount", "90", "--due", "2026-04-01", "--rough"}, response: `{}`, method: "POST", uri: "/v1/cash/costs", body: `{"userId":1,"name":"Bike tax","kind":"one_off","amount":"90","rough":true,"firstDueOn":"2026-04-01"}`},
		"cost edit":   {args: []string{"costs", "edit", "rent", "--next-month-budget=false"}, response: `{}`, method: "PATCH", uri: "/v1/cash/costs", body: `{"userId":1,"cost":"rent","budgetMonthOffset":0}`},
		"rules end":   {args: []string{"pay", "rules", "end", "5", "--last", "2026-05-01"}, response: `{}`, method: "POST", uri: "/v1/cash/pay-rules/end", body: `{"userId":1,"ruleId":5,"endsOn":"2026-05-01"}`},
	} {
		t.Run(name, func(t *testing.T) {
			code, calls, stderr := runCash(t, test.response, test.stdin, defaults, test.args...)
			if code != 0 || len(calls) != 1 {
				t.Fatalf("code=%d calls=%v stderr=%s", code, calls, stderr)
			}
			if got := (sent{test.method, test.uri, test.body}); calls[0] != got {
				t.Fatalf("sent %+v, want %+v", calls[0], got)
			}
		})
	}
}

func TestCashCommandsExplainMistakesWithoutCalling(t *testing.T) {
	t.Setenv("VOLTR_USER_ID", "")
	t.Setenv("VOLTR_HOUSEHOLD_ID", "")
	for name, test := range map[string]struct {
		defaults Defaults
		args     []string
		want     string
	}{
		"no user":       {args: []string{"accounts", "list"}, want: "--user-id"},
		"balance":       {defaults: Defaults{UserID: 1}, args: []string{"accounts", "check", "visa"}, want: "name=amount"},
		"both times":    {defaults: Defaults{UserID: 1}, args: []string{"pay", "moved", "2026-03-06", "--on", "2026-03-06", "--at", "2026-03-06T09:00:00Z"}, want: "can't be used together"},
		"bad time":      {defaults: Defaults{UserID: 1}, args: []string{"pay", "moved", "2026-03-06", "--at", "yesterday"}, want: "RFC3339"},
		"set aside":     {defaults: Defaults{UserID: 1}, args: []string{"pay", "set-aside", "2026-03-06"}, want: "--use-rule"},
		"rule amount":   {defaults: Defaults{UserID: 1}, args: []string{"pay", "rules", "add"}, want: "--whole"},
		"cost owner":    {defaults: Defaults{UserID: 1, HouseholdIDs: []int64{2}}, args: []string{"costs", "add", "Rent", "--amount", "1", "--due", "2026-04-01", "--category", "rent"}, want: "--personal"},
		"bad schedule":  {defaults: Defaults{UserID: 1}, args: []string{"pay", "load"}, want: "cannot read the schedule"},
		"format":        {defaults: Defaults{UserID: 1}, args: []string{"cash", "position", "--format", "xml"}, want: "json"},
		"negative user": {args: []string{"accounts", "list", "--user-id", "-1"}, want: "no user"},
	} {
		t.Run(name, func(t *testing.T) {
			code, calls, stderr := runCash(t, `{}`, "", test.defaults, test.args...)
			if code != 2 || len(calls) != 0 || !strings.Contains(stderr, test.want) {
				t.Fatalf("code=%d calls=%v stderr=%q, want %q", code, calls, stderr, test.want)
			}
		})
	}
}

func TestUserAndHouseholdPrecedence(t *testing.T) {
	defaults := Defaults{UserID: 1, HouseholdIDs: []int64{2}}
	for _, test := range []struct {
		envUser, envHousehold string
		flags                 []string
		want                  string
	}{
		{want: "/v1/cash/position?householdId=2&userId=1"},
		{envUser: "3", envHousehold: "4,5", want: "/v1/cash/position?householdId=4&householdId=5&userId=3"},
		{envUser: "3", envHousehold: "4", flags: []string{"--user-id", "6", "--household-id", "7"}, want: "/v1/cash/position?householdId=7&userId=6"},
	} {
		t.Setenv("VOLTR_USER_ID", test.envUser)
		t.Setenv("VOLTR_HOUSEHOLD_ID", test.envHousehold)
		code, calls, stderr := runCash(t, `{}`, "", defaults, append([]string{"cash", "position"}, test.flags...)...)
		if code != 0 || len(calls) != 1 || calls[0].uri != test.want {
			t.Errorf("code=%d calls=%v stderr=%s, want %s", code, calls, stderr, test.want)
		}
	}
}
