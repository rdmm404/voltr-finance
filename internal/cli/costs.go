package cli

import (
	"slices"

	"rdmm404/voltr-finance/internal/api"
)

type CostsCmd struct {
	List     CostListCmd     `cmd:"" help:"List one-off costs."`
	Add      CostAddCmd      `cmd:"" help:"Add a one-off cost. For one that repeats, use 'recurring add'."`
	Edit     CostEditCmd     `cmd:"" help:"Change a planned cost."`
	End      CostEndCmd      `cmd:"" help:"Cancel a planned cost: nothing is due after a day."`
	Upcoming CostUpcomingCmd `cmd:"" help:"List what is still unpaid, overdue, bills and subscriptions included."`
	Skip     CostSkipCmd     `cmd:"" help:"Skip a due date: not this time, or someone else paid it."`
	Change   CostChangeCmd   `cmd:"" help:"Move a due date or change its amount."`
	Link     CostLinkCmd     `cmd:"" help:"Say which transactions paid a due date. They may be several parts."`
	Unlink   CostUnlinkCmd   `cmd:"" help:"Say that a transaction did not pay a cost, linked or recognised."`
	Undo     CostUndoCmd     `cmd:"" help:"Forget what was said about a due date."`
}

type CostListCmd struct{ userFlag }

func (c *CostListCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	costs, err := ctx.cash.ListPlannedCosts(ctx.Context, userID)
	costs = slices.DeleteFunc(costs, func(cost api.PlannedCost) bool { return cost.Every != nil })
	return render(ctx, costs, err)
}

// budgetFlags say which budget scope and category a cost belongs to.
type budgetFlags struct {
	Category        string `help:"Category code for reporting (and for one-off costs planned in a budget line)."`
	HouseholdID     *int64 `xor:"owner" placeholder:"INT-64" help:"Belongs to this household's monthly budget."`
	Personal        bool   `xor:"owner" help:"Belongs to your personal monthly budget."`
	NextMonthBudget bool   `help:"It belongs to the next month's budget (rent paid on the 31st)."`
}

// check refuses a category without an owner: which budget holds the line
// matters, so a default household is not assumed.
func (f budgetFlags) check(ctx *runContext) error {
	if f.Category == "" || f.HouseholdID != nil || f.Personal {
		return nil
	}
	households, err := ctx.householdIDs(nil)
	if err != nil {
		return err
	}
	if len(households) > 0 {
		return NewCLIError("say whose budget has this category: --household-id N or --personal")
	}
	return nil
}

func (f budgetFlags) offset() int {
	if f.NextMonthBudget {
		return 1
	}
	return 0
}

type CostAddCmd struct {
	userFlag
	budgetFlags
	Name        string `arg:"" help:"Cost name."`
	Amount      string `required:"" help:"Amount."`
	Due         string `required:"" placeholder:"YYYY-MM-DD" help:"Due date."`
	FromAccount string `help:"Account that will pay it. Default: chequing."`
	Pocket      string `help:"Pocket to save for it in, one in chequing or a savings account. Default: one of its own in chequing."`
	SaveUp      *bool  `negatable:"" help:"Save for it a share a month, or not. Default: from 100 up, see 'cash settings'."`
	SaveFrom    string `placeholder:"YYYY-MM" help:"The month saving for it starts. Default: this one."`
	Rough       bool   `help:"The amount is only about right."`
	Notes       string `help:"Notes."`
}

func (c *CostAddCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	if err := c.check(ctx); err != nil {
		return err
	}
	var fromPtr, pocketPtr *string
	if c.FromAccount != "" {
		fromPtr = &c.FromAccount
	}
	if c.Pocket != "" {
		pocketPtr = &c.Pocket
	}
	fromID, pocketID, err := ctx.resolveOptionalAccountPair(userID, fromPtr, pocketPtr)
	if err != nil {
		return err
	}
	cost, err := ctx.cash.CreatePlannedCost(ctx.Context, userID, api.CreatePlannedCostRequest{
		Name: c.Name, Kind: "one_off", Amount: c.Amount, Rough: c.Rough, FirstDueOn: c.Due,
		Category: c.Category, HouseholdID: c.HouseholdID, BudgetMonthOffset: c.offset(),
		FromAccountID: fromID, PocketID: pocketID, SaveUp: c.SaveUp, SaveFrom: c.SaveFrom, Notes: c.Notes,
	})
	return render(ctx, cost, err)
}

// costEdits are what can change on a planned cost of any kind.
type costEdits struct {
	Name            *string `help:"New name."`
	Due             *string `placeholder:"YYYY-MM-DD" help:"Due date; the first one, for a cost that repeats."`
	Category        *string `xor:"category" help:"Category code."`
	NoCategory      bool    `xor:"category" help:"Remove its category."`
	HouseholdID     *int64  `xor:"owner" placeholder:"INT-64" help:"Household budget."`
	Personal        bool    `xor:"owner" help:"Personal budget."`
	NextMonthBudget *bool   `help:"Whether it belongs to the next month's budget (=true or =false)."`
	FromAccount     *string `xor:"account" help:"Account that usually pays it."`
	FromChequing    bool    `xor:"account" help:"Back to paying from chequing."`
	Pocket          *string `xor:"pocket" help:"Pocket to save for it in."`
	OwnPocket       bool    `xor:"pocket" help:"Back to a pocket of its own in chequing."`
	SaveUp          *bool   `xor:"save" negatable:"" help:"Save for it a share a month ahead of time, or not."`
	SaveFrom        *string `placeholder:"YYYY-MM" help:"The month saving for it starts. Empty is when it was added."`
	Rough           *bool   `negatable:"" help:"Whether the amount is only about right."`
	Notes           *string `help:"Notes."`
}

func (e costEdits) request(ctx *runContext, userID int64) (api.UpdatePlannedCostRequest, error) {
	fromID, pocketID, err := ctx.resolveOptionalAccountPair(userID, e.FromAccount, e.Pocket)
	if err != nil {
		return api.UpdatePlannedCostRequest{}, err
	}
	request := api.UpdatePlannedCostRequest{
		Name: e.Name, FirstDueOn: e.Due, Category: e.Category, ClearCategory: e.NoCategory,
		HouseholdID: e.HouseholdID, ClearHouseholdID: e.Personal, FromAccountID: fromID, ClearFromAccount: e.FromChequing,
		PocketID: pocketID, ClearPocket: e.OwnPocket, SaveUp: e.SaveUp, SaveFrom: e.SaveFrom, Rough: e.Rough, Notes: e.Notes,
	}
	if e.NextMonthBudget != nil {
		offset := 0
		if *e.NextMonthBudget {
			offset = 1
		}
		request.BudgetMonthOffset = &offset
	}
	return request, nil
}

type CostEditCmd struct {
	userFlag
	costEdits
	Cost   string  `arg:"" help:"Current name or ID."`
	Amount *string `help:"Amount."`
}

func (c *CostEditCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	costID, err := ctx.resolveCostID(userID, c.Cost)
	if err != nil {
		return err
	}
	request, err := c.request(ctx, userID)
	if err != nil {
		return err
	}
	request.Amount = c.Amount
	cost, err := ctx.cash.UpdatePlannedCost(ctx.Context, userID, costID, request)
	return render(ctx, cost, err)
}

type CostEndCmd struct {
	userFlag
	Cost string `arg:"" help:"Cost name or ID."`
	Last string `required:"" placeholder:"YYYY-MM-DD" help:"No due dates after this day."`
}

func (c *CostEndCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	costID, err := ctx.resolveCostID(userID, c.Cost)
	if err != nil {
		return err
	}
	cost, err := ctx.cash.EndPlannedCost(ctx.Context, userID, costID, api.EndPlannedCostRequest{LastOn: c.Last})
	return render(ctx, cost, err)
}

type CostUpcomingCmd struct {
	userFlag
	Cost string `help:"Only this planned cost (name or ID)."`
	To   string `placeholder:"YYYY-MM-DD" help:"Default: 60 days ahead."`
}

func (c *CostUpcomingCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	var costID *int64
	if c.Cost != "" {
		id, err := ctx.resolveCostID(userID, c.Cost)
		if err != nil {
			return err
		}
		costID = &id
	}
	items, err := ctx.cash.ListUpcomingCosts(ctx.Context, api.ListUpcomingCostsQuery{UserID: userID, CostID: costID, To: c.To})
	return render(ctx, items, err)
}

// occurrenceArgs name one due date of a cost.
type occurrenceArgs struct {
	Cost  string `arg:"" help:"Cost name or ID."`
	DueOn string `arg:"" name:"date" help:"Its due date (YYYY-MM-DD), as 'costs upcoming' shows in dueOn."`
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
	costID, err := ctx.resolveCostID(userID, c.Cost)
	if err != nil {
		return err
	}
	item, err := ctx.cash.SkipOccurrence(ctx.Context, userID, costID, c.DueOn)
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
	costID, err := ctx.resolveCostID(userID, c.Cost)
	if err != nil {
		return err
	}
	item, err := ctx.cash.ChangeOccurrence(ctx.Context, userID, costID, c.DueOn, api.ChangeOccurrenceRequest{
		MovedTo: c.To, Amount: c.Amount, Reset: c.Reset,
	})
	return render(ctx, item, err)
}

type CostLinkCmd struct {
	userFlag
	occurrenceArgs
	TransactionID []int64 `placeholder:"INT-64" help:"A transaction that paid it, or a part of it; repeatable."`
	Close         bool    `xor:"rest" help:"Nothing more is coming, whatever they add up to."`
	More          bool    `xor:"rest" help:"More is coming, even though the amount is only about right."`
}

func (c *CostLinkCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	if len(c.TransactionID) == 0 && !c.Close && !c.More {
		return NewCLIError("say which transaction paid it with --transaction-id N, or use --close or --more")
	}
	costID, err := ctx.resolveCostID(userID, c.Cost)
	if err != nil {
		return err
	}
	item, err := ctx.cash.LinkTransaction(ctx.Context, userID, costID, c.DueOn, api.LinkTransactionRequest{
		TransactionIDs: c.TransactionID, Close: c.Close, More: c.More,
	})
	return render(ctx, item, err)
}

type CostUnlinkCmd struct {
	userFlag
	occurrenceArgs
	TransactionID []int64 `required:"" placeholder:"INT-64" help:"A transaction that did not pay it; repeatable. 'link' takes it back."`
}

func (c *CostUnlinkCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	costID, err := ctx.resolveCostID(userID, c.Cost)
	if err != nil {
		return err
	}
	item, err := ctx.cash.UnlinkTransaction(ctx.Context, userID, costID, c.DueOn, api.UnlinkTransactionRequest{
		TransactionIDs: c.TransactionID,
	})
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
	costID, err := ctx.resolveCostID(userID, c.Cost)
	if err != nil {
		return err
	}
	item, err := ctx.cash.UndoOccurrence(ctx.Context, userID, costID, c.DueOn)
	return render(ctx, item, err)
}
