package cli

import (
	"strconv"
	"strings"

	"rdmm404/voltr-finance/internal/api"
)

type sourceFlag struct {
	Source string `help:"Pay source name or ID; needed only when there is more than one."`
}

func editPayroll(ctx *runContext, user userFlag, source sourceFlag, input api.UpdatePayrollRequest) error {
	userID, err := ctx.user(user)
	if err != nil {
		return err
	}
	sourceID, err := ctx.resolvePaySourceID(userID, source.Source, true)
	if err != nil {
		return err
	}
	payroll, err := ctx.cash.UpdatePayroll(ctx.Context, userID, sourceID, input)
	return render(ctx, payroll, err)
}

// ---- salary ----

type SalaryCmd struct {
	List   PayrollShowCmd  `cmd:"" help:"List the salaries, with the rest of the payroll."`
	Set    SalarySetCmd    `cmd:"" help:"Set the salary from a day on. A raise may be set ahead of time."`
	Remove SalaryRemoveCmd `cmd:"" help:"Remove a salary."`
}

type SalarySetCmd struct {
	userFlag
	sourceFlag
	Annual string `arg:"" help:"Yearly gross."`
	From   string `required:"" placeholder:"YYYY-MM-DD" help:"The first day it counts."`
	Note   string `help:"Why it changed."`
}

func (c *SalarySetCmd) Run(ctx *runContext) error {
	return editPayroll(ctx, c.userFlag, c.sourceFlag, api.UpdatePayrollRequest{Salaries: []api.SalaryRate{{EffectiveOn: c.From, Annual: c.Annual, Note: c.Note}}})
}

type SalaryRemoveCmd struct {
	userFlag
	sourceFlag
	From string `arg:"" help:"The day it starts (YYYY-MM-DD)."`
}

func (c *SalaryRemoveCmd) Run(ctx *runContext) error {
	return editPayroll(ctx, c.userFlag, c.sourceFlag, api.UpdatePayrollRequest{RemoveSalaries: []string{c.From}})
}

// ---- payroll ----

type PayrollCmd struct {
	Show      PayrollShowCmd  `cmd:"" help:"Show the payroll and how the next pay is worked out."`
	Set       PayrollSetCmd   `cmd:"" help:"Change retirement savings or how tax is withheld."`
	Deduction DeductionCmd    `cmd:"" help:"Fixed amounts taken from every pay."`
	Match     PayrollMatchCmd `cmd:"" help:"Set what the employer adds to retirement savings. It does not change take-home."`
}

type PayrollShowCmd struct {
	userFlag
	sourceFlag
}

func (c *PayrollShowCmd) Run(ctx *runContext) error {
	userID, err := ctx.user(c.userFlag)
	if err != nil {
		return err
	}
	sourceID, err := ctx.resolvePaySourceID(userID, c.Source, true)
	if err != nil {
		return err
	}
	payroll, err := ctx.cash.GetPayroll(ctx.Context, userID, sourceID)
	return render(ctx, payroll, err)
}

type PayrollSetCmd struct {
	userFlag
	sourceFlag
	RetirementPercent *float64 `help:"Percent of gross that goes to the RRSP from each pay."`
	RetirementFrom    *string  `placeholder:"YYYY-MM" help:"The first month it does. Empty is always."`
	TaxAtSource       *bool    `negatable:"" help:"Those savings lower the income tax of each pay."`
	WithholdingScale  *float64 `help:"Income tax on the payslip divided by the tax worked out here. 1 changes nothing."`
	Note              *string  `help:"Anything worth remembering."`
}

func (c *PayrollSetCmd) Run(ctx *runContext) error {
	if c.RetirementPercent == nil && c.RetirementFrom == nil && c.TaxAtSource == nil && c.WithholdingScale == nil && c.Note == nil {
		return NewCLIError("give at least one of --retirement-percent, --retirement-from, --tax-at-source, --withholding-scale or --note")
	}
	return editPayroll(ctx, c.userFlag, c.sourceFlag, api.UpdatePayrollRequest{
		RetirementPercent: c.RetirementPercent, RetirementFrom: c.RetirementFrom, TaxAtSource: c.TaxAtSource,
		WithholdingScale: c.WithholdingScale, Note: c.Note,
	})
}

type DeductionCmd struct {
	Set    DeductionSetCmd    `cmd:"" help:"Add a deduction, or change its amount."`
	Remove DeductionRemoveCmd `cmd:"" help:"Remove a deduction."`
}

type DeductionSetCmd struct {
	userFlag
	sourceFlag
	Name   string `arg:"" help:"Such as Insurance."`
	PerPay string `arg:"" name:"amount" help:"Amount taken after tax from every pay."`
	Note   string `help:"Anything worth remembering."`
}

func (c *DeductionSetCmd) Run(ctx *runContext) error {
	return editPayroll(ctx, c.userFlag, c.sourceFlag, api.UpdatePayrollRequest{Deductions: []api.PayDeduction{{Name: c.Name, PerPay: c.PerPay, Note: c.Note}}})
}

type DeductionRemoveCmd struct {
	userFlag
	sourceFlag
	Name string `arg:"" help:"Its name."`
}

func (c *DeductionRemoveCmd) Run(ctx *runContext) error {
	return editPayroll(ctx, c.userFlag, c.sourceFlag, api.UpdatePayrollRequest{RemoveDeductions: []string{c.Name}})
}

type PayrollMatchCmd struct {
	userFlag
	sourceFlag
	Tiers []string `arg:"" optional:"" name:"percent=rate" help:"In order: 3=1 5=0.5 matches the first 3% of gross in full, and half of the next 2%."`
	None  bool     `help:"The employer adds nothing."`
}

func (c *PayrollMatchCmd) Run(ctx *runContext) error {
	if c.None == (len(c.Tiers) > 0) {
		return NewCLIError("give the tiers like 3=1 5=0.5, or --none")
	}
	tiers := []api.MatchTier{}
	for _, tier := range c.Tiers {
		percent, rate, _ := strings.Cut(tier, "=")
		p, err := strconv.ParseFloat(percent, 64)
		r, rateErr := strconv.ParseFloat(rate, 64)
		if err != nil || rateErr != nil {
			return NewCLIError("a tier is percent=rate like 3=1, got " + tier)
		}
		tiers = append(tiers, api.MatchTier{UpToPercent: p, Rate: r})
	}
	return editPayroll(ctx, c.userFlag, c.sourceFlag, api.UpdatePayrollRequest{Match: &tiers})
}
