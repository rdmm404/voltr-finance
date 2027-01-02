package users

import (
	"context"
	"time"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
	appusers "rdmm404/voltr-finance/internal/app/users"
	"rdmm404/voltr-finance/internal/database/sqlc"
	"rdmm404/voltr-finance/internal/postgres"
)

type queries interface {
	CreateUser(context.Context, string) (sqlc.User, error)
	UpdateUser(context.Context, sqlc.UpdateUserParams) (sqlc.User, error)
	GetUserById(context.Context, int64) (sqlc.User, error)
	GetUsersByName(context.Context, string) ([]sqlc.User, error)
	ListUsers(context.Context) ([]sqlc.User, error)
}

type Repository struct{ queries queries }

func NewRepository(queries queries) *Repository { return &Repository{queries: queries} }

func (r *Repository) Create(ctx context.Context, input appusers.CreateInput) (appusers.User, error) {
	row, err := r.queries.CreateUser(ctx, input.Name)
	return mapUser(row), mapError(err)
}

func (r *Repository) Update(ctx context.Context, id int64, input appusers.Update) (appusers.User, error) {
	name := ""
	if input.Name != nil {
		name = *input.Name
	}
	row, err := r.queries.UpdateUser(ctx, sqlc.UpdateUserParams{
		SetName: input.Name != nil, Name: name, ID: id,
	})
	return mapUser(row), mapError(err)
}

func (r *Repository) GetByID(ctx context.Context, id int64) (appusers.User, error) {
	row, err := r.queries.GetUserById(ctx, id)
	return mapUser(row), mapError(err)
}

func (r *Repository) GetByName(ctx context.Context, name string) (appusers.User, error) {
	rows, err := r.queries.GetUsersByName(ctx, name)
	if err != nil {
		return appusers.User{}, mapError(err)
	}
	if len(rows) == 0 {
		return appusers.User{}, apperrors.NotFound(apperrors.CodeUserNotFound, "user not found", nil)
	}
	if len(rows) > 1 {
		return appusers.User{}, apperrors.Conflict(apperrors.CodeUserConflict, "multiple users match name", nil)
	}
	return mapUser(rows[0]), nil
}

func (r *Repository) List(ctx context.Context) ([]appusers.User, error) {
	rows, err := r.queries.ListUsers(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	items := make([]appusers.User, 0, len(rows))
	for _, row := range rows {
		items = append(items, mapUser(row))
	}
	return items, nil
}

func mapUser(row sqlc.User) appusers.User {
	return appusers.User{ID: row.ID, Name: row.Name, CreatedAt: timestamp(row.CreatedAt.Time, row.CreatedAt.Valid), UpdatedAt: timestamp(row.UpdatedAt.Time, row.UpdatedAt.Valid)}
}
func timestamp(value time.Time, valid bool) *time.Time {
	if !valid {
		return nil
	}
	return &value
}
func mapError(err error) error {
	return postgres.MapError(err, postgres.ErrorMapping{NotFoundCode: apperrors.CodeUserNotFound, NotFoundMessage: "user not found", ConflictCode: apperrors.CodeUserConflict, ConflictMessage: "user identity already exists"})
}

var _ appusers.Repository = (*Repository)(nil)
