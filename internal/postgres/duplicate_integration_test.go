package postgres_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	appcash "rdmm404/voltr-finance/internal/app/cash"
	appcategories "rdmm404/voltr-finance/internal/app/categories"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/patch"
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

func TestTransactionsExactDecimalsIdenticalSameDayAndDateFiltering(t *testing.T) {
	if os.Getenv("VOLTR_INTEGRATION_TEST") == "" {
		t.Skip("set VOLTR_INTEGRATION_TEST=1 to run against PostgreSQL")
	}
	ctx := context.Background()
	connString := os.Getenv("DATABASE_URL")
	if connString == "" {
		connString = "postgres://voltr:voltr@127.0.0.1:5432/voltr_finance?sslmode=disable&search_path=transactions"
	}
	pool, err := pgxpool.New(ctx, connString)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	suffix := fmt.Sprintf("modern-%d", time.Now().UnixNano())
	var user int64
	if err := pool.QueryRow(ctx, `INSERT INTO users(name) VALUES($1) RETURNING id`, suffix).Scan(&user); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Exec(context.Background(), `DELETE FROM transaction WHERE author_id=$1`, user)
		pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1`, user)
	})

	queries := sqlc.New(pool)
	service := apptransactions.NewService(
		postgrestransactions.NewRepository(pool),
		identityResolver{user},
		categoryResolver{appcategories.NewService(postgrescategories.NewRepository(queries))},
		noAccounts{},
	)

	// Two identical same-day transactions save cleanly with distinct IDs and exact NUMERIC(12,2) cents.
	description := "Coffee shop " + suffix
	notes := "latte"
	first, err := service.Create(ctx, apptransactions.CreateInput{
		Amount:      "19.99",
		On:          "2027-01-15",
		Description: &description,
		Notes:       &notes,
	})
	if err != nil {
		t.Fatalf("create first: %v", err)
	}
	second, err := service.Create(ctx, apptransactions.CreateInput{
		Amount:      "19.99",
		On:          "2027-01-15",
		Description: &description,
		Notes:       &notes,
	})
	if err != nil {
		t.Fatalf("create identical second: %v", err)
	}
	if first.ID == second.ID {
		t.Fatalf("expected distinct IDs, both were %d", first.ID)
	}
	if first.AmountCents != 1999 || first.Amount() != "19.99" || second.AmountCents != 1999 {
		t.Fatalf("exact cent precision lost: first=%d (%s) second=%d", first.AmountCents, first.Amount(), second.AmountCents)
	}
	if !first.TransactionDate.Equal(appcash.Noon("2027-01-15")) {
		t.Fatalf("on date = %s, want %s", first.TransactionDate, appcash.Noon("2027-01-15"))
	}

	// Negative refund on Jan 31 late evening Toronto, and an expense on Feb 1 00:00 Toronto.
	jan31Late, _ := time.Parse(time.RFC3339, "2027-01-31T23:55:00-05:00")
	feb1Start, _ := time.Parse(time.RFC3339, "2027-02-01T00:00:00-05:00")
	refund, err := service.Create(ctx, apptransactions.CreateInput{Amount: "-9.77", At: &jan31Late})
	if err != nil {
		t.Fatalf("create refund: %v", err)
	}
	if refund.AmountCents != -977 || refund.Amount() != "-9.77" || !refund.TransactionDate.Equal(jan31Late) {
		t.Fatalf("refund = %+v", refund)
	}
	feb1, err := service.Create(ctx, apptransactions.CreateInput{Amount: "5.00", At: &feb1Start})
	if err != nil {
		t.Fatalf("create feb1: %v", err)
	}

	// Inclusive local-day filtering: 2027-01-01 .. 2027-01-31 includes first, second, refund, and excludes feb1.
	from := appcash.StartOfDay("2027-01-01")
	to := appcash.EndOfDay("2027-01-31")
	janItems, err := service.List(ctx, apptransactions.ListFilter{
		AuthorID: &user,
		FromDate: &from,
		ToDate:   &to,
	})
	if err != nil {
		t.Fatalf("list jan: %v", err)
	}
	if len(janItems) != 3 {
		t.Fatalf("len(janItems) = %d, want 3 (got %+v)", len(janItems), janItems)
	}
	for _, item := range janItems {
		if item.ID == feb1.ID {
			t.Fatalf("feb1 transaction %d should not be in Jan range", feb1.ID)
		}
	}

	// Clearing notes leaves description untouched.
	cleared, err := service.Update(ctx, apptransactions.UpdateInput{
		ID:    first.ID,
		Notes: patch.Clear[string](),
	})
	if err != nil {
		t.Fatalf("clear notes: %v", err)
	}
	if cleared.Notes != nil || cleared.Description == nil || *cleared.Description != description {
		t.Fatalf("after clearing notes: %+v", cleared)
	}
}
