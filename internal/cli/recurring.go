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
	Add     RecurringAddCmd     `cmd:"" help:"Add a bill or subscription."`
	Edit    RecurringEditCmd    `cmd:"" help:"Change a bill or subscription. For a new price, use 'recurring price'."`
	Price   RecurringPriceCmd   `cmd:"" help:"Set a new price from a day on. Earlier months keep the old one."`
	End     CostEndCmd          `cmd:"" help:"Stop one after a day, for example when cancelled."`
	Suggest RecurringSuggestCmd `cmd:"" help:"Find logged charges that look like bills or subscriptions. Adds nothing."`
	Skip    CostSkipCmd         `cmd:"" help:"Skip a due date: not this time, or someone else paid it."`
	Change  CostChangeCmd       `cmd:"" help:"Move one due date or change its amount."`
	Link    CostLinkCmd         `cmd:"" help:"Say which transactions paid a due date. Only needed when they do not carry its name."`
	Unlink  CostUnlinkCmd       `cmd:"" help:"Say that a transaction did not pay one, linked or recognised by its name."`
	Undo    CostUndoCmd         `cmd:"" help:"Forget what was said about a due date."`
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
	Name             string `arg:"" help:"Name, as it should be shown."`
	Subscription     bool   `help:"It is a subscription. Default: a bill."`
	Amount           string `required:"" help:"Price."`
	Rough            bool   `help:"The amount changes from one to the next, so this is only about right."`
	Due              string `required:"" placeholder:"YYYY-MM-DD" help:"The next or latest due date."`
	Every            string `default:"month" help:"How often: week, month, year, or a number of them like 2weeks or 3months."`
	Until            string `placeholder:"YYYY-MM-DD" help:"Nothing is due after this day."`
	FromAccount      string `help:"Account or card that pays it. Default: chequing."`
	Pocket           string `help:"Pocket to save for it in, one in chequing or a savings account. Default: one of its own in chequing, when it is saved up for."`
	StatementPattern string `placeholder:"REGEX" help:"What statements call it, when not its name: a regular expression like 'acme|telco .*mobile'. Case does not matter. A logged transaction it matches marks the payment paid."`
	SaveUp           *bool  `negatable:"" help:"Save for it a share a month, or not. Default: when due every 3 months or more and 100 or more, see 'cash settings'."`
	SaveFrom         string `placeholder:"YYYY-MM" help:"The month saving for it starts. Default: this one."`
	Notes            string `help:"Notes."`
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
		Name: c.Name, Kind: kind, Amount: c.Amount, Rough: c.Rough, FirstDueOn: c.Due, Every: repeats, EndsOn: c.Until,
		Category: c.Category, HouseholdID: c.HouseholdID, BudgetMonthOffset: c.offset(), FromAccountID: fromID,
		PocketID: pocketID, StatementPattern: c.StatementPattern, SaveUp: c.SaveUp, SaveFrom: c.SaveFrom, Notes: c.Notes,
	})
	return render(ctx, cost, err)
}

type RecurringEditCmd struct {
	userFlag
	costEdits
	Payment          string  `arg:"" help:"Current name or ID."`
	Kind             *string `help:"bill or subscription."`
	Every            string  `help:"How often: week, month, year, or a number of them like 2weeks or 3months."`
	StatementPattern *string `placeholder:"REGEX" help:"What statements call it, a regular expression. Empty matches its own name only."`
	SaveUpBySettings bool    `xor:"save" help:"Back to the settings for saving up."`
	Until            *string `xor:"until" placeholder:"YYYY-MM-DD" help:"Nothing is due after this day."`
	NoEnd            bool    `xor:"until" help:"Remove its end date."`
}

func (c *RecurringEditCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	var parsedEvery *api.Every
	if c.Every != "" {
		if parsedEvery, err = every(c.Every); err != nil {
			return err
		}
	}
	costID, err := ctx.resolveCostID(userID, c.Payment)
	if err != nil {
		return err
	}
	request, err := c.request(ctx, userID)
	if err != nil {
		return err
	}
	request.Kind, request.ClearSaveUp, request.EndsOn, request.StatementPattern = c.Kind, c.SaveUpBySettings, c.Until, c.StatementPattern
	request.Every = parsedEvery
	if c.NoEnd {
		none := ""
		request.EndsOn = &none
	}
	cost, err := ctx.cash.UpdatePlannedCost(ctx.Context, userID, costID, request)
	return render(ctx, cost, err)
}

type RecurringPriceCmd struct {
	userFlag
	Payment string `arg:"" help:"Name or ID."`
	Amount  string `arg:"" help:"New price."`
	From    string `placeholder:"YYYY-MM-DD" help:"First due date it applies to. Default: the next unpaid one."`
}

func (c *RecurringPriceCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	costID, err := ctx.resolveCostID(userID, c.Payment)
	if err != nil {
		return err
	}
	cost, err := ctx.cash.UpdatePlannedCost(ctx.Context, userID, costID, api.UpdatePlannedCostRequest{Amount: &c.Amount, PriceFrom: c.From})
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
