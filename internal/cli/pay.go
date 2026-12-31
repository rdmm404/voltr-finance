package cli

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"rdmm404/voltr-finance/internal/api"
)

type PayCmd struct {
	Sources  PaySourcesCmd  `cmd:"" help:"Manage pay sources."`
	Rules    PayRulesCmd    `cmd:"" help:"Manage set-aside rules."`
	List     PayListCmd     `cmd:"" help:"List paydays."`
	Load     PayLoadCmd     `cmd:"" help:"Load a payroll calendar."`
	Receive  PayReceiveCmd  `cmd:"" help:"Record that a pay landed."`
	Undo     PayUndoCmd     `cmd:"" help:"Undo receiving a pay."`
	Waiting  PayWaitingCmd  `cmd:"" help:"Say a due pay has not landed yet, as of now."`
	SetAside PaySetAsideCmd `cmd:"" help:"Choose what is set aside from one pay."`
	Moved    PayMovedCmd    `cmd:"" help:"Log the transfer that took a set-aside out of chequing."`
}

const sourceHelp = "Pay source name; needed only when there is more than one."

// markFlags keep a day apart from an exact instant: a day alone leaves it open
// whether a balance read that same day already includes it.
type markFlags struct {
	On string `xor:"when" placeholder:"YYYY-MM-DD" help:"The day it happened, when the time is unknown."`
	At string `xor:"when" placeholder:"RFC3339" help:"The exact time it happened. Default with neither: today."`
}

func instant(flag, value string) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return nil, NewCLIError(fmt.Sprintf("%s must be RFC3339 like 2026-01-31T14:30:00-05:00, got %q", flag, value))
	}
	return &parsed, nil
}

// ---- sources ----

type PaySourcesCmd struct {
	List PaySourceListCmd `cmd:"" help:"List pay sources."`
	Add  PaySourceAddCmd  `cmd:"" help:"Add a pay source."`
	Edit PaySourceEditCmd `cmd:"" help:"Change a pay source."`
	End  PaySourceEndCmd  `cmd:"" help:"Stop a pay source after its last payday."`
}

type PaySourceListCmd struct{ userFlag }

func (c *PaySourceListCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	sources, err := ctx.cash.ListPaySources(ctx.Context, userID)
	return render(ctx, sources, err)
}

type PaySourceAddCmd struct {
	userFlag
	Name      string `arg:"" help:"Source name."`
	Frequency string `required:"" enum:"weekly,biweekly,semimonthly,monthly" help:"weekly, biweekly, semimonthly or monthly."`
	Anchor    string `required:"" placeholder:"YYYY-MM-DD" help:"One real payday."`
	Amount    string `required:"" help:"Expected net pay."`
	SecondDay int    `help:"Semimonthly only: the other day of the month."`
}

func (c *PaySourceAddCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	source, err := ctx.cash.CreatePaySource(ctx.Context, api.CreatePaySourceRequest{
		UserID: userID, Name: c.Name, Frequency: c.Frequency, AnchorOn: c.Anchor, SecondDay: c.SecondDay, Amount: c.Amount,
	})
	return render(ctx, source, err)
}

type PaySourceEditCmd struct {
	userFlag
	Source    string  `arg:"" help:"Current name."`
	Name      *string `help:"New name."`
	Frequency *string `help:"weekly, biweekly, semimonthly or monthly."`
	Anchor    *string `placeholder:"YYYY-MM-DD" help:"One real payday."`
	Amount    *string `help:"Expected net pay."`
	SecondDay *int    `help:"Semimonthly only: the other day of the month."`
}

func (c *PaySourceEditCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	source, err := ctx.cash.UpdatePaySource(ctx.Context, api.UpdatePaySourceRequest{
		UserID: userID, Source: c.Source, Name: c.Name, Frequency: c.Frequency, AnchorOn: c.Anchor, SecondDay: c.SecondDay, Amount: c.Amount,
	})
	return render(ctx, source, err)
}

type PaySourceEndCmd struct {
	userFlag
	Source string `arg:"" help:"Source name."`
	Last   string `required:"" placeholder:"YYYY-MM-DD" help:"The last payday."`
}

func (c *PaySourceEndCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	source, err := ctx.cash.EndPaySource(ctx.Context, api.EndPaySourceRequest{UserID: userID, Source: c.Source, LastPayOn: c.Last})
	return render(ctx, source, err)
}

// ---- rules ----

type PayRulesCmd struct {
	List PayRuleListCmd `cmd:"" help:"List set-aside rules."`
	Add  PayRuleAddCmd  `cmd:"" help:"Set money aside from pay."`
	End  PayRuleEndCmd  `cmd:"" help:"Stop a rule after a day."`
}

type PayRuleListCmd struct {
	userFlag
	Source string `help:"Pay source name; needed only when there is more than one."`
}

func (c *PayRuleListCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	rules, err := ctx.cash.ListPayRules(ctx.Context, userID, c.Source)
	return render(ctx, rules, err)
}

type PayRuleAddCmd struct {
	userFlag
	Source     string  `help:"Pay source name; needed only when there is more than one."`
	PayOfMonth *int    `help:"Only this pay of the month (1-5). Default: every pay."`
	Amount     *string `xor:"amount" help:"Amount from each matching pay."`
	Whole      bool    `xor:"amount" help:"The whole pay."`
	From       string  `placeholder:"YYYY-MM-DD" help:"First day it applies. Default: today."`
	Until      string  `placeholder:"YYYY-MM-DD" help:"Last day it applies."`
}

func (c *PayRuleAddCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	if c.Amount == nil && !c.Whole {
		return NewCLIError("say how much: --amount X, or --whole for the whole pay")
	}
	rule, err := ctx.cash.CreatePayRule(ctx.Context, api.CreatePayRuleRequest{
		UserID: userID, Source: c.Source, PayOfMonth: c.PayOfMonth, Amount: c.Amount, WholePay: c.Whole, StartsOn: c.From, EndsOn: c.Until,
	})
	return render(ctx, rule, err)
}

type PayRuleEndCmd struct {
	userFlag
	ID   int64  `arg:"" help:"Rule id from 'pay rules list'."`
	Last string `required:"" placeholder:"YYYY-MM-DD" help:"Last day it applies."`
}

func (c *PayRuleEndCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	ended, err := ctx.cash.EndPayRule(ctx.Context, api.EndPayRuleRequest{UserID: userID, RuleID: c.ID, EndsOn: c.Last})
	return render(ctx, ended, err)
}

// ---- paydays ----

type PayListCmd struct {
	userFlag
	Source string `help:"Only this pay source."`
	From   string `placeholder:"YYYY-MM-DD" help:"Default: the start of this month."`
	To     string `placeholder:"YYYY-MM-DD" help:"Default: 60 days ahead."`
}

func (c *PayListCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	pays, err := ctx.cash.ListPays(ctx.Context, api.ListPaysQuery{UserID: userID, Source: c.Source, From: c.From, To: c.To})
	return render(ctx, pays, err)
}

type PayLoadCmd struct {
	userFlag
	Source string  `help:"Pay source name; needed only when there is more than one."`
	Input  *string `help:"JSON or CSV file (date, optional amount). Default: stdin."`
}

func (c *PayLoadCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	reader := ctx.stdin
	if c.Input != nil {
		file, err := os.Open(*c.Input)
		if err != nil {
			return NewCLIError(err.Error())
		}
		defer file.Close()
		reader = file
	}
	pays, err := parseSchedule(reader)
	if err != nil {
		return NewCLIError("cannot read the schedule: " + err.Error() + `. Give lines like 2026-01-15,1234.56 (amount optional) or JSON {"pays":[{"date":"2026-01-15","amount":"1234.56"}]}`)
	}
	loaded, err := ctx.cash.LoadPaySchedule(ctx.Context, api.LoadPayScheduleRequest{UserID: userID, Source: c.Source, Pays: pays})
	return render(ctx, loaded, err)
}

// parseSchedule reads JSON (an array, or an object with "pays") or two-column CSV.
func parseSchedule(reader io.Reader) ([]api.ScheduledPay, error) {
	data, err := io.ReadAll(io.LimitReader(reader, 1<<20))
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff"))
	var pays []api.ScheduledPay
	switch {
	case text == "":
		return nil, errors.New("the input is empty")
	case text[0] == '[' || text[0] == '{':
		var wrapped struct {
			Pays []api.ScheduledPay `json:"pays"`
		}
		var target any = &wrapped
		if text[0] == '[' {
			target = &wrapped.Pays
		}
		decoder := json.NewDecoder(strings.NewReader(text))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(target); err != nil {
			return nil, err
		}
		if _, err := decoder.Token(); err != io.EOF {
			return nil, errors.New("there is something after the JSON")
		}
		pays = wrapped.Pays
	default:
		records := csv.NewReader(strings.NewReader(text))
		records.FieldsPerRecord = -1
		records.TrimLeadingSpace = true
		rows, err := records.ReadAll()
		if err != nil {
			return nil, err
		}
		for i, row := range rows {
			if i == 0 && strings.EqualFold(strings.TrimSpace(row[0]), "date") {
				continue
			}
			if len(row) > 2 {
				return nil, fmt.Errorf("line %d has more than two columns; write amounts without commas", i+1)
			}
			pay := api.ScheduledPay{Date: strings.TrimSpace(row[0])}
			if len(row) == 2 && strings.TrimSpace(row[1]) != "" {
				amount := strings.TrimSpace(row[1])
				pay.Amount = &amount
			}
			pays = append(pays, pay)
		}
	}
	if len(pays) == 0 {
		return nil, errors.New("there are no pays in it")
	}
	return pays, nil
}

type PayReceiveCmd struct {
	userFlag
	markFlags
	PayOn  string `arg:"" name:"date" help:"The payday it was for (YYYY-MM-DD)."`
	Amount string `required:"" help:"Net amount that landed."`
	Source string `help:"Pay source name; needed only when there is more than one."`
}

func (c *PayReceiveCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	at, err := instant("--at", c.At)
	if err != nil {
		return err
	}
	pay, err := ctx.cash.ReceivePay(ctx.Context, api.ReceivePayRequest{
		UserID: userID, Source: c.Source, PayOn: c.PayOn, Amount: c.Amount, On: c.On, At: at,
	})
	return render(ctx, pay, err)
}

type PayUndoCmd struct {
	userFlag
	PayOn  string `arg:"" name:"date" help:"The payday (YYYY-MM-DD)."`
	Source string `help:"Pay source name; needed only when there is more than one."`
}

func (c *PayUndoCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	pay, err := ctx.cash.UndoReceivePay(ctx.Context, api.PayRequest{UserID: userID, Source: c.Source, PayOn: c.PayOn})
	return render(ctx, pay, err)
}

type PayWaitingCmd struct {
	userFlag
	PayOn  string `arg:"" name:"date" help:"The payday that is due (YYYY-MM-DD)."`
	Source string `help:"Pay source name; needed only when there is more than one."`
}

func (c *PayWaitingCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	pay, err := ctx.cash.WaitForPay(ctx.Context, api.PayRequest{UserID: userID, Source: c.Source, PayOn: c.PayOn})
	return render(ctx, pay, err)
}

type PaySetAsideCmd struct {
	userFlag
	PayOn   string  `arg:"" name:"date" help:"The payday (YYYY-MM-DD)."`
	Amount  *string `xor:"choice" help:"Amount set aside from this pay."`
	None    bool    `xor:"choice" help:"Nothing this time."`
	UseRule bool    `xor:"choice" help:"Go back to what the rules say."`
	Source  string  `help:"Pay source name; needed only when there is more than one."`
}

func (c *PaySetAsideCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	request := api.SetAsideRequest{UserID: userID, Source: c.Source, PayOn: c.PayOn, Amount: c.Amount, UseRule: c.UseRule}
	switch {
	case c.None:
		zero := "0"
		request.Amount = &zero
	case c.Amount == nil && !c.UseRule:
		return NewCLIError("say what to set aside: --amount X, --none or --use-rule")
	}
	pay, err := ctx.cash.ChooseSetAside(ctx.Context, request)
	return render(ctx, pay, err)
}

type PayMovedCmd struct {
	userFlag
	markFlags
	PayOn  string `arg:"" name:"date" help:"The payday the money was set aside from (YYYY-MM-DD)."`
	To     string `help:"Account it went to; needed only when there is more than one it could be."`
	Undo   bool   `help:"Say it has not moved after all, deleting the transfer."`
	Source string `help:"Pay source name; needed only when there is more than one."`
}

func (c *PayMovedCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	at, err := instant("--at", c.At)
	if err != nil {
		return err
	}
	pay, err := ctx.cash.MarkSetAsideMoved(ctx.Context, api.SetAsideMovedRequest{
		UserID: userID, Source: c.Source, PayOn: c.PayOn, To: c.To, On: c.On, At: at, Undo: c.Undo,
	})
	return render(ctx, pay, err)
}
