package cli

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"rdmm404/voltr-finance/internal/api"
)

func months(n int) string {
	if n == 1 {
		return "1 month"
	}
	return strconv.Itoa(n) + " months"
}

// RenderPlanSince writes how each goal moved since a baseline, and why.
func RenderPlanSince(w io.Writer, since api.PlanSince) error {
	var out strings.Builder
	name := strconv.FormatInt(since.Baseline.ID, 10)
	if since.Baseline.Name != "" {
		name += " " + since.Baseline.Name
	}
	fmt.Fprintf(&out, "Since the forecast of %s (baseline %s)\n", since.Baseline.TakenOn, name)
	if since.Baseline.Rough {
		out.WriteString("! Balances needed an update when it was saved, so it is rough.\n")
	}
	if since.Status != api.CashStatusOK {
		out.WriteString("! Balances need an update, so today's forecast is rough.\n")
	}
	out.WriteString("\nGoals:\n")
	month := func(at *api.PlanGoalAt) string {
		switch {
		case at == nil:
			return "not in the plan"
		case at.FundedMonth == nil:
			return "not reached"
		}
		text := "funded " + monthName(*at.FundedMonth)
		if at.SpentMonth != nil && *at.SpentMonth != *at.FundedMonth {
			text += " and bought " + monthName(*at.SpentMonth)
		}
		return text
	}
	for _, g := range since.Goals {
		fmt.Fprintf(&out, "%s: %s then, %s now", g.Name, month(g.Then), month(g.Now))
		if g.MonthsLater != nil {
			switch later := *g.MonthsLater; {
			case later == 0:
				out.WriteString(" (no change)")
			case later < 0:
				fmt.Fprintf(&out, " (%s sooner)", months(-later))
			default:
				fmt.Fprintf(&out, " (%s later)", months(later))
			}
		}
		out.WriteString("\n")
	}
	out.WriteString("\nWhat changed in the plan:\n")
	if len(since.Changes) == 0 {
		out.WriteString("Nothing. Any difference is from balances and time passing.\n")
	}
	for _, c := range since.Changes {
		out.WriteString(c.What)
		if c.Then != "" || c.Now != "" {
			fmt.Fprintf(&out, ": %s -> %s", or(c.Then, "none"), or(c.Now, "none"))
		}
		out.WriteString("\n")
	}
	_, err := io.WriteString(w, out.String())
	return err
}
