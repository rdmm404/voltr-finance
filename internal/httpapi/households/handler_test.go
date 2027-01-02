package households

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	apphouseholds "rdmm404/voltr-finance/internal/app/households"
	"rdmm404/voltr-finance/internal/httpapi"
)

type householdServiceStub struct{}

func (householdServiceStub) Resolve(_ context.Context, selector apphouseholds.Selector) (apphouseholds.Household, error) {
	item := apphouseholds.Household{ID: 3}
	if selector.ID != nil {
		item.ID = *selector.ID
	}
	if selector.Name != nil {
		item.Name = *selector.Name
	}
	return item, nil
}
func (householdServiceStub) List(context.Context) ([]apphouseholds.Household, error) {
	return []apphouseholds.Household{}, nil
}
func (householdServiceStub) Get(_ context.Context, id int64) (apphouseholds.Household, error) {
	return apphouseholds.Household{ID: id}, nil
}
func (householdServiceStub) ListUsers(context.Context, int64) ([]apphouseholds.User, error) {
	return []apphouseholds.User{}, nil
}
func TestResolveRoute(t *testing.T) {
	router := httpapi.NewRouter()
	New(householdServiceStub{}).Register(router)
	for _, path := range []string{"/v1/households/resolve?name=Home", "/v1/households/resolve?id=3"} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusOK {
			t.Fatalf("GET %s = %d %s", path, response.Code, response.Body.String())
		}
	}
	invalid := httptest.NewRecorder()
	router.ServeHTTP(invalid, httptest.NewRequest(http.MethodGet, "/v1/households/resolve?id=abc", nil))
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid id = %d %s", invalid.Code, invalid.Body.String())
	}
}
func TestResolveQueryModel(t *testing.T) {
	query, err := resolveQuery(httptest.NewRequest(http.MethodGet, "/v1/households/resolve?id=3&name=Home", nil))
	if err != nil || query.ID == nil || *query.ID != 3 || query.Name == nil || *query.Name != "Home" {
		t.Fatalf("query = %#v err = %v", query, err)
	}
}

func TestHouseholdReadRoutes(t *testing.T) {
	router := httpapi.NewRouter()
	New(householdServiceStub{}).Register(router)
	for _, path := range []string{"/v1/households", "/v1/households/1", "/v1/households/1/users"} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusOK {
			t.Errorf("GET %s = %d: %s", path, response.Code, response.Body.String())
		}
	}
}
