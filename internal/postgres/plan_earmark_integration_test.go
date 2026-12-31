package postgres_test

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	appplan "rdmm404/voltr-finance/internal/app/plan"
	postgresplan "rdmm404/voltr-finance/internal/postgres/plan"
)

func TestTwoWithdrawalsAtOnceCannotOverdrawAGoal(t *testing.T) {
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
	id := func(sql string, args ...any) int64 {
		t.Helper()
		var out int64
		ok(pool.QueryRow(ctx, sql, args...).Scan(&out))
		return out
	}
	name := fmt.Sprintf("Earmarks %d", time.Now().UnixNano())
	user := id(`INSERT INTO users(name) VALUES($1) RETURNING id`, name)
	account := id(`INSERT INTO account(user_id,name,kind) VALUES($1,'Pot','savings') RETURNING id`, user)
	goal := id(`INSERT INTO goal(user_id,name,kind,priority,account_id) VALUES($1,'Thing','keep',1,$2) RETURNING id`, user, account)
	id(`INSERT INTO goal_part(goal_id,position,amount) VALUES($1,0,500) RETURNING goal_id`, goal)
	t.Cleanup(func() {
		for _, sql := range []string{
			`DELETE FROM goal_earmark WHERE goal_id IN (SELECT id FROM goal WHERE user_id=$1)`,
			`DELETE FROM goal WHERE user_id=$1`, `DELETE FROM account WHERE user_id=$1`, `DELETE FROM users WHERE id=$1`,
		} {
			if _, err := pool.Exec(context.Background(), sql, user); err != nil {
				t.Errorf("clean: %v", err)
			}
		}
	})
	service := appplan.NewService(postgresplan.NewRepository(pool), time.Now)
	owner := appplan.User{ID: user}
	for round := range 20 {
		ok(service.Earmark(ctx, owner, "Thing", 10_000, "", ""))
		var wait sync.WaitGroup
		errs := make([]error, 2)
		for i := range errs {
			wait.Go(func() { errs[i] = service.Earmark(ctx, owner, "Thing", -10_000, "", "") })
		}
		wait.Wait()
		if (errs[0] == nil) == (errs[1] == nil) {
			t.Fatalf("round %d: exactly one withdrawal should pass, got %v and %v", round, errs[0], errs[1])
		}
	}
}
