package postgres_test

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	appbudgets "rdmm404/voltr-finance/internal/app/budgets"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	postgresbudgets "rdmm404/voltr-finance/internal/postgres/budgets"
)

// The history is append only, so its rows stay behind; everything else is removed.
func TestBudgetMovesAndHistory(t *testing.T) {
	if os.Getenv("VOLTR_INTEGRATION_TEST") == "" {
		t.Skip("set VOLTR_INTEGRATION_TEST=1 to run against PostgreSQL")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// Removed in reverse order once the test is done.
	create := func(table, sql string, args ...any) int64 {
		t.Helper()
		var id int64
		ok(pool.QueryRow(ctx, sql, args...).Scan(&id))
		t.Cleanup(func() {
			if _, err := pool.Exec(context.Background(), `DELETE FROM `+table+` WHERE id=$1`, id); err != nil {
				t.Errorf("clean %s: %v", table, err)
			}
		})
		return id
	}
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	user := create("users", `INSERT INTO users(name) VALUES($1) RETURNING id`, "Moves "+suffix)
	code := "moves-" + suffix
	category := create("category", `INSERT INTO category(code,name) VALUES($1,$1) RETURNING id`, code)
	budget := create("budget", `INSERT INTO budget(user_id,period_start,period_end) VALUES($1,'2026-12-01','2026-12-31') RETURNING id`, user)

	service := appbudgets.NewService(postgresbudgets.NewRepository(pool))
	line := func(name, amount string, codes ...string) appbudgets.Line {
		t.Helper()
		created, err := service.CreateLine(ctx, appbudgets.CreateLineInput{BudgetID: budget, Name: name, AllocationAmount: amount,
			CategoryCodes: codes, By: appbudgets.Attribution{Actor: "bot", Reason: "setup"}})
		ok(err)
		return created
	}
	food := line("Food", "100.00", code)
	fun := line("Fun", "50.00")
	// 21:00 Toronto on December 31 is January in UTC, and counts against December.
	create("transaction", `INSERT INTO transaction(amount,author_id,category_id,transaction_date,transaction_id)
		VALUES(60,$1,$2,'2027-01-01T02:00:00Z',$3) RETURNING id`, user, category, "moves-"+suffix)

	move := func(amount string) (appbudgets.Change, error) {
		return service.Move(ctx, appbudgets.MoveInput{BudgetID: budget, From: appbudgets.LineRef{Name: "food"},
			To: appbudgets.LineRef{ID: fun.ID}, Amount: amount, Reason: "dinner out", Actor: "bot"})
	}
	if _, err := move("40.01"); !apperrors.IsKind(err, apperrors.KindConflict) {
		t.Fatalf("below spent: %v", err)
	}
	// Two moves at once cannot both take the same room.
	errs := make([]error, 2)
	var wait sync.WaitGroup
	for i := range errs {
		wait.Add(1)
		go func() { defer wait.Done(); _, errs[i] = move("30.00") }()
	}
	wait.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("concurrent moves: %v / %v", errs[0], errs[1])
	}

	name, amount := "Groceries", "75.00"
	_, err = service.UpdateLine(ctx, appbudgets.UpdateLineInput{LineID: food.ID, Name: &name, AllocationAmount: &amount})
	ok(err)
	_, err = service.UpdateLine(ctx, appbudgets.UpdateLineInput{LineID: food.ID, Name: &name}) // no change: not recorded
	ok(err)
	codes := []string{}
	_, err = service.UpdateLine(ctx, appbudgets.UpdateLineInput{LineID: food.ID, CategoryCodes: &codes})
	ok(err)
	ok(service.DeleteLine(ctx, food.ID, appbudgets.Attribution{}))
	if err := service.DeleteLine(ctx, food.ID, appbudgets.Attribution{}); !apperrors.IsKind(err, apperrors.KindNotFound) {
		t.Fatalf("second delete: %v", err)
	}

	changes, err := service.ListChanges(ctx, budget)
	ok(err)
	want := []appbudgets.ChangeKind{appbudgets.ChangeLineDeleted, appbudgets.ChangeLineUpdated, appbudgets.ChangeLineUpdated,
		appbudgets.ChangeMove, appbudgets.ChangeLineAdded, appbudgets.ChangeLineAdded}
	if len(changes) != len(want) {
		t.Fatalf("changes=%+v", changes)
	}
	for i, change := range changes {
		if change.Kind != want[i] {
			t.Fatalf("change %d=%s want %s", i, change.Kind, want[i])
		}
	}
	moved := changes[3]
	if moved.Actor != "bot" || moved.Reason != "dinner out" || moved.ChangedAt.IsZero() ||
		moved.Before[0].AllocationAmount != "100.00" || moved.After[0].AllocationAmount != "70.00" ||
		moved.Before[1].AllocationAmount != "50.00" || moved.After[1].AllocationAmount != "80.00" {
		t.Fatalf("move=%+v", moved)
	}
	deleted := changes[0]
	if len(deleted.After) != 0 || deleted.Before[0].Name != "Groceries" || deleted.Before[0].ID != food.ID {
		t.Fatalf("delete=%+v", deleted)
	}
	if recategorised := changes[1]; len(recategorised.Before[0].Categories) != 1 || len(recategorised.After[0].Categories) != 0 {
		t.Fatalf("categories=%+v", recategorised)
	}
	if _, err := pool.Exec(ctx, `UPDATE budget_change SET reason='x' WHERE budget_id=$1`, budget); err == nil {
		t.Fatal("history was rewritten")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM budget_change WHERE budget_id=$1`, budget); err == nil {
		t.Fatal("history was deleted")
	}
	if _, err := service.ListChanges(ctx, -1); !apperrors.IsKind(err, apperrors.KindNotFound) {
		t.Fatalf("unknown budget: %v", err)
	}
}
