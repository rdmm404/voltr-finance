package cli

import (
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
	Amount      string  `required:"" placeholder:"DECIMAL" help:"Transaction amount in dollars, for example 12.34 or -9.77."`
	On          string  `required:"" xor:"when" placeholder:"YYYY-MM-DD" help:"Transaction date in YYYY-MM-DD format (stored at local noon)."`
	At          string  `required:"" xor:"when" placeholder:"RFC3339" help:"Exact transaction timestamp in RFC3339 format, for example 2026-05-05T14:30:00-04:00."`
	BudgetMonth *string `placeholder:"YYYY-MM" help:"Month whose budget it counts in, when that is not the month of its date or of the bill it pays."`
	Description *string `help:"Short transaction description."`
	Notes       *string `help:"Longer transaction notes."`
	Category    *string `help:"Category code."`
	HouseholdID *int64  `placeholder:"INT-64" help:"Internal household ID. Omit for a personal transaction."`
	Account     *string `help:"The author's account it was paid from or into. Needed once their accounts are set up."`
	AuthorID    *int64  `placeholder:"INT-64" help:"Internal author user ID. Default: VOLTR_USER_ID, else defaults.userId in the config file."`
}

func (c *TransactionCreateCmd) Run(ctx *runContext) error {
	authorID, err := ctx.resolveUserID(c.AuthorID, "--author-id")
	if err != nil {
		return err
	}
	at, err := instant("--at", c.At)
	if err != nil {
		return err
	}
	transaction, err := ctx.transactions.CreateTransaction(ctx.Context, api.CreateTransactionRequest{
		Amount: c.Amount, On: c.On, At: at, BudgetMonth: c.BudgetMonth, Description: c.Description, Notes: c.Notes,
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
	ID               int64   `required:"" help:"Internal transaction ID."`
	Amount           *string `placeholder:"DECIMAL" help:"Replacement transaction amount in dollars, for example 12.34 or -9.77."`
	On               *string `xor:"when" placeholder:"YYYY-MM-DD" help:"Replacement transaction date in YYYY-MM-DD format (stored at local noon)."`
	At               string  `xor:"when" placeholder:"RFC3339" help:"Replacement transaction timestamp in RFC3339 format, for example 2026-05-05T14:30:00-04:00."`
	BudgetMonth      *string `xor:"budget-month" placeholder:"YYYY-MM" help:"Month whose budget it counts in, whatever its date."`
	Description      *string `xor:"description" help:"Replacement short transaction description."`
	Notes            *string `xor:"notes" help:"Replacement longer transaction notes."`
	Category         *string `xor:"category" help:"Replacement category code."`
	HouseholdID      *int64  `xor:"household" placeholder:"INT-64" help:"Replacement internal household ID."`
	Account          *string `xor:"account" help:"Replacement account name."`
	AuthorID         *int64  `placeholder:"INT-64" help:"Replacement internal author user ID."`
	ClearDescription bool    `xor:"description" help:"Clear the transaction description."`
	ClearNotes       bool    `xor:"notes" help:"Clear the transaction notes."`
	ClearCategory    bool    `xor:"category" help:"Clear the transaction category."`
	ClearHouseholdID bool    `xor:"household" aliases:"clear-household" help:"Clear the household ID."`
	ClearAccount     bool    `xor:"account" help:"Clear the account."`
	ClearBudgetMonth bool    `xor:"budget-month" help:"Count it in the month of its date, or of the bill it pays, again."`
}

func (c *TransactionUpdateCmd) Run(ctx *runContext) error {
	at, err := instant("--at", c.At)
	if err != nil {
		return err
	}
	req := api.UpdateTransactionRequest{
		Amount:       c.Amount,
		On:           c.On,
		At:           at,
		Description:  nullableFlag(c.Description, c.ClearDescription),
		Notes:        nullableFlag(c.Notes, c.ClearNotes),
		CategoryCode: nullableFlag(c.Category, c.ClearCategory),
		HouseholdID:  nullableFlag(c.HouseholdID, c.ClearHouseholdID),
		Account:      nullableFlag(c.Account, c.ClearAccount),
		BudgetMonth:  nullableFlag(c.BudgetMonth, c.ClearBudgetMonth),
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

func nullableFlag[T any](value *T, clear bool) api.Nullable[T] {
	if clear {
		return api.Null[T]()
	}
	if value != nil {
		return api.Some(*value)
	}
	return api.Nullable[T]{}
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
	Format         string  `default:"json" enum:"json,csv" help:"Output format: json or csv."`
	AuthorID       *int64  `placeholder:"INT-64" help:"Filter by internal author user ID."`
	HouseholdID    *int64  `placeholder:"INT-64" help:"Filter by internal household ID."`
	Account        *string `help:"Filter by account name."`
	FromDate       *string `placeholder:"YYYY-MM-DD|RFC3339" help:"Include transactions on or after this date (YYYY-MM-DD) or RFC3339 timestamp."`
	ToDate         *string `placeholder:"YYYY-MM-DD|RFC3339" help:"Include transactions on or before this date (YYYY-MM-DD, inclusive through end of day) or RFC3339 timestamp."`
	Search         *string `help:"Case-insensitive search across description and notes."`
	Sort           string  `help:"Sort field: transaction_date, created_at, amount, or id. Defaults to transaction_date."`
	Order          string  `name:"order" help:"Sort order: asc or desc. Defaults to desc."`
	Limit          int32   `default:"100" help:"Maximum number of transactions to return."`
	Offset         int32   `help:"Number of matching transactions to skip before returning results."`
	IncludeDeleted bool    `help:"Include soft-deleted transactions."`
	OnlyDeleted    bool    `help:"Return only soft-deleted transactions."`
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
