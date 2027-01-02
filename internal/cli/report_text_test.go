package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"rdmm404/voltr-finance/internal/api"
)

func TestRenderBudgetReportTextWithBillsAndPastMonth(t *testing.T) {
	householdID := int64(1)
	report := api.BudgetReport{
		Budget: api.BudgetSummary{
			ID:          12,
			HouseholdID: &householdID,
			PeriodStart: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
			PeriodEnd:   time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC),
		},
		Lines: []api.BudgetReportLine{{
			ID: 1, BudgetID: 12, Name: "Pets", AllocationAmount: "100.00", ActualAmount: "40.00", RemainingAmount: "60.00",
			Categories: []api.CategoryRef{{ID: 10, Code: "pets", Name: "Pets"}},
		}},
		BillCategories: []api.BudgetReportBillCategory{
			{
				Category:       &api.CategoryRef{ID: 10, Code: "pets", Name: "Pets"},
				ExpectedAmount: "198.56", ActualAmount: "198.56", RemainingAmount: "0.00",
				Bills: []api.BudgetReportBill{{
					PlannedCostID: 1, Name: "Pet Wellness Plan", Kind: "bill",
					Category:       &api.CategoryRef{ID: 10, Code: "pets", Name: "Pets"},
					DueOn:          "2026-12-24", Date: "2026-12-24",
					ExpectedAmount: "198.56", ActualAmount: "198.56", RemainingAmount: "0.00",
					Status: "paid", PaidOn: "2026-12-24",
				}},
			},
			{
				Category:       &api.CategoryRef{ID: 11, Code: "rent", Name: "Rent"},
				ExpectedAmount: "2000.00", ActualAmount: "0.00", RemainingAmount: "2000.00",
				Bills: []api.BudgetReportBill{{
					PlannedCostID: 2, Name: "Rent", Kind: "bill",
					DueOn: "2026-11-30", Date: "2026-11-30",
					ExpectedAmount: "2000.00", ActualAmount: "0.00", RemainingAmount: "2000.00",
					Status: "expected",
				}},
			},
		},
		Totals: api.BudgetReportTotals{
			AllocationAmount: "100.00", ActualAmount: "40.00", RemainingAmount: "60.00",
			UnmappedActualAmount: "0.00", UncategorizedActualAmount: "0.00",
			BillsExpectedAmount: "2198.56", BillsActualAmount: "198.56", BillsRemainingAmount: "2000.00",
			CombinedAllocationAmount: "2298.56", CombinedActualAmount: "238.56", CombinedRemainingAmount: "2060.00",
		},
	}

	var out bytes.Buffer
	if err := RenderBudgetReport(&out, report); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{
		"Budget 12 (Household 1, 2026-12)",
		"Total: 238.56 spent of 2298.56 planned (2060.00 left)",
		"Budgets: 40.00 spent of 100.00 (60.00 left)",
		"Bills:   198.56 paid of 2198.56 expected (2000.00 left)",
		"- Pets: 40.00 of 100.00 (60.00 left)",
		"Recurring bills:",
		"* Pet Wellness Plan (bill): 198.56 of 198.56 (paid Thu Dec 24)",
		"- Rent: 0.00 paid of 2000.00 expected",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Index(text, "Pet Wellness Plan") < strings.Index(text, "Recurring bills:") {
		t.Errorf("expected recurring bill under Recurring bills section:\n%s", text)
	}

	// Past month with no recurring bills renders without a Bills section.
	past := api.BudgetReport{
		Budget: api.BudgetSummary{ID: 3, PeriodStart: time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)},
		Lines:  []api.BudgetReportLine{{Name: "Food", AllocationAmount: "500.00", ActualAmount: "300.00", RemainingAmount: "200.00"}},
		Totals: api.BudgetReportTotals{AllocationAmount: "500.00", ActualAmount: "300.00", RemainingAmount: "200.00"},
	}
	out.Reset()
	if err := RenderBudgetReport(&out, past); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "Recurring bills:") || strings.Contains(out.String(), "Bills:") {
		t.Fatalf("unexpected bills output for past month:\n%s", out.String())
	}
}
