package transactions

import (
	"context"
	"testing"
	"time"
)

func TestDateOnlyHashMatchesRowsStoredBeforeTheyMovedToNoon(t *testing.T) {
	repo := newFakeRepository()
	service := NewService(repo, fakeIdentities{}, fakeCategories{}, fakeAccounts{})
	midnight := time.Date(2026, 5, 5, 0, 0, 0, 0, time.UTC)
	description := "statement line"
	// A row hashed from midnight UTC, which the migration then moved to noon.
	old, err := Hash(&description, midnight, 7, nil, nil, 12)
	if err != nil {
		t.Fatal(err)
	}
	repo.hashes[old] = 1
	input := CreateInput{Amount: 12, TransactionDate: midnight, Description: &description}
	if _, err := service.Create(context.Background(), input); err == nil {
		t.Fatal("the same statement sent again must be a duplicate")
	}
}

func TestBulkTorontoMidnightIsUnchanged(t *testing.T) {
	repo := newFakeRepository()
	service := NewService(repo, fakeIdentities{}, fakeCategories{}, fakeAccounts{})
	sent, err := time.Parse(time.RFC3339, "2026-05-05T00:00:00-04:00")
	if err != nil {
		t.Fatal(err)
	}
	result := service.CreateBatch(context.Background(), []CreateInput{{Amount: 3, TransactionDate: sent}})
	if len(result.Succeeded) != 1 {
		t.Fatalf("result = %+v", result)
	}
	want, _ := Hash(nil, sent, 7, nil, nil, 3)
	stored := repo.items[result.Succeeded[0].ID]
	if !stored.TransactionDate.Equal(sent) || stored.TransactionDate.Format(time.RFC3339) != "2026-05-05T00:00:00-04:00" || repo.hashes[want] != stored.ID {
		t.Fatalf("stored = %+v", stored)
	}
}

func TestBareDateIsStoredAtNoonToronto(t *testing.T) {
	got := storedDate(time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)).Format(time.RFC3339)
	if got != "2026-01-05T12:00:00-05:00" {
		t.Fatalf("stored = %s", got)
	}
}
