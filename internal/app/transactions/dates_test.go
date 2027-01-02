package transactions

import (
	"context"
	"testing"
	"time"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
)

func TestCreateWithOnStoresLocalNoonToronto(t *testing.T) {
	repo := newFakeRepository()
	service := NewService(repo, fakeIdentities{}, fakeCategories{}, fakeAccounts{})

	winter, err := service.Create(context.Background(), CreateInput{Amount: "12.34", On: "2027-01-05"})
	if err != nil {
		t.Fatalf("winter create: %v", err)
	}
	if got := winter.TransactionDate.Format(time.RFC3339); got != "2027-01-05T12:00:00-05:00" {
		t.Fatalf("winter stored = %s, want 2027-01-05T12:00:00-05:00", got)
	}

	summer, err := service.Create(context.Background(), CreateInput{Amount: "12.34", On: "2027-07-05"})
	if err != nil {
		t.Fatalf("summer create: %v", err)
	}
	if got := summer.TransactionDate.Format(time.RFC3339); got != "2027-07-05T12:00:00-04:00" {
		t.Fatalf("summer stored = %s, want 2027-07-05T12:00:00-04:00", got)
	}
}

func TestCreateWithAtPreservesExactInstant(t *testing.T) {
	repo := newFakeRepository()
	service := NewService(repo, fakeIdentities{}, fakeCategories{}, fakeAccounts{})

	// Even midnight UTC is preserved verbatim when sent via At (no storedDate rewrite).
	for _, raw := range []string{"2026-05-05T00:00:00Z", "2026-05-05T14:30:15-04:00"} {
		sent, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			t.Fatal(err)
		}
		created, err := service.Create(context.Background(), CreateInput{Amount: "3.00", At: &sent})
		if err != nil {
			t.Fatalf("create %s: %v", raw, err)
		}
		if !created.TransactionDate.Equal(sent) || created.TransactionDate.Format(time.RFC3339) != raw {
			t.Fatalf("stored = %s, want %s", created.TransactionDate.Format(time.RFC3339), raw)
		}
	}
}

func TestCreateAndUpdateDateValidation(t *testing.T) {
	repo := newFakeRepository()
	service := NewService(repo, fakeIdentities{}, fakeCategories{}, fakeAccounts{})
	exact := time.Date(2027, 1, 5, 15, 0, 0, 0, time.UTC)

	if _, err := service.Create(context.Background(), CreateInput{Amount: "10.00"}); !apperrors.IsKind(err, apperrors.KindValidation) {
		t.Fatalf("missing both on and at: err=%v", err)
	}
	if _, err := service.Create(context.Background(), CreateInput{Amount: "10.00", On: "2027-01-05", At: &exact}); !apperrors.IsKind(err, apperrors.KindValidation) {
		t.Fatalf("both on and at on create: err=%v", err)
	}
	if _, err := service.Create(context.Background(), CreateInput{Amount: "10.00", On: "2027-02-30"}); !apperrors.IsKind(err, apperrors.KindValidation) {
		t.Fatalf("invalid on date: err=%v", err)
	}

	created, err := service.Create(context.Background(), CreateInput{Amount: "10.00", On: "2027-01-05"})
	if err != nil {
		t.Fatal(err)
	}
	on := "2027-01-06"
	if _, err := service.Update(context.Background(), UpdateInput{ID: created.ID, On: &on, At: &exact}); !apperrors.IsKind(err, apperrors.KindValidation) {
		t.Fatalf("both on and at on update: err=%v", err)
	}
	updated, err := service.Update(context.Background(), UpdateInput{ID: created.ID, On: &on})
	if err != nil || updated.TransactionDate.Format(time.RFC3339) != "2027-01-06T12:00:00-05:00" {
		t.Fatalf("update on: %+v err=%v", updated, err)
	}
	updated, err = service.Update(context.Background(), UpdateInput{ID: created.ID, At: &exact})
	if err != nil || !updated.TransactionDate.Equal(exact) {
		t.Fatalf("update at: %+v err=%v", updated, err)
	}
}
