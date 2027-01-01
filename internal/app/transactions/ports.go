package transactions

import (
	"context"
	"time"
)

type Repository interface {
	Create(context.Context, NewTransaction) (Transaction, error)
	Get(context.Context, int64, bool) (Transaction, error)
	List(context.Context, ListFilter) ([]Transaction, error)
	Update(context.Context, int64, Mutation) (Transaction, error)
	SoftDelete(context.Context, DeleteInput) (Transaction, error)
	Restore(context.Context, RestoreInput) (Transaction, error)
}

type IdentityResolver interface {
	ResolveUserID(context.Context, IdentitySelector) (int64, error)
}

// Accounts knows the author's accounts and what may be written on them.
type Accounts interface {
	ResolveAccountID(ctx context.Context, authorID int64, selector AccountSelector) (int64, error)
	// CheckTransaction refuses a transaction that should name an account and does
	// not, or that its account cannot hold. unchanged is the account it already
	// named, if any.
	CheckTransaction(ctx context.Context, authorID int64, accountID *int64, at time.Time, unchanged *int64) error
}

type CategoryResolver interface {
	ResolveActiveCategoryID(context.Context, *int64, *string) (*int64, error)
}
