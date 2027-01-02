package cli

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rdmm404/voltr-finance/internal/api"
	"rdmm404/voltr-finance/internal/restclient"
)

type sent struct {
	method, uri, body string
}

const (
	testAccountsFixture = `[
		{"id":10,"name":"Chequing","kind":"chequing"},
		{"id":11,"name":"Visa","kind":"card"},
		{"id":12,"name":"TD Visa","kind":"card"},
		{"id":13,"name":"Savings","kind":"savings"},
		{"id":14,"name":"Trip","kind":"pocket","pocketOf":"Savings"},
		{"id":15,"name":"Big trip","kind":"pocket","pocketOf":"Savings"},
		{"id":16,"name":"Insurance","kind":"pocket","pocketOf":"Chequing"}
	]`
	testPaySourcesFixture = `[
		{"id":20,"name":"Job","frequency":"biweekly","anchorOn":"2026-01-09"}
	]`
	testCostsFixture = `[
		{"id":30,"name":"Phone","kind":"subscription","amount":"55.00","firstDueOn":"2026-03-15"},
		{"id":31,"name":"Rent","kind":"bill","amount":"1000.00","firstDueOn":"2026-03-01"},
		{"id":32,"name":"Bike tax","kind":"one_off","amount":"90.00","firstDueOn":"2026-03-31"},
		{"id":33,"name":"Insurance","kind":"bill","amount":"360.00","firstDueOn":"2026-11-14"}
	]`
)

// runCash runs a command against a server that serves lookup fixtures on list endpoints
// and responds with response for the action call.
func runCash(t *testing.T, response, stdin string, defaults Defaults, args ...string) (int, []sent, string) {
	t.Helper()
	return runCashWithFixtures(t, testAccountsFixture, testPaySourcesFixture, testCostsFixture, response, stdin, defaults, args...)
}

func runCashWithFixtures(t *testing.T, accountsJSON, sourcesJSON, costsJSON, response, stdin string, defaults Defaults, args ...string) (int, []sent, string) {
	t.Helper()
	var calls []sent
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		calls = append(calls, sent{request.Method, request.URL.RequestURI(), strings.TrimSpace(string(body))})
		if request.Method == http.MethodGet {
			switch request.URL.Path {
			case "/v1/cash/accounts":
				_, _ = io.WriteString(w, accountsJSON)
				return
			case "/v1/cash/pay-sources":
				_, _ = io.WriteString(w, sourcesJSON)
				return
			case "/v1/cash/costs":
				_, _ = io.WriteString(w, costsJSON)
				return
			}
		}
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
		wantCalls int
		method    string
		uri, body string
	}{
		"projection":          {args: []string{"cash", "position", "--projection"}, response: `{}`, wantCalls: 1, method: "GET", uri: "/v1/cash/position?projection=true&userId=1"},
		"settings":            {args: []string{"cash", "settings"}, response: `{}`, wantCalls: 1, method: "GET", uri: "/v1/cash/settings?userId=1"},
		"settings user":       {args: []string{"cash", "settings", "--user-id", "4"}, response: `{}`, wantCalls: 1, method: "GET", uri: "/v1/cash/settings?userId=4"},
		"settings set":        {args: []string{"cash", "settings", "set", "--cushion-amount", "500"}, response: `{}`, wantCalls: 1, method: "PATCH", uri: "/v1/cash/settings?userId=1", body: `{"cushionAmount":"500"}`},
		"reviewed":            {args: []string{"cash", "reviewed", "--through", "2026-03-09"}, response: `{}`, wantCalls: 1, method: "POST", uri: "/v1/cash/checkpoints?userId=1", body: `{"completeThrough":"2026-03-09"}`},
		"settings check days": {args: []string{"cash", "settings", "set", "--bank-check-every-days", "7", "--auto-save-min-interval-months", "6"}, response: `{}`, wantCalls: 1, method: "PATCH", uri: "/v1/cash/settings?userId=1", body: `{"bankCheckEveryDays":7,"autoSaveMinIntervalMonths":6}`},
		"account add": {
			args: []string{"accounts", "add", "TD Visa", "--kind", "card", "--balance", "12.50", "--payment-day", "28"}, response: `{}`, wantCalls: 1, method: "POST", uri: "/v1/cash/accounts?userId=1",
			body: `{"name":"TD Visa","kind":"card","paymentDay":28,"balance":"12.50"}`,
		},
		"account edit":           {args: []string{"accounts", "edit", "visa", "--payment-day", "31"}, response: `{}`, wantCalls: 2, method: "PATCH", uri: "/v1/cash/accounts/11?userId=1", body: `{"paymentDay":31}`},
		"account edit by id":     {args: []string{"accounts", "edit", "11", "--payment-day", "31"}, response: `{}`, wantCalls: 1, method: "PATCH", uri: "/v1/cash/accounts/11?userId=1", body: `{"paymentDay":31}`},
		"account accept":         {args: []string{"accounts", "accept", "visa", "--reason", "a fee"}, response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/accounts/11/accept?userId=1", body: `{"reason":"a fee"}`},
		"account undo":           {args: []string{"accounts", "accept", "visa", "--undo"}, response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/accounts/11/accept?userId=1", body: `{"undo":true}`},
		"account close":          {args: []string{"accounts", "close", "visa", "--on", "2026-03-10"}, response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/accounts/11/close?userId=1", body: `{"closedOn":"2026-03-10"}`},
		"account history":        {args: []string{"accounts", "history", "TD Visa"}, response: `{}`, wantCalls: 2, method: "GET", uri: "/v1/cash/accounts/12/history?userId=1"},
		"account history by id":  {args: []string{"accounts", "history", "12"}, response: `{}`, wantCalls: 1, method: "GET", uri: "/v1/cash/accounts/12/history?userId=1"},
		"transfer add": {
			args: []string{"transfers", "add", "300", "--from", "chequing", "--to", "visa", "--on", "2026-03-31", "--notes", "march"}, response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/transfers?userId=1",
			body: `{"fromAccountId":10,"toAccountId":11,"amount":"300","on":"2026-03-31","notes":"march"}`,
		},
		"transfer list":   {args: []string{"transfers", "list", "--account", "visa"}, response: `[]`, wantCalls: 2, method: "GET", uri: "/v1/cash/transfers?accountId=11&userId=1"},
		"transfer delete": {args: []string{"transfers", "delete", "4"}, response: `{}`, wantCalls: 1, method: "DELETE", uri: "/v1/cash/transfers/4?userId=1"},
		"recurring add": {
			args:     []string{"recurring", "add", "Phone", "--subscription", "--amount", "55", "--due", "2026-03-15", "--every", "month", "--category", "phone", "--personal", "--from-account", "visa", "--statement-pattern", "telco|mobile co"},
			response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/costs?userId=1",
			body: `{"name":"Phone","kind":"subscription","amount":"55","firstDueOn":"2026-03-15","every":{"count":1,"unit":"month"},"category":"phone","fromAccountId":11,"statementPattern":"telco|mobile co"}`,
		},
		"recurring rough": {
			args:     []string{"recurring", "add", "Hydro", "--amount", "90", "--rough", "--due", "2026-03-15", "--every", "3 months", "--no-save-up"},
			response: `{}`, wantCalls: 1, method: "POST", uri: "/v1/cash/costs?userId=1",
			body: `{"name":"Hydro","kind":"bill","amount":"90","rough":true,"firstDueOn":"2026-03-15","every":{"count":3,"unit":"month"},"saveUp":false}`,
		},
		"recurring price":   {args: []string{"recurring", "price", "Phone", "60", "--from", "2026-04-01"}, response: `{}`, wantCalls: 2, method: "PATCH", uri: "/v1/cash/costs/30?userId=1", body: `{"amount":"60","priceFrom":"2026-04-01"}`},
		"recurring list":    {args: []string{"recurring", "list"}, response: `{}`, wantCalls: 1, method: "GET", uri: "/v1/cash/recurring?userId=1"},
		"recurring suggest": {args: []string{"recurring", "suggest"}, response: `[]`, wantCalls: 1, method: "GET", uri: "/v1/cash/recurring/suggestions?userId=1"},
		"recurring end":     {args: []string{"recurring", "end", "Phone", "--last", "2026-05-15"}, response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/costs/30/end?userId=1", body: `{"lastOn":"2026-05-15"}`},
		"balances": {
			// Resolves both account names in a single ListAccounts call, then calls POST /v1/cash/account-checks.
			args: []string{"accounts", "check", "chequing=1200.50", "TD Visa=-3", "--as-of", "2026-03-09T18:00:00-04:00"}, response: `[]`, wantCalls: 2, method: "POST", uri: "/v1/cash/account-checks?userId=1",
			body: `{"balances":[{"accountId":10,"amount":"1200.50"},{"accountId":12,"amount":"-3"}],"asOf":"2026-03-09T18:00:00-04:00"}`,
		},
		"source add":      {args: []string{"pay", "sources", "add", "Job", "--frequency", "biweekly", "--anchor", "2026-01-09", "--salary", "60000"}, response: `{}`, wantCalls: 1, method: "POST", uri: "/v1/cash/pay-sources?userId=1", body: `{"name":"Job","frequency":"biweekly","anchorOn":"2026-01-09","salary":"60000"}`},
		"source edit":     {args: []string{"pay", "sources", "edit", "job", "--net", "2100"}, response: `{}`, wantCalls: 2, method: "PATCH", uri: "/v1/cash/pay-sources/20?userId=1", body: `{"fixedNet":"2100"}`},
		"source end":      {args: []string{"pay", "sources", "end", "job", "--last", "2026-12-31"}, response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/pay-sources/20/end?userId=1", body: `{"lastPayOn":"2026-12-31"}`},
		"salary set":      {args: []string{"pay", "salary", "set", "65000", "--from", "2026-04-01"}, response: `{}`, wantCalls: 2, method: "PATCH", uri: "/v1/cash/pay-sources/20/payroll?userId=1", body: `{"salaries":[{"effectiveOn":"2026-04-01","annual":"65000"}]}`},
		"salary remove":   {args: []string{"pay", "salary", "remove", "2026-04-01"}, response: `{}`, wantCalls: 2, method: "PATCH", uri: "/v1/cash/pay-sources/20/payroll?userId=1", body: `{"removeSalaries":["2026-04-01"]}`},
		"payroll show":    {args: []string{"pay", "payroll", "show"}, response: `{}`, wantCalls: 2, method: "GET", uri: "/v1/cash/pay-sources/20/payroll?userId=1"},
		"payroll set":     {args: []string{"pay", "payroll", "set", "--retirement-percent", "5", "--retirement-from", "2026-04", "--no-tax-at-source"}, response: `{}`, wantCalls: 2, method: "PATCH", uri: "/v1/cash/pay-sources/20/payroll?userId=1", body: `{"retirementPercent":5,"retirementFrom":"2026-04","taxAtSource":false}`},
		"payroll match":   {args: []string{"pay", "payroll", "match", "3=1", "5=0.5"}, response: `{}`, wantCalls: 2, method: "PATCH", uri: "/v1/cash/pay-sources/20/payroll?userId=1", body: `{"match":[{"upToPercent":3,"rate":1},{"upToPercent":5,"rate":0.5}]}`},
		"payroll unmatch": {args: []string{"pay", "payroll", "match", "--none"}, response: `{}`, wantCalls: 2, method: "PATCH", uri: "/v1/cash/pay-sources/20/payroll?userId=1", body: `{"match":[]}`},
		"deduction set":   {args: []string{"pay", "payroll", "deduction", "set", "Insurance", "10"}, response: `{}`, wantCalls: 2, method: "PATCH", uri: "/v1/cash/pay-sources/20/payroll?userId=1", body: `{"deductions":[{"name":"Insurance","perPay":"10"}]}`},
		"pay list":        {args: []string{"pay", "list", "--source", "Job", "--from", "2026-03-01"}, response: `[]`, wantCalls: 2, method: "GET", uri: "/v1/cash/pays?from=2026-03-01&paySourceId=20&userId=1"},
		"receive on a day": {
			args: []string{"pay", "receive", "2026-03-06", "--amount", "10", "--on", "2026-03-06"}, response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/pay-sources/20/pays/2026-03-06/receive?userId=1",
			body: `{"amount":"10","on":"2026-03-06"}`,
		},
		"receive at a time": {
			args: []string{"pay", "receive", "2026-03-06", "--amount", "10", "--at", "2026-03-06T09:00:00Z"}, response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/pay-sources/20/pays/2026-03-06/receive?userId=1",
			body: `{"amount":"10","at":"2026-03-06T09:00:00Z"}`,
		},
		"pay undo":    {args: []string{"pay", "undo", "2026-03-06"}, response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/pay-sources/20/pays/2026-03-06/undo?userId=1"},
		"pay waiting": {args: []string{"pay", "waiting", "2026-03-06", "--source", "20"}, response: `{}`, wantCalls: 1, method: "POST", uri: "/v1/cash/pay-sources/20/pays/2026-03-06/waiting?userId=1"},
		"load csv": {
			args: []string{"pay", "load"}, stdin: "date,amount\n2026-04-02, 2100\n2026-04-17\n", response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/pay-sources/20/schedule?userId=1",
			body: `{"pays":[{"date":"2026-04-02","amount":"2100"},{"date":"2026-04-17"}]}`,
		},
		"load json": {
			args: []string{"pay", "load", "--source", "Job"}, stdin: `[{"date":"2026-04-02"}]`, response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/pay-sources/20/schedule?userId=1",
			body: `{"pays":[{"date":"2026-04-02"}]}`,
		},
		"cost link": {
			args: []string{"costs", "link", "Bike tax", "2026-03-31", "--transaction-id", "9", "--transaction-id", "12", "--more"}, response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/costs/32/occurrences/2026-03-31/link?userId=1",
			body: `{"transactionIds":[9,12],"more":true}`,
		},
		"bill unlinked":      {args: []string{"recurring", "unlink", "Rent", "2026-03-31", "--transaction-id", "9"}, response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/costs/31/occurrences/2026-03-31/unlink?userId=1", body: `{"transactionIds":[9]}`},
		"cost skip":          {args: []string{"costs", "skip", "Rent", "2026-04-01"}, response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/costs/31/occurrences/2026-04-01/skip?userId=1"},
		"cost undo":          {args: []string{"costs", "undo", "31", "2026-04-01"}, response: `{}`, wantCalls: 1, method: "POST", uri: "/v1/cash/costs/31/occurrences/2026-04-01/undo?userId=1"},
		"cost upcoming":      {args: []string{"costs", "upcoming", "--cost", "Rent", "--to", "2026-04-30"}, response: `[]`, wantCalls: 2, method: "GET", uri: "/v1/cash/costs/upcoming?costId=31&to=2026-04-30&userId=1"},
		"cost saved later":   {args: []string{"costs", "add", "Trip", "--amount", "3000", "--due", "2026-11-20", "--save-from", "2026-05"}, response: `{}`, wantCalls: 1, method: "POST", uri: "/v1/cash/costs?userId=1", body: `{"name":"Trip","kind":"one_off","amount":"3000","firstDueOn":"2026-11-20","saveFrom":"2026-05"}`},
		"settings save min":  {args: []string{"cash", "settings", "set", "--auto-save-min-amount", "150"}, response: `{}`, wantCalls: 1, method: "PATCH", uri: "/v1/cash/settings?userId=1", body: `{"autoSaveMinAmount":"150"}`},
		"bill closed":        {args: []string{"recurring", "link", "Rent", "2026-03-31", "--close"}, response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/costs/31/occurrences/2026-03-31/link?userId=1", body: `{"close":true}`},
		"cost change":        {args: []string{"costs", "change", "rent", "2026-04-01", "--to", "2026-04-03"}, response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/costs/31/occurrences/2026-04-01/change?userId=1", body: `{"movedTo":"2026-04-03"}`},
		"cost add":           {args: []string{"costs", "add", "Bike tax", "--amount", "90", "--due", "2026-04-01", "--rough"}, response: `{}`, wantCalls: 1, method: "POST", uri: "/v1/cash/costs?userId=1", body: `{"name":"Bike tax","kind":"one_off","amount":"90","rough":true,"firstDueOn":"2026-04-01"}`},
		"cost from a pocket": {args: []string{"costs", "add", "Trip", "--amount", "3000", "--due", "2026-11-20", "--from-account", "Big trip", "--no-save-up"}, response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/costs?userId=1", body: `{"name":"Trip","kind":"one_off","amount":"3000","firstDueOn":"2026-11-20","fromAccountId":15,"saveUp":false}`},
		"saved in a pocket":  {args: []string{"costs", "add", "Trip", "--amount", "3000", "--due", "2026-11-20", "--pocket", "savings/trip"}, response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/costs?userId=1", body: `{"name":"Trip","kind":"one_off","amount":"3000","firstDueOn":"2026-11-20","pocketId":14}`},
		"own pocket":         {args: []string{"recurring", "edit", "Insurance", "--own-pocket", "--statement-pattern", ""}, response: `{}`, wantCalls: 2, method: "PATCH", uri: "/v1/cash/costs/33?userId=1", body: `{"clearPocket":true,"statementPattern":""}`},
		"transfer preview":   {args: []string{"transfers", "add", "70", "--from", "Insurance", "--to", "chequing", "--preview", "--household-id", "2"}, response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/transfers?userId=1", body: `{"fromAccountId":16,"toAccountId":10,"amount":"70","preview":true,"householdIds":[2]}`},
		"pocket":             {args: []string{"accounts", "add", "Big trip", "--pocket-of", "Savings"}, response: `{}`, wantCalls: 2, method: "POST", uri: "/v1/cash/accounts?userId=1", body: `{"name":"Big trip","kind":"","pocketOfAccountId":13}`},
		"cost edit":          {args: []string{"costs", "edit", "rent", "--next-month-budget=false"}, response: `{}`, wantCalls: 2, method: "PATCH", uri: "/v1/cash/costs/31?userId=1", body: `{"budgetMonthOffset":0}`},
	} {
		t.Run(name, func(t *testing.T) {
			code, calls, stderr := runCash(t, test.response, test.stdin, defaults, test.args...)
			if code != 0 || len(calls) != test.wantCalls {
				t.Fatalf("code=%d calls=%v (want %d) stderr=%s", code, calls, test.wantCalls, stderr)
			}
			got := calls[len(calls)-1]
			if want := (sent{test.method, test.uri, test.body}); got != want {
				t.Fatalf("sent %+v, want %+v", got, want)
			}
		})
	}
}

func TestCashNameResolutionErrorsAndParentPocketSyntax(t *testing.T) {
	t.Setenv("VOLTR_USER_ID", "")
	t.Setenv("VOLTR_HOUSEHOLD_ID", "")
	defaults := Defaults{UserID: 1}

	ambiguousAccounts := `[
		{"id":10,"name":"Chequing","kind":"chequing"},
		{"id":13,"name":"Savings","kind":"savings"},
		{"id":14,"name":"Trip","kind":"pocket","pocketOf":"Savings"},
		{"id":17,"name":"Trip","kind":"pocket","pocketOf":"Chequing"}
	]`
	twoPaySources := `[
		{"id":20,"name":"Job","frequency":"biweekly","anchorOn":"2026-01-09"},
		{"id":21,"name":"Side","frequency":"monthly","anchorOn":"2026-01-15"}
	]`

	t.Run("ambiguous pocket name suggests Parent/Pocket", func(t *testing.T) {
		code, calls, stderr := runCashWithFixtures(t, ambiguousAccounts, testPaySourcesFixture, testCostsFixture, `{}`, "", defaults,
			"transfers", "add", "50", "--from", "Trip", "--to", "Chequing")
		if code != 2 || len(calls) != 1 || !strings.Contains(stderr, "Savings/Trip") || !strings.Contains(stderr, "Chequing/Trip") {
			t.Fatalf("code=%d calls=%v stderr=%q", code, calls, stderr)
		}
	})

	t.Run("Parent/Pocket disambiguates cleanly", func(t *testing.T) {
		code, calls, stderr := runCashWithFixtures(t, ambiguousAccounts, testPaySourcesFixture, testCostsFixture, `{}`, "", defaults,
			"transfers", "add", "50", "--from", "chequing/trip", "--to", "Chequing")
		if code != 0 || len(calls) != 2 || calls[1].body != `{"fromAccountId":17,"toAccountId":10,"amount":"50"}` {
			t.Fatalf("code=%d calls=%v stderr=%q", code, calls, stderr)
		}
	})

	t.Run("account not found lists open accounts with qualified duplicates", func(t *testing.T) {
		code, calls, stderr := runCashWithFixtures(t, ambiguousAccounts, testPaySourcesFixture, testCostsFixture, `{}`, "", defaults,
			"accounts", "history", "missing")
		if code != 2 || len(calls) != 1 || !strings.Contains(stderr, `there is no account named "missing"`) || !strings.Contains(stderr, "Savings/Trip") {
			t.Fatalf("code=%d calls=%v stderr=%q", code, calls, stderr)
		}
	})

	t.Run("multiple pay sources requires --source", func(t *testing.T) {
		code, calls, stderr := runCashWithFixtures(t, testAccountsFixture, twoPaySources, testCostsFixture, `{}`, "", defaults,
			"pay", "payroll", "show")
		if code != 2 || len(calls) != 1 || !strings.Contains(stderr, "name one of: Job, Side") {
			t.Fatalf("code=%d calls=%v stderr=%q", code, calls, stderr)
		}
	})

	t.Run("zero pay sources explains how to add one", func(t *testing.T) {
		code, calls, stderr := runCashWithFixtures(t, testAccountsFixture, `[]`, testCostsFixture, `{}`, "", defaults,
			"pay", "undo", "2026-03-06")
		if code != 2 || len(calls) != 1 || !strings.Contains(stderr, "no pay source yet") {
			t.Fatalf("code=%d calls=%v stderr=%q", code, calls, stderr)
		}
	})

	t.Run("unknown pay source lists open pay sources", func(t *testing.T) {
		code, calls, stderr := runCashWithFixtures(t, testAccountsFixture, twoPaySources, testCostsFixture, `{}`, "", defaults,
			"pay", "sources", "end", "Nope", "--last", "2026-05-01")
		if code != 2 || len(calls) != 1 || !strings.Contains(stderr, `there is no pay source named "Nope"; use one of: Job, Side`) {
			t.Fatalf("code=%d calls=%v stderr=%q", code, calls, stderr)
		}
	})

	t.Run("unknown cost lists open costs", func(t *testing.T) {
		code, calls, stderr := runCash(t, `{}`, "", defaults, "costs", "skip", "Unknown", "2026-04-01")
		if code != 2 || len(calls) != 1 || !strings.Contains(stderr, `there is no planned cost named "Unknown"; use one of: Phone, Rent, Bike tax, Insurance`) {
			t.Fatalf("code=%d calls=%v stderr=%q", code, calls, stderr)
		}
	})

	t.Run("open account wins over closed account of same name", func(t *testing.T) {
		accounts := []api.AccountStatus{
			{Account: api.Account{ID: 1, Name: "Trip", Kind: "pocket", PocketOf: "Chequing", ClosedOn: "2026-03-01"}},
			{Account: api.Account{ID: 2, Name: "Trip", Kind: "pocket", PocketOf: "Savings"}},
		}
		id, err := matchAccountID(accounts, "trip")
		if err != nil || id != 2 {
			t.Fatalf("matchAccountID = (%d, %v), want (2, nil)", id, err)
		}
	})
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
