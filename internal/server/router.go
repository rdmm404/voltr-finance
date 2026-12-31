// Package server is the HTTP composition root.
package server

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"rdmm404/voltr-finance/internal/httpapi"
	budgethttp "rdmm404/voltr-finance/internal/httpapi/budgets"
	cashhttp "rdmm404/voltr-finance/internal/httpapi/cash"
	categoryhttp "rdmm404/voltr-finance/internal/httpapi/categories"
	householdhttp "rdmm404/voltr-finance/internal/httpapi/households"
	planhttp "rdmm404/voltr-finance/internal/httpapi/plan"
	transactionhttp "rdmm404/voltr-finance/internal/httpapi/transactions"
	userhttp "rdmm404/voltr-finance/internal/httpapi/users"
	"rdmm404/voltr-finance/internal/webui"
)

// New wires feature handlers into the shared authenticated HTTP server.
func New(
	config httpapi.Config,
	uiConfig webui.Config,
	transactionService transactionhttp.Service,
	userService userhttp.Service,
	householdService householdhttp.Service,
	categoryService categoryhttp.Service,
	budgetService interface {
		budgethttp.Service
		webui.BudgetReader
	},
	cashService cashhttp.Service,
	planService planhttp.Service,
) (*http.Server, error) {
	support := httpapi.NewHandlerSupport(slog.Default())
	apiServer, err := httpapi.NewServer(config, func(router *httpapi.Router) {
		transactionhttp.New(transactionService, support).Register(router)
		userhttp.New(userService, support).Register(router)
		householdhttp.New(householdService, support).Register(router)
		categoryhttp.New(categoryService, support).Register(router)
		budgethttp.New(budgetService, support).Register(router)
		if cashService != nil {
			cashhttp.New(cashService, categoryService, householdService, time.Now, support).Register(router)
		}
		if planService != nil {
			planhttp.New(planService, householdService, support).Register(router)
		}
	})
	if err != nil {
		return nil, err
	}
	services := webui.Services{Budgets: budgetService, Users: userService, Households: householdService, Cash: cashService}
	if reader, ok := planService.(webui.PlanReader); ok {
		services.Plan = reader
	}
	ui, err := webui.New(uiConfig, services, slog.Default())
	if err != nil {
		return nil, err
	}
	uiMux := http.NewServeMux()
	ui.Register(uiMux)
	apiHandler := apiServer.Handler
	apiServer.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/live", r.URL.Path == "/v1", strings.HasPrefix(r.URL.Path, "/v1/"):
			apiHandler.ServeHTTP(w, r)
		default:
			uiMux.ServeHTTP(w, r)
		}
	})
	return apiServer, nil
}
