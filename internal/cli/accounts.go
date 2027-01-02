package cli

import (
	"strings"

	"rdmm404/voltr-finance/internal/api"
)

type AccountsCmd struct {
	List    AccountListCmd    `cmd:"" help:"List accounts with their balance, last bank check and any difference."`
	Add     AccountAddCmd     `cmd:"" help:"Add an account and what it holds now."`
	Edit    AccountEditCmd    `cmd:"" help:"Rename an account or change a card's payment day."`
	Check   AccountCheckCmd   `cmd:"" help:"Compare accounts with what the bank shows. Changes no balance."`
	Accept  AccountAcceptCmd  `cmd:"" help:"Count the last check's difference without explaining it."`
	History AccountHistoryCmd `cmd:"" help:"Show an account's bank checks, newest first."`
	Close   AccountCloseCmd   `cmd:"" help:"Stop counting an account. A pocket has to be empty."`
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
	Name       string  `arg:"" help:"Account name."`
	Kind       string  `required:"" xor:"kind" enum:"chequing,card,savings,investment" help:"chequing, card, savings or investment."`
	PocketOf   string  `required:"" xor:"kind" placeholder:"ACCOUNT" help:"Make it a pocket of this chequing or savings account: a part of it kept for something. It starts empty; move money in with 'transfers add'. Costs that are saved for get their own."`
	Balance    *string `help:"What the bank shows now; on cards, what is owed. Everything since is added to it. Can also be given later with 'accounts check'."`
	AsOf       string  `placeholder:"RFC3339" help:"When the balance was read. Default: now."`
	PaymentDay int     `help:"Cards: day of the month it is paid; 31 is the last day of any month. Default: 31."`
}

func (c *AccountAddCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	request := api.CreateAccountRequest{Name: c.Name, Kind: c.Kind, PaymentDay: c.PaymentDay, Balance: c.Balance}
	if request.AsOf, err = instant("--as-of", c.AsOf); err != nil {
		return err
	}
	if c.PocketOf != "" {
		parentID, err := ctx.resolveAccountID(userID, c.PocketOf)
		if err != nil {
			return err
		}
		request.PocketOfAccountID = &parentID
	}
	account, err := ctx.cash.CreateAccount(ctx.Context, userID, request)
	return render(ctx, account, err)
}

type AccountEditCmd struct {
	userFlag
	Account    string  `arg:"" help:"Current name or ID."`
	Name       *string `help:"New name."`
	PaymentDay *int    `help:"Cards: day of the month it is paid; 31 is the last day of any month."`
}

func (c *AccountEditCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	accountID, err := ctx.resolveAccountID(userID, c.Account)
	if err != nil {
		return err
	}
	account, err := ctx.cash.UpdateAccount(ctx.Context, userID, accountID, api.UpdateAccountRequest{Name: c.Name, PaymentDay: c.PaymentDay})
	return render(ctx, account, err)
}

type AccountCheckCmd struct {
	userFlag
	Balances []string `arg:"" name:"name=amount" help:"What the bank shows, like chequing=1200.50 visa=300. On cards, a positive amount is owed. An account's first is its opening balance; for investments it is the new value. For one with pockets, the whole account."`
	AsOf     string   `placeholder:"RFC3339" help:"When they were read. Default: now."`
}

func (c *AccountCheckCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	var names, amounts []string
	for _, value := range c.Balances {
		// The last "=" splits, so a name may contain one.
		i := strings.LastIndex(value, "=")
		if i < 1 || i == len(value)-1 {
			return NewCLIError("balances are written name=amount, like chequing=1200.50; got " + value)
		}
		names = append(names, value[:i])
		amounts = append(amounts, value[i+1:])
	}
	request := api.CheckAccountsRequest{}
	if request.AsOf, err = instant("--as-of", c.AsOf); err != nil {
		return err
	}
	ids, err := ctx.resolveAccountIDs(userID, names)
	if err != nil {
		return err
	}
	for i, id := range ids {
		request.Balances = append(request.Balances, api.BalanceEntry{AccountID: id, Amount: amounts[i]})
	}
	checked, err := ctx.cash.CheckAccounts(ctx.Context, userID, request)
	return render(ctx, checked, err)
}

type AccountAcceptCmd struct {
	userFlag
	Account string `arg:"" help:"Account name or ID."`
	Reason  string `help:"What it probably was."`
	Undo    bool   `help:"Stop counting what was accepted at the last check."`
}

func (c *AccountAcceptCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	accountID, err := ctx.resolveAccountID(userID, c.Account)
	if err != nil {
		return err
	}
	account, err := ctx.cash.AcceptDifference(ctx.Context, userID, accountID, api.AcceptDifferenceRequest{Reason: c.Reason, Undo: c.Undo})
	return render(ctx, account, err)
}

type AccountHistoryCmd struct {
	userFlag
	Account string `arg:"" help:"Account name or ID."`
}

func (c *AccountHistoryCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	accountID, err := ctx.resolveAccountID(userID, c.Account)
	if err != nil {
		return err
	}
	history, err := ctx.cash.GetAccountHistory(ctx.Context, userID, accountID)
	return render(ctx, history, err)
}

type AccountCloseCmd struct {
	userFlag
	Account string `arg:"" help:"Account name or ID."`
	On      string `placeholder:"YYYY-MM-DD" help:"Closing day. Default: today."`
}

func (c *AccountCloseCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	accountID, err := ctx.resolveAccountID(userID, c.Account)
	if err != nil {
		return err
	}
	account, err := ctx.cash.CloseAccount(ctx.Context, userID, accountID, api.CloseAccountRequest{ClosedOn: c.On})
	return render(ctx, account, err)
}

// ---- transfers ----

type TransfersCmd struct {
	List   TransferListCmd   `cmd:"" help:"List transfers, newest first."`
	Add    TransferAddCmd    `cmd:"" help:"Log money moved between two accounts, such as a card payment, or in or out of a pocket."`
	Delete TransferDeleteCmd `cmd:"" help:"Remove a transfer logged by mistake."`
}

type TransferListCmd struct {
	userFlag
	Account string `help:"Only this account's (name or ID)."`
}

func (c *TransferListCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	var accountID *int64
	if c.Account != "" {
		id, err := ctx.resolveAccountID(userID, c.Account)
		if err != nil {
			return err
		}
		accountID = &id
	}
	transfers, err := ctx.cash.ListTransfers(ctx.Context, userID, accountID)
	return render(ctx, transfers, err)
}

type TransferAddCmd struct {
	userFlag
	markFlags
	Amount      string  `arg:"" help:"Amount moved."`
	From        string  `required:"" help:"Account or pocket it left."`
	To          string  `required:"" help:"Account or pocket it went to. A card, when paying one."`
	Notes       string  `help:"Notes."`
	Preview     bool    `help:"Only show what it would do, such as to the pocket and to next month. Logs nothing."`
	HouseholdID []int64 `placeholder:"INT-64" help:"Household budgets that count next month; repeatable. Default: VOLTR_HOUSEHOLD_ID, else defaults.householdIds."`
	Format      string  `enum:"json,text" default:"json" help:"json or text."`
}

func (c *TransferAddCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	at, err := instant("--at", c.At)
	if err != nil {
		return err
	}
	households, err := ctx.householdIDs(c.HouseholdID)
	if err != nil {
		return err
	}
	ids, err := ctx.resolveAccountIDs(userID, []string{c.From, c.To})
	if err != nil {
		return err
	}
	transfer, err := ctx.cash.CreateTransfer(ctx.Context, userID, api.CreateTransferRequest{
		FromAccountID: ids[0], ToAccountID: ids[1], Amount: c.Amount, On: c.On, At: at, Notes: c.Notes,
		Preview: c.Preview, HouseholdIDs: households,
	})
	if err != nil || c.Format == "json" {
		return render(ctx, transfer, err)
	}
	return RenderTransfer(ctx.stdout, transfer)
}

type TransferDeleteCmd struct {
	userFlag
	ID int64 `arg:"" help:"Transfer id from 'transfers list'."`
}

func (c *TransferDeleteCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	deleted, err := ctx.cash.DeleteTransfer(ctx.Context, userID, c.ID)
	return render(ctx, deleted, err)
}
