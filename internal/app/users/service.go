package users

import (
	"context"
	"strings"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
)

type Service struct{ repo Repository }

func NewService(repo Repository) *Service { return &Service{repo: repo} }

func (s *Service) Create(ctx context.Context, input CreateInput) (User, error) {
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" {
		return User{}, apperrors.Validation("user name is required")
	}
	user, err := s.repo.Create(ctx, input)
	return user, apperrors.WrapInternal("create user", err)
}

func (s *Service) Update(ctx context.Context, input UpdateInput) (User, error) {
	if input.ID == 0 {
		return User{}, apperrors.Validation("user id is required")
	}
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if name == "" {
			return User{}, apperrors.Validation("user name cannot be empty")
		}
		input.Name = &name
	}
	user, err := s.repo.Update(ctx, input.ID, Update{Name: input.Name})
	return user, apperrors.WrapInternal("update user", err)
}

func (s *Service) Get(ctx context.Context, id int64) (User, error) {
	if id == 0 {
		return User{}, apperrors.Validation("user id is required")
	}
	user, err := s.repo.GetByID(ctx, id)
	return user, apperrors.WrapInternal("get user", err)
}

func (s *Service) Resolve(ctx context.Context, selector Selector) (User, error) {
	if err := selector.validate(); err != nil {
		return User{}, err
	}
	var user User
	var err error
	switch {
	case selector.UserID != nil:
		if *selector.UserID < 1 {
			return User{}, apperrors.Validation("user id must be positive")
		}
		user, err = s.repo.GetByID(ctx, *selector.UserID)
	case selector.Name != nil:
		name := strings.TrimSpace(*selector.Name)
		if name == "" {
			return User{}, apperrors.Validation("user name is required")
		}
		user, err = s.repo.GetByName(ctx, name)
	}
	return user, apperrors.WrapInternal("resolve user", err)
}

func (s *Service) List(ctx context.Context) ([]User, error) {
	items, err := s.repo.List(ctx)
	if items == nil && err == nil {
		items = []User{}
	}
	return items, apperrors.WrapInternal("list users", err)
}

func (s Selector) validate() error {
	count := 0
	for _, set := range []bool{s.UserID != nil, s.Name != nil} {
		if set {
			count++
		}
	}
	if count != 1 {
		return apperrors.Validation("exactly one identity selector is required")
	}
	return nil
}
