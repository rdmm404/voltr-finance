package cli

import (
	"time"

	"rdmm404/voltr-finance/internal/api"
)

type TransactionsCmd struct {
	Create     TransactionCreateCmd     `cmd:"" help:"Create one transaction."`
	CreateBulk TransactionCreateBulkCmd `cmd:"create-bulk" help:"Create multiple transactions from JSON."`
	Update     TransactionUpdateCmd     `cmd:"" help:"Update one transaction by internal ID."`
	UpdateBulk TransactionUpdateBulkCmd `cmd:"update-bulk" help:"Update multiple transactions from JSON."`
	Get        TransactionGetCmd        `cmd:"" help:"Get transactions by internal ID."`
	List       TransactionListCmd       `cmd:"" help:"List transactions with filters, sorting, and pagination."`
	Delete     TransactionDeleteCmd     `cmd:"" help:"Soft-delete transactions by internal ID."`
	Restore    TransactionRestoreCmd    `cmd:"" help:"Restore soft-deleted transactions by internal ID."`
}

type TransactionCreateCmd struct {
	Amount          float32   `required:"" help:"Transaction amount, in dollars."`
	TransactionDate time.Time `required:"" placeholder:"RFC3339" help:"Transaction timestamp in RFC3339 format, for example 2026-05-05T14:30:00-04:00."`
	BudgetMonth     *string   `placeholder:"YYYY-MM" help:"Month whose budget it counts in, when that is not the month of its date or of the bill it pays."`
	Description     *string   `help:"Short transaction description."`
	Notes           *string   `help:"Longer transaction notes."`
	Category        *string   `help:"Category code."`
	HouseholdID     *int64    `placeholder:"INT-64" help:"Internal household ID. Omit for a personal transaction."`
	Account         *string   `help:"The author's account it was paid from or into. Needed once their accounts are set up."`
	AuthorID        *int64    `placeholder:"INT-64" help:"Internal author user ID. Default: VOLTR_USER_ID, else defaults.userId in the config file."`
}

func (c *TransactionCreateCmd) Run(ctx *runContext) error {
	authorID, err := ctx.resolveUserID(c.AuthorID, "--author-id")
	if err != nil {
		return err
	}
	transaction, err := ctx.transactions.CreateTransaction(ctx.Context, api.CreateTransactionRequest{
		Amount: c.Amount, TransactionDate: c.TransactionDate, BudgetMonth: c.BudgetMonth, Description: c.Description, Notes: c.Notes,
		CategoryCode: c.Category, HouseholdID: c.HouseholdID, Account: c.Account,
		Author: api.IdentitySelector{UserID: &authorID},
	})
	if err != nil {
		return err
	}
	return RenderJSON(ctx.stdout, transaction)
}

type TransactionCreateBulkCmd struct {
	Input *string `help:"Path to a JSON file containing a bulk create request. Reads stdin when omitted. Expected shape: {\"transactions\":[...]}."`
}

func (c *TransactionCreateBulkCmd) Run(ctx *runContext) error {
	var req api.BulkCreateTransactionsRequest
	if err := decodeJSONInput(ctx.stdin, c.Input, &req); err != nil {
		return err
	}
	result, err := ctx.transactions.CreateTransactions(ctx.Context, req)
	if err != nil {
		return err
	}
	return renderBulkResult(ctx.stdout, result)
}

type TransactionUpdateCmd struct {
	ID               int64      `required:"" help:"Internal transaction ID."`
	Amount           *float32   `placeholder:"FLOAT-32" help:"Replacement transaction amount, in dollars."`
	TransactionDate  *time.Time `placeholder:"RFC3339" help:"Replacement transaction timestamp in RFC3339 format, for example 2026-05-05T14:30:00-04:00."`
	BudgetMonth      *string    `placeholder:"YYYY-MM" help:"Month whose budget it counts in, whatever its date."`
	Description      *string    `help:"Replacement short transaction description."`
	Notes            *string    `help:"Replacement longer transaction notes."`
	Category         *string    `help:"Replacement category code."`
	HouseholdID      *int64     `placeholder:"INT-64" help:"Replacement internal household ID."`
	Account          *string    `help:"Replacement account name."`
	AuthorID         *int64     `placeholder:"INT-64" help:"Replacement internal author user ID."`
	ClearDescription bool       `help:"Clear the transaction description."`
	ClearNotes       bool       `help:"Clear the transaction notes."`
	ClearCategory    bool       `help:"Clear the transaction category."`
	ClearHouseholdID bool       `help:"Clear the household ID."`
	ClearAccount     bool       `help:"Clear the account."`
	ClearBudgetMonth bool       `help:"Count it in the month of its date, or of the bill it pays, again."`
}

func (c *TransactionUpdateCmd) Run(ctx *runContext) error {
	req := api.UpdateTransactionRequest{
		Amount:           c.Amount,
		TransactionDate:  c.TransactionDate,
		Description:      c.Description,
		Notes:            c.Notes,
		CategoryCode:     c.Category,
		HouseholdID:      c.HouseholdID,
		ClearDescription: c.ClearDescription,
		ClearNotes:       c.ClearNotes,
		ClearCategoryID:  c.ClearCategory,
		ClearHouseholdID: c.ClearHouseholdID,
		Account:          c.Account,
		ClearAccount:     c.ClearAccount,
		BudgetMonth:      c.BudgetMonth,
		ClearBudgetMonth: c.ClearBudgetMonth,
	}
	if c.AuthorID != nil {
		req.Author = &api.IdentitySelector{UserID: c.AuthorID}
	}
	transaction, err := ctx.transactions.UpdateTransaction(ctx.Context, c.ID, req)
	if err != nil {
		return err
	}
	return RenderJSON(ctx.stdout, transaction)
}

type TransactionUpdateBulkCmd struct {
	Input *string `help:"Path to a JSON file containing a bulk update request. Reads stdin when omitted. Expected shape: {\"transactions\":[...]}."`
}

func (c *TransactionUpdateBulkCmd) Run(ctx *runContext) error {
	var req api.BulkUpdateTransactionsRequest
	if err := decodeJSONInput(ctx.stdin, c.Input, &req); err != nil {
		return err
	}
	result, err := ctx.transactions.UpdateTransactions(ctx.Context, req)
	if err != nil {
		return err
	}
	return renderBulkResult(ctx.stdout, result)
}

type TransactionGetCmd struct {
	IDs            string `name:"ids" required:"" help:"Comma-separated internal transaction IDs, for example 101,102,103."`
	IncludeDeleted bool   `help:"Include soft-deleted transactions in the lookup."`
	Format         string `default:"json" enum:"json,compact" help:"Output format: json or compact. Compact is only used for a single transaction."`
}

func (c *TransactionGetCmd) Run(ctx *runContext) error {
	ids, err := parseIDs(c.IDs)
	if err != nil {
		return err
	}
	txs, err := ctx.transactions.ListTransactions(ctx.Context, api.ListTransactionsQuery{IDs: ids, IncludeDeleted: c.IncludeDeleted})
	if err != nil {
		return err
	}
	if c.Format == "compact" && len(txs) == 1 {
		return RenderTransactionCompact(ctx.stdout, txs[0])
	}
	return RenderJSON(ctx.stdout, txs)
}

type TransactionListCmd struct {
	Format         string     `default:"json" enum:"json,csv" help:"Output format: json or csv."`
	AuthorID       *int64     `placeholder:"INT-64" help:"Filter by internal author user ID."`
	HouseholdID    *int64     `placeholder:"INT-64" help:"Filter by internal household ID."`
	Account        *string    `help:"Filter by account name."`
	FromDate       *time.Time `placeholder:"RFC3339" help:"Include transactions on or after this RFC3339 timestamp."`
	ToDate         *time.Time `placeholder:"RFC3339" help:"Include transactions on or before this RFC3339 timestamp."`
	Search         *string    `help:"Case-insensitive search across description and notes."`
	Sort           string     `help:"Sort field: transaction_date, created_at, amount, or id. Defaults to transaction_date."`
	Order          string     `name:"order" help:"Sort order: asc or desc. Defaults to desc."`
	Limit          int32      `default:"100" help:"Maximum number of transactions to return."`
	Offset         int32      `help:"Number of matching transactions to skip before returning results."`
	IncludeDeleted bool       `help:"Include soft-deleted transactions."`
	OnlyDeleted    bool       `help:"Return only soft-deleted transactions."`
}

func (c *TransactionListCmd) Run(ctx *runContext) error {
	txs, err := ctx.transactions.ListTransactions(ctx.Context, api.ListTransactionsQuery{
		AuthorID:       c.AuthorID,
		HouseholdID:    c.HouseholdID,
		Account:        c.Account,
		FromDate:       c.FromDate,
		ToDate:         c.ToDate,
		Search:         c.Search,
		Sort:           c.Sort,
		SortOrder:      c.Order,
		Limit:          c.Limit,
		Offset:         c.Offset,
		IncludeDeleted: c.IncludeDeleted,
		OnlyDeleted:    c.OnlyDeleted,
	})
	if err != nil {
		return err
	}
	if c.Format == "csv" {
		return RenderTransactionsCSV(ctx.stdout, txs)
	}
	return RenderJSON(ctx.stdout, txs)
}

type TransactionDeleteCmd struct {
	IDs             string  `name:"ids" required:"" help:"Comma-separated internal transaction IDs, for example 101,102,103."`
	Reason          *string `help:"Optional reason stored with the soft delete."`
	DeletedByUserID *int64  `placeholder:"INT-64" help:"Internal user ID of the person performing the delete. Default: VOLTR_USER_ID, else defaults.userId in the config file."`
}

func (c *TransactionDeleteCmd) Run(ctx *runContext) error {
	ids, err := parseIDs(c.IDs)
	if err != nil {
		return err
	}
	deletedByUserID, err := ctx.resolveUserID(c.DeletedByUserID, "--deleted-by-user-id")
	if err != nil {
		return err
	}
	result, err := ctx.transactions.DeleteTransactions(ctx.Context, api.DeleteTransactionsRequest{IDs: ids, DeletedByUserID: deletedByUserID, Reason: c.Reason})
	if err != nil {
		return err
	}
	return renderBulkResult(ctx.stdout, result)
}

type TransactionRestoreCmd struct {
	IDs              string `name:"ids" required:"" help:"Comma-separated internal transaction IDs, for example 101,102,103."`
	RestoredByUserID *int64 `placeholder:"INT-64" help:"Internal user ID of the person performing the restore. Default: VOLTR_USER_ID, else defaults.userId in the config file."`
}

func (c *TransactionRestoreCmd) Run(ctx *runContext) error {
	ids, err := parseIDs(c.IDs)
	if err != nil {
		return err
	}
	restoredByUserID, err := ctx.resolveUserID(c.RestoredByUserID, "--restored-by-user-id")
	if err != nil {
		return err
	}
	result, err := ctx.transactions.RestoreTransactions(ctx.Context, api.RestoreTransactionsRequest{IDs: ids, RestoredByUserID: restoredByUserID})
	if err != nil {
		return err
	}
	return renderBulkResult(ctx.stdout, result)
}
