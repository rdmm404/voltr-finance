package plan_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"rdmm404/voltr-finance/internal/api"
	appplan "rdmm404/voltr-finance/internal/app/plan"
	"rdmm404/voltr-finance/internal/database/sqlc"
	"rdmm404/voltr-finance/internal/httpapi"
	planhttp "rdmm404/voltr-finance/internal/httpapi/plan"
	postgreshouseholds "rdmm404/voltr-finance/internal/postgres/households"
	planpostgres "rdmm404/voltr-finance/internal/postgres/plan"
)

// The handlers over the real service and database, with invented data.
func TestPlanThroughHandlersAndPostgres(t *testing.T) {
	if os.Getenv("VOLTR_INTEGRATION_TEST") == "" {
		t.Skip("set VOLTR_INTEGRATION_TEST=1 to run against PostgreSQL")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var user int64
	if err := pool.QueryRow(ctx, `INSERT INTO users(name) VALUES($1) RETURNING id`, fmt.Sprintf("Demo %d", time.Now().UnixNano())).Scan(&user); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { removeUser(pool, user) })

	now := func() time.Time { return time.Date(2026, 12, 24, 17, 0, 0, 0, time.UTC) }
	router := httpapi.NewRouter()
	planhttp.New(appplan.NewService(planpostgres.NewRepository(pool), now), postgreshouseholds.NewRepository(sqlc.New(pool))).Register(router)
	call := func(method, path, body string) string {
		t.Helper()
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(method, path, strings.NewReader(body)))
		if response.Code != http.StatusOK {
			t.Fatalf("%s %s = %d %s", method, path, response.Code, response.Body)
		}
		return response.Body.String()
	}
	post := func(path, rest string) string {
		t.Helper()
		return call(http.MethodPost, path, fmt.Sprintf(`{"userId":%d%s}`, user, rest))
	}

	// There is other spending: a total that held only the private goal's costs
	// would give them away by itself.
	post(api.PlanApplyPath, `,"document":{
		"facts":{"assumptions":[{"name":"flexible_monthly","value":900}]},
		"accounts":[{"name":"chequing","kind":"chequing","balance":"4000.00"},{"name":"savings","kind":"savings","balance":"1000.00"}],
		"incomeSources":[{"name":"Demo job","frequency":"biweekly","anchorOn":"2026-12-18","amount":"2000.00",
			"payroll":{"salary":[{"effectiveOn":"2026-01-01","annual":"70000.00"}]}}],
		"goals":[
			{"name":"Trip","kind":"buy","spend":"funded","parts":[{"amount":"3000.00"}],"account":"savings"},
			{"name":"Course","kind":"buy","spend":"funded","private":true,"parts":[{"name":"coursefee","amount":"7700.00"}],
			 "monthlyCost":"113.00","note":"coursenote","followCosts":[{"name":"Coursebooks","amount":"470.00","monthsAfter":1}]}],
		"scenarios":[{"name":"Dearer","changes":[{"op":"goal.target","key":"Course","amount":"8800.00"},{"op":"salary.raise","percent":10,"from":"2027-03"}]}]}`)

	get := func(path, extra string) string {
		t.Helper()
		return call(http.MethodGet, fmt.Sprintf("%s?userId=%d%s", path, user, extra), "")
	}
	exported := get(api.PlanDocumentPath, "")
	var changed api.PlanChanged
	if err := json.Unmarshal([]byte(post(api.PlanApplyPath, `,"document":`+exported)), &changed); err != nil {
		t.Fatal(err)
	}
	if len(changed.Changes) != 0 {
		t.Errorf("applying an export changed %v", changed.Changes)
	}

	var forecast api.PlanForecast
	if err := json.Unmarshal([]byte(post(api.PlanForecastPath, `,"scenario":"Dearer"`)), &forecast); err != nil {
		t.Fatal(err)
	}
	if forecast.Difference == nil || len(forecast.Goals) != 2 || forecast.Difference.FreePerMonth == "0.00" {
		t.Errorf("forecast with a scenario = %+v", forecast)
	}

	removal := post(api.PlanApplyPath, `,"document":{"goals":[{"name":"Course","followCosts":[{"name":"Coursebooks","remove":true}]}]},"dryRun":true`)
	if !strings.Contains(removal, "removed the cost Coursebooks") {
		t.Errorf("removing a following cost: %s", removal)
	}
	post(api.PlanBaselinesPath, `,"name":"start"`)
	const hide = `,"hidePrivate":true`
	bodies := map[string]string{
		"goals":       get(api.PlanGoalsPath, "&hidePrivate=true"),
		"goal":        get(api.PlanGoalDetailPath, "&goal=Trip&hidePrivate=true"),
		"forecast":    post(api.PlanForecastPath, hide+`,"monthly":true`),
		"scenario":    post(api.PlanForecastPath, hide+`,"scenario":"Dearer","monthly":true`),
		"compare":     post(api.PlanComparePath, hide+`,"scenarios":["Dearer"]`),
		"sensitivity": post(api.PlanSensitivityPath, hide),
		"scenarios":   get(api.PlanScenariosPath, "&hidePrivate=true"),
		"document":    get(api.PlanDocumentPath, "&hidePrivate=true"),
		"baselines":   get(api.PlanBaselinesPath, "&hidePrivate=true"),
		"actuals":     get(api.PlanActualsPath, "&hidePrivate=true"),
	}
	for name, body := range bodies {
		lower, amounts := strings.ToLower(body), strings.ToLower(withoutTotals(t, body))
		for _, secret := range []string{"course", "coursefee", "coursenote", "coursebooks"} {
			if strings.Contains(lower, secret) {
				t.Errorf("%s shows the name %q: %s", name, secret, body)
			}
		}
		for _, secret := range []string{"7700.00", "8800.00", "113.00", "470.00"} {
			if strings.Contains(amounts, secret) {
				t.Errorf("%s shows the amount %q: %s", name, secret, body)
			}
		}
	}
}

// withoutTotals drops the whole-plan figures of a month. They include private
// money, so when little else moves in a month one can equal a private amount:
// hiding private goals cannot prevent that, only leave out their own figures.
func withoutTotals(t *testing.T, body string) string {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(body), &value); err != nil {
		t.Fatal(err)
	}
	var strip func(any)
	strip = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if _, row := v["month"]; row {
				for _, total := range []string{"income", "spending", "chequing", "invested", "takeHome", "saved"} {
					delete(v, total)
				}
			}
			for _, item := range v {
				strip(item)
			}
		case []any:
			for _, item := range v {
				strip(item)
			}
		}
	}
	strip(value)
	out, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// removeUser clears what the test made; rows are tried until their dependants are gone.
func removeUser(pool *pgxpool.Pool, user int64) {
	ctx := context.Background()
	rows, err := pool.Query(ctx, `SELECT table_name FROM information_schema.columns WHERE column_name='user_id' AND table_schema=current_schema()`)
	if err != nil {
		return
	}
	var tables []string
	for rows.Next() {
		var table string
		if rows.Scan(&table) == nil {
			tables = append(tables, table)
		}
	}
	pool.Exec(ctx, `DELETE FROM goal_earmark WHERE goal_id IN (SELECT id FROM goal WHERE user_id=$1)`, user)
	for range 4 {
		for _, table := range tables {
			pool.Exec(ctx, `DELETE FROM `+table+` WHERE user_id=$1`, user)
		}
		pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, user)
	}
}
