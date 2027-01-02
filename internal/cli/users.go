package cli

import "rdmm404/voltr-finance/internal/api"

type UsersCmd struct {
	Create  UserCreateCmd  `cmd:"" help:"Create a user."`
	Update  UserUpdateCmd  `cmd:"" help:"Update a user."`
	Get     UserGetCmd     `cmd:"" help:"Get a user by internal ID."`
	Resolve UserResolveCmd `cmd:"" help:"Resolve a user by internal ID or name."`
	List    UserListCmd    `cmd:"" help:"List all users."`
}

type UserCreateCmd struct {
	Name string `required:"" help:"Display name for the user."`
}

func (c *UserCreateCmd) Run(ctx *runContext) error {
	user, err := ctx.users.CreateUser(ctx.Context, api.CreateUserRequest{Name: c.Name})
	if err != nil {
		return err
	}
	return RenderJSON(ctx.stdout, user)
}

type UserUpdateCmd struct {
	ID   int64   `required:"" help:"Internal user ID."`
	Name *string `help:"Replacement display name."`
}

func (c *UserUpdateCmd) Run(ctx *runContext) error {
	user, err := ctx.users.UpdateUser(ctx.Context, c.ID, api.UpdateUserRequest{Name: c.Name})
	if err != nil {
		return err
	}
	return RenderJSON(ctx.stdout, user)
}

type UserGetCmd struct {
	ID int64 `required:"" help:"Internal user ID."`
}

func (c *UserGetCmd) Run(ctx *runContext) error {
	user, err := ctx.users.GetUser(ctx.Context, c.ID)
	if err != nil {
		return err
	}
	return RenderJSON(ctx.stdout, user)
}

type UserResolveCmd struct {
	UserID *int64  `placeholder:"INT-64" help:"Internal user ID. Exactly one selector is required."`
	Name   *string `help:"User display name. Exactly one selector is required."`
}

func (c *UserResolveCmd) Run(ctx *runContext) error {
	user, err := ctx.users.ResolveUser(ctx.Context, api.IdentitySelector{UserID: c.UserID, Name: c.Name})
	if err != nil {
		return err
	}
	return RenderJSON(ctx.stdout, user)
}

type UserListCmd struct{}

func (c *UserListCmd) Run(ctx *runContext) error {
	users, err := ctx.users.ListUsers(ctx.Context)
	if err != nil {
		return err
	}
	return RenderJSON(ctx.stdout, users)
}
