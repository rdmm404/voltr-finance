package cli

import (
	"fmt"
	"io"
	"strings"

	"rdmm404/voltr-finance/internal/api"
)

// RenderBudgetReport writes a monthly budget report as short plain lines,
// keeping manual budget lines and recurring bills distinct and transparent.
func RenderBudgetReport(w io.Writer, report api.BudgetReport) error {
	var out strings.Builder
	month := report.Budget.PeriodStart.Format("2006-01")
	owner := "Personal"
	if report.Budget.HouseholdID != nil {
		owner = fmt.Sprintf("Household %d", *report.Budget.HouseholdID)
	}
	fmt.Fprintf(&out, "Budget %d (%s, %s)\n", report.Budget.ID, owner, month)

	t := report.Totals
	hasBills := t.BillsExpectedAmount != "" && t.BillsExpectedAmount != "0.00" ||
		t.BillsActualAmount != "" && t.BillsActualAmount != "0.00"
	if hasBills {
		fmt.Fprintf(&out, "Total: %s spent of %s planned (%s left)\n", t.CombinedActualAmount, t.CombinedAllocationAmount, t.CombinedRemainingAmount)
		fmt.Fprintf(&out, "  Budgets: %s spent of %s (%s left)\n", t.ActualAmount, t.AllocationAmount, t.RemainingAmount)
		fmt.Fprintf(&out, "  Bills:   %s paid of %s expected (%s left)\n", t.BillsActualAmount, t.BillsExpectedAmount, t.BillsRemainingAmount)
	} else {
		fmt.Fprintf(&out, "Budgets: %s spent of %s (%s left)\n", t.ActualAmount, t.AllocationAmount, t.RemainingAmount)
	}
	if t.UnmappedActualAmount != "" && t.UnmappedActualAmount != "0.00" {
		fmt.Fprintf(&out, "  Unmapped: %s\n", t.UnmappedActualAmount)
	}

	if len(report.Lines) > 0 {
		out.WriteString("\nBudget lines:\n")
		for _, line := range report.Lines {
			fmt.Fprintf(&out, "- %s: %s of %s (%s left)\n", line.Name, line.ActualAmount, line.AllocationAmount, line.RemainingAmount)
			for _, bill := range line.Bills {
				writeReportBill(&out, bill)
			}
		}
	}

	if len(report.BillCategories) > 0 {
		out.WriteString("\nRecurring bills:\n")
		for _, group := range report.BillCategories {
			name := "Uncategorized"
			if group.Category != nil {
				name = group.Category.Name
			}
			fmt.Fprintf(&out, "- %s: %s paid of %s expected\n", name, group.ActualAmount, group.ExpectedAmount)
			for _, bill := range group.Bills {
				writeReportBill(&out, bill)
			}
		}
	}

	if len(report.UnmappedTransactions) > 0 {
		out.WriteString("\nUnmapped spending:\n")
		for _, tx := range report.UnmappedTransactions {
			desc := "No description"
			if tx.Description != nil && strings.TrimSpace(*tx.Description) != "" {
				desc = *tx.Description
			}
			cat := "uncategorized"
			if tx.Category != nil {
				cat = tx.Category.Code
			}
			fmt.Fprintf(&out, "- %s (%s): %s\n", desc, cat, tx.Amount)
		}
	}

	_, err := io.WriteString(w, out.String())
	return err
}

func writeReportBill(out *strings.Builder, bill api.BudgetReportBill) {
	status := bill.Status
	switch bill.Status {
	case "paid":
		if bill.PaidOn != "" {
			status = "paid " + shortDay(bill.PaidOn)
		} else {
			status = "paid"
		}
	case "partly_paid":
		status = "partly paid"
	case "expected":
		status = "due " + shortDay(bill.Date)
	}
	expected := bill.ExpectedAmount
	if bill.Rough {
		expected = "~" + expected
	}
	fmt.Fprintf(out, "    * %s (%s): %s of %s (%s)\n", bill.Name, bill.Kind, bill.ActualAmount, expected, status)
}
