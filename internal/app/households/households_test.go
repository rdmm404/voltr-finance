package households

import (
	"context"
	"testing"
)

type fakeRepository struct {
	id   int64
	name string
}

func (*fakeRepository) List(context.Context) ([]Household, error) { return nil, nil }
func (f *fakeRepository) GetByID(_ context.Context, id int64) (Household, error) {
	f.id = id
	return Household{ID: id}, nil
}
func (f *fakeRepository) GetByName(_ context.Context, value string) (Household, error) {
	f.name = value
	return Household{ID: 1, Name: value}, nil
}
func (*fakeRepository) ListUsers(context.Context, int64) ([]User, error) { return nil, nil }

func TestServiceSupportsLookupResolutionAndUsers(t *testing.T) {
	repo := &fakeRepository{}
	service := NewService(repo)
	if item, err := service.Get(context.Background(), 7); err != nil || item.ID != 7 {
		t.Fatalf("Get=%+v error=%v", item, err)
	}
	name := " Home "
	if _, err := service.Resolve(context.Background(), Selector{Name: &name}); err != nil || repo.name != "Home" {
		t.Fatalf("Resolve by name error=%v name=%q", err, repo.name)
	}
	id := int64(9)
	if _, err := service.Resolve(context.Background(), Selector{ID: &id}); err != nil || repo.id != 9 {
		t.Fatalf("Resolve by id error=%v id=%d", err, repo.id)
	}
	if _, err := service.Resolve(context.Background(), Selector{ID: &id, Name: &name}); err == nil {
		t.Fatal("Resolve accepted two selectors")
	}
	if _, err := service.Resolve(context.Background(), Selector{}); err == nil {
		t.Fatal("Resolve accepted empty selector")
	}
	items, err := service.List(context.Background())
	if err != nil || items == nil {
		t.Fatalf("List=%#v error=%v", items, err)
	}
	users, err := service.ListUsers(context.Background(), 7)
	if err != nil || users == nil {
		t.Fatalf("ListUsers=%#v error=%v", users, err)
	}
}
