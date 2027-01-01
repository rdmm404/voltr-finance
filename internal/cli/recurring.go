package cli

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"rdmm404/voltr-finance/internal/api"
)

type RecurringCmd struct {
	List    RecurringListCmd    `cmd:"" help:"List bills and subscriptions: state, price, next date, and cost per month and year."`
	Add     RecurringAddCmd     `cmd:"" help:"Add a bill or subscription. Its budget line grows in the months it is due."`
	Edit    RecurringEditCmd    `cmd:"" help:"Change a bill or subscription. For a new price, use 'recurring price'."`
	Price   RecurringPriceCmd   `cmd:"" help:"Set a new price from a day on. Earlier months keep the old one."`
	End     CostEndCmd          `cmd:"" help:"Stop one after a day, for example when cancelled."`
	Suggest RecurringSuggestCmd `cmd:"" help:"Find logged charges that look like bills or subscriptions. Adds nothing."`
	Skip    CostSkipCmd         `cmd:"" help:"Skip a due date: not this time, or someone else paid it."`
	Change  CostChangeCmd       `cmd:"" help:"Move one due date or change its amount."`
	Link    CostLinkCmd         `cmd:"" help:"Say which transactions paid a due date. Only needed when they do not carry its name."`
	Unlink  CostUnlinkCmd       `cmd:"" help:"Say that a transaction did not pay one, linked or recognised by its name."`
	Undo    CostUndoCmd         `cmd:"" help:"Forget what was said about a due date."`

	Postpone CostPostponeCmd `cmd:"" help:"Put off this month's share of money saved for one. Shows what it does; --yes does it."`
}

type RecurringListCmd struct {
	userFlag
	HouseholdID []int64 `placeholder:"INT-64" help:"Household budgets to look for its line in; repeatable. Default: VOLTR_HOUSEHOLD_ID, else defaults.householdIds."`
	Format      string  `enum:"json,text" default:"json" help:"json or text."`
}

func (c *RecurringListCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	households, err := ctx.householdIDs(c.HouseholdID)
	if err != nil {
		return err
	}
	payments, err := ctx.cash.ListRecurring(ctx.Context, userID, households)
	if err != nil || c.Format == "json" {
		return render(ctx, payments, err)
	}
	return RenderRecurring(ctx.stdout, payments)
}

var everyPattern = regexp.MustCompile(`^([0-9]{1,3})? *(week|month|year)s?$`)

// every reads how often something repeats: "month", "3 months" or "2 weeks".
func every(value string) (*api.Every, error) {
	parts := everyPattern.FindStringSubmatch(strings.ToLower(strings.TrimSpace(value)))
	if parts == nil {
		return nil, NewCLIError(fmt.Sprintf("--every is like month, year, 2weeks or 3months, got %q", value))
	}
	count := 1
	if parts[1] != "" {
		count, _ = strconv.Atoi(parts[1])
	}
	return &api.Every{Count: count, Unit: parts[2]}, nil
}

type RecurringAddCmd struct {
	userFlag
	budgetFlags
	Name            string   `arg:"" help:"Name, as it should be shown."`
	Subscription    bool     `help:"It is a subscription. Default: a bill."`
	Amount          string   `required:"" help:"Price."`
	Rough           bool     `help:"The amount changes from one to the next, so this is only about right."`
	Due             string   `required:"" placeholder:"YYYY-MM-DD" help:"The next or latest due date."`
	Every           string   `default:"month" help:"How often: week, month, year, or a number of them like 2weeks or 3months."`
	Until           string   `placeholder:"YYYY-MM-DD" help:"Nothing is due after this day."`
	FromAccount     string   `help:"Account or card that pays it. Default: chequing."`
	StatementName   []string `sep:"none" help:"What statements call it, when not its name; repeatable. A logged transaction with it marks the payment paid."`
	SaveUp          *bool    `negatable:"" help:"Hold money back for it ahead of time, or not. Default: when due every 3 months or more and 100 or more, see 'cash settings'."`
	SaveFrom        string   `placeholder:"YYYY-MM" help:"The month saving for it starts. Default: this one."`
	AlreadyInBudget bool     `help:"Its budget line already includes it, so the line's total stays."`
	Notes           string   `help:"Notes."`
}

func (c *RecurringAddCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	if err := c.check(ctx); err != nil {
		return err
	}
	repeats, err := every(c.Every)
	if err != nil {
		return err
	}
	kind := "bill"
	if c.Subscription {
		kind = "subscription"
	}
	cost, err := ctx.cash.CreatePlannedCost(ctx.Context, api.CreatePlannedCostRequest{
		UserID: userID, Name: c.Name, Kind: kind, Amount: c.Amount, Rough: c.Rough, FirstDueOn: c.Due, Every: repeats, EndsOn: c.Until,
		Category: c.Category, HouseholdID: c.HouseholdID, BudgetMonthOffset: c.offset(), FromAccount: c.FromAccount,
		StatementNames: c.StatementName, SaveUp: c.SaveUp, SaveFrom: c.SaveFrom, AlreadyInBudget: c.AlreadyInBudget, Notes: c.Notes,
	})
	return render(ctx, cost, err)
}

type RecurringEditCmd struct {
	userFlag
	costEdits
	Payment          string   `arg:"" help:"Current name."`
	Kind             *string  `help:"bill or subscription."`
	Every            string   `help:"How often: week, month, year, or a number of them like 2weeks or 3months."`
	StatementName    []string `sep:"none" xor:"names" help:"What statements call it; repeatable. Replaces the names there were."`
	NoStatementNames bool     `xor:"names" help:"Match its own name only."`
	SaveUpBySettings bool     `xor:"save" help:"Back to the settings for saving up."`
	Until            *string  `xor:"until" placeholder:"YYYY-MM-DD" help:"Nothing is due after this day."`
	NoEnd            bool     `xor:"until" help:"Remove its end date."`
}

func (c *RecurringEditCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	request := c.request(userID, c.Payment)
	request.Kind, request.ClearSaveUp, request.EndsOn = c.Kind, c.SaveUpBySettings, c.Until
	if c.Every != "" {
		if request.Every, err = every(c.Every); err != nil {
			return err
		}
	}
	if len(c.StatementName) > 0 || c.NoStatementNames {
		names := append([]string{}, c.StatementName...)
		request.StatementNames = &names
	}
	if c.NoEnd {
		none := ""
		request.EndsOn = &none
	}
	cost, err := ctx.cash.UpdatePlannedCost(ctx.Context, request)
	return render(ctx, cost, err)
}

type RecurringPriceCmd struct {
	userFlag
	Payment string `arg:"" help:"Name."`
	Amount  string `arg:"" help:"New price."`
	From    string `placeholder:"YYYY-MM-DD" help:"First due date it applies to. Default: the next unpaid one."`
}

func (c *RecurringPriceCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	cost, err := ctx.cash.UpdatePlannedCost(ctx.Context, api.UpdatePlannedCostRequest{UserID: userID, Cost: c.Payment, Amount: &c.Amount, PriceFrom: c.From})
	return render(ctx, cost, err)
}

type RecurringSuggestCmd struct{ userFlag }

func (c *RecurringSuggestCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	items, err := ctx.cash.SuggestRecurring(ctx.Context, userID)
	for i := range items {
		items[i].Add = addSuggestion(items[i], c.UserID)
	}
	return render(ctx, items, err)
}

// addSuggestion is the command that adds one, assuming a subscription and that
// the budget does not have it yet.
func addSuggestion(item api.SuggestedPayment, userID *int64) string {
	command := fmt.Sprintf("voltr-finance recurring add %s --amount %s --due %s --every %s", quote(item.Name), item.Amount, item.NextDueOn, everyFlag(item.Every))
	if item.Rough {
		command += " --rough"
	}
	switch {
	case item.Category == "":
	case item.HouseholdID != nil:
		command += fmt.Sprintf(" --category %s --household-id %d", quote(item.Category), *item.HouseholdID)
	default:
		command += fmt.Sprintf(" --category %s --personal", quote(item.Category))
	}
	if item.FromAccount != "" {
		command += " --from-account " + quote(item.FromAccount)
	}
	if userID != nil {
		command += fmt.Sprintf(" --user-id %d", *userID)
	}
	return command
}

func everyFlag(every api.Every) string {
	if every.Count == 1 {
		return every.Unit
	}
	return fmt.Sprintf("%d%ss", every.Count, every.Unit)
}
