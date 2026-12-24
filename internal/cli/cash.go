package cli

import (
	"context"
	"strings"

	"rdmm404/voltr-finance/internal/api"
)

type cashClient interface {
	GetCashPosition(context.Context, int64, []int64, bool) (api.CashPosition, error)
	GetCashSettings(context.Context, int64) (api.CashSettings, error)
	UpdateCashSettings(context.Context, api.UpdateCashSettingsRequest) (api.CashSettings, error)
	SetCheckpoint(context.Context, api.SetCheckpointRequest) (api.Checkpoint, error)

	ListAccounts(context.Context, int64) ([]api.AccountWithBalance, error)
	CreateAccount(context.Context, api.CreateAccountRequest) (api.Account, error)
	RenameAccount(context.Context, api.RenameAccountRequest) (api.Account, error)
	CloseAccount(context.Context, api.CloseAccountRequest) (api.Account, error)
	RecordBalances(context.Context, api.RecordBalancesRequest) (api.RecordedBalances, error)
	ListBalances(context.Context, int64, string) (api.BalanceHistory, error)

	ListPaySources(context.Context, int64) ([]api.PaySource, error)
	CreatePaySource(context.Context, api.CreatePaySourceRequest) (api.PaySource, error)
	UpdatePaySource(context.Context, api.UpdatePaySourceRequest) (api.PaySource, error)
	EndPaySource(context.Context, api.EndPaySourceRequest) (api.PaySource, error)
	ListPayRules(context.Context, int64, string) ([]api.PayRule, error)
	CreatePayRule(context.Context, api.CreatePayRuleRequest) (api.PayRule, error)
	EndPayRule(context.Context, api.EndPayRuleRequest) (api.EndedPayRule, error)

	ListPays(context.Context, api.ListPaysQuery) ([]api.Pay, error)
	LoadPaySchedule(context.Context, api.LoadPayScheduleRequest) (api.LoadedPaySchedule, error)
	ReceivePay(context.Context, api.ReceivePayRequest) (api.Pay, error)
	UndoReceivePay(context.Context, api.PayRequest) (api.Pay, error)
	WaitForPay(context.Context, api.PayRequest) (api.Pay, error)
	ChooseSetAside(context.Context, api.SetAsideRequest) (api.Pay, error)
	MarkSetAsideMoved(context.Context, api.SetAsideMovedRequest) (api.Pay, error)

	ListPlannedCosts(context.Context, int64) ([]api.PlannedCost, error)
	CreatePlannedCost(context.Context, api.CreatePlannedCostRequest) (api.PlannedCost, error)
	UpdatePlannedCost(context.Context, api.UpdatePlannedCostRequest) (api.PlannedCost, error)
	EndPlannedCost(context.Context, api.EndPlannedCostRequest) (api.PlannedCost, error)
	ListUpcomingCosts(context.Context, int64, string) ([]api.Occurrence, error)
	PayOccurrence(context.Context, api.PayOccurrenceRequest) (api.Occurrence, error)
	SkipOccurrence(context.Context, api.OccurrenceRequest) (api.Occurrence, error)
	ChangeOccurrence(context.Context, api.ChangeOccurrenceRequest) (api.Occurrence, error)
	LinkTransaction(context.Context, api.LinkTransactionRequest) (api.Occurrence, error)
	UndoOccurrence(context.Context, api.OccurrenceRequest) (api.Occurrence, error)
}

// render writes the response of a call that succeeded.
func render[T any](ctx *runContext, value T, err error) error {
	if err != nil {
		return err
	}
	return RenderJSON(ctx.stdout, value)
}

// ---- cash ----

type CashCmd struct {
	Position CashPositionCmd `cmd:"" help:"How much is free to spend, and what to update if unknown."`
	Settings CashSettingsCmd `cmd:"" help:"Show or set the cushion, horizon and balance age limit."`
	Reviewed CashReviewedCmd `cmd:"" help:"Say that all transactions up to a day are entered."`
}

type CashPositionCmd struct {
	userFlag
	HouseholdID []int64 `placeholder:"INT-64" help:"Household budgets to count; repeatable. Default: VOLTR_HOUSEHOLD_ID, else defaults.householdIds."`
	Format      string  `enum:"json,text" default:"json" help:"json or text."`
	Projection  bool    `help:"Include each of the projected days in the JSON, not just the lowest."`
}

func (c *CashPositionCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	households, err := ctx.householdIDs(c.HouseholdID)
	if err != nil {
		return err
	}
	position, err := ctx.cash.GetCashPosition(ctx.Context, userID, households, c.Projection)
	if err != nil {
		return err
	}
	options := PositionText{UserID: userID, UserFlag: c.UserID != nil, HouseholdIDs: households}
	if c.Format == "json" {
		addFixes(&position, options)
		return RenderJSON(ctx.stdout, position)
	}
	return RenderCashPosition(ctx.stdout, position, options)
}

type CashSettingsCmd struct {
	Show CashSettingsShowCmd `cmd:"" default:"withargs" help:"Show the settings."`
	Set  CashSettingsSetCmd  `cmd:"" help:"Change settings."`
}

type CashSettingsShowCmd struct{ userFlag }

func (c *CashSettingsShowCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	settings, err := ctx.cash.GetCashSettings(ctx.Context, userID)
	return render(ctx, settings, err)
}

type CashSettingsSetCmd struct {
	userFlag
	Cushion     *string `help:"Money never counted as free, like 500.00."`
	HorizonDays *int    `help:"Days ahead whose costs are subtracted (at least to month end)."`
	MaxAgeDays  *int    `help:"How old a balance may be."`
}

func (c *CashSettingsSetCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	settings, err := ctx.cash.UpdateCashSettings(ctx.Context, api.UpdateCashSettingsRequest{
		UserID: userID, Cushion: c.Cushion, HorizonDays: c.HorizonDays, MaxAgeDays: c.MaxAgeDays,
	})
	return render(ctx, settings, err)
}

type CashReviewedCmd struct {
	userFlag
	Through string `required:"" placeholder:"YYYY-MM-DD" help:"Every transaction up to and including this day is entered."`
}

func (c *CashReviewedCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	checkpoint, err := ctx.cash.SetCheckpoint(ctx.Context, api.SetCheckpointRequest{UserID: userID, CompleteThrough: c.Through})
	return render(ctx, checkpoint, err)
}

// ---- accounts and balances ----

type AccountsCmd struct {
	List   AccountListCmd   `cmd:"" help:"List accounts."`
	Add    AccountAddCmd    `cmd:"" help:"Add an account."`
	Rename AccountRenameCmd `cmd:"" help:"Rename an account."`
	Close  AccountCloseCmd  `cmd:"" help:"Stop counting an account."`
}

type AccountListCmd struct{ userFlag }

func (c *AccountListCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	accounts, err := ctx.cash.ListAccounts(ctx.Context, userID)
	return render(ctx, accounts, err)
}

type AccountAddCmd struct {
	userFlag
	Name string `arg:"" help:"Account name."`
	Kind string `required:"" enum:"chequing,card,savings,investment" help:"chequing, card, savings or investment."`
}

func (c *AccountAddCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	account, err := ctx.cash.CreateAccount(ctx.Context, api.CreateAccountRequest{UserID: userID, Name: c.Name, Kind: c.Kind})
	return render(ctx, account, err)
}

type AccountRenameCmd struct {
	userFlag
	Account string `arg:"" help:"Current name."`
	Name    string `arg:"" help:"New name."`
}

func (c *AccountRenameCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	account, err := ctx.cash.RenameAccount(ctx.Context, api.RenameAccountRequest{UserID: userID, Account: c.Account, Name: c.Name})
	return render(ctx, account, err)
}

type AccountCloseCmd struct {
	userFlag
	Account string `arg:"" help:"Account name."`
	On      string `placeholder:"YYYY-MM-DD" help:"Closing day. Default: today."`
}

func (c *AccountCloseCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	account, err := ctx.cash.CloseAccount(ctx.Context, api.CloseAccountRequest{UserID: userID, Account: c.Account, ClosedOn: c.On})
	return render(ctx, account, err)
}

type BalancesCmd struct {
	Set     BalanceSetCmd     `cmd:"" help:"Record balances taken now, all or none."`
	History BalanceHistoryCmd `cmd:"" help:"Show an account's balances, newest first."`
}

type BalanceSetCmd struct {
	userFlag
	Balances []string `arg:"" name:"name=amount" help:"Like chequing=1200.50 visa=300. On cards, a positive amount is owed."`
	AsOf     string   `placeholder:"RFC3339" help:"When the balances were read. Default: now."`
}

func (c *BalanceSetCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	request := api.RecordBalancesRequest{UserID: userID}
	for _, value := range c.Balances {
		// The last "=" splits, so a name may contain one.
		i := strings.LastIndex(value, "=")
		if i < 1 || i == len(value)-1 {
			return NewCLIError("balances are written name=amount, like chequing=1200.50; got " + value)
		}
		request.Balances = append(request.Balances, api.BalanceEntry{Account: value[:i], Amount: value[i+1:]})
	}
	if request.AsOf, err = instant("--as-of", c.AsOf); err != nil {
		return err
	}
	recorded, err := ctx.cash.RecordBalances(ctx.Context, request)
	return render(ctx, recorded, err)
}

type BalanceHistoryCmd struct {
	userFlag
	Account string `arg:"" help:"Account name."`
}

func (c *BalanceHistoryCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	history, err := ctx.cash.ListBalances(ctx.Context, userID, c.Account)
	return render(ctx, history, err)
}
