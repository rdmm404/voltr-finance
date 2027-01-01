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
		"settings set":        {args: []string{"cash", "settings", "set", "--cushion-amount", "500"}, response: `{}`, method: "PATCH", uri: "/v1/cash/settings", body: `{"userId":1,"cushionAmount":"500"}`},
		"reviewed":            {args: []string{"cash", "reviewed", "--through", "2026-03-09"}, response: `{}`, method: "POST", uri: "/v1/cash/checkpoints", body: `{"userId":1,"completeThrough":"2026-03-09"}`},
		"settings check days": {args: []string{"cash", "settings", "set", "--bank-check-every-days", "7", "--auto-save-min-interval-months", "6"}, response: `{}`, method: "PATCH", uri: "/v1/cash/settings", body: `{"userId":1,"bankCheckEveryDays":7,"autoSaveMinIntervalMonths":6}`},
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
			args:     []string{"recurring", "add", "Phone", "--subscription", "--amount", "55", "--due", "2026-03-15", "--every", "month", "--category", "phone", "--personal", "--from-account", "visa", "--statement-pattern", "telco|mobile co", "--already-in-budget"},
			response: `{}`, method: "POST", uri: "/v1/cash/costs",
			body: `{"userId":1,"name":"Phone","kind":"subscription","amount":"55","firstDueOn":"2026-03-15","every":{"count":1,"unit":"month"},"category":"phone","fromAccount":"visa","statementPattern":"telco|mobile co","alreadyInBudget":true}`,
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
		"source add":      {args: []string{"pay", "sources", "add", "Job", "--frequency", "biweekly", "--anchor", "2026-01-09", "--salary", "60000"}, response: `{}`, method: "POST", uri: "/v1/cash/pay-sources", body: `{"userId":1,"name":"Job","frequency":"biweekly","anchorOn":"2026-01-09","salary":"60000"}`},
		"salary set":      {args: []string{"pay", "salary", "set", "65000", "--from", "2026-04-01"}, response: `{}`, method: "PATCH", uri: "/v1/cash/pay-sources/payroll", body: `{"userId":1,"salaries":[{"effectiveOn":"2026-04-01","annual":"65000"}]}`},
		"salary remove":   {args: []string{"pay", "salary", "remove", "2026-04-01"}, response: `{}`, method: "PATCH", uri: "/v1/cash/pay-sources/payroll", body: `{"userId":1,"removeSalaries":["2026-04-01"]}`},
		"payroll show":    {args: []string{"pay", "payroll", "show"}, response: `{}`, method: "GET", uri: "/v1/cash/pay-sources/payroll?userId=1"},
		"payroll set":     {args: []string{"pay", "payroll", "set", "--retirement-percent", "5", "--retirement-from", "2026-04", "--no-tax-at-source"}, response: `{}`, method: "PATCH", uri: "/v1/cash/pay-sources/payroll", body: `{"userId":1,"retirementPercent":5,"retirementFrom":"2026-04","taxAtSource":false}`},
		"payroll match":   {args: []string{"pay", "payroll", "match", "3=1", "5=0.5"}, response: `{}`, method: "PATCH", uri: "/v1/cash/pay-sources/payroll", body: `{"userId":1,"match":[{"upToPercent":3,"rate":1},{"upToPercent":5,"rate":0.5}]}`},
		"payroll unmatch": {args: []string{"pay", "payroll", "match", "--none"}, response: `{}`, method: "PATCH", uri: "/v1/cash/pay-sources/payroll", body: `{"userId":1,"match":[]}`},
		"deduction set":   {args: []string{"pay", "payroll", "deduction", "set", "Insurance", "10"}, response: `{}`, method: "PATCH", uri: "/v1/cash/pay-sources/payroll", body: `{"userId":1,"deductions":[{"name":"Insurance","perPay":"10"}]}`},
		"receive on a day": {
			args: []string{"pay", "receive", "2026-03-06", "--amount", "10", "--on", "2026-03-06"}, response: `{}`, method: "POST", uri: "/v1/cash/pays/receive",
			body: `{"userId":1,"payOn":"2026-03-06","amount":"10","on":"2026-03-06"}`,
		},
		"receive at a time": {
			args: []string{"pay", "receive", "2026-03-06", "--amount", "10", "--at", "2026-03-06T09:00:00Z"}, response: `{}`, method: "POST", uri: "/v1/cash/pays/receive",
			body: `{"userId":1,"payOn":"2026-03-06","amount":"10","at":"2026-03-06T09:00:00Z"}`,
		},
		"load csv": {
			args: []string{"pay", "load"}, stdin: "date,amount\n2026-04-02, 2100\n2026-04-17\n", response: `{}`, method: "POST", uri: "/v1/cash/pays/schedule",
			body: `{"userId":1,"pays":[{"date":"2026-04-02","amount":"2100"},{"date":"2026-04-17"}]}`,
		},
		"load json": {
			args: []string{"pay", "load", "--source", "Job"}, stdin: `[{"date":"2026-04-02"}]`, response: `{}`, method: "POST", uri: "/v1/cash/pays/schedule",
			body: `{"userId":1,"source":"Job","pays":[{"date":"2026-04-02"}]}`,
		},
		"cost link": {
			args: []string{"costs", "link", "Bike tax", "2026-03-31", "--transaction-id", "9", "--transaction-id", "12", "--more"}, response: `{}`, method: "POST", uri: "/v1/cash/costs/link",
			body: `{"userId":1,"cost":"Bike tax","dueOn":"2026-03-31","transactionIds":[9,12],"more":true}`,
		},
		"bill unlinked":      {args: []string{"recurring", "unlink", "Rent", "2026-03-31", "--transaction-id", "9"}, response: `{}`, method: "POST", uri: "/v1/cash/costs/unlink", body: `{"userId":1,"cost":"Rent","dueOn":"2026-03-31","transactionIds":[9]}`},
		"cost saved later":   {args: []string{"costs", "add", "Trip", "--amount", "3000", "--due", "2026-11-20", "--save-from", "2026-05"}, response: `{}`, method: "POST", uri: "/v1/cash/costs", body: `{"userId":1,"name":"Trip","kind":"one_off","amount":"3000","firstDueOn":"2026-11-20","saveFrom":"2026-05"}`},
		"settings save min":  {args: []string{"cash", "settings", "set", "--auto-save-min-amount", "150"}, response: `{}`, method: "PATCH", uri: "/v1/cash/settings", body: `{"userId":1,"autoSaveMinAmount":"150"}`},
		"bill closed":        {args: []string{"recurring", "link", "Rent", "2026-03-31", "--close"}, response: `{}`, method: "POST", uri: "/v1/cash/costs/link", body: `{"userId":1,"cost":"Rent","dueOn":"2026-03-31","close":true}`},
		"cost change":        {args: []string{"costs", "change", "rent", "2026-04-01", "--to", "2026-04-03"}, response: `{}`, method: "POST", uri: "/v1/cash/costs/change", body: `{"userId":1,"cost":"rent","dueOn":"2026-04-01","movedTo":"2026-04-03"}`},
		"cost add":           {args: []string{"costs", "add", "Bike tax", "--amount", "90", "--due", "2026-04-01", "--rough"}, response: `{}`, method: "POST", uri: "/v1/cash/costs", body: `{"userId":1,"name":"Bike tax","kind":"one_off","amount":"90","rough":true,"firstDueOn":"2026-04-01"}`},
		"cost from a pocket": {args: []string{"costs", "add", "Trip", "--amount", "3000", "--due", "2026-11-20", "--from-account", "Big trip", "--no-save-up"}, response: `{}`, method: "POST", uri: "/v1/cash/costs", body: `{"userId":1,"name":"Trip","kind":"one_off","amount":"3000","firstDueOn":"2026-11-20","fromAccount":"Big trip","saveUp":false}`},
		"saved in a pocket":  {args: []string{"costs", "add", "Trip", "--amount", "3000", "--due", "2026-11-20", "--pocket", "savings/trip"}, response: `{}`, method: "POST", uri: "/v1/cash/costs", body: `{"userId":1,"name":"Trip","kind":"one_off","amount":"3000","firstDueOn":"2026-11-20","pocket":"savings/trip"}`},
		"own pocket":         {args: []string{"recurring", "edit", "Insurance", "--own-pocket", "--statement-pattern", ""}, response: `{}`, method: "PATCH", uri: "/v1/cash/costs", body: `{"userId":1,"cost":"Insurance","clearPocket":true,"statementPattern":""}`},
		"transfer preview":   {args: []string{"transfers", "add", "70", "--from", "Insurance", "--to", "chequing", "--preview", "--household-id", "2"}, response: `{}`, method: "POST", uri: "/v1/cash/transfers", body: `{"userId":1,"from":"Insurance","to":"chequing","amount":"70","preview":true,"householdIds":[2]}`},
		"pocket":             {args: []string{"accounts", "add", "Big trip", "--pocket-of", "Savings"}, response: `{}`, method: "POST", uri: "/v1/cash/accounts", body: `{"userId":1,"name":"Big trip","kind":"","pocketOf":"Savings"}`},
		"cost edit":          {args: []string{"costs", "edit", "rent", "--next-month-budget=false"}, response: `{}`, method: "PATCH", uri: "/v1/cash/costs", body: `{"userId":1,"cost":"rent","budgetMonthOffset":0}`},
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
		"no user":         {args: []string{"accounts", "list"}, want: "--user-id"},
		"balance":         {defaults: Defaults{UserID: 1}, args: []string{"accounts", "check", "visa"}, want: "name=amount"},
		"both times":      {defaults: Defaults{UserID: 1}, args: []string{"pay", "receive", "2026-03-06", "--amount", "1", "--on", "2026-03-06", "--at", "2026-03-06T09:00:00Z"}, want: "can't be used together"},
		"bad time":        {defaults: Defaults{UserID: 1}, args: []string{"pay", "receive", "2026-03-06", "--amount", "1", "--at", "yesterday"}, want: "RFC3339"},
		"nothing to link": {defaults: Defaults{UserID: 1}, args: []string{"costs", "link", "Rent", "2026-04-01"}, want: "--transaction-id"},
		"close and more":  {defaults: Defaults{UserID: 1}, args: []string{"costs", "link", "Rent", "2026-04-01", "--close", "--more"}, want: "can't be used together"},
		"cost owner":      {defaults: Defaults{UserID: 1, HouseholdIDs: []int64{2}}, args: []string{"costs", "add", "Rent", "--amount", "1", "--due", "2026-04-01", "--category", "rent"}, want: "--personal"},
		"account kind":    {defaults: Defaults{UserID: 1}, args: []string{"accounts", "add", "X"}, want: "--pocket-of"},
		"kind and pocket": {defaults: Defaults{UserID: 1}, args: []string{"accounts", "add", "X", "--kind", "savings", "--pocket-of", "Y"}, want: "can't be used together"},
		"source pay":      {defaults: Defaults{UserID: 1}, args: []string{"pay", "sources", "add", "Job", "--frequency", "monthly", "--anchor", "2026-01-09"}, want: "--salary"},
		"match":           {defaults: Defaults{UserID: 1}, args: []string{"pay", "payroll", "match", "3"}, want: "percent=rate"},
		"bad schedule":    {defaults: Defaults{UserID: 1}, args: []string{"pay", "load"}, want: "cannot read the schedule"},
		"format":          {defaults: Defaults{UserID: 1}, args: []string{"cash", "position", "--format", "xml"}, want: "json"},
		"negative user":   {args: []string{"accounts", "list", "--user-id", "-1"}, want: "no user"},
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
