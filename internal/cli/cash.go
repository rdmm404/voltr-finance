package cli

import (
	"context"

	"rdmm404/voltr-finance/internal/api"
)

type cashClient interface {
	GetCashPosition(context.Context, int64, []int64, bool) (api.CashPosition, error)
	GetCashSettings(context.Context, int64) (api.CashSettings, error)
	UpdateCashSettings(context.Context, int64, api.UpdateCashSettingsRequest) (api.CashSettings, error)
	SetCheckpoint(context.Context, int64, api.SetCheckpointRequest) (api.Checkpoint, error)

	ListAccounts(context.Context, int64) ([]api.AccountStatus, error)
	CreateAccount(context.Context, int64, api.CreateAccountRequest) (api.AccountStatus, error)
	UpdateAccount(context.Context, int64, int64, api.UpdateAccountRequest) (api.Account, error)
	CloseAccount(context.Context, int64, int64, api.CloseAccountRequest) (api.Account, error)
	CheckAccounts(context.Context, int64, api.CheckAccountsRequest) ([]api.CheckedAccount, error)
	AcceptDifference(context.Context, int64, int64, api.AcceptDifferenceRequest) (api.AccountStatus, error)
	GetAccountHistory(context.Context, int64, int64) (api.AccountHistory, error)

	ListTransfers(context.Context, int64, *int64) ([]api.Transfer, error)
	CreateTransfer(context.Context, int64, api.CreateTransferRequest) (api.AddedTransfer, error)
	DeleteTransfer(context.Context, int64, int64) (api.DeletedTransfer, error)

	ListPaySources(context.Context, int64) ([]api.PaySource, error)
	CreatePaySource(context.Context, int64, api.CreatePaySourceRequest) (api.PaySource, error)
	UpdatePaySource(context.Context, int64, int64, api.UpdatePaySourceRequest) (api.PaySource, error)
	EndPaySource(context.Context, int64, int64, api.EndPaySourceRequest) (api.PaySource, error)

	GetPayroll(context.Context, int64, int64) (api.Payroll, error)
	UpdatePayroll(context.Context, int64, int64, api.UpdatePayrollRequest) (api.Payroll, error)
	ListPays(context.Context, api.ListPaysQuery) ([]api.Pay, error)
	LoadPaySchedule(context.Context, int64, int64, api.LoadPayScheduleRequest) (api.LoadedPaySchedule, error)
	ReceivePay(context.Context, int64, int64, string, api.ReceivePayRequest) (api.Pay, error)
	UndoReceivePay(context.Context, int64, int64, string) (api.Pay, error)
	WaitForPay(context.Context, int64, int64, string) (api.Pay, error)

	ListPlannedCosts(context.Context, int64) ([]api.PlannedCost, error)
	CreatePlannedCost(context.Context, int64, api.CreatePlannedCostRequest) (api.PlannedCost, error)
	UpdatePlannedCost(context.Context, int64, int64, api.UpdatePlannedCostRequest) (api.PlannedCost, error)
	EndPlannedCost(context.Context, int64, int64, api.EndPlannedCostRequest) (api.PlannedCost, error)
	ListUpcomingCosts(context.Context, api.ListUpcomingCostsQuery) ([]api.Occurrence, error)
	SkipOccurrence(context.Context, int64, int64, string) (api.Occurrence, error)
	ChangeOccurrence(context.Context, int64, int64, string, api.ChangeOccurrenceRequest) (api.Occurrence, error)
	LinkTransaction(context.Context, int64, int64, string, api.LinkTransactionRequest) (api.Occurrence, error)
	UnlinkTransaction(context.Context, int64, int64, string, api.UnlinkTransactionRequest) (api.Occurrence, error)
	UndoOccurrence(context.Context, int64, int64, string) (api.Occurrence, error)

	ListRecurring(context.Context, int64, []int64) (api.RecurringPayments, error)
	SuggestRecurring(context.Context, int64) ([]api.SuggestedPayment, error)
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
	Settings CashSettingsCmd `cmd:"" help:"Show or set the cushion and how often things must be checked."`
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
	CushionAmount              *string `help:"Money never counted as free, like 500.00."`
	UpcomingCostsDays          *int    `help:"Days ahead whose costs are subtracted (at least to month end)."`
	TransactionsStaleAfterDays *int    `help:"How many days behind the logged transactions may be. Default 3."`
	BankCheckEveryDays         *int    `help:"Days between bank checks of chequing and cards. Default 14."`
	AutoSaveMinIntervalMonths  *int    `help:"Save up for bills due every N months or more. Default 3."`
	AutoSaveMinAmount          *string `help:"Save up only for costs and bills of this amount or more. Default 100."`
}

func (c *CashSettingsSetCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	settings, err := ctx.cash.UpdateCashSettings(ctx.Context, userID, api.UpdateCashSettingsRequest{
		CushionAmount: c.CushionAmount, UpcomingCostsDays: c.UpcomingCostsDays, TransactionsStaleAfterDays: c.TransactionsStaleAfterDays,
		BankCheckEveryDays: c.BankCheckEveryDays, AutoSaveMinIntervalMonths: c.AutoSaveMinIntervalMonths, AutoSaveMinAmount: c.AutoSaveMinAmount,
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
	checkpoint, err := ctx.cash.SetCheckpoint(ctx.Context, userID, api.SetCheckpointRequest{CompleteThrough: c.Through})
	return render(ctx, checkpoint, err)
}
