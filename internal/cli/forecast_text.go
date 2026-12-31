package cli

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"rdmm404/voltr-finance/internal/api"
)

func monthName(value string) string {
	month, err := time.Parse("2006-01", value)
	if err != nil {
		return value
	}
	return month.Format("Jan 2006")
}

func privateMark(private bool) string {
	if private {
		return " (private)"
	}
	return ""
}

// signed writes a difference; none reads "same".
func signed(amount string) string {
	if amount == "0.00" {
		return "same"
	}
	// Words, such as why a figure is left out, carry no sign.
	if strings.HasPrefix(amount, "-") || strings.ContainsAny(amount, " ") {
		return amount
	}
	return "+" + amount
}

// sooner says how a month moved; positive is earlier.
func sooner(months int) string {
	unit := "months"
	if months == 1 || months == -1 {
		unit = "month"
	}
	if months < 0 {
		return fmt.Sprintf("%d %s later", -months, unit)
	}
	return fmt.Sprintf("%d %s sooner", months, unit)
}

// shifted says what happened to a goal's purchase, or else its funding, against
// the forecast it is compared with. It is empty if neither ever happens.
func shifted(s api.PlanMonthShift, months int, against string) string {
	said := func(verb string, before, after *string, by *int) string {
		switch {
		case before == nil && after != nil:
			return fmt.Sprintf("%s %s, not in the %s's %d months", verb, monthName(*after), against, months)
		case before != nil && after == nil:
			return fmt.Sprintf("no longer %s within %d months (%s: %s)", verb, months, strings.TrimPrefix(against, "current "), monthName(*before))
		case by != nil && *by != 0:
			return verb + " " + sooner(*by)
		}
		return ""
	}
	if text := said("bought", s.PlanSpentMonth, s.SpentMonth, s.SpentSooner); text != "" {
		return text
	}
	if text := said("funded", s.PlanFundedMonth, s.FundedMonth, s.FundedSooner); text != "" {
		return text
	}
	if s.FundedMonth != nil || s.SpentMonth != nil {
		return "same month"
	}
	return ""
}

func outcome(g api.PlanGoalOutcome) string {
	var parts []string
	switch {
	case g.FundedMonth == nil && g.SpentMonth == nil:
		parts = append(parts, "not funded in this forecast")
	case g.FundedMonth != nil:
		parts = append(parts, "funded "+monthName(*g.FundedMonth))
	}
	if g.SpentMonth != nil {
		parts = append(parts, "bought "+monthName(*g.SpentMonth))
		if g.Shortfall != nil && *g.Shortfall != "0.00" {
			parts = append(parts, "short "+*g.Shortfall)
		}
	}
	return g.Name + privateMark(g.Private) + ": " + strings.Join(parts, ", ")
}

func afterPurchases(f api.PlanForecast) string {
	if f.FreeAfterPurchases == nil {
		return ""
	}
	text := ", " + *f.FreeAfterPurchases + " after purchases and their running costs"
	if f.TightestAfterPurchases != nil {
		text += " (in a two-pay month as low as " + *f.TightestAfterPurchases + ")"
	}
	return text
}

func forecastText(f api.PlanForecast, changed bool) string {
	var out strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&out, format+"\n", args...) }
	title := fmt.Sprintf("Forecast, %d months from %s", f.Months, monthName(f.From))
	if f.Scenario != "" {
		title += ", scenario " + f.Scenario
	} else if changed {
		title += ", with changes"
	}
	line("%s", title)
	line("")
	if writeOpening(&out, f) {
		line("")
	}
	for _, g := range f.Goals {
		line("%s", outcome(g))
	}
	line("Free per month: %s (first year average)%s", f.FreePerMonth, afterPurchases(f))
	line("Lowest chequing: %s in %s", f.LowestChequing.Amount, monthName(f.LowestChequing.Month))
	line("Invested at the end: %s", f.InvestedAtEnd)
	if d := f.Difference; d != nil {
		line("")
		line("Against the current plan:")
		for _, g := range d.Goals {
			// Buying is what the person asks about; funding stands in for goals
			// that are only kept.
			if text := shifted(g.PlanMonthShift, f.Months, "current plan"); text != "" {
				line("%s: %s", g.Name, text)
			} else if g.Shortfall != nil && *g.Shortfall != "0.00" {
				line("%s: shortfall %s", g.Name, signed(*g.Shortfall))
			}
		}
		line("Free per month: %s", signed(d.FreePerMonth))
		line("Lowest chequing: %s", signed(d.LowestChequing))
		line("Invested at the end: %s", signed(d.InvestedAtEnd))
	}
	if len(f.Warnings) > 0 {
		line("")
		for _, w := range f.Warnings {
			line("! %s", w.Message)
		}
	}
	writeAssumptions(&out, f.Assumptions)
	if len(f.Notes) > 0 {
		line("")
		for _, note := range f.Notes {
			line("Note: %s", note)
		}
	}
	if len(f.Monthly) > 0 {
		line("")
		line("Month by month:")
		for _, m := range f.Monthly {
			line("%s: in %s, out %s, chequing %s", monthName(m.Month), m.Income, m.Spending, m.Chequing)
		}
	}
	return out.String()
}

func comparisonText(c api.PlanComparison) string {
	var out strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&out, format+"\n", args...) }
	row := func(name string, f api.PlanForecast) {
		line("")
		line("%s", name)
		for _, g := range f.Goals {
			line("%s", outcome(g))
		}
		line("Free per month: %s%s. Lowest chequing: %s in %s. Invested: %s", f.FreePerMonth, afterPurchases(f), f.LowestChequing.Amount, monthName(f.LowestChequing.Month), f.InvestedAtEnd)
		for _, w := range f.Warnings {
			line("! %s", w.Message)
		}
	}
	line("Scenarios, %d months from %s", c.Plan.Months, monthName(c.Plan.From))
	if len(c.Plan.Reasons)+len(c.Plan.Cautions) > 0 {
		line("")
		writeOpening(&out, c.Plan)
	}
	row("Current plan", c.Plan)
	for _, s := range c.Scenarios {
		row(s.Scenario, s)
	}
	for _, b := range c.Broken {
		line("")
		line("%s: cannot run, %s", b.Name, b.Broken)
	}
	var all []api.PlanBasis
	for _, f := range append([]api.PlanForecast{c.Plan}, c.Scenarios...) {
		for _, a := range f.Assumptions {
			if !slices.Contains(all, a) {
				all = append(all, a)
			}
		}
	}
	writeAssumptions(&out, all)
	return out.String()
}

// sensitivityText writes the effects. against names what they are measured
// from: the current plan, or the scenario asked about.
func sensitivityText(items []api.PlanSensitivity, against string) string {
	var out strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&out, format+"\n", args...) }
	line("What moves each goal, largest first")
	for _, item := range items {
		line("")
		line("%s%s", item.Goal, privateMark(item.Private))
		if len(item.Effects) == 0 {
			line("nothing tried moves it")
		}
		for _, e := range item.Effects {
			text := shifted(e.PlanMonthShift, item.Months, against)
			if (text == "" || text == "same month") && e.Shortfall != nil && *e.Shortfall != "0.00" {
				text = "shortfall " + signed(*e.Shortfall)
			}
			if text != "" {
				line("%s: %s", e.Change, text)
			}
			for _, note := range e.Notes {
				line("Note: %s", note)
			}
		}
	}
	return out.String()
}

// writeOpening says what puts the opening balance in doubt, and reports whether
// there was anything to say.
func writeOpening(out *strings.Builder, f api.PlanForecast) bool {
	if f.Status == api.CashStatusNeedsUpdate {
		out.WriteString("Starts from old or missing balances, so treat it as rough:\n")
		for _, reason := range f.Reasons {
			out.WriteString("- " + reason + "\n")
		}
	}
	for _, caution := range f.Cautions {
		out.WriteString("! " + caution + "\n")
	}
	return f.Status == api.CashStatusNeedsUpdate || len(f.Cautions) > 0
}

func writeAssumptions(out *strings.Builder, items []api.PlanBasis) {
	if len(items) == 0 {
		return
	}
	out.WriteString("\nRests on figures that are not confirmed:\n")
	for _, a := range items {
		fmt.Fprintf(out, "%s: %s (%s)", a.What, a.Value, a.Confidence)
		if a.Note != "" {
			out.WriteString(", " + a.Note)
		}
		out.WriteString("\n")
	}
}
