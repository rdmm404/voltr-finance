package users

import "context"

type Repository interface {
	Create(context.Context, CreateInput) (User, error)
	Update(context.Context, int64, Update) (User, error)
	GetByID(context.Context, int64) (User, error)
	GetByName(context.Context, string) (User, error)
	List(context.Context) ([]User, error)
}
