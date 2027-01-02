package users

import "time"

type User struct {
	ID        int64
	Name      string
	CreatedAt *time.Time
	UpdatedAt *time.Time
}

type Selector struct {
	UserID *int64
	Name   *string
}

type CreateInput struct {
	Name string
}

type UpdateInput struct {
	ID   int64
	Name *string
}

type Update struct {
	Name *string
}
