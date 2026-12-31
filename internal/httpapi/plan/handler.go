// Package plan serves the goals and forecast use cases.
package plan

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"rdmm404/voltr-finance/internal/api"
	appcash "rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
	apphouseholds "rdmm404/voltr-finance/internal/app/households"
	appplan "rdmm404/voltr-finance/internal/app/plan"
	"rdmm404/voltr-finance/internal/httpapi"
)

type Service interface {
	Goals(context.Context, appplan.User, bool) ([]appplan.Progress, []string, error)
	SaveGoal(context.Context, appplan.User, appplan.GoalSpec) ([]string, error)
	Earmark(context.Context, appplan.User, string, forecast.Cents, appcash.Date, string) error
	SetStatus(context.Context, appplan.User, string, appplan.GoalStatus) error
	DeleteGoal(context.Context, appplan.User, string) error
	Reorder(context.Context, appplan.User, []string) error

	Forecast(context.Context, appplan.User, appplan.Request) (appplan.Forecast, error)
	Compare(context.Context, appplan.User, appplan.Request, []string) (appplan.Comparison, error)
	Sensitivity(context.Context, appplan.User, appplan.Request, []forecast.Scenario) ([]appplan.Effect, error)

	Scenarios(context.Context, appplan.User) ([]appplan.Scenario, error)
	SaveScenario(context.Context, appplan.User, appplan.ScenarioSpec) ([]string, error)
	RenameScenario(context.Context, appplan.User, string, string) error
	DeleteScenario(context.Context, appplan.User, string) error

	Facts(context.Context, appplan.User) (appplan.Facts, []appplan.SourcePayroll, error)
	SetCorrections(context.Context, appplan.User, bool) error
	ApplyPlan(context.Context, appplan.User, appplan.Document, bool) ([]string, error)
	Export(context.Context, appplan.User) (appplan.Document, error)

	SaveBaseline(context.Context, appplan.User, string, appplan.Request) (appplan.Baseline, error)
	Baselines(context.Context, appplan.User, bool) ([]appplan.Baseline, error)
	SinceBaseline(context.Context, appplan.User, int64, bool) (appplan.Drift, error)
	Actuals(context.Context, appplan.User, int64, forecast.Month, bool) ([]appplan.MonthActual, error)
}

var _ Service = (*appplan.Service)(nil)

// Households says who belongs to a household whose budget is asked for.
type Households interface {
	ListUsers(context.Context, int64) ([]apphouseholds.User, error)
}

type Handler struct {
	service    Service
	households Households
	support    *httpapi.HandlerSupport
}

func New(service Service, households Households, support ...*httpapi.HandlerSupport) *Handler {
	return &Handler{service: service, households: households, support: httpapi.HandlerSupportOrDefault(support...)}
}

func (h *Handler) Register(router *httpapi.Router) {
	router.HandleFunc(http.MethodGet, api.PlanGoalsPath, get(h, h.goals))
	router.HandleFunc(http.MethodGet, api.PlanGoalDetailPath, get(h, h.goal))
	router.HandleFunc(http.MethodPost, api.PlanGoalsPath, post(h, h.addGoal))
	router.HandleFunc(http.MethodPatch, api.PlanGoalsPath, post(h, h.editGoal))
	router.HandleFunc(http.MethodPost, api.PlanGoalStatusPath, post(h, h.goalStatus))
	router.HandleFunc(http.MethodPost, api.PlanGoalOrderPath, post(h, h.orderGoals))
	router.HandleFunc(http.MethodPost, api.PlanGoalEarmarkPath, post(h, h.earmark))
	router.HandleFunc(http.MethodPost, api.PlanGoalDeletePath, post(h, h.deleteGoal))
	router.HandleFunc(http.MethodPost, api.PlanForecastPath, post(h, h.forecast))
	router.HandleFunc(http.MethodPost, api.PlanComparePath, post(h, h.compare))
	router.HandleFunc(http.MethodPost, api.PlanSensitivityPath, post(h, h.sensitivity))
	router.HandleFunc(http.MethodGet, api.PlanScenariosPath, get(h, h.scenarios))
	router.HandleFunc(http.MethodPost, api.PlanScenariosPath, post(h, h.saveScenario))
	router.HandleFunc(http.MethodPost, api.PlanScenarioRenamePath, post(h, h.renameScenario))
	router.HandleFunc(http.MethodPost, api.PlanScenarioDeletePath, post(h, h.deleteScenario))
	router.HandleFunc(http.MethodGet, api.PlanFactsPath, get(h, h.facts))
	router.HandleFunc(http.MethodPost, api.PlanCorrectionsPath, post(h, h.corrections))
	router.HandleFunc(http.MethodPost, api.PlanApplyPath, post(h, h.apply))
	router.HandleFunc(http.MethodGet, api.PlanDocumentPath, get(h, h.document))
	router.HandleFunc(http.MethodGet, api.PlanChangesPath, h.operations)
	router.HandleFunc(http.MethodPost, api.PlanBaselinesPath, post(h, h.saveBaseline))
	router.HandleFunc(http.MethodGet, api.PlanBaselinesPath, get(h, h.baselines))
	router.HandleFunc(http.MethodGet, api.PlanBaselineSincePath, get(h, h.sinceBaseline))
	router.HandleFunc(http.MethodGet, api.PlanActualsPath, get(h, h.actuals))
}

// member refuses households the user is not in, whose budgets they may not see.
func (h *Handler) member(ctx context.Context, userID int64, householdIDs []int64) (appplan.User, error) {
	user := appplan.User{ID: userID, HouseholdIDs: householdIDs}
	if userID < 1 {
		return user, apperrors.Validation("userId is required")
	}
	for _, id := range householdIDs {
		members, err := h.households.ListUsers(ctx, id)
		if err != nil {
			return user, err
		}
		if !slices.ContainsFunc(members, func(m apphouseholds.User) bool { return m.ID == userID }) {
			return user, apperrors.NotFound(appplan.CodeNotFound, fmt.Sprintf("user %d is not in household %d", userID, id), nil)
		}
	}
	return user, nil
}

// query is a GET request's user and options.
type query struct {
	user        appplan.User
	hidePrivate bool
	values      func(string) string
}

func get(h *Handler, serve func(context.Context, query) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		values := r.URL.Query()
		userID, _ := strconv.ParseInt(values.Get("userId"), 10, 64)
		var households []int64
		for _, text := range values["householdId"] {
			id, err := strconv.ParseInt(text, 10, 64)
			if err != nil {
				httpapi.WriteValidationError(w, "householdId must be a number")
				return
			}
			households = append(households, id)
		}
		user, err := h.member(r.Context(), userID, households)
		var result any
		if err == nil {
			result, err = serve(r.Context(), query{user: user, hidePrivate: values.Get("hidePrivate") == "true", values: values.Get})
		}
		if err != nil {
			h.support.Fail(w, r, err)
			return
		}
		httpapi.WriteJSON(w, http.StatusOK, result)
	}
}

func post[T any](h *Handler, serve func(context.Context, appplan.User, T) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body T
		if !h.support.Decode(w, r, &body) {
			return
		}
		// Every request body starts with PlanUser.
		var who api.PlanUser
		encoded, err := json.Marshal(body)
		if err == nil {
			err = json.Unmarshal(encoded, &who)
		}
		var user appplan.User
		if err == nil {
			user, err = h.member(r.Context(), who.UserID, who.HouseholdIDs)
		}
		var result any
		if err == nil {
			result, err = serve(r.Context(), user, body)
		}
		if err != nil {
			h.support.Fail(w, r, err)
			return
		}
		httpapi.WriteJSON(w, http.StatusOK, result)
	}
}

// raw is a value as API JSON.
func raw(value any) (json.RawMessage, error) {
	data, err := json.Marshal(wire(value))
	if err != nil {
		return nil, apperrors.Internal(err)
	}
	return data, nil
}
