package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"rdmm404/voltr-finance/internal/api"
)

type planClient interface {
	ListGoals(context.Context, api.PlanUser, bool) (api.PlanGoals, error)
	GetGoal(context.Context, api.PlanUser, string, bool) (api.PlanGoal, error)
	AddGoal(context.Context, api.PlanGoalRequest) (api.PlanChanged, error)
	EditGoal(context.Context, api.PlanGoalRequest) (api.PlanChanged, error)
	SetGoalStatus(context.Context, api.PlanGoalNameRequest) (api.PlanChanged, error)
	OrderGoals(context.Context, api.PlanOrderRequest) (api.PlanChanged, error)
	EarmarkGoal(context.Context, api.PlanGoalNameRequest) (api.PlanChanged, error)
	DeleteGoal(context.Context, api.PlanGoalNameRequest) (api.PlanChanged, error)

	Forecast(context.Context, api.PlanForecastRequest) (api.PlanForecast, error)
	CompareForecasts(context.Context, api.PlanCompareRequest) (api.PlanComparison, error)
	ForecastSensitivity(context.Context, api.PlanForecastRequest) ([]api.PlanSensitivity, error)

	ListScenarios(context.Context, api.PlanUser, bool) ([]api.PlanScenario, error)
	SaveScenario(context.Context, api.PlanScenarioRequest) (api.PlanChanged, error)
	RenameScenario(context.Context, api.PlanScenarioRequest) (api.PlanChanged, error)
	DeleteScenario(context.Context, api.PlanScenarioRequest) (api.PlanChanged, error)

	GetPlanFacts(context.Context, api.PlanUser) (api.PlanFacts, error)
	SetCorrections(context.Context, api.PlanCorrectionsRequest) (api.PlanChanged, error)
	ApplyPlan(context.Context, api.PlanApplyRequest) (api.PlanChanged, error)
	PlanDocument(context.Context, api.PlanUser, bool) (json.RawMessage, error)
	ListPlanOperations(context.Context) ([]api.PlanOperation, error)
	SaveBaseline(context.Context, api.PlanBaselineRequest) (json.RawMessage, error)
	ListBaselines(context.Context, api.PlanUser, bool) (json.RawMessage, error)
	SinceBaseline(context.Context, api.PlanUser, int64, bool) (api.PlanSince, error)
	PlanActuals(context.Context, api.PlanUser, int64, string, bool) (json.RawMessage, error)
}

// planFlags say whose plan and which budgets.
type planFlags struct {
	userFlag
	HouseholdID []int64 `placeholder:"INT-64" help:"Household budgets to count; repeatable. Default: VOLTR_HOUSEHOLD_ID, else defaults.householdIds."`
}

func (f planFlags) who(ctx *runContext) (api.PlanUser, error) {
	userID, err := ctx.user(f.userFlag)
	if err != nil {
		return api.PlanUser{}, err
	}
	households, err := ctx.householdIDs(f.HouseholdID)
	return api.PlanUser{UserID: userID, HouseholdIDs: households}, err
}

type privacyFlag struct {
	HidePrivate bool `help:"Leave out the names and amounts of private goals. Use it for anything others will see: private goals must not go into shared messages. Totals can still hint at a private goal."`
}

// ---- goals ----

type GoalsCmd struct {
	List    GoalListCmd    `cmd:"" help:"Goals in order: saved, target, and when each is funded and spent."`
	Show    GoalShowCmd    `cmd:"" help:"One goal in full."`
	Add     GoalAddCmd     `cmd:"" help:"Add a goal."`
	Edit    GoalEditCmd    `cmd:"" help:"Change the fields given."`
	Reorder GoalReorderCmd `cmd:"" help:"Put the named goals first, in this order."`
	Pause   GoalPauseCmd   `cmd:"" help:"Stop adding to a goal."`
	Resume  GoalResumeCmd  `cmd:"" help:"Resume a paused goal."`
	Finish  GoalFinishCmd  `cmd:"" help:"Mark a goal done."`
	Delete  GoalDeleteCmd  `cmd:"" help:"Delete a goal that has no history."`
	Earmark GoalEarmarkCmd `cmd:"" help:"Put part of a shared account's money toward a goal."`
}

type GoalListCmd struct {
	planFlags
	privacyFlag
}

func (c *GoalListCmd) Run(ctx *runContext) error {
	user, err := c.who(ctx)
	if err != nil {
		return err
	}
	goals, err := ctx.plan.ListGoals(ctx.Context, user, c.HidePrivate)
	return render(ctx, goals, err)
}

type GoalShowCmd struct {
	Name string `arg:"" help:"Goal name."`
	planFlags
	privacyFlag
}

func (c *GoalShowCmd) Run(ctx *runContext) error {
	user, err := c.who(ctx)
	if err != nil {
		return err
	}
	goal, err := ctx.plan.GetGoal(ctx.Context, user, c.Name, c.HidePrivate)
	return render(ctx, goal, err)
}

// goalFields are what add and edit can set. Only the flags given are sent.
type goalFields struct {
	Kind        string   `help:"keep (held) or buy (spent)."`
	Target      string   `help:"All-in target; replaces any parts."`
	Part        []string `sep:"none" placeholder:"NAME=AMOUNT" help:"A piece of the target; repeatable; replaces the target."`
	Spend       string   `help:"For buy goals: funded, or the month it is bought (YYYY-MM)."`
	Advance     string   `placeholder:"AMOUNT@YYYY-MM" help:"Part of the target paid early; 0@ removes it."`
	MonthlyCost string   `help:"What it costs to run each month once bought."`
	Account     *string  `help:"Account it is saved in; empty removes it."`
	Registered  *bool    `negatable:"" help:"The account is a registered one."`
	Private     *bool    `negatable:"" help:"Private goals must not go into shared messages."`
	Priority    *int     `help:"Place in the order, 1 first."`
	BorrowRank  *int     `help:"Order in which it can be borrowed from; 0 never."`
	// PaysShortfall is true for a new goal unless said otherwise.
	PaysShortfall *bool    `help:"Chequing pays what the goal lacks when it is bought. Default true."`
	Before        []string `sep:"none" placeholder:"COST" help:"A planned cost expected before it is bought; repeatable."`
	Confidence    string   `help:"confirmed, assumed or rough."`
	Note          *string  `help:"Note."`
}

func (f goalFields) spec(name string) (map[string]any, error) {
	out := map[string]any{"name": name}
	set := func(key, value string) {
		if value != "" {
			out[key] = value
		}
	}
	set("kind", f.Kind)
	set("monthlyCost", f.MonthlyCost)
	set("confidence", f.Confidence)
	switch {
	case f.Spend == "funded":
		out["spend"] = "funded"
	case f.Spend != "":
		out["spend"], out["spendOn"] = "month", f.Spend
	}
	if len(f.Part) > 0 {
		var parts []map[string]string
		for _, text := range f.Part {
			label, value, ok := strings.Cut(text, "=")
			if !ok {
				return nil, NewCLIError(fmt.Sprintf("--part is NAME=AMOUNT, got %q", text))
			}
			parts = append(parts, map[string]string{"name": label, "amount": value})
		}
		out["parts"] = parts
	} else if f.Target != "" {
		out["parts"] = []map[string]string{{"amount": f.Target}}
	}
	if f.Advance != "" {
		value, month, ok := strings.Cut(f.Advance, "@")
		if !ok {
			return nil, NewCLIError(fmt.Sprintf("--advance is AMOUNT@YYYY-MM, got %q", f.Advance))
		}
		out["advance"] = map[string]string{"amount": value, "on": month}
	}
	for key, value := range map[string]any{"account": f.Account, "note": f.Note} {
		if s := value.(*string); s != nil {
			out[key] = *s
		}
	}
	if f.Registered != nil {
		out["registered"] = *f.Registered
	}
	if f.Private != nil {
		out["private"] = *f.Private
	}
	if f.Priority != nil {
		out["priority"] = *f.Priority
	}
	if f.PaysShortfall != nil {
		out["paysShortfall"] = *f.PaysShortfall
	}
	if f.BorrowRank != nil {
		out["borrowRank"] = *f.BorrowRank
	}
	if f.Before != nil {
		out["before"] = f.Before
	}
	return out, nil
}

func goalRequest(ctx *runContext, flags planFlags, spec map[string]any) (api.PlanGoalRequest, error) {
	user, err := flags.who(ctx)
	if err != nil {
		return api.PlanGoalRequest{}, err
	}
	data, err := json.Marshal(spec)
	return api.PlanGoalRequest{PlanUser: user, Goal: data}, err
}

type GoalAddCmd struct {
	Name string `arg:"" help:"Goal name."`
	goalFields
	planFlags
}

func (c *GoalAddCmd) Run(ctx *runContext) error {
	if c.Kind == "" || (c.Target == "" && len(c.Part) == 0) {
		return NewCLIError("a new goal needs --kind keep|buy and --target AMOUNT (or --part NAME=AMOUNT)")
	}
	fields := c.goalFields
	if fields.Kind == "buy" && fields.Spend == "" {
		fields.Spend = "funded"
	}
	spec, err := fields.spec(c.Name)
	if err != nil {
		return err
	}
	request, err := goalRequest(ctx, c.planFlags, spec)
	if err != nil {
		return err
	}
	changed, err := ctx.plan.AddGoal(ctx.Context, request)
	return render(ctx, changed, err)
}

type GoalEditCmd struct {
	Name     string `arg:"" help:"Goal name."`
	RenameTo string `help:"New name."`
	goalFields
	planFlags
}

func (c *GoalEditCmd) Run(ctx *runContext) error {
	spec, err := c.spec(c.Name)
	if err != nil {
		return err
	}
	if c.RenameTo != "" {
		spec["renameTo"] = c.RenameTo
	}
	if len(spec) == 1 {
		return NewCLIError("nothing to change: give at least one flag, such as --target")
	}
	request, err := goalRequest(ctx, c.planFlags, spec)
	if err != nil {
		return err
	}
	changed, err := ctx.plan.EditGoal(ctx.Context, request)
	return render(ctx, changed, err)
}

type GoalReorderCmd struct {
	Names []string `arg:"" help:"Goal names, first one first."`
	planFlags
}

func (c *GoalReorderCmd) Run(ctx *runContext) error {
	user, err := c.who(ctx)
	if err != nil {
		return err
	}
	changed, err := ctx.plan.OrderGoals(ctx.Context, api.PlanOrderRequest{PlanUser: user, Goals: c.Names})
	return render(ctx, changed, err)
}

type goalName struct {
	Name string `arg:"" help:"Goal name."`
	planFlags
}

func (c goalName) send(ctx *runContext, call func(context.Context, api.PlanGoalNameRequest) (api.PlanChanged, error), request api.PlanGoalNameRequest) error {
	user, err := c.who(ctx)
	if err != nil {
		return err
	}
	request.PlanUser, request.Goal = user, c.Name
	changed, err := call(ctx.Context, request)
	return render(ctx, changed, err)
}

type GoalPauseCmd struct{ goalName }
type GoalResumeCmd struct{ goalName }
type GoalFinishCmd struct{ goalName }
type GoalDeleteCmd struct{ goalName }

func (c *GoalPauseCmd) Run(ctx *runContext) error {
	return c.send(ctx, ctx.plan.SetGoalStatus, api.PlanGoalNameRequest{Status: "paused"})
}

func (c *GoalResumeCmd) Run(ctx *runContext) error {
	return c.send(ctx, ctx.plan.SetGoalStatus, api.PlanGoalNameRequest{Status: "active"})
}

func (c *GoalFinishCmd) Run(ctx *runContext) error {
	return c.send(ctx, ctx.plan.SetGoalStatus, api.PlanGoalNameRequest{Status: "done"})
}

func (c *GoalDeleteCmd) Run(ctx *runContext) error {
	return c.send(ctx, ctx.plan.DeleteGoal, api.PlanGoalNameRequest{})
}

type GoalEarmarkCmd struct {
	goalName
	Amount string `required:"" help:"Amount to add; --amount=-50 takes it back."`
	On     string `placeholder:"YYYY-MM-DD" help:"Day. Default: today."`
	Note   string `help:"Note."`
}

func (c *GoalEarmarkCmd) Run(ctx *runContext) error {
	return c.send(ctx, ctx.plan.EarmarkGoal, api.PlanGoalNameRequest{Amount: c.Amount, On: c.On, Note: c.Note})
}

// ---- changes ----

var changeField = regexp.MustCompile(`(^|\s)(key|amount|percent|month|order|enabled|from)=`)

// parseChange reads "op field=value ...". A value runs to the next field, so
// names may hold spaces.
func parseChange(text string) (map[string]any, error) {
	text = strings.TrimSpace(text)
	op, rest, _ := strings.Cut(text, " ")
	example := `like "salary.raise percent=10 from=2027-03" or "goal.target key=Bike amount=30000"`
	if op == "" || strings.Contains(op, "=") {
		return nil, NewCLIError(fmt.Sprintf("--change starts with the operation, %s; got %q", example, text))
	}
	out := map[string]any{"op": op}
	var found [][]int
	if rest = strings.TrimSpace(rest); rest != "" {
		found = changeField.FindAllStringSubmatchIndex(rest, -1)
		if len(found) == 0 || found[0][0] != 0 {
			return nil, NewCLIError(fmt.Sprintf("--change fields are field=value, %s; got %q", example, text))
		}
	}
	for i, match := range found {
		name, end := rest[match[4]:match[5]], len(rest)
		if i+1 < len(found) {
			end = found[i+1][0]
		}
		value := strings.TrimSpace(rest[match[1]:end])
		switch name {
		case "percent":
			number, err := strconv.ParseFloat(value, 64)
			if err != nil {
				return nil, NewCLIError(fmt.Sprintf("percent must be a number, got %q", value))
			}
			out[name] = number
		case "enabled":
			on, err := strconv.ParseBool(value)
			if err != nil {
				return nil, NewCLIError(fmt.Sprintf("enabled is true or false, got %q", value))
			}
			out[name] = on
		case "order":
			items := []string{}
			for _, item := range strings.Split(value, ",") {
				if item = strings.TrimSpace(item); item != "" {
					items = append(items, item)
				}
			}
			out[name] = items
		default:
			out[name] = value
		}
	}
	return out, nil
}

type changeFlags struct {
	Change []string `sep:"none" placeholder:"'OP FIELD=VALUE ...'" help:"One change to the plan; repeatable. Goals, budget lines and costs go by name."`
	Input  *string  `help:"JSON file of changes (an array, or {\"changes\": [...]}); - reads stdin. Applied before --change."`
}

func readInput(ctx *runContext, path string) ([]byte, error) {
	reader := ctx.stdin
	if path != "-" {
		file, err := os.Open(path)
		if err != nil {
			return nil, NewCLIError("cannot read " + path + ": " + err.Error())
		}
		defer file.Close()
		reader = file
	}
	data, err := io.ReadAll(io.LimitReader(reader, 1<<20))
	if err != nil {
		return nil, NewCLIError("cannot read the input: " + err.Error())
	}
	return data, nil
}

func (f changeFlags) changes(ctx *runContext) (json.RawMessage, error) {
	var out []json.RawMessage
	if f.Input != nil {
		data, err := readInput(ctx, *f.Input)
		if err != nil {
			return nil, err
		}
		if json.Unmarshal(data, &out) != nil {
			var wrapped struct {
				Changes []json.RawMessage `json:"changes"`
			}
			if err := json.Unmarshal(data, &wrapped); err != nil || wrapped.Changes == nil {
				return nil, NewCLIError(`--input must be a JSON array of changes or {"changes": [...]}`)
			}
			out = wrapped.Changes
		}
	}
	for _, text := range f.Change {
		change, err := parseChange(text)
		if err != nil {
			return nil, err
		}
		data, err := json.Marshal(change)
		if err != nil {
			return nil, err
		}
		out = append(out, data)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return json.Marshal(out)
}

// ---- forecast ----

// forecastFlags are shared by the forecast commands and baselines.
type forecastFlags struct {
	planFlags
	privacyFlag
	changeFlags
	Scenario    string `help:"Saved scenario to apply."`
	Months      int    `help:"Months to project. Default 36."`
	From        string `placeholder:"YYYY-MM" help:"First month shown. Default: this month."`
	Corrections string `help:"all or none, for this run only. Default: as stored, all on unless switched off."`
}

func (f forecastFlags) request(ctx *runContext) (api.PlanForecastRequest, error) {
	user, err := f.who(ctx)
	if err != nil {
		return api.PlanForecastRequest{}, err
	}
	changes, err := f.changes(ctx)
	if err != nil {
		return api.PlanForecastRequest{}, err
	}
	if !slices.Contains([]string{"", "all", "none"}, f.Corrections) {
		return api.PlanForecastRequest{}, NewCLIError("--corrections is all or none")
	}
	return api.PlanForecastRequest{
		PlanUser: user, Scenario: f.Scenario, Changes: changes, From: f.From, Months: f.Months,
		Corrections: f.Corrections, HidePrivate: f.HidePrivate,
	}, nil
}

type formatFlag struct {
	Format string `enum:"json,text" default:"json" help:"json or text."`
}

type ForecastCmd struct {
	Show        ForecastShowCmd        `cmd:"" default:"withargs" help:"Project the plan, optionally changed."`
	Compare     ForecastCompareCmd     `cmd:"" help:"The plan beside saved scenarios."`
	Sensitivity ForecastSensitivityCmd `cmd:"" help:"What moves each goal's date, largest first."`
	Changes     ForecastChangesCmd     `cmd:"" help:"The operations --change takes, with an example of each."`
}

type ForecastShowCmd struct {
	forecastFlags
	formatFlag
	Monthly bool `help:"Add one row per month."`
}

func (c *ForecastShowCmd) Run(ctx *runContext) error {
	request, err := c.request(ctx)
	if err != nil {
		return err
	}
	request.Monthly = c.Monthly
	result, err := ctx.plan.Forecast(ctx.Context, request)
	if err != nil {
		return err
	}
	if c.Format == "json" {
		return RenderJSON(ctx.stdout, result)
	}
	_, err = io.WriteString(ctx.stdout, forecastText(result, len(request.Changes) > 0 || request.Scenario != ""))
	return err
}

type ForecastCompareCmd struct {
	Names []string `arg:"" help:"Saved scenario names."`
	forecastFlags
	formatFlag
}

func (c *ForecastCompareCmd) Run(ctx *runContext) error {
	request, err := c.request(ctx)
	if err != nil {
		return err
	}
	result, err := ctx.plan.CompareForecasts(ctx.Context, api.PlanCompareRequest{PlanForecastRequest: request, Scenarios: c.Names})
	if err != nil {
		return err
	}
	if c.Format == "json" {
		return RenderJSON(ctx.stdout, result)
	}
	_, err = io.WriteString(ctx.stdout, comparisonText(result))
	return err
}

type ForecastSensitivityCmd struct {
	forecastFlags
	formatFlag
}

func (c *ForecastSensitivityCmd) Run(ctx *runContext) error {
	request, err := c.request(ctx)
	if err != nil {
		return err
	}
	result, err := ctx.plan.ForecastSensitivity(ctx.Context, request)
	if err != nil {
		return err
	}
	if c.Format == "json" {
		return RenderJSON(ctx.stdout, result)
	}
	against := "current plan"
	if len(request.Changes) > 0 || request.Scenario != "" {
		against = "scenario"
	}
	_, err = io.WriteString(ctx.stdout, sensitivityText(result, against))
	return err
}

// ---- scenarios ----

type ScenariosCmd struct {
	List   ScenarioListCmd   `cmd:"" help:"Saved scenarios; broken ones say why."`
	Show   ScenarioShowCmd   `cmd:"" help:"One scenario."`
	Save   ScenarioSaveCmd   `cmd:"" help:"Save changes under a name, replacing that name."`
	Rename ScenarioRenameCmd `cmd:"" help:"Rename a scenario."`
	Delete ScenarioDeleteCmd `cmd:"" help:"Delete a scenario."`
}

type ScenarioListCmd struct {
	planFlags
	privacyFlag
}

func (c *ScenarioListCmd) Run(ctx *runContext) error {
	user, err := c.who(ctx)
	if err != nil {
		return err
	}
	items, err := ctx.plan.ListScenarios(ctx.Context, user, c.HidePrivate)
	return render(ctx, items, err)
}

type ScenarioShowCmd struct {
	Name string `arg:"" help:"Scenario name."`
	planFlags
	privacyFlag
}

func (c *ScenarioShowCmd) Run(ctx *runContext) error {
	user, err := c.who(ctx)
	if err != nil {
		return err
	}
	items, err := ctx.plan.ListScenarios(ctx.Context, user, c.HidePrivate)
	if err != nil {
		return err
	}
	var names []string
	for _, item := range items {
		if strings.EqualFold(item.Name, c.Name) {
			return RenderJSON(ctx.stdout, item)
		}
		names = append(names, item.Name)
	}
	return NewCLIError(fmt.Sprintf("there is no scenario %q; saved scenarios: %s", c.Name, or(strings.Join(names, ", "), "none")))
}

type ScenarioSaveCmd struct {
	Name string `arg:"" help:"Scenario name."`
	Note string `help:"Note."`
	planFlags
	changeFlags
}

func (c *ScenarioSaveCmd) Run(ctx *runContext) error {
	user, err := c.who(ctx)
	if err != nil {
		return err
	}
	changes, err := c.changes(ctx)
	if err != nil {
		return err
	}
	if changes == nil {
		return NewCLIError("give the changes with --change or --input")
	}
	changed, err := ctx.plan.SaveScenario(ctx.Context, api.PlanScenarioRequest{PlanUser: user, Name: c.Name, Note: c.Note, Changes: changes})
	return render(ctx, changed, err)
}

type ScenarioRenameCmd struct {
	Name string `arg:"" help:"Scenario name."`
	To   string `arg:"" help:"New name."`
	planFlags
}

func (c *ScenarioRenameCmd) Run(ctx *runContext) error {
	user, err := c.who(ctx)
	if err != nil {
		return err
	}
	changed, err := ctx.plan.RenameScenario(ctx.Context, api.PlanScenarioRequest{PlanUser: user, Name: c.Name, RenameTo: c.To})
	return render(ctx, changed, err)
}

type ScenarioDeleteCmd struct {
	Name string `arg:"" help:"Scenario name."`
	planFlags
}

func (c *ScenarioDeleteCmd) Run(ctx *runContext) error {
	user, err := c.who(ctx)
	if err != nil {
		return err
	}
	changed, err := ctx.plan.DeleteScenario(ctx.Context, api.PlanScenarioRequest{PlanUser: user, Name: c.Name})
	return render(ctx, changed, err)
}

// ---- plan ----

type PlanCmd struct {
	Export      PlanExportCmd      `cmd:"" help:"The whole plan as a document apply accepts. It includes private goals: never share it."`
	Show        PlanShowCmd        `cmd:"" help:"The plan as a document, optionally without private goals."`
	Apply       PlanApplyCmd       `cmd:"" help:"Change many things at once from a JSON document; all or nothing."`
	Facts       PlanFactsCmd       `cmd:"" help:"Stored assumptions and your payrolls."`
	Corrections PlanCorrectionsCmd `cmd:"" help:"Switch every correction on (all) or off (none)."`
	Baseline    PlanBaselineCmd    `cmd:"" help:"Saved forecasts to compare reality with."`
	Actuals     PlanActualsCmd     `cmd:"" help:"Planned against actual, month by month."`
}

type PlanApplyCmd struct {
	Input  string `required:"" help:"JSON document; - reads stdin."`
	DryRun bool   `help:"List what would change and keep none of it."`
	planFlags
}

func (c *PlanApplyCmd) Run(ctx *runContext) error {
	user, err := c.who(ctx)
	if err != nil {
		return err
	}
	data, err := readInput(ctx, c.Input)
	if err != nil {
		return err
	}
	if !json.Valid(data) {
		return NewCLIError("the document is not valid JSON")
	}
	changed, err := ctx.plan.ApplyPlan(ctx.Context, api.PlanApplyRequest{PlanUser: user, Document: data, DryRun: c.DryRun})
	return render(ctx, changed, err)
}

type PlanFactsCmd struct{ planFlags }

func (c *PlanFactsCmd) Run(ctx *runContext) error {
	user, err := c.who(ctx)
	if err != nil {
		return err
	}
	facts, err := ctx.plan.GetPlanFacts(ctx.Context, user)
	return render(ctx, facts, err)
}

type PlanCorrectionsCmd struct {
	State string `arg:"" enum:"all,none" help:"all or none."`
	planFlags
}

func (c *PlanCorrectionsCmd) Run(ctx *runContext) error {
	user, err := c.who(ctx)
	if err != nil {
		return err
	}
	changed, err := ctx.plan.SetCorrections(ctx.Context, api.PlanCorrectionsRequest{PlanUser: user, On: c.State == "all"})
	return render(ctx, changed, err)
}

type PlanBaselineCmd struct {
	Save  PlanBaselineSaveCmd  `cmd:"" help:"Keep the current forecast. One is also saved each month, and before the day's first change to the plan."`
	List  PlanBaselineListCmd  `cmd:"" help:"Saved baselines, newest first."`
	Since PlanBaselineSinceCmd `cmd:"" help:"How the forecast moved since a baseline: each goal then and now, and what changed in the plan."`
}

type PlanBaselineSaveCmd struct {
	Name string `help:"Name."`
	forecastFlags
}

func (c *PlanBaselineSaveCmd) Run(ctx *runContext) error {
	request, err := c.request(ctx)
	if err != nil {
		return err
	}
	saved, err := ctx.plan.SaveBaseline(ctx.Context, api.PlanBaselineRequest{PlanForecastRequest: request, Name: c.Name})
	return render(ctx, saved, err)
}

type PlanBaselineListCmd struct {
	planFlags
	privacyFlag
}

func (c *PlanBaselineListCmd) Run(ctx *runContext) error {
	user, err := c.who(ctx)
	if err != nil {
		return err
	}
	items, err := ctx.plan.ListBaselines(ctx.Context, user, c.HidePrivate)
	return render(ctx, items, err)
}

type PlanBaselineSinceCmd struct {
	ID int64 `arg:"" optional:"" help:"Baseline id. Default: the latest."`
	planFlags
	privacyFlag
	formatFlag
}

func (c *PlanBaselineSinceCmd) Run(ctx *runContext) error {
	user, err := c.who(ctx)
	if err != nil {
		return err
	}
	since, err := ctx.plan.SinceBaseline(ctx.Context, user, c.ID, c.HidePrivate)
	if err != nil || c.Format == "json" {
		return render(ctx, since, err)
	}
	return RenderPlanSince(ctx.stdout, since)
}

type PlanActualsCmd struct {
	Baseline int64  `help:"Baseline id. Default: the latest not saved just before a change."`
	Through  string `placeholder:"YYYY-MM" help:"Last month. Default: this month."`
	planFlags
	privacyFlag
}

func (c *PlanActualsCmd) Run(ctx *runContext) error {
	user, err := c.who(ctx)
	if err != nil {
		return err
	}
	rows, err := ctx.plan.PlanActuals(ctx.Context, user, c.Baseline, c.Through, c.HidePrivate)
	return render(ctx, rows, err)
}

type ForecastChangesCmd struct{}

func (c *ForecastChangesCmd) Run(ctx *runContext) error {
	operations, err := ctx.plan.ListPlanOperations(ctx.Context)
	if err != nil {
		return err
	}
	for i := range operations {
		operations[i].Example = example(operations[i])
	}
	return RenderJSON(ctx.stdout, operations)
}

// example writes an operation the way --change takes it, with made-up values.
func example(o api.PlanOperation) string {
	key := "Bike"
	switch {
	case strings.HasPrefix(o.Op, "cost."):
		key = "Groceries"
	case strings.HasPrefix(o.Op, "one_off."):
		key = "Insurance"
	case strings.HasPrefix(o.Op, "refund."):
		key = "Tax refund"
	case strings.HasPrefix(o.Op, "option."):
		key = "inflate_running_costs"
	}
	order := "Bike,Trip"
	if o.Op == "savings.borrow_from" {
		order = "Trip"
	}
	values := map[string]string{
		"key": key, "amount": "30000", "percent": "4", "month": "2027-09", "order": order, "from": "2027-03", "enabled": "true",
	}
	out := o.Op
	for _, field := range slices.Concat(o.Required, o.Optional) {
		out += " " + field + "=" + values[field]
	}
	return out
}

type PlanExportCmd struct{ planFlags }

func (c *PlanExportCmd) Run(ctx *runContext) error {
	user, err := c.who(ctx)
	if err != nil {
		return err
	}
	document, err := ctx.plan.PlanDocument(ctx.Context, user, false)
	return render(ctx, document, err)
}

type PlanShowCmd struct {
	planFlags
	privacyFlag
}

func (c *PlanShowCmd) Run(ctx *runContext) error {
	user, err := c.who(ctx)
	if err != nil {
		return err
	}
	document, err := ctx.plan.PlanDocument(ctx.Context, user, c.HidePrivate)
	return render(ctx, document, err)
}
