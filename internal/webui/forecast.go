package webui

import (
	"context"
	"embed"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
	"rdmm404/voltr-finance/internal/app/plan"
)

// The forecast page reads the plan and never writes it: what-ifs live in the URL.

//go:embed assets/forecast.js
var forecastAssets embed.FS

// PlanReader is what the forecast page needs of plan.Service.
type PlanReader interface {
	Forecast(context.Context, plan.User, plan.Request) (plan.Forecast, error)
	Compare(context.Context, plan.User, plan.Request, []string) (plan.Comparison, error)
	Scenarios(context.Context, plan.User) ([]plan.Scenario, error)
	Goals(context.Context, plan.User, bool) ([]plan.Progress, []string, error)
	Facts(context.Context, plan.User) (plan.Facts, []plan.SourcePayroll, error)
	SinceBaseline(context.Context, plan.User, int64, bool) (plan.Drift, error)
	Actuals(context.Context, plan.User, int64, forecast.Month, bool) ([]plan.MonthActual, error)
}

const (
	defaultHorizon = 36
	minHorizon     = 12
	maxHorizon     = 120
	minRaise       = -50
	maxRaise       = 100
	maxFlexible    = 20_000    // dollars a month
	maxTarget      = 2_000_000 // dollars
	maxQuery       = 2000
)

var horizons = []int{12, 24, 36, 60, 120}

// forecastQuery is the whole state of the page. Amounts are whole dollars. A
// setting that is present is explicit, even when it equals the plan's; one that
// is absent is left as the plan or the chosen scenario has it.
type forecastQuery struct {
	Scenario  int64
	Numbers   string // "", "original" or "corrected"
	Months    int
	Raise     *float64
	RaiseFrom forecast.Month
	Flexible  *int64
	Targets   map[int64]int64
	Order     []int64
}

var targetParam = regexp.MustCompile(`^g([1-9][0-9]{0,17})$`)

// wasPrefix marks what a control showed when the form was drawn, so that a form
// sent without scripts can tell what was touched.
const wasPrefix = "was_"

// untouched drops the settings a plain form sent back as it showed them. It
// reports whether there was anything of the sort to tidy out of the address.
func untouched(raw string) (string, bool) {
	values, err := url.ParseQuery(raw)
	if err != nil || len(raw) > maxQuery {
		return raw, false
	}
	found := false
	for name := range values {
		setting, ok := strings.CutPrefix(name, wasPrefix)
		if !ok {
			continue
		}
		found = true
		if values.Get(setting) == values.Get(name) {
			values.Del(setting)
		}
		values.Del(name)
	}
	if !found {
		return raw, false
	}
	return values.Encode(), true
}

// parseForecastQuery reads and bounds every input. current is this month.
func parseForecastQuery(raw string, current forecast.Month) (forecastQuery, error) {
	q := forecastQuery{Months: defaultHorizon, Targets: map[int64]int64{}}
	if len(raw) > maxQuery {
		return q, fmt.Errorf("the address is too long")
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return q, fmt.Errorf("the address could not be read")
	}
	whole := func(name, text string, low, high int64) (int64, error) {
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil || n < low || n > high {
			return 0, fmt.Errorf("%s must be a whole number from %d to %d", name, low, high)
		}
		return n, nil
	}
	for name, all := range values {
		text := all[0]
		if len(all) != 1 {
			return q, fmt.Errorf("a setting is given twice")
		}
		if text == "" {
			continue
		}
		switch name {
		case "s":
			q.Scenario, err = whole("scenario", text, 0, 1<<62)
		case "numbers":
			if text != "original" && text != "corrected" {
				err = fmt.Errorf("numbers is original or corrected")
			}
			q.Numbers = text
		case "months":
			var n int64
			n, err = whole("months", text, minHorizon, maxHorizon)
			q.Months = int(n)
		case "raise":
			var percent float64
			percent, err = strconv.ParseFloat(text, 64)
			// The comparison also refuses NaN.
			if err != nil || !(percent >= minRaise && percent <= maxRaise) {
				err = fmt.Errorf("raise must be from %d to %d percent", minRaise, maxRaise)
			}
			q.Raise = &percent
		case "raiseFrom":
			err = q.RaiseFrom.UnmarshalText([]byte(text))
			if err != nil || q.RaiseFrom.Before(current) || q.RaiseFrom.Sub(current) > maxHorizon {
				err = fmt.Errorf("the raise month must be within the forecast")
			}
		case "flex":
			var n int64
			n, err = whole("flexible spending", text, 0, maxFlexible)
			q.Flexible = &n
		case "order":
			for _, part := range strings.Split(text, ",") {
				var id int64
				if id, err = whole("goal order", part, 1, 1<<62); err != nil {
					break
				}
				if slices.Contains(q.Order, id) {
					err = fmt.Errorf("the goal order names a goal twice")
					break
				}
				q.Order = append(q.Order, id)
			}
		default:
			if m := targetParam.FindStringSubmatch(name); m != nil {
				id, _ := strconv.ParseInt(m[1], 10, 64)
				q.Targets[id], err = whole("goal target", text, 0, maxTarget)
			}
		}
		if err != nil {
			return q, err
		}
	}
	return q, nil
}

func (q forecastQuery) values() url.Values {
	v := url.Values{}
	if q.Scenario != 0 {
		v.Set("s", strconv.FormatInt(q.Scenario, 10))
	}
	if q.Numbers != "" {
		v.Set("numbers", q.Numbers)
	}
	if q.Months != defaultHorizon {
		v.Set("months", strconv.Itoa(q.Months))
	}
	if q.Raise != nil {
		v.Set("raise", strconv.FormatFloat(*q.Raise, 'f', -1, 64))
	}
	if !q.RaiseFrom.IsZero() {
		v.Set("raiseFrom", q.RaiseFrom.String())
	}
	if q.Flexible != nil {
		v.Set("flex", strconv.FormatInt(*q.Flexible, 10))
	}
	for id, amount := range q.Targets {
		v.Set("g"+strconv.FormatInt(id, 10), strconv.FormatInt(amount, 10))
	}
	if len(q.Order) > 0 {
		parts := make([]string, len(q.Order))
		for i, id := range q.Order {
			parts[i] = strconv.FormatInt(id, 10)
		}
		v.Set("order", strings.Join(parts, ","))
	}
	return v
}

func (q forecastQuery) url() string {
	if encoded := q.values().Encode(); encoded != "" {
		return "/forecast?" + encoded
	}
	return "/forecast"
}

func (q forecastQuery) corrections() plan.Corrections {
	switch q.Numbers {
	case "original":
		return plan.NoCorrections
	case "corrected":
		return plan.AllCorrections
	}
	return plan.StoredCorrections
}

func (h *Handler) forecastScript(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=3600")
	http.ServeFileFS(w, r, forecastAssets, "assets/forecast.js")
}

func (h *Handler) forecastPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	today := h.now()
	current := forecast.MonthOf(today)
	raw, tidy := untouched(r.URL.RawQuery)
	query, err := parseForecastQuery(raw, current)
	if err != nil {
		h.renderStatus(w, http.StatusBadRequest, "Invalid forecast request", err.Error())
		return
	}
	if tidy {
		http.Redirect(w, r, query.url(), http.StatusSeeOther)
		return
	}
	view, err := h.assembleForecast(r.Context(), query)
	status := http.StatusOK
	if err != nil {
		h.logger.ErrorContext(r.Context(), "render forecast", "error", err)
		view, status = ForecastView{Status: ForecastFailed}, http.StatusInternalServerError
	}
	h.render(r.Context(), w, status, ForecastPage(view))
}

// planUser is the dashboard's default owner and the households they belong to.
func (h *Handler) planUser(ctx context.Context) (plan.User, error) {
	user := plan.User{ID: h.config.DefaultUserID}
	households, err := h.dashboard.services.Households.List(ctx)
	if err != nil {
		return user, err
	}
	for _, household := range households {
		members, err := h.dashboard.services.Households.ListUsers(ctx, household.ID)
		if err != nil {
			return user, err
		}
		for _, member := range members {
			if member.ID == user.ID {
				user.HouseholdIDs = append(user.HouseholdIDs, household.ID)
				break
			}
		}
	}
	return user, nil
}

func isNotFound(err error) bool { return apperrors.IsKind(err, apperrors.KindNotFound) }

func validationText(err error) (string, bool) {
	if apperrors.IsKind(err, apperrors.KindValidation) {
		return apperrors.MessageOf(err), true
	}
	return "", false
}
