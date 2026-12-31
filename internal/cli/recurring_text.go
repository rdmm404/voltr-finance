package cli

import (
	"fmt"
	"io"
	"strings"

	"rdmm404/voltr-finance/internal/api"
)

// RenderRecurring writes one short line per payment, for a chat window.
func RenderRecurring(w io.Writer, payments api.RecurringPayments) error {
	var out strings.Builder
	if len(payments.Payments) == 0 {
		out.WriteString("No bills or subscriptions yet. 'voltr-finance recurring suggest' looks for likely ones.\n")
	} else {
		fmt.Fprintf(&out, "Bills and subscriptions: %s a month, %s a year\n\n", payments.PerMonth, payments.PerYear)
	}
	for _, p := range payments.Payments {
		out.WriteString(p.Name + ": ")
		if p.State == "ended" {
			fmt.Fprintf(&out, "ended %s\n", shortDay(p.EndsOn))
			continue
		}
		if p.Rough {
			out.WriteString("about ")
		}
		fmt.Fprintf(&out, "%s %s", p.NextAmount, everyWords(p.Every))
		if p.NextDueOn != "" {
			out.WriteString(", next " + shortDay(p.NextDueOn))
		}
		switch p.State {
		case "late":
			fmt.Fprintf(&out, ". LATE: due %s and no payment is logged", shortDay(p.DueOn))
		case "partly_paid":
			fmt.Fprintf(&out, ". Partly paid: %s so far of the one due %s", p.PaidSoFar, shortDay(p.DueOn))
		case "unknown":
			fmt.Fprintf(&out, ". Unknown: due %s, and transactions are not logged that far", shortDay(p.DueOn))
		case "due_soon":
			out.WriteString(". Due soon")
		case "paid":
			fmt.Fprintf(&out, ". Paid %s", shortDay(p.LastPaidOn))
		}
		if p.Saved != nil && !p.Saved.Counted {
			fmt.Fprintf(&out, ". Saved for: %s of %s", p.Saved.Target, p.Saved.Amount)
			if p.Saved.PausedUntil != "" {
				out.WriteString(", postponed to " + p.Saved.PausedUntil)
			}
		}
		if p.NoBudgetLine {
			out.WriteString(". In no budget line")
		}
		out.WriteString("\n")
	}
	_, err := io.WriteString(w, out.String())
	return err
}

func everyWords(every *api.Every) string {
	switch {
	case every == nil:
		return "once"
	case every.Count == 1:
		return "every " + every.Unit
	}
	return fmt.Sprintf("every %d %ss", every.Count, every.Unit)
}
