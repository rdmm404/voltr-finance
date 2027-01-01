package cli

import (
	"bytes"
	"testing"
	"time"

	"rdmm404/voltr-finance/internal/api"
)

func TestBudgetChangesText(t *testing.T) {
	line := func(id int64, name, amount string, categories ...string) api.BudgetLineState {
		return api.BudgetLineState{ID: id, Name: name, AllocationAmount: amount, Categories: categories}
	}
	at := time.Date(2026, 3, 10, 2, 30, 0, 0, time.UTC)
	var out bytes.Buffer
	err := RenderBudgetChanges(&out, 5, []api.BudgetChange{
		{Kind: "move", By: "voltio", Reason: "dinner out", ChangedAt: at,
			Before: []api.BudgetLineState{line(1, "Fun", "300.00"), line(2, "Food", "600.00")},
			After:  []api.BudgetLineState{line(1, "Fun", "260.00"), line(2, "Food", "640.00")}},
		{Kind: "line_updated", By: "cli", ChangedAt: at,
			Before: []api.BudgetLineState{line(2, "Groceries", "600.00", "food")},
			After:  []api.BudgetLineState{line(2, "Food", "600.00", "food", "costco")}},
		{Kind: "line_deleted", ChangedAt: at, Before: []api.BudgetLineState{line(3, "Old", "5.00")}},
		{Kind: "line_added", By: "api", ChangedAt: at, After: []api.BudgetLineState{line(1, "Fun", "300.00")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `Budget 5 changes, newest first

Mar 9 2026 22:30, move by voltio: dinner out
Fun: 300.00 -> 260.00
Food: 600.00 -> 640.00

Mar 9 2026 22:30, line updated by cli
Groceries renamed to Food: 600.00, categories now food, costco

Mar 9 2026 22:30, line deleted by unknown
Old: deleted, had 5.00

Mar 9 2026 22:30, line added by api
Fun: added with 300.00
`
	if out.String() != want {
		t.Fatalf("output:\n%s", out.String())
	}
}

func TestBudgetMoveSendsSelectors(t *testing.T) {
	code, calls, stderr := runCash(t, `{}`, "", Defaults{}, "budgets", "move", "--budget", "5", "--from", "12", "--to", "Eating out", "--amount", "40.00", "--reason", "dinner")
	want := sent{"POST", "/v1/budgets/5/moves", `{"from":{"id":12},"to":{"name":"Eating out"},"amount":"40.00","reason":"dinner","by":"cli"}`}
	if code != 0 || len(calls) != 1 || calls[0] != want {
		t.Fatalf("code=%d calls=%+v stderr=%s", code, calls, stderr)
	}
}
