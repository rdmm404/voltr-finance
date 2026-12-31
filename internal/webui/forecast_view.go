package webui

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	appcash "rdmm404/voltr-finance/internal/app/cash"
	"rdmm404/voltr-finance/internal/app/forecast"
	"rdmm404/voltr-finance/internal/app/plan"
)

type ForecastStatus string

const (
	ForecastOK       ForecastStatus = "ok"
	ForecastFirstRun ForecastStatus = "first_run"
	ForecastFailed   ForecastStatus = "failed"
)

type ForecastView struct {
	Status ForecastStatus

	Changed  bool // a what-if is applied
	ResetURL string
	Problems []string // why something asked for is not shown
	Rough    []string // why the opening balance is rough
	Cautions []string // doubts about the opening balance
	Scenario string   // the one shown, empty for the plan itself

	Goals       []ForecastGoal
	Figures     []KeyFigure
	Warnings    []ForecastWarning
	Notes       []string
	Basis       []plan.Basis
	Panels      []SeriesPanel
	HiddenGoals int
	Table       MonthTable
	Compare     ScenarioTable
	Broken      []BrokenScenario
	Since       *SinceView
	Actual      *ActualView
	Form        ForecastForm
}

type ForecastGoal struct {
	Name, Saved, Target, SavedNote string
	Percent                        int
	Known, Private, Paused         bool
	Lines                          []string // when it is funded and bought
	Short                          []string
}

type KeyFigure struct {
	Label, Value, Note, Delta string
	Problem                   bool
	Tight                     string // the worst ordinary month behind an average
	TightBelow                bool
	Caveat                    string
}

type ForecastWarning struct{ Level, Text string }

type BrokenScenario struct{ Name, Reason string }

type MonthTable struct {
	Columns []string
	Rows    [][]string // the first cell is the month
}

type ScenarioTable struct {
	Columns []string
	Rows    []ScenarioRow
}

type ScenarioRow struct {
	Name    string
	Current bool
	Cells   []string
}

type ActualView struct {
	Columns []string
	Rows    []ActualRow
	Notes   []string // what is left out, and why
	Empty   string
}

type ActualRow struct {
	Month string
	Cells []ActualCell
}

// SinceView is the forecast as last saved beside today's, without what-ifs.
type SinceView struct {
	Saved   string // the day it was saved
	Rough   bool
	Goals   []SinceGoal
	Changes []SinceChange
}

type SinceGoal struct{ Name, Then, Now, Moved string }

type SinceChange struct{ What, Then, Now string }

// ActualCell is what happened over what was planned. Value is empty when the
// records cannot say, and Why says so.
type ActualCell struct{ Value, Planned, Why string }

type ForecastForm struct {
	Scenarios []Option
	Numbers   []Option
	Months    []Option
	RaiseFrom []Option
	Raise     Slider
	Flexible  *Slider
	Targets   []Slider
	Order     []OrderItem
	OrderText string
	// Was is what each untouched control showed.
	Was []Option
}

type Option struct {
	Value, Label string
	Selected     bool
}

type Slider struct {
	Name, Label, Min, Max, Step, Value, Shown, Plan, Prefix, Suffix string
}

type OrderItem struct {
	Name, UpURL, DownURL string
}

// masker keeps the names of private things out of any free text.
type masker struct{ patterns []*regexp.Regexp }

func (m *masker) add(name string) {
	if name = strings.TrimSpace(name); name != "" {
		m.patterns = append(m.patterns, regexp.MustCompile("(?i)"+regexp.QuoteMeta(name)))
	}
}

func (m masker) text(s string) string {
	for _, p := range m.patterns {
		s = p.ReplaceAllLiteralString(s, "private goal")
	}
	return s
}

// planGoals is the plan's goals with everything private taken off them.
type planGoals struct {
	byID  map[int64]plan.Progress
	order []int64 // unfinished, by priority
	mask  masker
}

func goalKeyOf(id int64) string { return "goal:" + strconv.FormatInt(id, 10) }

func goalIDOf(key string) int64 {
	id, _ := strconv.ParseInt(strings.TrimPrefix(key, "goal:"), 10, 64)
	return id
}

// safeGoals is the only place that sees private goals whole, to learn which
// words must not be shown.
func safeGoals(all []plan.Progress) planGoals {
	out := planGoals{byID: map[int64]plan.Progress{}}
	slices.SortStableFunc(all, func(a, b plan.Progress) int { return cmp.Compare(a.Goal.Priority, b.Goal.Priority) })
	for _, p := range all {
		g := p.Goal
		if g.Private {
			out.mask.add(g.Name)
			p = plan.Progress{Goal: plan.Goal{ID: g.ID, Kind: g.Kind, Name: "Private goal", Private: true, Status: g.Status, Priority: g.Priority}, Source: p.Source}
		}
		out.byID[g.ID] = p
		if g.Status != plan.Done {
			out.order = append(out.order, g.ID)
		}
	}
	return out
}

func money(c forecast.Cents) string { return formatCAD(int64(c)) }

func signedMoney(c forecast.Cents) string {
	if c > 0 {
		return "+" + money(c)
	}
	return money(c)
}

func monthName(m forecast.Month) string {
	if m.IsZero() {
		return ""
	}
	return fmt.Sprintf("%s %d", m.Month.String()[:3], m.Year)
}

// correctionCount is how many corrections there are; with that many switched
// off, the numbers are the original page's.
const correctionCount = 9

// since compares the latest saved forecast with today's. Without one there is
// nothing to show.
func (h *Handler) since(ctx context.Context, user plan.User, goals planGoals) *SinceView {
	drift, err := h.plan.SinceBaseline(ctx, user, 0, true)
	if err != nil {
		if !isNotFound(err) {
			h.logger.ErrorContext(ctx, "compare with the saved forecast", "error", err)
		}
		return nil
	}
	view := SinceView{Rough: drift.Baseline.Rough, Saved: shortDate(drift.Baseline.TakenOn, appcash.DateOf(h.now()))}
	month := func(o *plan.Outcome) string {
		switch {
		case o == nil:
			return "not in the plan"
		case o.FundedMonth.IsZero():
			return "not reached"
		}
		return monthName(o.FundedMonth)
	}
	for _, g := range drift.Goals {
		row := SinceGoal{Name: g.Name, Then: month(g.Then), Now: month(g.Now)}
		if g.Private {
			row.Name = "Private goal"
		}
		if g.MonthsLater != nil {
			switch n := *g.MonthsLater; {
			case n > 0:
				row.Moved = monthCount(n) + " later"
			case n < 0:
				row.Moved = monthCount(-n) + " sooner"
			default:
				row.Moved = "no change"
			}
		}
		view.Goals = append(view.Goals, row)
	}
	for _, c := range drift.Changes {
		view.Changes = append(view.Changes, SinceChange{What: sentence(goals.mask.text(c.What)), Then: goals.mask.text(c.Then), Now: goals.mask.text(c.Now)})
	}
	return &view
}

func monthCount(n int) string {
	if n == 1 {
		return "1 month"
	}
	return strconv.Itoa(n) + " months"
}

func dollarsOf(c forecast.Cents) int64 { return int64(math.Round(float64(c) / 100)) }

func (h *Handler) assembleForecast(ctx context.Context, q forecastQuery) (ForecastView, error) {
	view := ForecastView{Status: ForecastOK}
	if h.plan == nil {
		view.Status = ForecastFirstRun
		return view, nil
	}
	user, err := h.planUser(ctx)
	if err != nil {
		return view, err
	}
	everything, goalNotes, err := h.plan.Goals(ctx, user, false)
	if err != nil {
		return view, err
	}
	goals := safeGoals(everything)
	facts, payrolls, err := h.plan.Facts(ctx, user)
	if err != nil {
		return view, err
	}
	scenarios, err := h.plan.Scenarios(ctx, user)
	if err != nil {
		return view, err
	}
	if len(goals.order) == 0 && len(payrolls) == 0 && len(scenarios) == 0 {
		view.Status = ForecastFirstRun
		return view, nil
	}
	names := scenarioNames(scenarios, goals)

	request := plan.Request{Months: q.Months, Corrections: q.corrections(), HidePrivate: true}
	var fitting []string
	for _, s := range scenarios {
		if s.Broken == "" {
			fitting = append(fitting, s.Name)
		}
	}
	comparison, err := h.plan.Compare(ctx, user, request, fitting)
	if err != nil {
		return view, err
	}
	base := comparison.Baseline

	current := forecast.MonthOf(h.now())
	var chosen *plan.Scenario
	if q.Scenario != 0 {
		i := slices.IndexFunc(scenarios, func(s plan.Scenario) bool { return s.ID == q.Scenario })
		switch {
		case i < 0:
			view.Problems = append(view.Problems, "That scenario no longer exists. The current plan is shown.")
		case scenarios[i].Broken != "":
			view.Problems = append(view.Problems, names[scenarios[i].ID]+" no longer fits the plan, so the current plan is shown: "+goals.mask.text(scenarios[i].Broken))
		default:
			chosen, view.Scenario = &scenarios[i], names[scenarios[i].ID]
		}
	}

	changes, kept := whatIfs(q, goals, chosen, base.Levers, current)
	view.Changed = len(changes) > 0

	shown := base
	if chosen != nil || view.Changed {
		asked := request
		if view.Changed {
			// The scenario's own settings give way to the ones asked for.
			asked.Changes = append(kept, changes...)
		} else {
			asked.Scenario = chosen.Name
		}
		got, err := h.plan.Forecast(ctx, user, asked)
		if text, ok := validationText(err); ok {
			view.Problems = append(view.Problems, "These settings can't be applied: "+goals.mask.text(text))
			view.Changed, view.Scenario, chosen = false, "", nil
		} else if err != nil {
			return view, err
		} else {
			shown = got
		}
	}

	if shown.Status == appcash.StatusNeedsUpdate {
		for _, reason := range shown.Reasons {
			view.Rough = append(view.Rough, goals.mask.text(reason))
		}
	}
	for _, caution := range shown.Cautions {
		view.Cautions = append(view.Cautions, sentence(goals.mask.text(caution)))
	}

	cushion, haveCushion := h.cushion(ctx, user)
	if chosen != nil {
		for _, c := range chosen.Changes {
			if c.Op == forecast.OpChequingFloor && c.Amount != nil {
				cushion, haveCushion = *c.Amount, true
			}
		}
	}

	view.Goals = goalCards(goals, base, shown, view.Changed || chosen != nil)
	view.Figures = keyFigures(base, shown, view.Changed || chosen != nil, cushion, haveCushion, ordinaryMonth(payrolls))
	view.Warnings = warningTexts(shown, goals)
	for _, note := range append(append([]string{}, shown.Notes...), goalNotes...) {
		if text := goals.mask.text(note); !slices.Contains(view.Notes, text) {
			view.Notes = append(view.Notes, text)
		}
	}
	for _, b := range shown.Assumptions {
		b.What, b.Note = goals.mask.text(b.What), goals.mask.text(b.Note)
		view.Basis = append(view.Basis, b)
	}
	view.Panels, view.HiddenGoals = seriesPanels(shown, goals, cushion, haveCushion)
	view.Table = monthTable(shown, goals)
	view.Compare = scenarioTable(comparison, scenarios, names, goals, chosen)
	for _, s := range scenarios {
		if s.Broken != "" {
			view.Broken = append(view.Broken, BrokenScenario{Name: names[s.ID], Reason: goals.mask.text(s.Broken)})
		}
	}
	for _, s := range comparison.Broken {
		view.Broken = append(view.Broken, BrokenScenario{Name: names[s.ID], Reason: goals.mask.text(s.Broken)})
	}
	view.Since = h.since(ctx, user, goals)
	view.Actual = h.actuals(ctx, user, goals)
	view.Form = forecastForm(q, goals, scenarios, names, chosen, base.Levers, shown.Levers, facts, current)
	view.ResetURL = forecastQuery{Scenario: q.Scenario, Numbers: q.Numbers, Months: q.Months}.url()
	return view, nil
}

// cushion is the chequing floor, from the cash side.
func (h *Handler) cushion(ctx context.Context, user plan.User) (forecast.Cents, bool) {
	cash := h.dashboard.services.Cash
	if cash == nil {
		return 0, false
	}
	position, err := cash.Position(ctx, user.ID, user.HouseholdIDs, h.now())
	if err != nil {
		h.logger.ErrorContext(ctx, "load chequing floor", "error", err)
		return 0, false
	}
	return forecast.Cents(position.Totals.CushionCents), true
}

// scenarioNames hides a scenario's name only when it says a private goal's.
func scenarioNames(scenarios []plan.Scenario, goals planGoals) map[int64]string {
	out := map[int64]string{}
	for i, s := range scenarios {
		name := s.Name
		if goals.mask.text(name) != name {
			name = fmt.Sprintf("Scenario %d (private)", i+1)
		}
		out[s.ID] = name
	}
	return out
}

// scenarioRaise is the raise a scenario asks for, if it asks for one.
func scenarioRaise(chosen *plan.Scenario) (percent float64, from forecast.Month) {
	if chosen == nil {
		return 0, forecast.Month{}
	}
	for _, c := range chosen.Changes {
		if c.Op == forecast.OpRaise && c.Percent != nil {
			return *c.Percent, c.From
		}
	}
	return 0, forecast.Month{}
}

// whatIfs are the settings asked for, and the chosen scenario's changes that
// they leave in place. A private goal's target cannot be set here, and one that
// no longer exists is ignored. Without a scenario, the plan's own figure is no
// change at all.
func whatIfs(q forecastQuery, goals planGoals, chosen *plan.Scenario, planned plan.Levers, current forecast.Month) (out, kept []forecast.Change) {
	cents := func(dollars int64) *forecast.Cents { c := forecast.Cents(dollars * 100); return &c }
	if chosen != nil {
		kept = slices.Clone(chosen.Changes)
	}
	drop := func(match func(forecast.Change) bool) { kept = slices.DeleteFunc(kept, match) }

	if q.Raise != nil || !q.RaiseFrom.IsZero() {
		percent, from := scenarioRaise(chosen)
		if q.Raise != nil {
			percent = *q.Raise
		}
		if !q.RaiseFrom.IsZero() {
			from = q.RaiseFrom
		}
		if from.IsZero() || from.Before(current) {
			from = defaultRaiseMonth(current)
		}
		// The slider shows the scenario's first raise: only that one gives way.
		shown := slices.IndexFunc(kept, func(c forecast.Change) bool { return c.Op == forecast.OpRaise && c.Percent != nil })
		had := shown >= 0
		if had {
			kept = slices.Delete(kept, shown, shown+1)
		}
		// Taking a scenario's raise away is a change even though nothing is added.
		if percent != 0 {
			out = append(out, forecast.Change{Op: forecast.OpRaise, Percent: &percent, From: from})
		} else if had {
			zero := 0.0
			out = append(out, forecast.Change{Op: forecast.OpRaise, Percent: &zero, From: from})
		}
	}
	if q.Flexible != nil && planned.Flexible != nil && (chosen != nil || *q.Flexible != dollarsOf(*planned.Flexible)) {
		out = append(out, forecast.Change{Op: forecast.OpCostSet, Key: plan.FlexibleKey, Amount: cents(*q.Flexible)})
	}
	for _, id := range goals.order {
		key := goalKeyOf(id)
		amount, ok := q.Targets[id]
		if !ok || goals.byID[id].Goal.Private || (chosen == nil && amount == dollarsOf(planned.Targets[key])) {
			continue
		}
		drop(func(c forecast.Change) bool {
			return c.Key == key && (c.Op == forecast.OpGoalTarget || c.Op == forecast.OpGoalAddTarget)
		})
		out = append(out, forecast.Change{Op: forecast.OpGoalTarget, Key: key, Amount: cents(amount)})
	}
	if len(q.Order) > 0 {
		order := orderOf(q.Order, goals.order)
		if chosen != nil || !slices.Equal(order, goals.order) {
			keys := make([]string, len(order))
			for i, id := range order {
				keys[i] = goalKeyOf(id)
			}
			drop(func(c forecast.Change) bool { return c.Op == forecast.OpGoalOrder || c.Op == forecast.OpSwapGoals })
			out = append(out, forecast.Change{Op: forecast.OpGoalOrder, Order: keys})
		}
	}
	return out, kept
}

// orderOf is the asked order with goals it does not name kept after it.
func orderOf(asked, goals []int64) []int64 {
	var out []int64
	for _, id := range asked {
		if slices.Contains(goals, id) {
			out = append(out, id)
		}
	}
	for _, id := range goals {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func defaultRaiseMonth(current forecast.Month) forecast.Month {
	return forecast.Month{Year: current.Year + 1, Month: 1}
}

// ordinaryMonth names a month with only the usual number of pays.
func ordinaryMonth(payrolls []plan.SourcePayroll) string {
	if len(payrolls) > 0 {
		switch payrolls[0].Source.Frequency {
		case appcash.Biweekly, appcash.Semimonthly:
			return "In a two-pay month"
		case appcash.Weekly:
			return "In a four-pay month"
		}
	}
	return "In an ordinary month"
}

func summaryOf(f plan.Forecast, key string) (forecast.GoalSummary, bool) {
	i := slices.IndexFunc(f.Result.Goals, func(g forecast.GoalSummary) bool { return g.Key == key })
	if i < 0 {
		return forecast.GoalSummary{}, false
	}
	return f.Result.Goals[i], true
}

func hasWarning(f plan.Forecast, key string, codes ...forecast.WarningCode) bool {
	return slices.ContainsFunc(f.Result.Warnings, func(w forecast.Warning) bool { return w.Goal == key && slices.Contains(codes, w.Code) })
}

// goalCards lists goals in the order the shown forecast runs them.
func goalCards(goals planGoals, base, shown plan.Forecast, compare bool) []ForecastGoal {
	var out []ForecastGoal
	for _, result := range shown.Result.Goals {
		p, ok := goals.byID[goalIDOf(result.Key)]
		if !ok {
			continue
		}
		card := ForecastGoal{Name: p.Goal.Name, Private: p.Goal.Private, Paused: p.Goal.Status == plan.Paused}
		if !card.Private {
			target := p.Target
			if before, ok := summaryOf(base, result.Key); ok && compare && before.Target != result.Target {
				target = result.Target
			}
			card.Target = money(target)
			switch {
			case p.Saved != nil:
				card.Saved, card.Known = money(*p.Saved), true
				if target > 0 {
					card.Percent = int(min(100, *p.Saved*100/target))
				}
				switch p.Source {
				case plan.FromBalance:
					card.SavedNote = "account balance on " + longDate(p.AsOf)
				case plan.FromEarmarks:
					card.SavedNote = "set aside as of " + longDate(p.AsOf)
				}
			case p.Goal.AccountID == nil:
				card.SavedNote = "no account is linked to it"
			default:
				card.SavedNote = "its account has no balance or split recorded"
			}
		}

		before, had := summaryOf(base, result.Key)
		months := len(shown.Result.Months)
		when := func(verb, never string, now, then forecast.Month) string {
			differs := compare && had && now != then
			switch {
			case now.IsZero() && differs:
				return fmt.Sprintf("No longer %s within %d months (plan: %s)", strings.ToLower(verb), months, monthName(then))
			case now.IsZero():
				return never
			case differs && then.IsZero():
				return fmt.Sprintf("%s %s, not in the current plan's %d months", verb, monthName(now), months)
			case differs:
				return verb + " " + monthName(now) + " (plan: " + monthName(then) + ")"
			}
			return verb + " " + monthName(now)
		}
		card.Lines = append(card.Lines, when("Funded", "Not fully funded in this forecast", result.FundedMonth, before.FundedMonth))
		if p.Goal.Kind == plan.Buy {
			card.Lines = append(card.Lines, when("Bought", "Not bought in this forecast", result.SpentMonth, before.SpentMonth))
		} else {
			card.Lines = append(card.Lines, "Kept, never spent")
		}

		from := "The shortfall is paid from chequing."
		if !p.Goal.PaysShortfall {
			from = "The shortfall is not taken from chequing."
		}
		switch {
		case card.Private:
			if hasWarning(shown, result.Key, forecast.WarnGoalSpentShort, forecast.WarnGoalShortAtDate, forecast.WarnAdvanceShort) {
				card.Short = append(card.Short, "Short of money when bought.")
			}
		default:
			if result.Shortfall > 50 {
				card.Short = append(card.Short, "Short by "+money(result.Shortfall)+" when bought. "+from)
			}
			if result.AdvanceShort > 50 {
				card.Short = append(card.Short, "The advance is "+money(result.AdvanceShort)+" short; chequing pays it.")
			}
		}
		out = append(out, card)
	}
	return out
}

func longDate(d appcash.Date) string {
	if !d.Valid() {
		return string(d)
	}
	return d.Time().Format("Jan 2, 2006")
}

func keyFigures(base, shown plan.Forecast, compare bool, cushion forecast.Cents, haveCushion bool, ordinary string) []KeyFigure {
	now, then := shown.Result.Summary, base.Result.Summary
	delta := func(a, b forecast.Cents) string {
		if !compare {
			return ""
		}
		if a == b {
			return "same as the plan"
		}
		return signedMoney(a-b) + " against the plan"
	}
	out := []KeyFigure{{
		Label: "Free a month", Value: money(now.FreeCash), Note: "average of the first whole year", Problem: now.FreeCash < 0,
		Delta: delta(now.FreeCash, then.FreeCash),
	}}
	if shown.FreeWithheld || (compare && base.FreeWithheld) {
		out[0].Delta = ""
	}
	if shown.FreeWithheld {
		out[0].Value, out[0].Note, out[0].Problem = "Not shown", plan.Withheld, false
	}
	if after := now.FreeAfterPurchases; after != nil {
		f := KeyFigure{
			Label: "Free a month after purchases", Value: money(*after), Problem: *after < 0,
			Note:   "the same average over the year after the last purchase, running costs taken off",
			Caveat: "Rent and price rises are included. No raise is assumed unless the plan has one.",
		}
		if tight := now.TightestAfterPurchases; tight != nil {
			f.Tight, f.TightBelow = ordinary+": as low as "+money(*tight), *tight < 0
		}
		if then.FreeAfterPurchases != nil {
			f.Delta = delta(*after, *then.FreeAfterPurchases)
		}
		out = append(out, f)
	} else if compare && then.FreeAfterPurchases != nil {
		// Said rather than dropped: a figure that vanishes reads as no cost.
		out = append(out, KeyFigure{Label: "Free a month after purchases", Value: "Not known", Note: "not every purchase is ever reached"})
	}
	low := KeyFigure{
		Label: "Lowest chequing", Value: money(now.LowestChequing), Note: "end of " + monthName(now.LowestChequingMonth),
		Delta: delta(now.LowestChequing, then.LowestChequing),
	}
	if haveCushion {
		// Within a dollar is at it, as for the engine's warning.
		switch gap := now.LowestChequing - cushion; {
		case now.LowestChequing < 0:
			low.Note += ", below zero"
			low.Problem = true
		case gap < -100:
			low.Note += ", under the " + money(cushion) + " floor"
			low.Problem = true
		case gap <= 100:
			low.Note += ", at the " + money(cushion) + " floor"
		default:
			low.Note += ", above the " + money(cushion) + " floor"
		}
	}
	return append(out, low)
}

func warningTexts(f plan.Forecast, goals planGoals) []ForecastWarning {
	name := func(key string) string {
		if p, ok := goals.byID[goalIDOf(key)]; ok {
			return p.Goal.Name
		}
		if l, ok := f.Labels[key]; ok {
			return goals.mask.text(l.Name)
		}
		return "a cost"
	}
	amount := func(prefix string, c forecast.Cents) string {
		if c == 0 {
			return ""
		}
		return prefix + money(c)
	}
	var out []ForecastWarning
	for _, w := range f.Result.Warnings {
		var text string
		switch w.Code {
		case forecast.WarnChequingNegative:
			text = fmt.Sprintf("Chequing goes below zero: %s at the end of %s.", money(w.Amount), monthName(w.Month))
		case forecast.WarnChequingBelowFloor:
			text = fmt.Sprintf("Chequing dips under its floor: %s at the end of %s.", money(w.Amount), monthName(w.Month))
		case forecast.WarnGoalNeverFunded:
			text = name(w.Goal) + " is not bought within the forecast."
		case forecast.WarnGoalSpentShort, forecast.WarnGoalShortAtDate:
			text = fmt.Sprintf("%s is short%s when bought in %s.", name(w.Goal), amount(" by ", w.Amount), monthName(w.Month))
		case forecast.WarnGoalDateBeyondHorizon:
			text = fmt.Sprintf("%s is dated %s, after the months shown.", name(w.Goal), monthName(w.Month))
		case forecast.WarnRoomExceeded:
			text = "Registered deposits go past the room by " + money(w.Amount) + "."
		case forecast.WarnOneOffAfterGoal:
			text = fmt.Sprintf("%s falls in %s, not before %s as expected.", name(w.OneOff), monthName(w.Month), name(w.Goal))
		case forecast.WarnOneOffBeyondHorizon:
			text = fmt.Sprintf("%s falls in %s, after the months shown.", name(w.OneOff), monthName(w.Month))
		case forecast.WarnBorrowed:
			text = fmt.Sprintf("Money is borrowed from %s%s to cover short months (%d of them, first %s).", name(w.Goal), amount(": ", w.Amount), len(w.Months), monthName(w.Months[0]))
		case forecast.WarnAdvanceShort:
			text = fmt.Sprintf("The advance on %s in %s is short%s.", name(w.Goal), monthName(w.Month), amount(" by ", w.Amount))
		case forecast.WarnGoalBelowTarget:
			text = name(w.Goal) + " is under its target at the end of the forecast."
		default:
			continue
		}
		level := "Note"
		switch w.Severity {
		case forecast.SeverityProblem:
			level = "Problem"
		case forecast.SeverityWatch:
			level = "Watch"
		}
		out = append(out, ForecastWarning{Level: level, Text: text})
	}
	return out
}

func forecastForm(q forecastQuery, goals planGoals, scenarios []plan.Scenario, names map[int64]string, chosen *plan.Scenario, planned, shown plan.Levers, facts plan.Facts, current forecast.Month) ForecastForm {
	var form ForecastForm
	form.Scenarios = []Option{{Value: "0", Label: "Current plan", Selected: q.Scenario == 0}}
	for _, s := range scenarios {
		label := names[s.ID]
		if s.Broken != "" {
			label += " (no longer fits)"
		}
		form.Scenarios = append(form.Scenarios, Option{Value: strconv.FormatInt(s.ID, 10), Label: label, Selected: q.Scenario == s.ID})
	}

	// Which switch position is on follows the stored corrections until asked.
	original := q.Numbers == "original" || (q.Numbers == "" && len(facts.CorrectionsOff) >= correctionCount)
	corrected := q.Numbers == "corrected" || (q.Numbers == "" && len(facts.CorrectionsOff) == 0)
	form.Numbers = []Option{
		{Value: "original", Label: "Original page", Selected: original},
		{Value: "corrected", Label: "Corrected", Selected: corrected},
	}

	months := slices.Clone(horizons)
	if !slices.Contains(months, q.Months) {
		months = append(months, q.Months)
		slices.Sort(months)
	}
	for _, m := range months {
		form.Months = append(form.Months, Option{Value: strconv.Itoa(m), Label: fmt.Sprintf("%d months", m), Selected: m == q.Months})
	}

	was := func(name, value string) { form.Was = append(form.Was, Option{Label: wasPrefix + name, Value: value}) }
	if q.Numbers == "" {
		for _, item := range form.Numbers {
			if item.Selected {
				was("numbers", item.Value)
			}
		}
	}

	raise, from := scenarioRaise(chosen)
	if q.Raise != nil {
		raise = *q.Raise
	}
	if !q.RaiseFrom.IsZero() {
		from = q.RaiseFrom
	}
	if from.IsZero() || from.Before(current) {
		from = defaultRaiseMonth(current)
	}
	var starts []forecast.Month
	for i := 1; i <= 36; i++ {
		starts = append(starts, current.Add(i))
	}
	if !slices.Contains(starts, from) {
		starts = append(starts, from)
	}
	for _, m := range starts {
		form.RaiseFrom = append(form.RaiseFrom, Option{Value: m.String(), Label: monthName(m), Selected: m == from})
	}
	if q.RaiseFrom.IsZero() {
		was("raiseFrom", from.String())
	}
	percent := strconv.FormatFloat(raise, 'f', -1, 64)
	step := "0.5"
	if raise*2 != math.Trunc(raise*2) {
		step = "any"
	}
	form.Raise = Slider{
		Name: "raise", Label: "Salary raise", Step: step, Value: percent, Shown: percent, Suffix: "%", Plan: "none",
		Min: strconv.FormatFloat(min(0, math.Floor(raise)), 'f', -1, 64), Max: strconv.FormatFloat(max(20, math.Ceil(raise)), 'f', -1, 64),
	}
	if q.Raise == nil {
		was("raise", percent)
	}

	// A range snaps to steps counted from its minimum, so the minimum is placed
	// to leave the shown figure on a step.
	slider := func(name, label string, planned, value, step int64, explicit bool) Slider {
		low := value - value/step*step
		high := low + ((max(planned*2, value, 20*step)-low)+step-1)/step*step
		if !explicit {
			was(name, strconv.FormatInt(value, 10))
		}
		return Slider{
			Name: name, Label: label, Min: strconv.FormatInt(low, 10), Max: strconv.FormatInt(high, 10), Step: strconv.FormatInt(step, 10),
			Value: strconv.FormatInt(value, 10), Shown: formatWhole(value), Plan: "$" + formatWhole(planned), Prefix: "$",
		}
	}
	if planned.Flexible != nil && shown.Flexible != nil {
		value := dollarsOf(*shown.Flexible)
		if q.Flexible != nil {
			value = *q.Flexible
		}
		s := slider("flex", "Flexible spending a month", dollarsOf(*planned.Flexible), value, 25, q.Flexible != nil)
		form.Flexible = &s
	}

	// Targets keep the plan's order, so a reorder does not move the sliders.
	for _, id := range goals.order {
		p, key := goals.byID[id], goalKeyOf(id)
		if p.Goal.Private {
			continue
		}
		plannedTarget := dollarsOf(planned.Targets[key])
		value, explicit := q.Targets[id]
		if !explicit {
			value = dollarsOf(shown.Targets[key])
		}
		step := int64(100)
		if plannedTarget < 2000 {
			step = 25
		}
		name := "g" + strconv.FormatInt(id, 10)
		form.Targets = append(form.Targets, slider(name, p.Goal.Name+" target", plannedTarget, value, step, explicit))
	}

	var running []int64
	for _, key := range shown.Order {
		running = append(running, goalIDOf(key))
	}
	order := orderOf(running, goals.order)
	ids := make([]string, len(order))
	for i, id := range order {
		ids[i] = strconv.FormatInt(id, 10)
	}
	for i, id := range order {
		move := func(to int) string {
			if to < 0 || to >= len(order) {
				return ""
			}
			next := q
			next.Order = slices.Clone(order)
			next.Order[i], next.Order[to] = next.Order[to], next.Order[i]
			if chosen == nil && slices.Equal(next.Order, goals.order) {
				next.Order = nil
			}
			return next.url()
		}
		form.Order = append(form.Order, OrderItem{Name: goals.byID[id].Goal.Name, UpURL: move(i - 1), DownURL: move(i + 1)})
	}
	if len(q.Order) > 0 {
		form.OrderText = strings.Join(ids, ",")
	}
	return form
}

func formatWhole(n int64) string {
	return strings.TrimSuffix(strings.TrimPrefix(formatCAD(n*100), "$"), ".00")
}
