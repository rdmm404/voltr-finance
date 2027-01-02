package users

import (
	"context"
	"testing"
)

type fakeRepository struct {
	created CreateInput
	updated Update
	gotID   int64
	gotName string
	list    []User
}

func (f *fakeRepository) Create(_ context.Context, input CreateInput) (User, error) {
	f.created = input
	return User{ID: 1, Name: input.Name}, nil
}
func (f *fakeRepository) Update(_ context.Context, id int64, update Update) (User, error) {
	f.updated = update
	return User{ID: id, Name: "user"}, nil
}
func (f *fakeRepository) GetByID(_ context.Context, id int64) (User, error) {
	f.gotID = id
	return User{ID: id}, nil
}
func (f *fakeRepository) GetByName(_ context.Context, name string) (User, error) {
	f.gotName = name
	return User{ID: 2, Name: name}, nil
}
func (f *fakeRepository) List(context.Context) ([]User, error) { return f.list, nil }

func TestServicePreservesSelectorsAndUpdates(t *testing.T) {
	repo := &fakeRepository{}
	service := NewService(repo)
	if _, err := service.Create(context.Background(), CreateInput{Name: "  Alex  "}); err != nil || repo.created.Name != "Alex" {
		t.Fatalf("Create error=%v input=%+v", err, repo.created)
	}
	userID := int64(7)
	if _, err := service.Resolve(context.Background(), Selector{UserID: &userID}); err != nil || repo.gotID != 7 {
		t.Fatalf("Resolve by ID error=%v gotID=%d", err, repo.gotID)
	}
	if _, err := service.Resolve(context.Background(), Selector{Name: stringPointer("  Alex  ")}); err != nil || repo.gotName != "Alex" {
		t.Fatalf("Resolve by name error=%v gotName=%q", err, repo.gotName)
	}
	if _, err := service.Resolve(context.Background(), Selector{UserID: &userID, Name: stringPointer("Alex")}); err == nil {
		t.Fatal("Resolve accepted multiple selectors")
	}
	if _, err := service.Resolve(context.Background(), Selector{}); err == nil {
		t.Fatal("Resolve accepted empty selector")
	}
	zero := int64(0)
	if _, err := service.Resolve(context.Background(), Selector{UserID: &zero}); err == nil {
		t.Fatal("Resolve accepted non-positive user id")
	}
	if _, err := service.Resolve(context.Background(), Selector{Name: stringPointer("   ")}); err == nil {
		t.Fatal("Resolve accepted blank name")
	}
	if _, err := service.Update(context.Background(), UpdateInput{ID: 1, Name: stringPointer("  Sam  ")}); err != nil || repo.updated.Name == nil || *repo.updated.Name != "Sam" {
		t.Fatalf("Update error=%v update=%+v", err, repo.updated)
	}
	items, err := service.List(context.Background())
	if err != nil || items == nil {
		t.Fatalf("List=%#v error=%v", items, err)
	}
}

func stringPointer(value string) *string { return &value }
