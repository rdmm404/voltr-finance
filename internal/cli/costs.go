package cli

import "rdmm404/voltr-finance/internal/api"

type CostsCmd struct {
	List     CostListCmd     `cmd:"" help:"List planned costs."`
	Add      CostAddCmd      `cmd:"" help:"Add a one-off or repeating cost."`
	Edit     CostEditCmd     `cmd:"" help:"Change a planned cost."`
	End      CostEndCmd      `cmd:"" help:"Stop a planned cost after a day."`
	Upcoming CostUpcomingCmd `cmd:"" help:"List what is still unpaid, overdue included."`
	Pay      CostPayCmd      `cmd:"" help:"Mark a due date paid."`
	Skip     CostSkipCmd     `cmd:"" help:"Skip a due date."`
	Change   CostChangeCmd   `cmd:"" help:"Move a due date or change its amount."`
	Link     CostLinkCmd     `cmd:"" help:"Say which transaction paid a due date."`
	Undo     CostUndoCmd     `cmd:"" help:"Forget what was said about a due date."`
}

type CostListCmd struct{ userFlag }

func (c *CostListCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	costs, err := ctx.cash.ListPlannedCosts(ctx.Context, userID)
	return render(ctx, costs, err)
}

type CostAddCmd struct {
	userFlag
	Name            string `arg:"" help:"Cost name."`
	Amount          string `required:"" help:"Amount."`
	Due             string `required:"" placeholder:"YYYY-MM-DD" help:"First due date; for a repeating cost, the next or latest one."`
	EveryMonths     *int   `help:"Repeat every N months. Default: one-off."`
	Until           string `placeholder:"YYYY-MM-DD" help:"No due dates after this day."`
	Category        string `help:"Category code, when a budget line also plans for it."`
	HouseholdID     *int64 `xor:"owner" placeholder:"INT-64" help:"Its budget line is in this household's budget."`
	Personal        bool   `xor:"owner" help:"Its budget line is in your personal budget."`
	NextMonthBudget bool   `help:"It belongs to the next month's budget (rent paid on the 31st)."`
	FromAccount     string `help:"Account that usually pays it. Default: chequing."`
	Confidence      string `enum:"confirmed,assumed,rough" default:"confirmed" help:"confirmed, assumed or rough."`
	Notes           string `help:"Notes."`
}

func (c *CostAddCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	// Which budget holds the line matters, so a default household is not assumed.
	if c.Category != "" && c.HouseholdID == nil && !c.Personal {
		households, err := ctx.householdIDs(nil)
		if err != nil {
			return err
		}
		if len(households) > 0 {
			return NewCLIError("say whose budget has this category: --household-id N or --personal")
		}
	}
	request := api.CreatePlannedCostRequest{
		UserID: userID, Name: c.Name, Amount: c.Amount, FirstDueOn: c.Due, EveryMonths: c.EveryMonths, EndsOn: c.Until,
		Category: c.Category, HouseholdID: c.HouseholdID, FromAccount: c.FromAccount, Confidence: c.Confidence, Notes: c.Notes,
	}
	if c.NextMonthBudget {
		request.BudgetMonthOffset = 1
	}
	cost, err := ctx.cash.CreatePlannedCost(ctx.Context, request)
	return render(ctx, cost, err)
}

type CostEditCmd struct {
	userFlag
	Cost            string  `arg:"" help:"Current name."`
	Name            *string `help:"New name."`
	Amount          *string `help:"Amount."`
	Due             *string `placeholder:"YYYY-MM-DD" help:"First due date."`
	EveryMonths     *int    `xor:"every" help:"Repeat every N months."`
	OneOff          bool    `xor:"every" help:"Stop repeating."`
	Category        *string `xor:"category" help:"Category code."`
	NoCategory      bool    `xor:"category" help:"No budget line plans for it."`
	HouseholdID     *int64  `xor:"owner" placeholder:"INT-64" help:"Household budget."`
	Personal        bool    `xor:"owner" help:"Personal budget."`
	NextMonthBudget *bool   `help:"Whether it belongs to the next month's budget (=true or =false)."`
	FromAccount     *string `xor:"account" help:"Account that usually pays it."`
	FromChequing    bool    `xor:"account" help:"Back to paying from chequing."`
	Confidence      *string `help:"confirmed, assumed or rough."`
	Notes           *string `help:"Notes."`
}

func (c *CostEditCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	request := api.UpdatePlannedCostRequest{
		UserID: userID, Cost: c.Cost, Name: c.Name, Amount: c.Amount, FirstDueOn: c.Due,
		EveryMonths: c.EveryMonths, ClearEveryMonths: c.OneOff, Category: c.Category, ClearCategory: c.NoCategory,
		HouseholdID: c.HouseholdID, ClearHouseholdID: c.Personal, FromAccount: c.FromAccount, ClearFromAccount: c.FromChequing,
		Confidence: c.Confidence, Notes: c.Notes,
	}
	if c.NextMonthBudget != nil {
		offset := 0
		if *c.NextMonthBudget {
			offset = 1
		}
		request.BudgetMonthOffset = &offset
	}
	cost, err := ctx.cash.UpdatePlannedCost(ctx.Context, request)
	return render(ctx, cost, err)
}

type CostEndCmd struct {
	userFlag
	Cost string `arg:"" help:"Cost name."`
	Last string `required:"" placeholder:"YYYY-MM-DD" help:"No due dates after this day."`
}

func (c *CostEndCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	cost, err := ctx.cash.EndPlannedCost(ctx.Context, api.EndPlannedCostRequest{UserID: userID, Cost: c.Cost, LastOn: c.Last})
	return render(ctx, cost, err)
}

type CostUpcomingCmd struct {
	userFlag
	To string `placeholder:"YYYY-MM-DD" help:"Default: 60 days ahead."`
}

func (c *CostUpcomingCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	items, err := ctx.cash.ListUpcomingCosts(ctx.Context, userID, c.To)
	return render(ctx, items, err)
}

// occurrenceArgs name one due date of a cost.
type occurrenceArgs struct {
	Cost  string `arg:"" help:"Cost name."`
	DueOn string `arg:"" name:"date" help:"Its due date (YYYY-MM-DD), as 'costs upcoming' shows in dueOn."`
}

type CostPayCmd struct {
	userFlag
	occurrenceArgs
	markFlags
	Amount        *string `help:"Amount paid, when it differs."`
	FromAccount   string  `help:"Account that paid. Default: the cost's."`
	TransactionID *int64  `placeholder:"INT-64" help:"The logged transaction."`
}

func (c *CostPayCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	at, err := instant("--at", c.At)
	if err != nil {
		return err
	}
	item, err := ctx.cash.PayOccurrence(ctx.Context, api.PayOccurrenceRequest{
		UserID: userID, Cost: c.Cost, DueOn: c.DueOn, On: c.On, At: at,
		Amount: c.Amount, FromAccount: c.FromAccount, TransactionID: c.TransactionID,
	})
	return render(ctx, item, err)
}

type CostSkipCmd struct {
	userFlag
	occurrenceArgs
}

func (c *CostSkipCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	item, err := ctx.cash.SkipOccurrence(ctx.Context, api.OccurrenceRequest{UserID: userID, Cost: c.Cost, DueOn: c.DueOn})
	return render(ctx, item, err)
}

type CostChangeCmd struct {
	userFlag
	occurrenceArgs
	To     string  `placeholder:"YYYY-MM-DD" help:"New date for this one."`
	Amount *string `help:"Amount for this one."`
	Reset  bool    `help:"Back to the cost's own date and amount."`
}

func (c *CostChangeCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	item, err := ctx.cash.ChangeOccurrence(ctx.Context, api.ChangeOccurrenceRequest{
		UserID: userID, Cost: c.Cost, DueOn: c.DueOn, MovedTo: c.To, Amount: c.Amount, Reset: c.Reset,
	})
	return render(ctx, item, err)
}

type CostLinkCmd struct {
	userFlag
	occurrenceArgs
	TransactionID int64 `required:"" placeholder:"INT-64" help:"The transaction that paid it."`
}

func (c *CostLinkCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	item, err := ctx.cash.LinkTransaction(ctx.Context, api.LinkTransactionRequest{UserID: userID, Cost: c.Cost, DueOn: c.DueOn, TransactionID: c.TransactionID})
	return render(ctx, item, err)
}

type CostUndoCmd struct {
	userFlag
	occurrenceArgs
}

func (c *CostUndoCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	item, err := ctx.cash.UndoOccurrence(ctx.Context, api.OccurrenceRequest{UserID: userID, Cost: c.Cost, DueOn: c.DueOn})
	return render(ctx, item, err)
}
