package postgres_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	apphouseholds "rdmm404/voltr-finance/internal/app/households"
	appplan "rdmm404/voltr-finance/internal/app/plan"
	"rdmm404/voltr-finance/internal/webui"
)

type oneHousehold struct {
	webui.HouseholdReader
	user appplan.User
}

func (h oneHousehold) List(context.Context) ([]apphouseholds.Household, error) {
	return []apphouseholds.Household{{ID: h.user.HouseholdIDs[0]}}, nil
}

func (h oneHousehold) ListUsers(context.Context, int64) ([]apphouseholds.User, error) {
	return []apphouseholds.User{{ID: h.user.ID}}, nil
}

// searchForecastPage renders the page from the stored plan, once per scenario,
// and looks for each secret in the whole response.
func searchForecastPage(t *testing.T, plans *appplan.Service, user appplan.User, secrets ...string) {
	t.Helper()
	handler, err := webui.New(webui.Config{DefaultUserID: user.ID, DefaultHouseholdID: user.HouseholdIDs[0]}, webui.Services{
		Budgets: struct{ webui.BudgetReader }{}, Users: struct{ webui.UserReader }{},
		Households: oneHousehold{user: user}, Plan: plans,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	handler.Register(mux)
	scenarios, err := plans.Scenarios(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	queries := []string{"", "months=120", "numbers=corrected", "raise=5&flex=900"}
	for _, s := range scenarios {
		queries = append(queries, "s="+strconv.FormatInt(s.ID, 10))
	}
	for _, query := range queries {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/forecast?"+query, nil))
		body := strings.ToLower(response.Body.String())
		if response.Code != http.StatusOK || !strings.Contains(body, "private goal") {
			t.Errorf("forecast page %q: %d", query, response.Code)
		}
		for _, secret := range secrets {
			if strings.Contains(body, strings.ToLower(secret)) {
				t.Errorf("forecast page %q shows %q", query, secret)
			}
		}
	}
}
