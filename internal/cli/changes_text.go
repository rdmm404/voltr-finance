package cli

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // the machine may have no zoneinfo

	"rdmm404/voltr-finance/internal/api"
)

// RenderBudgetChanges writes a budget's history as short plain lines.
func RenderBudgetChanges(w io.Writer, budgetID int64, changes []api.BudgetChange) error {
	var out strings.Builder
	if len(changes) == 0 {
		fmt.Fprintf(&out, "Budget %d has no recorded changes.\n", budgetID)
	} else {
		fmt.Fprintf(&out, "Budget %d changes, newest first\n", budgetID)
	}
	toronto, err := time.LoadLocation("America/Toronto")
	if err != nil {
		return err
	}
	for _, change := range changes {
		by := change.By
		if by == "" {
			by = "unknown"
		}
		fmt.Fprintf(&out, "\n%s, %s by %s", change.ChangedAt.In(toronto).Format("Jan 2 2006 15:04"), strings.ReplaceAll(change.Kind, "_", " "), by)
		if change.Reason != "" {
			out.WriteString(": " + change.Reason)
		}
		out.WriteString("\n")
		writeLineChanges(&out, change)
	}
	_, err = io.WriteString(w, out.String())
	return err
}

func writeLineChanges(out *strings.Builder, change api.BudgetChange) {
	before := map[int64]api.BudgetLineState{}
	for _, line := range change.Before {
		before[line.ID] = line
	}
	for _, line := range change.After {
		old, existed := before[line.ID]
		delete(before, line.ID)
		if !existed {
			fmt.Fprintf(out, "%s: added with %s\n", line.Name, line.AllocationAmount)
			continue
		}
		name := old.Name
		if line.Name != old.Name {
			name += " renamed to " + line.Name
		}
		fmt.Fprintf(out, "%s: %s", name, old.AllocationAmount)
		if line.AllocationAmount != old.AllocationAmount {
			out.WriteString(" -> " + line.AllocationAmount)
		}
		if !slices.Equal(old.Categories, line.Categories) {
			out.WriteString(", categories now " + or(strings.Join(line.Categories, ", "), "none"))
		}
		out.WriteString("\n")
	}
	for _, line := range change.Before {
		if _, deleted := before[line.ID]; deleted {
			fmt.Fprintf(out, "%s: deleted, had %s\n", line.Name, line.AllocationAmount)
		}
	}
}
