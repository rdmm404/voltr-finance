package restclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"rdmm404/voltr-finance/internal/api"
)

func planQuery(user api.PlanUser, hidePrivate bool) url.Values {
	query := url.Values{"userId": {strconv.FormatInt(user.UserID, 10)}}
	for _, id := range user.HouseholdIDs {
		query.Add("householdId", strconv.FormatInt(id, 10))
	}
	if hidePrivate {
		query.Set("hidePrivate", "true")
	}
	return query
}

func (c *Client) ListGoals(ctx context.Context, user api.PlanUser, hidePrivate bool) (api.PlanGoals, error) {
	return send[api.PlanGoals](ctx, c, http.MethodGet, api.PlanGoalsPath, planQuery(user, hidePrivate), nil)
}

func (c *Client) GetGoal(ctx context.Context, user api.PlanUser, goal string, hidePrivate bool) (api.PlanGoal, error) {
	query := planQuery(user, hidePrivate)
	query.Set("goal", goal)
	return send[api.PlanGoal](ctx, c, http.MethodGet, api.PlanGoalDetailPath, query, nil)
}

func (c *Client) AddGoal(ctx context.Context, input api.PlanGoalRequest) (api.PlanChanged, error) {
	return send[api.PlanChanged](ctx, c, http.MethodPost, api.PlanGoalsPath, nil, input)
}

func (c *Client) EditGoal(ctx context.Context, input api.PlanGoalRequest) (api.PlanChanged, error) {
	return send[api.PlanChanged](ctx, c, http.MethodPatch, api.PlanGoalsPath, nil, input)
}

func (c *Client) SetGoalStatus(ctx context.Context, input api.PlanGoalNameRequest) (api.PlanChanged, error) {
	return send[api.PlanChanged](ctx, c, http.MethodPost, api.PlanGoalStatusPath, nil, input)
}

func (c *Client) OrderGoals(ctx context.Context, input api.PlanOrderRequest) (api.PlanChanged, error) {
	return send[api.PlanChanged](ctx, c, http.MethodPost, api.PlanGoalOrderPath, nil, input)
}

func (c *Client) EarmarkGoal(ctx context.Context, input api.PlanGoalNameRequest) (api.PlanChanged, error) {
	return send[api.PlanChanged](ctx, c, http.MethodPost, api.PlanGoalEarmarkPath, nil, input)
}

func (c *Client) DeleteGoal(ctx context.Context, input api.PlanGoalNameRequest) (api.PlanChanged, error) {
	return send[api.PlanChanged](ctx, c, http.MethodPost, api.PlanGoalDeletePath, nil, input)
}

func (c *Client) Forecast(ctx context.Context, input api.PlanForecastRequest) (api.PlanForecast, error) {
	return send[api.PlanForecast](ctx, c, http.MethodPost, api.PlanForecastPath, nil, input)
}

func (c *Client) CompareForecasts(ctx context.Context, input api.PlanCompareRequest) (api.PlanComparison, error) {
	return send[api.PlanComparison](ctx, c, http.MethodPost, api.PlanComparePath, nil, input)
}

func (c *Client) ForecastSensitivity(ctx context.Context, input api.PlanForecastRequest) ([]api.PlanSensitivity, error) {
	return send[[]api.PlanSensitivity](ctx, c, http.MethodPost, api.PlanSensitivityPath, nil, input)
}

func (c *Client) ListScenarios(ctx context.Context, user api.PlanUser, hidePrivate bool) ([]api.PlanScenario, error) {
	return send[[]api.PlanScenario](ctx, c, http.MethodGet, api.PlanScenariosPath, planQuery(user, hidePrivate), nil)
}

func (c *Client) SaveScenario(ctx context.Context, input api.PlanScenarioRequest) (api.PlanChanged, error) {
	return send[api.PlanChanged](ctx, c, http.MethodPost, api.PlanScenariosPath, nil, input)
}

func (c *Client) RenameScenario(ctx context.Context, input api.PlanScenarioRequest) (api.PlanChanged, error) {
	return send[api.PlanChanged](ctx, c, http.MethodPost, api.PlanScenarioRenamePath, nil, input)
}

func (c *Client) DeleteScenario(ctx context.Context, input api.PlanScenarioRequest) (api.PlanChanged, error) {
	return send[api.PlanChanged](ctx, c, http.MethodPost, api.PlanScenarioDeletePath, nil, input)
}

func (c *Client) GetPlanFacts(ctx context.Context, user api.PlanUser) (api.PlanFacts, error) {
	return send[api.PlanFacts](ctx, c, http.MethodGet, api.PlanFactsPath, planQuery(user, false), nil)
}

func (c *Client) SetCorrections(ctx context.Context, input api.PlanCorrectionsRequest) (api.PlanChanged, error) {
	return send[api.PlanChanged](ctx, c, http.MethodPost, api.PlanCorrectionsPath, nil, input)
}

func (c *Client) ApplyPlan(ctx context.Context, input api.PlanApplyRequest) (api.PlanChanged, error) {
	return send[api.PlanChanged](ctx, c, http.MethodPost, api.PlanApplyPath, nil, input)
}

func (c *Client) SaveBaseline(ctx context.Context, input api.PlanBaselineRequest) (json.RawMessage, error) {
	return send[json.RawMessage](ctx, c, http.MethodPost, api.PlanBaselinesPath, nil, input)
}

func (c *Client) ListBaselines(ctx context.Context, user api.PlanUser, hidePrivate bool) (json.RawMessage, error) {
	return send[json.RawMessage](ctx, c, http.MethodGet, api.PlanBaselinesPath, planQuery(user, hidePrivate), nil)
}

// SinceBaseline compares a baseline, the latest when id is zero, with today's
// forecast.
func (c *Client) SinceBaseline(ctx context.Context, user api.PlanUser, baseline int64, hidePrivate bool) (api.PlanSince, error) {
	query := planQuery(user, hidePrivate)
	if baseline != 0 {
		query.Set("baseline", strconv.FormatInt(baseline, 10))
	}
	return send[api.PlanSince](ctx, c, http.MethodGet, api.PlanBaselineSincePath, query, nil)
}

func (c *Client) PlanActuals(ctx context.Context, user api.PlanUser, baseline int64, through string, hidePrivate bool) (json.RawMessage, error) {
	query := planQuery(user, hidePrivate)
	if baseline != 0 {
		query.Set("baseline", strconv.FormatInt(baseline, 10))
	}
	if through != "" {
		query.Set("through", through)
	}
	return send[json.RawMessage](ctx, c, http.MethodGet, api.PlanActualsPath, query, nil)
}

// PlanDocument is the plan in the form ApplyPlan takes.
func (c *Client) PlanDocument(ctx context.Context, user api.PlanUser, hidePrivate bool) (json.RawMessage, error) {
	return send[json.RawMessage](ctx, c, http.MethodGet, api.PlanDocumentPath, planQuery(user, hidePrivate), nil)
}

func (c *Client) ListPlanOperations(ctx context.Context) ([]api.PlanOperation, error) {
	return send[[]api.PlanOperation](ctx, c, http.MethodGet, api.PlanChangesPath, nil, nil)
}
