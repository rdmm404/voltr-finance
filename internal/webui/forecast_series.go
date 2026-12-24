package webui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"rdmm404/voltr-finance/internal/app/forecast"
	"rdmm404/voltr-finance/internal/app/plan"
)

// SeriesPanel is one balance over the months, on its own scale. Positions are
// percentages of the plot, as in the cash chart.
type SeriesPanel struct {
	ID, Title, Summary   string
	Top, Bottom          string
	Start, End           string
	ZeroY, FloorY, Floor string
	Segments             []Segment
	Points               []ChartDay
	Marks                []PanelMark
}

type PanelMark struct{ X, Y, Label string }

func percentOf(v float64) string { return fmt.Sprintf("%.2f%%", v) }

func seriesPanel(id, title string, months []forecast.Month, values []forecast.Cents, floor forecast.Cents, marks map[int]string) SeriesPanel {
	top, bottom := floor, forecast.Cents(0)
	for _, v := range values {
		top, bottom = max(top, v), min(bottom, v)
	}
	if top == bottom {
		top = bottom + 100
	}
	y := func(v forecast.Cents) string { return percentOf(float64(top-v) / float64(top-bottom) * 100) }
	width := 100 / float64(len(values))
	centre := func(i int) string { return percentOf((float64(i) + .5) * width) }
	out := SeriesPanel{
		ID: id, Title: title, Top: money(top), Bottom: money(bottom), ZeroY: y(0),
		Start: monthName(months[0]), End: monthName(months[len(months)-1]),
	}
	if floor > 0 {
		out.FloorY, out.Floor = y(floor), money(floor)
	}
	for i, v := range values {
		if i > 0 {
			out.Segments = append(out.Segments, Segment{X1: centre(i - 1), Y1: y(values[i-1]), X2: centre(i), Y2: y(v)})
		}
		text := money(v)
		if mark, ok := marks[i]; ok {
			text += ", " + mark
			out.Marks = append(out.Marks, PanelMark{X: centre(i), Y: y(v), Label: mark + ", " + monthName(months[i])})
		}
		out.Points = append(out.Points, ChartDay{X: percentOf(float64(i) * width), Width: percentOf(width), Date: monthName(months[i]), Balance: text})
	}
	return out
}

// publicGoals are the goals of a result whose amounts may be shown.
func publicGoals(f plan.Forecast, goals planGoals) (keys []string, names []string, hidden int) {
	for _, g := range f.Result.Goals {
		p, ok := goals.byID[goalIDOf(g.Key)]
		switch {
		case !ok:
		case p.Goal.Private:
			hidden++
		default:
			keys, names = append(keys, g.Key), append(names, p.Goal.Name)
		}
	}
	return keys, names, hidden
}

func goalBalance(m forecast.MonthResult, key string) forecast.Cents {
	for _, g := range m.Goals {
		if g.Key == key {
			return g.Balance
		}
	}
	return 0
}

// purchases are the names bought in each month shown, by month index.
func purchases(f plan.Forecast, goals planGoals) map[int]string {
	at := map[int][]string{}
	for _, g := range f.Result.Goals {
		p, ok := goals.byID[goalIDOf(g.Key)]
		i := slices.IndexFunc(f.Result.Months, func(m forecast.MonthResult) bool { return m.Month == g.SpentMonth })
		if ok && i >= 0 {
			name := p.Goal.Name
			if p.Goal.Private {
				name = "a private goal"
			}
			at[i] = append(at[i], name)
		}
	}
	out := map[int]string{}
	for i, names := range at {
		out[i] = "bought " + strings.Join(names, " and ")
	}
	return out
}

func seriesPanels(f plan.Forecast, goals planGoals, cushion forecast.Cents, haveCushion bool) ([]SeriesPanel, int) {
	rows := f.Result.Months
	keys, names, hidden := publicGoals(f, goals)
	if len(rows) == 0 {
		return nil, hidden
	}
	months, chequing := make([]forecast.Month, len(rows)), make([]forecast.Cents, len(rows))
	for i, m := range rows {
		months[i], chequing[i] = m.Month, m.Chequing
	}
	floor := forecast.Cents(0)
	if haveCushion {
		floor = cushion
	}
	bought := purchases(f, goals)
	first := seriesPanel("chequing", "Chequing", months, chequing, floor, bought)
	first.Summary = "Lowest " + money(f.Result.Summary.LowestChequing) + " at the end of " + monthName(f.Result.Summary.LowestChequingMonth)
	out := []SeriesPanel{first}
	for i, key := range keys {
		values := make([]forecast.Cents, len(rows))
		marks := map[int]string{}
		var peak forecast.Cents
		for j, m := range rows {
			values[j] = goalBalance(m, key)
			peak = max(peak, values[j])
			if g, ok := summaryOf(f, key); ok && g.SpentMonth == m.Month {
				marks[j] = "bought"
			}
		}
		panel := seriesPanel("goal-"+strings.TrimPrefix(key, "goal:"), names[i], months, values, 0, marks)
		panel.Summary = "Highest " + money(peak) + ", ends at " + money(values[len(values)-1])
		out = append(out, panel)
	}
	return out, hidden
}

func monthTable(f plan.Forecast, goals planGoals) MonthTable {
	keys, names, _ := publicGoals(f, goals)
	table := MonthTable{Columns: append([]string{"Month", "Income", "Spending", "Chequing"}, names...)}
	for _, m := range f.Result.Months {
		spend := money(m.Spend)
		if f.SpendingWithheld {
			spend = plan.Withheld
		}
		row := []string{monthName(m.Month), money(m.Income), spend, money(m.Chequing)}
		for _, key := range keys {
			row = append(row, money(goalBalance(m, key)))
		}
		table.Rows = append(table.Rows, row)
	}
	return table
}

func scenarioTable(c plan.Comparison, scenarios []plan.Scenario, names map[int64]string, goals planGoals, chosen *plan.Scenario) ScenarioTable {
	if len(c.Variants) == 0 {
		return ScenarioTable{}
	}
	table := ScenarioTable{Columns: []string{"Scenario", "Free a month", "Lowest chequing"}}
	var keys []string
	for _, g := range c.Baseline.Result.Goals {
		p, ok := goals.byID[goalIDOf(g.Key)]
		if !ok || p.Goal.Kind != plan.Buy {
			continue
		}
		keys = append(keys, g.Key)
		table.Columns = append(table.Columns, p.Goal.Name+" bought")
	}
	row := func(name string, f plan.Forecast, current bool) ScenarioRow {
		s := f.Result.Summary
		free := money(s.FreeCash)
		if f.FreeWithheld {
			free = plan.Withheld
		}
		out := ScenarioRow{Name: name, Current: current, Cells: []string{free, money(s.LowestChequing) + " " + monthName(s.LowestChequingMonth)}}
		for _, key := range keys {
			cell := "not in forecast"
			if g, ok := summaryOf(f, key); ok && !g.SpentMonth.IsZero() {
				cell = monthName(g.SpentMonth)
			}
			out.Cells = append(out.Cells, cell)
		}
		return out
	}
	table.Rows = []ScenarioRow{row("Current plan", c.Baseline, chosen == nil)}
	for _, variant := range c.Variants {
		i := slices.IndexFunc(scenarios, func(s plan.Scenario) bool { return s.Name == variant.Name })
		if i < 0 {
			continue
		}
		id := scenarios[i].ID
		table.Rows = append(table.Rows, row(names[id], variant, chosen != nil && chosen.ID == id))
	}
	return table
}

func goalActual(m plan.MonthActual, id int64) (plan.GoalActual, bool) {
	i := slices.IndexFunc(m.Goals, func(g plan.GoalActual) bool { return g.GoalID == id })
	if i < 0 {
		return plan.GoalActual{}, false
	}
	return m.Goals[i], true
}

// actuals compares the latest baseline with the records, leaving the section out
// when there is none or it cannot be read.
func (h *Handler) actuals(ctx context.Context, user plan.User, goals planGoals) *ActualView {
	current := forecast.MonthOf(h.now())
	months, err := h.plan.Actuals(ctx, user, 0, current.Add(-1), true)
	if err != nil {
		if !isNotFound(err) {
			h.logger.ErrorContext(ctx, "load plan against actual", "error", err)
		}
		return nil
	}
	if len(months) == 0 {
		return &ActualView{Empty: "A baseline is saved. The first comparison comes once its first month has ended."}
	}
	if len(months) > 12 {
		months = months[len(months)-12:]
	}
	cell := func(f plan.Figure) ActualCell {
		var out ActualCell
		if f.Planned != nil {
			out.Planned = money(*f.Planned)
		}
		if f.Actual == nil {
			out.Why = goals.mask.text(f.Missing)
			return out
		}
		out.Value = money(*f.Actual)
		return out
	}
	out := &ActualView{Columns: []string{"Month", "Take-home", "Spending", "Chequing", "Saved"}}
	// A goal gets a column when the records answer for it at least once, and a
	// line underneath when they never do.
	var compared []int64
	for _, id := range goals.order {
		p := goals.byID[id]
		if p.Goal.Private {
			continue
		}
		why, known := "", false
		for _, m := range months {
			if item, ok := goalActual(m, id); ok {
				why, known = item.Missing, known || item.Actual != nil
			}
		}
		switch {
		case known:
			compared = append(compared, id)
			out.Columns = append(out.Columns, p.Goal.Name)
		case why != "":
			out.Notes = append(out.Notes, p.Goal.Name+" is not compared: "+goals.mask.text(why)+".")
		}
	}
	for _, m := range months {
		row := ActualRow{Month: monthName(m.Month), Cells: []ActualCell{cell(m.TakeHome), cell(m.Spending), cell(m.Chequing), cell(m.Saved)}}
		for _, id := range compared {
			item, ok := goalActual(m, id)
			if !ok {
				row.Cells = append(row.Cells, ActualCell{Why: "not in the baseline"})
				continue
			}
			row.Cells = append(row.Cells, cell(item.Figure))
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}
