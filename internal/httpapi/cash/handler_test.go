package cash

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	appcash "rdmm404/voltr-finance/internal/app/cash"
	appcategories "rdmm404/voltr-finance/internal/app/categories"
	apphouseholds "rdmm404/voltr-finance/internal/app/households"
	"rdmm404/voltr-finance/internal/httpapi"
)

var testNow = time.Date(2026, 3, 10, 15, 0, 0, 0, time.UTC)

type categoryList struct{}

func (categoryList) List(context.Context, bool) ([]appcategories.Category, error) {
	return []appcategories.Category{{ID: 3, Code: "rent"}, {ID: 4, Code: "fun"}}, nil
}

// householdUsers puts user 1 in households 2 and 3.
type householdUsers struct{}

func (householdUsers) ListUsers(_ context.Context, id int64) ([]apphouseholds.User, error) {
	if id == 2 || id == 3 {
		return []apphouseholds.User{{ID: 1}}, nil
	}
	return nil, nil
}

type exchange struct {
	method, path, body string
	status             int
	contains           []string
}

func newRouter(service Service) *httpapi.Router {
	router := httpapi.NewRouter()
	New(service, categoryList{}, householdUsers{}, func() time.Time { return testNow }).Register(router)
	return router
}

func run(t *testing.T, router *httpapi.Router, steps ...exchange) {
	t.Helper()
	for _, step := range steps {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(step.method, step.path, strings.NewReader(step.body)))
		if response.Code != step.status {
			t.Fatalf("%s %s %s: status=%d body=%s", step.method, step.path, step.body, response.Code, response.Body)
		}
		for _, want := range step.contains {
			if !strings.Contains(response.Body.String(), want) {
				t.Fatalf("%s %s %s: body=%s, want %s", step.method, step.path, step.body, response.Body, want)
			}
		}
	}
}

func router() *httpapi.Router {
	repo := &memory{settings: appcash.DefaultSettings()}
	return newRouter(appcash.NewService(repo, func() time.Time { return testNow }))
}

func post(path, body string, status int, contains ...string) exchange {
	return exchange{http.MethodPost, path, body, status, contains}
}
func patched(path, body string, status int, contains ...string) exchange {
	return exchange{http.MethodPatch, path, body, status, contains}
}
func get(path string, status int, contains ...string) exchange {
	return exchange{http.MethodGet, path, "", status, contains}
}

func TestAccountsFromOpeningToCheck(t *testing.T) {
	run(t, router(),
		post("/v1/cash/accounts", `{"userId":1,"name":"Chequing","kind":"chequing","balance":"1000","asOf":"2026-03-05T14:00:00Z"}`, 201,
			`"name":"Chequing"`, `"balance":"1000.00"`, `"kind":"opening"`, `"daysSinceCheck":5`, `"checkDueOn":"2026-03-19"`),
		post("/v1/cash/accounts", `{"userId":1,"name":"Visa","kind":"card","paymentDay":28}`, 201, `"paymentDay":28`, `"balance":null`),
		post("/v1/cash/accounts", `{"userId":1,"name":"x","kind":"chequing","paymentDay":3}`, 400, "card"),
		post("/v1/cash/accounts", `{"name":"x","kind":"card"}`, 400, "userId is required"),
		post("/v1/cash/accounts", `{"userId":1,"name":"y","kind":"card","asOf":"2026-03-05T14:00:00Z"}`, 400, "give the balance too"),
		// The first reading of an account opens it; a later one is compared.
		post("/v1/cash/accounts/check", `{"userId":1,"balances":[{"account":"chequing","amount":"990.5"},{"account":"visa","amount":"20"}]}`, 201,
			`"result":"check"`, `"difference":"-9.50"`, `"result":"opening"`, `"balance":"1000.00"`),
		post("/v1/cash/accounts/check", `{"userId":1,"balances":[{"account":"vsa","amount":"1"}]}`, 404, `there is no account named \"vsa\"; use one of: Chequing, Visa`),
		post("/v1/cash/accounts/check", `{"userId":1,"balances":[{"account":"visa","amount":"1,200"}]}`, 400, "without $ or commas"),
		post("/v1/cash/accounts/check", `{"userId":1,"asOf":"2026-03-06T14:00:00Z","balances":[{"account":"chequing","amount":"1"}]}`, 400, "cannot go back"),
		post("/v1/cash/accounts/accept", `{"userId":1,"account":"visa"}`, 400, "not been compared"),
		post("/v1/cash/accounts/accept", `{"userId":1,"account":"chequing","reason":"a fee"}`, 200, `"balance":"990.50"`, `"difference":"0.00"`, `"accepted":"-9.50"`, `"reason":"a fee"`),
		post("/v1/cash/accounts/accept", `{"userId":1,"account":"chequing"}`, 400, "no difference"),
		post("/v1/cash/accounts/accept", `{"userId":1,"account":"chequing","undo":true}`, 200, `"balance":"1000.00"`, `"difference":"-9.50"`),
		get("/v1/cash/accounts/history?userId=1&account=chequing", 200, `"account":"Chequing","readings":[{"kind":"check","amount":"990.50"`, `{"kind":"opening"`),
		get("/v1/cash/accounts/history?userId=1", 400, "account is required"),
		patched("/v1/cash/accounts", `{"userId":1,"account":"visa","name":"Amex","paymentDay":31}`, 200, `"name":"Amex"`, `"paymentDay":31`),
		patched("/v1/cash/accounts", `{"userId":1,"account":"amex"}`, 400, "give a name"),
		post("/v1/cash/accounts/close", `{"userId":1,"account":"amex"}`, 409, "still owes $20.00"),
		post("/v1/cash/transfers", `{"userId":1,"from":"chequing","to":"amex","amount":"20"}`, 201, `"from":"Chequing","to":"Amex","amount":"20.00","on":"2026-03-10"`),
		post("/v1/cash/accounts/close", `{"userId":1,"account":"amex"}`, 200, `"closedOn":"2026-03-10"`),
		get("/v1/cash/accounts?userId=1", 200, `"name":"Amex"`, `"balance":"980.00"`),
		get("/v1/cash/accounts", 400, "userId is required"),
	)
}

func TestTransfers(t *testing.T) {
	run(t, router(),
		post("/v1/cash/accounts", `{"userId":1,"name":"main","kind":"chequing","balance":"500","asOf":"2026-03-05T14:00:00Z"}`, 201),
		post("/v1/cash/accounts", `{"userId":1,"name":"pot","kind":"savings","balance":"0","asOf":"2026-03-05T14:00:00Z"}`, 201),
		post("/v1/cash/accounts", `{"userId":1,"name":"fund","kind":"investment"}`, 201),
		post("/v1/cash/transfers", `{"userId":1,"from":"main","to":"pot","amount":"100","on":"2026-03-04"}`, 400, "starts from its balance of 2026-03-05"),
		post("/v1/cash/transfers", `{"userId":1,"from":"main","to":"main","amount":"100"}`, 400, "two different accounts"),
		post("/v1/cash/transfers", `{"userId":1,"from":"main","to":"pot","amount":"-1"}`, 400, "positive"),
		post("/v1/cash/transfers", `{"userId":1,"from":"main","to":"pit","amount":"1"}`, 404, "use one of: main, pot, fund"),
		post("/v1/cash/transfers", `{"userId":1,"from":"main","to":"fund","amount":"50","on":"2026-03-06"}`, 201),
		post("/v1/cash/transfers", `{"userId":1,"from":"main","to":"pot","amount":"100","on":"2026-03-07","notes":"buffer"}`, 201, `"notes":"buffer"`),
		get("/v1/cash/transfers?userId=1&account=pot", 200, `[{"id":7,"from":"main","to":"pot"`),
		get("/v1/cash/accounts?userId=1", 200, `"balance":"350.00"`, `"balance":"100.00"`),
		post("/v1/cash/transfers/delete", `{"userId":1,"id":7}`, 200, `{"id":7}`),
		post("/v1/cash/transfers/delete", `{"userId":1,"id":7}`, 404, "not found"),
		get("/v1/cash/accounts?userId=1", 200, `"balance":"450.00"`),
	)
}

func TestPockets(t *testing.T) {
	run(t, router(),
		post("/v1/cash/accounts", `{"userId":1,"name":"Chequing","kind":"chequing","balance":"5000","asOf":"2026-03-05T14:00:00Z"}`, 201),
		post("/v1/cash/accounts", `{"userId":1,"name":"HISA","kind":"savings"}`, 201),
		post("/v1/cash/accounts", `{"userId":1,"name":"Trip","pocketOf":"hisa"}`, 400, "record the opening balance of HISA first"),
		post("/v1/cash/accounts/check", `{"userId":1,"balances":[{"account":"hisa","amount":"1000"}],"asOf":"2026-03-05T14:00:00Z"}`, 201),
		post("/v1/cash/accounts", `{"userId":1,"name":"Visa","kind":"card","balance":"0"}`, 201),
		post("/v1/cash/accounts", `{"userId":1,"name":"Trip","pocketOf":"visa"}`, 400, "only chequing and savings accounts have pockets"),
		post("/v1/cash/accounts", `{"userId":1,"name":"Trip","pocketOf":"hsa"}`, 404, `there is no account named \"hsa\"`),
		post("/v1/cash/accounts", `{"userId":1,"name":"Trip","kind":"pocket"}`, 400, "say which one"),
		post("/v1/cash/accounts", `{"userId":1,"name":"Trip","pocketOf":"hisa","balance":"20"}`, 400, "starts empty"),
		post("/v1/cash/accounts", `{"userId":1,"name":"Trip","pocketOf":"hisa"}`, 201, `"kind":"pocket"`, `"pocketOf":"HISA"`, `"balance":"0.00"`),
		post("/v1/cash/transfers", `{"userId":1,"from":"hisa","to":"trip","amount":"150"}`, 201, `"from":"HISA","to":"Trip"`),
		post("/v1/cash/transfers", `{"userId":1,"from":"chequing","to":"trip","amount":"50"}`, 201),
		get("/v1/cash/accounts?userId=1", 200, `"name":"HISA","kind":"savings","balance":"1050.00","notAssigned":"850.00"`, `"name":"Trip","kind":"pocket","pocketOf":"HISA","balance":"200.00"`),
		post("/v1/cash/accounts/check", `{"userId":1,"balances":[{"account":"trip","amount":"200"}]}`, 400, "check HISA, with all its pockets"),
		post("/v1/cash/accounts/check", `{"userId":1,"balances":[{"account":"hisa","amount":"1050"}]}`, 201, `"difference":"0.00"`),
		post("/v1/cash/accounts/close", `{"userId":1,"account":"trip"}`, 409, "still holds $200.00"),
		post("/v1/cash/accounts/close", `{"userId":1,"account":"hisa"}`, 409, "close the pockets of HISA first: Trip"),
		post("/v1/cash/transfers", `{"userId":1,"from":"trip","to":"hisa","amount":"200"}`, 201),
		post("/v1/cash/accounts/close", `{"userId":1,"account":"trip"}`, 200, `"closedOn"`),
		get("/v1/cash/accounts?userId=1", 200, `"name":"HISA","kind":"savings","balance":"1050.00","lastCheck"`),
		post("/v1/cash/transfers", `{"userId":1,"from":"hisa","to":"chequing","amount":"50"}`, 201),
	)
}

func TestSavingInPockets(t *testing.T) {
	run(t, router(),
		post("/v1/cash/accounts", `{"userId":1,"name":"Chequing","kind":"chequing","balance":"5000","asOf":"2026-03-05T14:00:00Z"}`, 201),
		post("/v1/cash/accounts", `{"userId":1,"name":"HISA","kind":"savings","balance":"500","asOf":"2026-03-05T14:00:00Z"}`, 201),
		// Eight months from March to October. It gets a pocket, held back for until pay comes.
		post("/v1/cash/costs", `{"userId":1,"name":"Trip","amount":"800","firstDueOn":"2026-11-20"}`, 201, `"pocket":"Trip"`),
		get("/v1/cash/position?userId=1", 200, `{"name":"Trip","dueOn":"2026-11-20","amount":"800.00","account":"Trip","inChequing":true,"saved":"0.00","held":"100.00","counted":false}`),
		post("/v1/cash/pay-sources", `{"userId":1,"name":"Job","frequency":"monthly","anchorOn":"2026-03-06","fixedNet":"2000"}`, 201),
		post("/v1/cash/pays/receive", `{"userId":1,"payOn":"2026-03-06","amount":"2000","on":"2026-03-06"}`, 200),
		get("/v1/cash/accounts?userId=1", 200, `"name":"Chequing","kind":"chequing","balance":"7000.00","notAssigned":"6900.00"`, `"name":"Trip","kind":"pocket","pocketOf":"Chequing","balance":"100.00"`),
		get("/v1/cash/transfers?userId=1", 200, `"from":"Chequing","to":"Trip","amount":"100.00","on":"2026-03-06"`, "saved from the pay of 2026-03-06"),
		// A look at taking some out again, and then doing it.
		post("/v1/cash/transfers", `{"userId":1,"from":"trip","to":"chequing","amount":"70","preview":true}`, 200,
			`"logged":false,"pocket":{"name":"Trip","nextMonth":"2026-04","before":{"in":"100.00","held":"0.00","nextShare":"100.00"`, `"after":{"in":"30.00","held":"0.00","nextShare":"110.00"`),
		post("/v1/cash/transfers", `{"userId":1,"from":"trip","to":"chequing","amount":"70","householdIds":[9]}`, 404, "not in household 9"),
		get("/v1/cash/position?userId=1", 200, `"saved":"100.00","held":"0.00"`),
		post("/v1/cash/transfers", `{"userId":1,"from":"trip","to":"chequing","amount":"70"}`, 201, `"logged":true`),
		get("/v1/cash/position?userId=1", 200, `"saved":"30.00","held":"0.00"`),
		// Two pockets may share a name in different accounts, and then need the full one.
		post("/v1/cash/accounts", `{"userId":1,"name":"Trip","pocketOf":"chequing"}`, 409, "already exists"),
		post("/v1/cash/accounts", `{"userId":1,"name":"a/b","pocketOf":"chequing"}`, 400, "no slash"),
		post("/v1/cash/accounts", `{"userId":1,"name":"Trip","pocketOf":"hisa"}`, 201),
		post("/v1/cash/transfers", `{"userId":1,"from":"trip","to":"chequing","amount":"5"}`, 400, "say Chequing/Trip or HISA/Trip"),
		post("/v1/cash/transfers", `{"userId":1,"from":"chequing","to":"chequing/trip","amount":"5"}`, 201, `"to":"Chequing/Trip"`, `"name":"Chequing/Trip"`),
		// Saved up elsewhere: what was in the old pocket goes back, and it closes.
		patched("/v1/cash/costs", `{"userId":1,"cost":"trip","pocket":"hisa/trip"}`, 200, `"pocket":"Trip"`),
		get("/v1/cash/accounts?userId=1", 200, `"balance":"7000.00","lastCheck"`, `"closedOn":"2026-03-10","pocketOf":"Chequing"`),
		post("/v1/cash/costs", `{"userId":1,"name":"Bike","amount":"200","firstDueOn":"2026-11-20","pocket":"hsa/trip"}`, 404, `there is no account named \"hsa/trip\"; use one of: Chequing, HISA, Trip`),
		post("/v1/cash/costs", `{"userId":1,"name":"Bike","amount":"200","firstDueOn":"2026-11-20","pocket":"hisa"}`, 400, "HISA is not a pocket"),
		post("/v1/cash/costs", `{"userId":1,"name":"Bike","amount":"200","firstDueOn":"2026-11-20","statementPattern":"bike("}`, 400, "pattern"),
		patched("/v1/cash/costs", `{"userId":1,"cost":"trip","pocket":"trip","clearPocket":true}`, 400, "not both"),
		patched("/v1/cash/costs", `{"userId":1,"cost":"trip","clearPocket":true}`, 200, `"pocket":"Trip"`),
		patched("/v1/cash/costs", `{"userId":1,"cost":"trip","saveUp":false}`, 200, `"saveUp":false`),
		patched("/v1/cash/costs", `{"userId":1,"cost":"trip","saveUp":false,"saveFrom":"2026-07"}`, 400, "not both"),
		patched("/v1/cash/costs", `{"userId":1,"cost":"trip","saveFrom":"July"}`, 400, "a month like"),
		patched("/v1/cash/costs", `{"userId":1,"cost":"trip","saveUp":true,"saveFrom":"2026-11"}`, 400, "before the month it is due in, 2026-11"),
		patched("/v1/cash/costs", `{"userId":1,"cost":"trip","clearSaveUp":true,"saveFrom":"2026-07"}`, 200, `"saveFrom":"2026-07"`),
		// Small ones are saved for only when asked.
		post("/v1/cash/costs", `{"userId":1,"name":"Gift","amount":"99.99","firstDueOn":"2026-11-20"}`, 201, `"firstDueOn":"2026-11-20","every":null,"budgetMonthOffset":0`),
		patched("/v1/cash/settings", `{"userId":1,"autoSaveMinAmount":"50"}`, 200, `"autoSaveMinAmount":"50.00"`),
		get("/v1/cash/costs?userId=1", 200, `"name":"Gift","kind":"one_off","amount":"99.99","firstDueOn":"2026-11-20","every":null,"pocket":"Gift"`),
		post("/v1/cash/costs/end", `{"userId":1,"cost":"gift","lastOn":"2026-03-01"}`, 200),
		get("/v1/cash/accounts?userId=1", 200, `"name":"Gift","kind":"pocket","closedOn":"2026-03-10"`),
	)
}

func TestBalanceDatedAtMidnightUTCKeepsItsDay(t *testing.T) {
	run(t, router(),
		post("/v1/cash/accounts", `{"userId":1,"name":"Chequing","kind":"chequing"}`, 201),
		post("/v1/cash/accounts/check", `{"userId":1,"asOf":"2026-03-08T00:00:00Z","balances":[{"account":"chequing","amount":"1"}]}`, 201, `"asOf":"2026-03-08T12:00:00-04:00"`),
		post("/v1/cash/accounts/check", `{"userId":1,"asOf":"2026-03-10T00:00:00Z","balances":[{"account":"chequing","amount":"2"}]}`, 201, `"asOf":"2026-03-10T15:00:00Z"`),
		post("/v1/cash/accounts/check", `{"userId":1,"asOf":"2026-03-11T00:00:00Z","balances":[{"account":"chequing","amount":"3"}]}`, 400, "not happened yet"),
	)
}

func TestAccountsAreListedInOrder(t *testing.T) {
	router := router()
	run(t, router,
		post("/v1/cash/accounts", `{"userId":1,"name":"buffer","kind":"savings"}`, 201),
		post("/v1/cash/accounts", `{"userId":1,"name":"visa","kind":"card"}`, 201),
		post("/v1/cash/accounts", `{"userId":1,"name":"Amex","kind":"card"}`, 201),
		post("/v1/cash/accounts", `{"userId":1,"name":"main","kind":"chequing"}`, 201),
		post("/v1/cash/accounts/check", `{"userId":1,"balances":[{"account":"x","amount":"1"}]}`, 404, "use one of: main, Amex, visa, buffer"),
	)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/cash/accounts?userId=1", nil))
	var items []struct{ Name string }
	if err := json.Unmarshal(response.Body.Bytes(), &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 4 || items[0].Name != "main" || items[1].Name != "Amex" || items[2].Name != "visa" || items[3].Name != "buffer" {
		t.Fatalf("items=%+v", items)
	}
}

func TestRecurringPayments(t *testing.T) {
	repo := &memory{settings: appcash.DefaultSettings(), changes: []appcash.LineChange{{Budget: "Home", Month: "2026-03-01", Line: "Bills", BeforeCents: 1000, AfterCents: 6500, RecurringCents: 5500}}}
	router := newRouter(appcash.NewService(repo, func() time.Time { return testNow }))
	run(t, router,
		post("/v1/cash/accounts", `{"userId":1,"name":"Visa","kind":"card","balance":"0","asOf":"2026-03-01T14:00:00Z"}`, 201),
		post("/v1/cash/costs", `{"userId":1,"name":"Phone","kind":"subscription","amount":"55","firstDueOn":"2026-03-15","every":{"count":1,"unit":"month"},"category":"rent","householdId":1,"fromAccount":"visa","statementPattern":"telco"}`, 201,
			`"kind":"subscription"`, `"every":{"count":1,"unit":"month"}`, `"statementPattern":"telco"`, `"budgetChanges":[{"budget":"Home","month":"2026-03","line":"Bills","before":"10.00","after":"65.00","recurring":"55.00"}]`),
		post("/v1/cash/costs", `{"userId":1,"name":"phone","amount":"1","firstDueOn":"2026-03-15"}`, 409, "already exists"),
		post("/v1/cash/costs", `{"userId":1,"name":"Old","amount":"1","firstDueOn":"2025-12-15","every":{"count":1,"unit":"month"}}`, 400, "next or latest due date"),
		post("/v1/cash/costs", `{"userId":1,"name":"Odd","amount":"1","firstDueOn":"2026-03-15","every":{"count":1,"unit":"day"}}`, 400, "weeks, months or years"),
		get("/v1/cash/recurring?userId=1", 200, `"state":"due_soon","nextDueOn":"2026-03-15","nextAmount":"55.00"`, `"perMonth":"55.00","perYear":"660.00"`),
		// A new price starts at the next unpaid date and leaves March as it is.
		patched("/v1/cash/costs", `{"userId":1,"cost":"phone","amount":"60","priceFrom":"2026-04-01"}`, 200, `"prices":[{"startsOn":"2026-03-15","amount":"55.00"},{"startsOn":"2026-04-01","amount":"60.00"}]`),
		post("/v1/cash/costs", `{"userId":1,"name":"Club","amount":"20","firstDueOn":"2026-03-15","every":{"count":1,"unit":"month"}}`, 201),
		patched("/v1/cash/costs", `{"userId":1,"cost":"club","amount":"25","priceFrom":"2026-04-01"}`, 200, `"prices":[`),
		// Paid only once from now on, it has one amount.
		patched("/v1/cash/costs", `{"userId":1,"cost":"club","clearEvery":true,"amount":"50"}`, 200, `"kind":"one_off","amount":"50.00"`),
		get("/v1/cash/costs/upcoming?userId=1&to=2026-04-30", 200, `"amount":"50.00"`),
		post("/v1/cash/costs/end", `{"userId":1,"cost":"club","lastOn":"2026-03-01"}`, 200),
		post("/v1/cash/costs", `{"userId":1,"name":"Gym","amount":"30","firstDueOn":"2026-02-20","every":{"count":1,"unit":"month"}}`, 201, `"kind":"bill"`),
		patched("/v1/cash/costs", `{"userId":1,"cost":"gym","amount":"35","priceFrom":"2026-02-01"}`, 400, "past months keep"),
		post("/v1/cash/costs/end", `{"userId":1,"cost":"gym","lastOn":"2026-03-01"}`, 200, `"endsOn":"2026-03-01"`),
		get("/v1/cash/costs/upcoming?userId=1&to=2026-04-30", 200, `"dueOn":"2026-03-15","date":"2026-03-15","amount":"55.00"`, `"dueOn":"2026-04-15","date":"2026-04-15","amount":"60.00"`),
		get("/v1/cash/recurring/suggestions?userId=1", 200, `[]`),
	)
	for i, date := range []string{"2026-01-04", "2026-02-04", "2026-03-04"} {
		repo.spending = append(repo.spending, appcash.Transaction{ID: int64(100 + i), AuthorID: 1, AmountCents: 1700, At: appcash.Noon(appcash.Date(date)), Description: "Streamflix"})
	}
	run(t, router, get("/v1/cash/recurring/suggestions?userId=1", 200, `"name":"Streamflix","amount":"17.00","every":{"count":1,"unit":"month"}`, `"nextDueOn":"2026-04-04"`, `"charges":3`))
}

func TestPaysHaveThePositionsStateAndSkipThoseBeforeTheAnchor(t *testing.T) {
	router := router()
	run(t, router,
		post("/v1/cash/accounts", `{"userId":1,"name":"main","kind":"chequing","balance":"1"}`, 201),
		post("/v1/cash/pay-sources", `{"userId":1,"name":"Job","frequency":"biweekly","anchorOn":"2026-03-06","fixedNet":"2000"}`, 201),
	)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/cash/pays?userId=1&from=2026-02-01&to=2026-03-31", nil))
	var pays []struct{ PayOn, State string }
	if err := json.Unmarshal(response.Body.Bytes(), &pays); err != nil {
		t.Fatal(err)
	}
	got := ""
	for _, pay := range pays {
		got += pay.PayOn + " " + pay.State + "; "
	}
	if want := "2026-03-06 assumed_in_balance; 2026-03-20 coming; "; got != want {
		t.Fatalf("pays = %q, want %q", got, want)
	}
}

func TestSettingsChangeOnlyWhatIsGiven(t *testing.T) {
	run(t, router(),
		patched("/v1/cash/settings", `{"userId":1,"cushionAmount":"500"}`, 200, `{"cushionAmount":"500.00","upcomingCostsDays":14,"transactionsStaleAfterDays":3,"bankCheckEveryDays":14,"autoSaveMinIntervalMonths":3,"autoSaveMinAmount":"100.00"}`),
		patched("/v1/cash/settings", `{"userId":1,"upcomingCostsDays":30}`, 200, `"cushionAmount":"500.00","upcomingCostsDays":30`),
		patched("/v1/cash/settings", `{"userId":1,"bankCheckEveryDays":7,"autoSaveMinIntervalMonths":6}`, 200, `"upcomingCostsDays":30,"transactionsStaleAfterDays":3,"bankCheckEveryDays":7,"autoSaveMinIntervalMonths":6`),
		patched("/v1/cash/settings", `{"userId":1}`, 400, "at least one"),
		get("/v1/cash/settings?userId=1", 200, `"upcomingCostsDays":30`),
		post("/v1/cash/checkpoints", `{"userId":1,"completeThrough":"2026-03-09"}`, 201, `"completeThrough":"2026-03-09"`),
		post("/v1/cash/checkpoints", `{"userId":1}`, 400, "completeThrough is required"),
	)
}

func TestPaySourcesAndPaydays(t *testing.T) {
	run(t, router(),
		post("/v1/cash/accounts", `{"userId":1,"name":"main","kind":"chequing","balance":"100","asOf":"2026-03-05T14:00:00Z"}`, 201),
		post("/v1/cash/accounts", `{"userId":1,"name":"pot","kind":"savings","balance":"0","asOf":"2026-03-05T14:00:00Z"}`, 201),
		post("/v1/cash/pays/receive", `{"userId":1,"payOn":"2026-03-06","amount":"1"}`, 400, "no pay source yet"),
		post("/v1/cash/pay-sources", `{"userId":1,"name":"Job","frequency":"biweekly","anchorOn":"2026-03-06","fixedNet":"2000"}`, 201, `"fixedNet":"2000.00"`),
		post("/v1/cash/pays/receive", `{"userId":1,"payOn":"2026-03-06","amount":"1999.99","on":"2026-03-06"}`, 200,
			`"receivedOn":"2026-03-06"`, `"receivedAmount":"1999.99"`),
		post("/v1/cash/pays/receive", `{"userId":1,"payOn":"2026-03-07","amount":"1"}`, 400, "nearby payday is 2026-03-06"),
		post("/v1/cash/pays/receive", `{"userId":1,"payOn":"2026-03-06","amount":"1","on":"2026-03-06","at":"2026-03-06T10:00:00Z"}`, 400, "not both"),
		post("/v1/cash/pays/undo", `{"userId":1,"payOn":"2026-03-06"}`, 200, `"payOn":"2026-03-06"`),
		post("/v1/cash/pays/schedule", `{"userId":1,"pays":[{"date":"2026-04-02","amount":"2100"},{"date":"2026-04-17"}]}`, 200,
			`{"source":"Job","count":2,"first":"2026-04-02","last":"2026-04-17"}`),
		get("/v1/cash/pays?userId=1&from=2026-04-01&to=2026-04-30", 200, `"payOn":"2026-04-02","state":"coming","expectedAmount":"2100.00","fromSchedule":true`, `"payOn":"2026-04-17"`),
		post("/v1/cash/pay-sources", `{"userId":1,"name":"Side","frequency":"monthly","anchorOn":"2026-03-15","fixedNet":"10"}`, 201),
		post("/v1/cash/pays/undo", `{"userId":1,"payOn":"2026-03-06"}`, 400, "name one of: Job, Side"),
		post("/v1/cash/pays/undo", `{"userId":1,"source":"nope","payOn":"2026-03-06"}`, 404, "use one of: Job, Side"),
		patched("/v1/cash/pay-sources", `{"userId":1,"source":"side","fixedNet":"20"}`, 200, `"fixedNet":"20.00"`),
		post("/v1/cash/pay-sources/end", `{"userId":1,"source":"side","lastPayOn":"2026-03-01"}`, 200, `"endsOn":"2026-03-01"`),
	)
}

// A salary of 60,000 every two weeks is 2307.69 gross.
func TestPayroll(t *testing.T) {
	const path = "/v1/cash/pay-sources/payroll"
	run(t, router(),
		post("/v1/cash/accounts", `{"userId":1,"name":"main","kind":"chequing","balance":"100","asOf":"2026-03-05T14:00:00Z"}`, 201),
		post("/v1/cash/pay-sources", `{"userId":1,"name":"Job","frequency":"biweekly","anchorOn":"2026-01-09"}`, 400, "yearly salary, or the take-home"),
		post("/v1/cash/pay-sources", `{"userId":1,"name":"Job","frequency":"biweekly","anchorOn":"2026-01-09","salary":"60000"}`, 201, `"salary":"60000.00"`),
		get(path+"?userId=1", 200, `"salaries":[{"effectiveOn":"2026-01-09","annual":"60000.00"}]`,
			`"nextPay":{"payOn":"2026-03-20","gross":"2307.69","incomeTax":"320.02","cpp":"129.30","ei":"37.62","retirement":"0.00","deductions":"0.00","net":"1820.75"`),
		patched(path, `{"userId":1,"retirementPercent":5,"retirementFrom":"2026-04","taxAtSource":true,"match":[{"upToPercent":3,"rate":1},{"upToPercent":5,"rate":0.5}],"deductions":[{"name":"Insurance","perPay":"10"}],"salaries":[{"effectiveOn":"2026-04-01","annual":"65000","note":"raise"}]}`, 200,
			`"retirementFrom":"2026-04"`, `"rate":0.5`, `"net":"1810.75"`, `{"effectiveOn":"2026-04-01","annual":"65000.00","note":"raise"}`),
		get("/v1/cash/pays?userId=1&from=2026-03-20&to=2026-04-03", 200, `"payOn":"2026-03-20","state":"coming","expectedAmount":"1810.75","grossAmount":"2307.69"`, `"payOn":"2026-04-03"`, `"grossAmount":"2500.00"`),
		// Nothing is saved of a change that is partly wrong.
		patched(path, `{"userId":1,"note":"kept out","match":[{"upToPercent":5,"rate":1},{"upToPercent":3,"rate":1}]}`, 400, "match tiers go up"),
		patched(path, `{"userId":1,"removeSalaries":["2026-05-01"]}`, 404, "salary from 2026-05-01"),
		patched(path, `{"userId":1,"removeSalaries":["2026-01-09","2026-04-01"]}`, 400, "yearly salary, or the take-home"),
		patched(path, `{"userId":1,"withholdingScale":0.0000001}`, 400, "withholding scale"),
		patched(path, `{"userId":1,"removeDeductions":["insurance"],"withholdingScale":1.1}`, 200, `"withholdingScale":1.1`, `"incomeTax":"352.02"`, `"deductions":[]`),
		patched(path, `{"userId":1}`, 400, "at least one"),
		// The gross of a received pay stays with it.
		post("/v1/cash/pays/receive", `{"userId":1,"payOn":"2026-03-06","amount":"1800","on":"2026-03-06"}`, 200, `"grossAmount":"2307.69"`),
		post("/v1/cash/pays/receive", `{"userId":1,"payOn":"2026-02-20","amount":"1800","gross":"2400","on":"2026-02-20"}`, 200, `"grossAmount":"2400.00"`),
		post("/v1/cash/pays/receive", `{"userId":1,"payOn":"2026-02-20","amount":"1800","gross":"1700","on":"2026-02-20"}`, 400, "not less than what landed"),
		patched(path, `{"userId":1,"salaries":[{"effectiveOn":"2026-01-01","annual":"90000"}]}`, 200),
		get("/v1/cash/pays?userId=1&from=2026-03-06&to=2026-03-06", 200, `"grossAmount":"2307.69"`),
		patched("/v1/cash/pay-sources", `{"userId":1,"source":"job","fixedNet":"1500"}`, 200, `"fixedNet":"1500.00"`),
		patched(path, `{"userId":1,"removeSalaries":["2026-01-01","2026-01-09","2026-04-01"]}`, 200, `"salaries":[]`),
		patched("/v1/cash/pay-sources", `{"userId":1,"source":"job","fixedNet":""}`, 400, "yearly salary, or the take-home"),
	)
}

func TestPlannedCostLifecycle(t *testing.T) {
	repo := &memory{settings: appcash.DefaultSettings()}
	for i, cents := range []int64{60000, 40000, -500} {
		id := int64(77 + i)
		repo.spending = append(repo.spending, appcash.Transaction{ID: id, AuthorID: 1, AmountCents: cents, At: time.Date(2026, 3, 2, 17, 0, 0, 0, time.UTC)})
	}
	link := func(rest string, status int, contains ...string) exchange {
		return post("/v1/cash/costs/link", `{"userId":1,"cost":"rent","dueOn":"2026-03-01"`+rest+`}`, status, contains...)
	}
	run(t, newRouter(appcash.NewService(repo, func() time.Time { return testNow })),
		post("/v1/cash/accounts", `{"userId":1,"name":"Visa","kind":"card","balance":"0","asOf":"2026-03-01T14:00:00Z"}`, 201),
		post("/v1/cash/costs", `{"userId":1,"name":"Rent","amount":"1000","firstDueOn":"2026-03-01","every":{"count":1,"unit":"month"},"category":"rent","householdId":1}`, 201,
			`"category":"rent"`, `"householdId":1`),
		post("/v1/cash/costs/link", `{"userId":1,"cost":"rnt","dueOn":"2026-03-01","transactionIds":[77]}`, 404, `use one of: Rent`),
		post("/v1/cash/costs/link", `{"userId":1,"cost":"rent","dueOn":"2026-03-02","transactionIds":[77]}`, 400, "nearby due dates: 2026-03-01, 2026-04-01"),
		get("/v1/cash/costs/upcoming?userId=1&to=2026-04-30", 200, `"dueOn":"2026-03-01","date":"2026-03-01","amount":"1000.00","status":"expected","overdue":true`, `"dueOn":"2026-04-01"`),
		// Only money that left pays anything, and only what is linked.
		link(``, 400), link(`,"close":true`, 400), link(`,"transactionIds":[79]`, 400), link(`,"transactionIds":[99]`, 404),
		link(`,"transactionIds":[77]`, 200, `"status":"expected"`, `"paid":"600.00"`),
		link(`,"transactionIds":[78]`, 200, `"status":"paid"`, `"paid":"1000.00","paidOn":"2026-03-02"`, `"transactionIds":[77,78]`),
		post("/v1/cash/costs/undo", `{"userId":1,"cost":"rent","dueOn":"2026-03-01"}`, 200, `"status":"expected"`, `"paid":"0.00"`),
		link(`,"transactionIds":[77],"close":true`, 200, `"status":"paid"`, `"paid":"600.00"`),
		link(`,"close":true,"more":true`, 400, "not both"),
		link(`,"more":true`, 200, `"status":"expected"`, `"moreComing":true`),
		post("/v1/cash/costs/change", `{"userId":1,"cost":"rent","dueOn":"2026-04-01","movedTo":"2026-04-03"}`, 200, `"date":"2026-04-03"`),
		// Changing the amount keeps the moved date.
		post("/v1/cash/costs/change", `{"userId":1,"cost":"rent","dueOn":"2026-04-01","amount":"900"}`, 200, `"date":"2026-04-03","amount":"900.00"`),
		post("/v1/cash/costs/skip", `{"userId":1,"cost":"rent","dueOn":"2026-04-03"}`, 400, "use its original due date 2026-04-01"),
		post("/v1/cash/costs/change", `{"userId":1,"cost":"rent","dueOn":"2026-04-01","reset":true}`, 200, `"date":"2026-04-01","amount":"1000.00"`),
		post("/v1/cash/costs/skip", `{"userId":1,"cost":"rent","dueOn":"2026-04-01"}`, 200, `"status":"skipped"`),
		patched("/v1/cash/costs", `{"userId":1,"cost":"rent","category":"nope"}`, 404, "use one of: rent, fun"),
		patched("/v1/cash/costs", `{"userId":1,"cost":"rent","clearCategory":true,"fromAccount":"visa"}`, 200, `"fromAccount":"Visa"`),
		patched("/v1/cash/costs", `{"userId":1,"cost":"rent"}`, 400, "at least one"),
		post("/v1/cash/costs/end", `{"userId":1,"cost":"rent","lastOn":"2026-05-01"}`, 200, `"endsOn":"2026-05-01"`),
		get("/v1/cash/costs?userId=1", 200, `"name":"Rent"`),
	)
}

// positionService returns a fixed position; the calculation is tested elsewhere.
type positionService struct {
	Service
	position   appcash.Position
	households []int64
}

func (s *positionService) Position(_ context.Context, _ int64, households []int64, _ time.Time) (appcash.Position, error) {
	s.households = households
	return s.position, nil
}
func (s *positionService) ListAccounts(context.Context, int64) ([]appcash.Account, error) {
	return []appcash.Account{{ID: 5, Name: "Visa"}}, nil
}

func TestPositionMapping(t *testing.T) {
	unbudgeted, free := int64(123456), int64(-50)
	service := &positionService{position: appcash.Position{
		Status: appcash.StatusNeedsUpdate, Today: "2026-03-10", UnbudgetedCents: &unbudgeted, FreeCents: &free, Limit: &appcash.Limit{By: appcash.LowestPoint, Date: "2026-03-12", MonthCents: 7, LowestCents: -50, LowestOn: "2026-03-12", From: "2026-03-11"},
		Reasons: []appcash.Notice{{Code: appcash.CodeCheckDue, Message: "old", AccountID: 5},
			{Code: appcash.CodeMissingBudget, Message: "none", HouseholdID: 2, Budget: "Home"}},
		Accounts: []appcash.AccountState{{Account: appcash.Account{ID: 5, Name: "Visa", Kind: appcash.Card}, Balance: &appcash.Balance{AmountCents: 100, AsOf: testNow}, LastCheck: &appcash.Reading{Kind: appcash.Check, AmountCents: 100, AsOf: testNow.AddDate(0, 0, -4)}}},
	}}
	router := newRouter(service)
	run(t, router,
		get("/v1/cash/position?userId=1&householdId=2&householdId=3", 200,
			`"unbudgetedCash":null,"freeToSpend":null,"limit":null,"budgetLeft":null,"totals":null`, `"account":"Visa"`, `"householdId":2,"budget":"Home"`, `"balance":"1.00"`, `"daysSinceCheck":4`, `"pays":[]`),
		get("/v1/cash/position?userId=1&householdId=x", 400, "householdId must be"),
		get("/v1/cash/position?userId=1&householdId=9", 404, "user 1 is not in household 9"),
		get("/v1/cash/position", 400, "userId is required"),
	)
	if len(service.households) != 2 {
		t.Fatalf("households=%v", service.households)
	}
	stale := httptest.NewRecorder()
	router.ServeHTTP(stale, httptest.NewRequest(http.MethodGet, "/v1/cash/position?userId=1&projection=true", nil))
	if strings.Contains(stale.Body.String(), `"projection"`) {
		t.Fatalf("needs_update carries a projection: %s", stale.Body)
	}

	service.position.Status, service.position.Reasons = appcash.StatusOK, nil
	service.position.Projection = &appcash.Projection{Days: []appcash.DayBalance{{Date: "2026-03-10"}}, Lowest: appcash.DayBalance{Date: "2026-03-12"}}
	run(t, router,
		get("/v1/cash/position?userId=1", 200, `"projection":{"lowest":{"date":"2026-03-12","balance":"0.00"},"cardPayments":[]}`, `"limit":{"by":"lowest_point","date":"2026-03-12","thisMonth":"0.07","lowestPoint":"-0.50","lowestOn":"2026-03-12","from":"2026-03-11"}`),
		get("/v1/cash/position?userId=1&projection=true", 200, `"projection":{"days":[{"date":"2026-03-10"`),
	)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/cash/position?userId=1", nil))
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["unbudgetedCash"] != "1234.56" || body["freeToSpend"] != "-0.50" {
		t.Fatalf("body=%s", response.Body)
	}
}

func TestMoney(t *testing.T) {
	for value, want := range map[string]int64{"0": 0, "1234.56": 123456, "-0.5": -50, "9999999999.99": 999999999999} {
		if got, err := parseMoney("amount", value); err != nil || got != want {
			t.Errorf("parseMoney(%q) = %d, %v", value, got, err)
		}
	}
	for _, value := range []string{"", "1.234", "1,000", "$5", "10000000000", "1e3", ".5", "+1"} {
		if _, err := parseMoney("amount", value); err == nil {
			t.Errorf("parseMoney(%q) should fail", value)
		}
	}
}

func TestAPayCanBeSaidNotToHaveLanded(t *testing.T) {
	run(t, router(),
		post("/v1/cash/accounts", `{"userId":1,"name":"main","kind":"chequing","balance":"100","asOf":"2026-03-05T14:00:00Z"}`, 201),
		post("/v1/cash/pay-sources", `{"userId":1,"name":"Job","frequency":"biweekly","anchorOn":"2026-03-09","fixedNet":"2000"}`, 201),
		get("/v1/cash/position?userId=1", 200, `"status":"needs_update"`, `"code":"confirm_pay"`),
		post("/v1/cash/pays/waiting", `{"userId":1,"payOn":"2026-03-23"}`, 400, "not due until 2026-03-23"),
		post("/v1/cash/pays/waiting", `{"userId":1,"payOn":"2026-03-09"}`, 200, `"state":"coming"`, `"waitingAsOf":"2026-03-10T15:00:00Z"`),
		get("/v1/cash/position?userId=1", 200, `"code":"pay_waiting"`, `"counted":"2000.00","waiting":true`),
		post("/v1/cash/pays/receive", `{"userId":1,"payOn":"2026-03-09","amount":"2000"}`, 200, `"receivedAmount":"2000.00"`),
		post("/v1/cash/pays/waiting", `{"userId":1,"payOn":"2026-03-09"}`, 400, "marked received"),
	)
}
