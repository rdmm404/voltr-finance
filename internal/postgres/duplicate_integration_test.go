package postgres_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	appcategories "rdmm404/voltr-finance/internal/app/categories"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	apptransactions "rdmm404/voltr-finance/internal/app/transactions"
	"rdmm404/voltr-finance/internal/database/sqlc"
	postgrescategories "rdmm404/voltr-finance/internal/postgres/categories"
	postgrestransactions "rdmm404/voltr-finance/internal/postgres/transactions"
)

// noAccounts is a user who has none.
type noAccounts struct{}

func (noAccounts) ResolveAccountID(context.Context, int64, apptransactions.AccountSelector) (int64, error) {
	return 0, apperrors.Validation("no accounts")
}
func (noAccounts) CheckTransaction(context.Context, int64, *int64, time.Time, *int64) error {
	return nil
}

// A date-only row stored before the cash migration was hashed at midnight UTC
// and then moved to noon Toronto. Sending it again must still be a duplicate.
func TestDateOnlyDuplicateOfAMigratedRow(t *testing.T) {
	if os.Getenv("VOLTR_INTEGRATION_TEST") == "" {
		t.Skip("set VOLTR_INTEGRATION_TEST=1 to run against PostgreSQL")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	description := fmt.Sprintf("migrated row %d", time.Now().UnixNano())
	var user int64
	if err := pool.QueryRow(ctx, `INSERT INTO users(name) VALUES($1) RETURNING id`, description).Scan(&user); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Exec(context.Background(), `DELETE FROM transaction WHERE author_id=$1`, user)
		pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1`, user)
	})

	midnight := time.Date(2026, 5, 5, 0, 0, 0, 0, time.UTC)
	hash, err := apptransactions.Hash(&description, midnight, user, nil, nil, 12.34)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO transaction(amount,author_id,description,transaction_date,transaction_id)
		VALUES(12.34,$1,$2,'2026-05-05T12:00:00-04:00',$3)`, user, description, hash); err != nil {
		t.Fatal(err)
	}

	queries := sqlc.New(pool)
	service := apptransactions.NewService(postgrestransactions.NewRepository(pool), identityResolver{user},
		categoryResolver{appcategories.NewService(postgrescategories.NewRepository(queries))}, noAccounts{})
	_, err = service.Create(ctx, apptransactions.CreateInput{Amount: 12.34, TransactionDate: midnight, Description: &description})
	if !apperrors.IsKind(err, apperrors.KindConflict) {
		t.Fatalf("sent again: error = %v, want a duplicate conflict", err)
	}
}
