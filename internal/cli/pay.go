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
	Sources PaySourcesCmd `cmd:"" help:"Manage pay sources."`
	Payroll PayrollCmd    `cmd:"" help:"What a job holds back: retirement savings, deductions and tax."`
	Salary  SalaryCmd     `cmd:"" help:"Yearly salary, with raises."`
	List    PayListCmd    `cmd:"" help:"List paydays."`
	Load    PayLoadCmd    `cmd:"" help:"Load a payroll calendar."`
	Receive PayReceiveCmd `cmd:"" help:"Record that a pay landed."`
	Undo    PayUndoCmd    `cmd:"" help:"Undo receiving a pay."`
	Waiting PayWaitingCmd `cmd:"" help:"Say a due pay has not landed yet, as of now."`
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
	Name      string  `arg:"" help:"Source name."`
	Frequency string  `required:"" enum:"weekly,biweekly,semimonthly,monthly" help:"weekly, biweekly, semimonthly or monthly."`
	Anchor    string  `required:"" placeholder:"YYYY-MM-DD" help:"One real payday."`
	Salary    *string `xor:"pay" required:"" help:"Yearly gross salary. Take-home is worked out from it."`
	Net       *string `xor:"pay" required:"" help:"Take-home of each pay, when the salary is not known."`
	SecondDay int     `help:"Semimonthly only: the other day of the month."`
}

func (c *PaySourceAddCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	source, err := ctx.cash.CreatePaySource(ctx.Context, userID, api.CreatePaySourceRequest{
		Name: c.Name, Frequency: c.Frequency, AnchorOn: c.Anchor, SecondDay: c.SecondDay, Salary: c.Salary, FixedNet: c.Net,
	})
	return render(ctx, source, err)
}

type PaySourceEditCmd struct {
	userFlag
	Source    string  `arg:"" help:"Current name or ID."`
	Name      *string `help:"New name."`
	Frequency *string `help:"weekly, biweekly, semimonthly or monthly."`
	Anchor    *string `placeholder:"YYYY-MM-DD" help:"One real payday."`
	Net       *string `help:"Take-home of each pay, used while there is no salary. Empty removes it."`
	SecondDay *int    `help:"Semimonthly only: the other day of the month."`
}

func (c *PaySourceEditCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	sourceID, err := ctx.resolvePaySourceID(userID, c.Source, false)
	if err != nil {
		return err
	}
	source, err := ctx.cash.UpdatePaySource(ctx.Context, userID, sourceID, api.UpdatePaySourceRequest{
		Name: c.Name, Frequency: c.Frequency, AnchorOn: c.Anchor, SecondDay: c.SecondDay, FixedNet: c.Net,
	})
	return render(ctx, source, err)
}

type PaySourceEndCmd struct {
	userFlag
	Source string `arg:"" help:"Source name or ID."`
	Last   string `required:"" placeholder:"YYYY-MM-DD" help:"The last payday."`
}

func (c *PaySourceEndCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	sourceID, err := ctx.resolvePaySourceID(userID, c.Source, false)
	if err != nil {
		return err
	}
	source, err := ctx.cash.EndPaySource(ctx.Context, userID, sourceID, api.EndPaySourceRequest{LastPayOn: c.Last})
	return render(ctx, source, err)
}

// ---- paydays ----

type PayListCmd struct {
	userFlag
	Source string `help:"Only this pay source (name or ID)."`
	From   string `placeholder:"YYYY-MM-DD" help:"Default: the start of this month."`
	To     string `placeholder:"YYYY-MM-DD" help:"Default: 60 days ahead."`
}

func (c *PayListCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	var sourceID *int64
	if c.Source != "" {
		id, err := ctx.resolvePaySourceID(userID, c.Source, false)
		if err != nil {
			return err
		}
		sourceID = &id
	}
	pays, err := ctx.cash.ListPays(ctx.Context, api.ListPaysQuery{UserID: userID, PaySourceID: sourceID, From: c.From, To: c.To})
	return render(ctx, pays, err)
}

type PayLoadCmd struct {
	userFlag
	Source string  `help:"Pay source name or ID; needed only when there is more than one."`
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
	sourceID, err := ctx.resolvePaySourceID(userID, c.Source, true)
	if err != nil {
		return err
	}
	loaded, err := ctx.cash.LoadPaySchedule(ctx.Context, userID, sourceID, api.LoadPayScheduleRequest{Pays: pays})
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
	PayOn  string  `arg:"" name:"date" help:"The payday it was for (YYYY-MM-DD)."`
	Amount string  `required:"" help:"Net amount that landed."`
	Gross  *string `help:"Gross on the payslip. Default: what the salary gives."`
	Source string  `help:"Pay source name; needed only when there is more than one."`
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
	sourceID, err := ctx.resolvePaySourceID(userID, c.Source, true)
	if err != nil {
		return err
	}
	pay, err := ctx.cash.ReceivePay(ctx.Context, userID, sourceID, c.PayOn, api.ReceivePayRequest{
		Amount: c.Amount, Gross: c.Gross, On: c.On, At: at,
	})
	return render(ctx, pay, err)
}

type PayUndoCmd struct {
	userFlag
	PayOn  string `arg:"" name:"date" help:"The payday (YYYY-MM-DD)."`
	Source string `help:"Pay source name or ID; needed only when there is more than one."`
}

func (c *PayUndoCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	sourceID, err := ctx.resolvePaySourceID(userID, c.Source, true)
	if err != nil {
		return err
	}
	pay, err := ctx.cash.UndoReceivePay(ctx.Context, userID, sourceID, c.PayOn)
	return render(ctx, pay, err)
}

type PayWaitingCmd struct {
	userFlag
	PayOn  string `arg:"" name:"date" help:"The payday that is due (YYYY-MM-DD)."`
	Source string `help:"Pay source name or ID; needed only when there is more than one."`
}

func (c *PayWaitingCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	sourceID, err := ctx.resolvePaySourceID(userID, c.Source, true)
	if err != nil {
		return err
	}
	pay, err := ctx.cash.WaitForPay(ctx.Context, userID, sourceID, c.PayOn)
	return render(ctx, pay, err)
}
