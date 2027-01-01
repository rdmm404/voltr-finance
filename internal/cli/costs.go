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
	Postpone CostPostponeCmd `cmd:"" help:"Put off this month's share of money saved for a cost. Shows what it does; --yes does it."`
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

// budgetFlags say which budget line plans for a cost.
type budgetFlags struct {
	Category        string `help:"Category code, when a budget line also plans for it."`
	HouseholdID     *int64 `xor:"owner" placeholder:"INT-64" help:"Its budget line is in this household's budget."`
	Personal        bool   `xor:"owner" help:"Its budget line is in your personal budget."`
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
	FromAccount string `help:"Account that will pay it, where money for it is saved. A savings account or pocket works. Default: chequing."`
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
	cost, err := ctx.cash.CreatePlannedCost(ctx.Context, api.CreatePlannedCostRequest{
		UserID: userID, Name: c.Name, Kind: "one_off", Amount: c.Amount, Rough: c.Rough, FirstDueOn: c.Due,
		Category: c.Category, HouseholdID: c.HouseholdID, BudgetMonthOffset: c.offset(),
		FromAccount: c.FromAccount, SaveUp: c.SaveUp, SaveFrom: c.SaveFrom, Notes: c.Notes,
	})
	return render(ctx, cost, err)
}

// costEdits are what can change on a planned cost of any kind.
type costEdits struct {
	Name            *string `help:"New name."`
	Due             *string `placeholder:"YYYY-MM-DD" help:"Due date; the first one, for a cost that repeats."`
	Category        *string `xor:"category" help:"Category code."`
	NoCategory      bool    `xor:"category" help:"No budget line plans for it."`
	HouseholdID     *int64  `xor:"owner" placeholder:"INT-64" help:"Household budget."`
	Personal        bool    `xor:"owner" help:"Personal budget."`
	NextMonthBudget *bool   `help:"Whether it belongs to the next month's budget (=true or =false)."`
	FromAccount     *string `xor:"account" help:"Account that usually pays it."`
	FromChequing    bool    `xor:"account" help:"Back to paying from chequing."`
	SaveUp          *bool   `xor:"save" negatable:"" help:"Save for it a share a month ahead of time, or not."`
	SaveFrom        *string `placeholder:"YYYY-MM" help:"The month saving for it starts. Empty is when it was added."`
	Rough           *bool   `negatable:"" help:"Whether the amount is only about right."`
	Notes           *string `help:"Notes."`
}

func (e costEdits) request(userID int64, cost string) api.UpdatePlannedCostRequest {
	request := api.UpdatePlannedCostRequest{
		UserID: userID, Cost: cost, Name: e.Name, FirstDueOn: e.Due, Category: e.Category, ClearCategory: e.NoCategory,
		HouseholdID: e.HouseholdID, ClearHouseholdID: e.Personal, FromAccount: e.FromAccount, ClearFromAccount: e.FromChequing,
		SaveUp: e.SaveUp, SaveFrom: e.SaveFrom, Rough: e.Rough, Notes: e.Notes,
	}
	if e.NextMonthBudget != nil {
		offset := 0
		if *e.NextMonthBudget {
			offset = 1
		}
		request.BudgetMonthOffset = &offset
	}
	return request
}

type CostEditCmd struct {
	userFlag
	costEdits
	Cost   string  `arg:"" help:"Current name."`
	Amount *string `help:"Amount."`
}

func (c *CostEditCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	request := c.request(userID, c.Cost)
	request.Amount = c.Amount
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
	item, err := ctx.cash.LinkTransaction(ctx.Context, api.LinkTransactionRequest{
		UserID: userID, Cost: c.Cost, DueOn: c.DueOn, TransactionIDs: c.TransactionID, Close: c.Close, More: c.More,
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
	item, err := ctx.cash.UnlinkTransaction(ctx.Context, api.UnlinkTransactionRequest{
		UserID: userID, Cost: c.Cost, DueOn: c.DueOn, TransactionIDs: c.TransactionID,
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
	item, err := ctx.cash.UndoOccurrence(ctx.Context, api.OccurrenceRequest{UserID: userID, Cost: c.Cost, DueOn: c.DueOn})
	return render(ctx, item, err)
}

type CostPostponeCmd struct {
	userFlag
	Cost        string  `arg:"" help:"Cost name."`
	Spread      bool    `xor:"how" help:"Share it over the months that are left. Default: next month catches up."`
	Undo        bool    `xor:"how" help:"Back to the plan."`
	Yes         bool    `help:"Do it. Without this, only show what it would do."`
	HouseholdID []int64 `placeholder:"INT-64" help:"Household budgets that count next month; repeatable. Default: VOLTR_HOUSEHOLD_ID, else defaults.householdIds."`
	Format      string  `enum:"json,text" default:"json" help:"json or text."`
}

func (c *CostPostponeCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	households, err := ctx.householdIDs(c.HouseholdID)
	if err != nil {
		return err
	}
	result, err := ctx.cash.PostponeSaving(ctx.Context, api.PostponeRequest{
		UserID: userID, Cost: c.Cost, Spread: c.Spread, Undo: c.Undo, Save: c.Yes, HouseholdIDs: households,
	})
	if err != nil || c.Format == "json" {
		return render(ctx, result, err)
	}
	return RenderPostponed(ctx.stdout, result)
}
