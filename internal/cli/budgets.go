package cli

import (
	"strconv"

	"rdmm404/voltr-finance/internal/api"
)

type BudgetsCmd struct {
	Get     BudgetGetCmd     `cmd:"" help:"Get a monthly budget."`
	Report  BudgetReportCmd  `cmd:"" help:"Show a budget report."`
	Lines   BudgetLinesCmd   `cmd:"" help:"Manage budget lines."`
	Move    BudgetMoveCmd    `cmd:"" help:"Move money from one line to another."`
	Changes BudgetChangesCmd `cmd:"" help:"Show a budget's history, newest first."`
}

type BudgetGetCmd struct {
	HouseholdID *int64 `placeholder:"INT-64" help:"Household budget owner."`
	UserID      *int64 `placeholder:"INT-64" help:"Personal budget owner. Default when --household-id is omitted: VOLTR_USER_ID, else defaults.userId in the config file."`
	Month       string `required:"" help:"Budget month in YYYY-MM format."`
	Create      bool   `help:"Create the monthly budget if missing."`
}

func (c *BudgetGetCmd) Run(ctx *runContext) error {
	year, month, err := parseBudgetMonth(c.Month)
	if err != nil {
		return err
	}
	userID := c.UserID
	if c.HouseholdID == nil && userID == nil {
		resolved, err := ctx.resolveUserID(nil, "--user-id")
		if err != nil {
			return err
		}
		userID = &resolved
	}
	var budget api.Budget
	if c.Create {
		request := api.EnsureMonthlyBudgetRequest{HouseholdID: c.HouseholdID, UserID: userID, Year: year, Month: month}
		budget, err = ctx.budgets.EnsureMonthlyBudget(ctx.Context, request)
	} else {
		query := api.MonthlyBudgetQuery{HouseholdID: c.HouseholdID, UserID: userID, Year: year, Month: month}
		budget, err = ctx.budgets.GetMonthlyBudget(ctx.Context, query)
	}
	if err != nil {
		return err
	}
	return RenderJSON(ctx.stdout, budget)
}

type BudgetReportCmd struct {
	ID     int64  `arg:"" required:"" help:"Budget ID."`
	Format string `enum:"json,text" default:"json" help:"json or text."`
}

func (c *BudgetReportCmd) Run(ctx *runContext) error {
	report, err := ctx.budgets.GetBudgetReport(ctx.Context, c.ID)
	if err != nil {
		return err
	}
	if c.Format == "text" {
		return RenderBudgetReport(ctx.stdout, report)
	}
	return RenderJSON(ctx.stdout, report)
}

// byFlags say who changed a budget and why, for its history.
type byFlags struct {
	Reason string `help:"Why, kept in the budget history."`
	By     string `default:"cli" help:"Who is making the change."`
}

type BudgetMoveCmd struct {
	Budget int64  `required:"" placeholder:"INT-64" help:"Budget ID."`
	From   string `required:"" placeholder:"LINE" help:"Line id or name to take from."`
	To     string `required:"" placeholder:"LINE" help:"Line id or name to add to."`
	Amount string `required:"" help:"Amount to move."`
	Reason string `required:"" help:"Why, kept in the budget history."`
	By     string `default:"cli" help:"Who is making the change."`
}

// lineSelector reads a number as a line id and anything else as its name.
func lineSelector(value string) api.LineSelector {
	if id, err := strconv.ParseInt(value, 10, 64); err == nil && id > 0 {
		return api.LineSelector{ID: id}
	}
	return api.LineSelector{Name: value}
}

func (c *BudgetMoveCmd) Run(ctx *runContext) error {
	moved, err := ctx.budgets.MoveBudget(ctx.Context, c.Budget, api.MoveBudgetRequest{
		From: lineSelector(c.From), To: lineSelector(c.To), Amount: c.Amount, Reason: c.Reason, By: c.By,
	})
	return render(ctx, moved, err)
}

type BudgetChangesCmd struct {
	Budget int64  `required:"" placeholder:"INT-64" help:"Budget ID."`
	Format string `enum:"json,text" default:"json" help:"json or text."`
}

func (c *BudgetChangesCmd) Run(ctx *runContext) error {
	changes, err := ctx.budgets.ListBudgetChanges(ctx.Context, c.Budget)
	if err != nil {
		return err
	}
	if c.Format == "json" {
		return RenderJSON(ctx.stdout, changes)
	}
	return RenderBudgetChanges(ctx.stdout, c.Budget, changes)
}

type BudgetLinesCmd struct {
	Add    BudgetLineAddCmd    `cmd:"" help:"Add a budget line."`
	Update BudgetLineUpdateCmd `cmd:"" help:"Update a budget line."`
	Delete BudgetLineDeleteCmd `cmd:"" help:"Delete a budget line."`
}

type BudgetLineAddCmd struct {
	BudgetID   int64   `required:"" placeholder:"INT-64" help:"Budget ID."`
	Name       string  `required:"" help:"Budget line name."`
	Amount     string  `required:"" help:"Allocation amount."`
	Categories *string `help:"Comma-separated category codes."`
	SortOrder  *int32  `help:"Display sort order."`
	byFlags
}

func (c *BudgetLineAddCmd) Run(ctx *runContext) error {
	line, err := ctx.budgets.CreateBudgetLine(ctx.Context, c.BudgetID, api.CreateBudgetLineRequest{
		Name:             c.Name,
		AllocationAmount: c.Amount,
		CategoryCodes:    parseOptionalCSV(c.Categories),
		SortOrder:        c.SortOrder,
		Reason:           c.Reason,
		By:               c.By,
	})
	if err != nil {
		return err
	}
	return RenderJSON(ctx.stdout, line)
}

type BudgetLineUpdateCmd struct {
	ID         int64   `arg:"" required:"" help:"Budget line ID."`
	Name       *string `help:"Replacement budget line name."`
	Amount     *string `help:"Replacement allocation amount."`
	Categories *string `help:"Replacement comma-separated category codes."`
	SortOrder  *int32  `help:"Replacement display sort order."`
	byFlags
}

func (c *BudgetLineUpdateCmd) Run(ctx *runContext) error {
	var categoryCodes *[]string
	if c.Categories != nil {
		parsed := parseOptionalCSV(c.Categories)
		categoryCodes = &parsed
	}
	line, err := ctx.budgets.UpdateBudgetLine(ctx.Context, c.ID, api.UpdateBudgetLineRequest{
		Name:             c.Name,
		AllocationAmount: c.Amount,
		CategoryCodes:    categoryCodes,
		SortOrder:        c.SortOrder,
		Reason:           c.Reason,
		By:               c.By,
	})
	if err != nil {
		return err
	}
	return RenderJSON(ctx.stdout, line)
}

type BudgetLineDeleteCmd struct {
	ID int64 `arg:"" required:"" help:"Budget line ID."`
	byFlags
}

func (c *BudgetLineDeleteCmd) Run(ctx *runContext) error {
	return ctx.budgets.DeleteBudgetLine(ctx.Context, c.ID, api.Attribution{By: c.By, Reason: c.Reason})
}
