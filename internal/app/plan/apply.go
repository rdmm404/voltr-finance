package plan

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
	"rdmm404/voltr-finance/internal/app/patch"
)

// Document describes any part of a plan. Entries are matched by name; what a
// document leaves out stays as it is. Money is in cents.
type Document struct {
	CushionCents    *int64         `json:"cushionCents,omitempty"`
	CompleteThrough cash.Date      `json:"completeThrough,omitempty"`
	Accounts        []AccountSpec  `json:"accounts,omitempty"`
	IncomeSources   []SourceSpec   `json:"incomeSources,omitempty"`
	PlannedCosts    []CostSpec     `json:"plannedCosts,omitempty"`
	Goals           []GoalSpec     `json:"goals,omitempty"`
	Facts           *FactsSpec     `json:"facts,omitempty"`
	Scenarios       []ScenarioSpec `json:"scenarios,omitempty"`
}

// AccountSpec is an account. BalanceCents is what the bank shows: an account's
// first is its opening balance, and a different one later is a check.
type AccountSpec struct {
	Name         string           `json:"name"`
	Kind         cash.AccountKind `json:"kind"`
	PaymentDay   int              `json:"paymentDay,omitempty"` // cards
	BalanceCents *int64           `json:"balanceCents,omitempty"`
}

type SourceSpec struct {
	Name        string         `json:"name"`
	Frequency   cash.Frequency `json:"frequency,omitempty"`
	AnchorOn    cash.Date      `json:"anchorOn,omitempty"`
	SecondDay   int            `json:"secondDay,omitempty"`
	AmountCents int64          `json:"amountCents,omitempty"` // net; left out to set only the payroll
	// Payroll replaces the whole payroll when present.
	Payroll *Payroll `json:"payroll,omitempty"`
}

// CostSpec is a one-off cost, or a bill or subscription when it repeats.
// AmountCents is today's price; an earlier or later one is not in a document.
type CostSpec struct {
	Name              string        `json:"name"`
	Kind              cash.CostKind `json:"kind,omitempty"`
	AmountCents       int64         `json:"amountCents"`
	Varies            bool          `json:"varies,omitempty"`
	FirstDueOn        cash.Date     `json:"firstDueOn"`
	Every             *cash.Every   `json:"every,omitempty"`
	EndsOn            cash.Date     `json:"endsOn,omitempty"`
	CategoryCode      string        `json:"categoryCode,omitempty"`
	HouseholdID       *int64        `json:"householdId,omitempty"`
	PaidFrom          string        `json:"paidFrom,omitempty"` // account; chequing when left out
	StatementNames    []string      `json:"statementNames,omitempty"`
	SaveUp            *bool         `json:"saveUp,omitempty"`
	BudgetMonthOffset int           `json:"budgetMonthOffset,omitempty"`
	Notes             string        `json:"notes,omitempty"`
}

// GoalSpec changes only what it gives. A new goal needs a kind and parts.
type GoalSpec struct {
	Name        string          `json:"name"`
	RenameTo    string          `json:"renameTo,omitempty"`
	Kind        GoalKind        `json:"kind,omitempty"`
	Priority    *int            `json:"priority,omitempty"`
	Parts       []Part          `json:"parts,omitempty"`
	Spend       SpendRule       `json:"spend,omitempty"`
	SpendOn     forecast.Month  `json:"spendOn,omitzero"`
	Advance     *Advance        `json:"advance,omitempty"`
	MonthlyCost *forecast.Cents `json:"monthlyCost,omitempty"`
	// PaysShortfall false leaves what a dated goal lacks out of chequing, as the
	// original page does. A new goal is true.
	PaysShortfall *bool      `json:"paysShortfall,omitempty"`
	Account       *string    `json:"account,omitempty"` // empty removes it
	Registered    *bool      `json:"registered,omitempty"`
	BorrowRank    *int       `json:"borrowRank,omitempty"`
	Private       *bool      `json:"private,omitempty"`
	Status        GoalStatus `json:"status,omitempty"`
	Confidence    Confidence `json:"confidence,omitempty"`
	Note          *string    `json:"note,omitempty"`
	// Before names planned costs expected to be paid before the goal is spent.
	Before      *[]string    `json:"before,omitempty"`
	FollowCosts []FollowSpec `json:"followCosts,omitempty"`
}

type FollowSpec struct {
	Name        string         `json:"name"`
	Amount      forecast.Cents `json:"amount"`
	MonthsAfter int            `json:"monthsAfter"`
	NotBefore   forecast.Month `json:"notBefore,omitzero"`
	Confidence  Confidence     `json:"confidence,omitempty"`
	Note        string         `json:"note,omitempty"`
	// Remove takes away the goal's following cost of this name.
	Remove bool `json:"remove,omitempty"`
}

// FactsSpec replaces each group it gives, except assumptions, which merge by name.
type FactsSpec struct {
	Assumptions []Assumption `json:"assumptions,omitempty"`
	// CorrectionsOff are the corrections to switch off; the rest are on.
	CorrectionsOff *[]string    `json:"correctionsOff,omitempty"`
	Rises          *[]RiseSpec  `json:"rises,omitempty"`
	Rooms          *[]Room      `json:"rooms,omitempty"`
	Limits         *[]YearLimit `json:"limits,omitempty"`
	Refunds        *[]Refund    `json:"refunds,omitempty"`
}

type RiseSpec struct {
	CategoryCode     string     `json:"categoryCode,omitempty"` // empty is everything else
	AnniversaryMonth int        `json:"anniversaryMonth"`
	FirstYear        int        `json:"firstYear"`
	Rates            []RiseRate `json:"rates"`
}

type ScenarioSpec struct {
	Name    string            `json:"name"`
	Note    string            `json:"note,omitempty"`
	Changes []forecast.Change `json:"changes"`
}

var errDryRun = errors.New("dry run")

const sharingWarning = "its members see only the take-home it adds, but may be able to work out the salary from the totals"

// ApplyPlan applies a document as a whole or not at all, and lists what it
// changed. Applying the same document again changes nothing. A dry run lists
// the changes and keeps none.
func (s *Service) ApplyPlan(ctx context.Context, user User, doc Document, dryRun bool) ([]string, error) {
	done := []string{}
	err := s.repo.Atomically(ctx, func(repo Repository, cashRepo cash.Repository) error {
		a := &applying{
			ctx: ctx, user: user, repo: repo, cashRepo: cashRepo, service: s, done: &done,
			cash: cash.NewService(cashRepo, s.now),
		}
		before, err := a.load()
		if err != nil {
			return err
		}
		for _, step := range []func(Document) error{a.accounts, a.sources, a.costs, a.goals, a.facts} {
			if err := step(doc); err != nil {
				return err
			}
		}
		// A scenario is a question about the plan, not a change to it.
		if len(done) > 0 && !dryRun {
			if err := keepBefore(ctx, repo, before); err != nil {
				return err
			}
		}
		if err := a.scenarios(doc); err != nil {
			return err
		}
		if dryRun {
			return errDryRun
		}
		return nil
	})
	if err != nil && !errors.Is(err, errDryRun) {
		return nil, apperrors.Normalize(err)
	}
	return done, nil
}

type applying struct {
	ctx      context.Context
	user     User
	repo     Repository
	cashRepo cash.Repository
	cash     *cash.Service
	service  *Service
	done     *[]string
}

func (a *applying) did(format string, args ...any) {
	*a.done = append(*a.done, fmt.Sprintf(format, args...))
}

func same(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func (a *applying) load() (facts, error) { return load(a.ctx, a.repo, a.user, a.service.now()) }

func (a *applying) accounts(doc Document) error {
	if doc.CushionCents != nil {
		settings, err := a.cash.Settings(a.ctx, a.user.ID)
		if err != nil {
			return err
		}
		if settings.CushionCents != *doc.CushionCents {
			settings.CushionCents = *doc.CushionCents
			if err := a.cash.SaveSettings(a.ctx, a.user.ID, settings); err != nil {
				return err
			}
			a.did("set the chequing floor")
		}
	}
	for _, spec := range doc.Accounts {
		existing, err := a.cash.ListAccounts(a.ctx, a.user.ID)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(existing, func(x cash.Account) bool { return strings.EqualFold(x.Name, spec.Name) })
		var account cash.Account
		if i >= 0 {
			account = existing[i]
			if spec.Kind != "" && spec.Kind != account.Kind {
				return apperrors.Validation("account " + spec.Name + " is already of another kind")
			}
		} else {
			if account, err = a.cash.AddAccount(a.ctx, a.user.ID, cash.AccountInput{Name: spec.Name, Kind: spec.Kind, PaymentDay: spec.PaymentDay}); err != nil {
				return err
			}
			a.did("add account %s", spec.Name)
		}
		if spec.PaymentDay != 0 && spec.PaymentDay != account.PaymentDay {
			if account, err = a.cash.EditAccount(a.ctx, a.user.ID, cash.Ref{ID: account.ID}, cash.AccountPatch{PaymentDay: given(spec.PaymentDay)}); err != nil {
				return err
			}
			a.did("change the payment day of %s", spec.Name)
		}
		if spec.BalanceCents == nil {
			continue
		}
		_, readings, err := a.cash.ListReadings(a.ctx, a.user.ID, cash.Ref{ID: account.ID})
		if err != nil {
			return err
		}
		if len(readings) == 0 || readings[0].AmountCents != *spec.BalanceCents {
			input := []cash.ReadingInput{{Account: cash.Ref{ID: account.ID}, AmountCents: *spec.BalanceCents}}
			results, err := a.cash.CheckAccounts(a.ctx, a.user.ID, input, cash.When{}, "import")
			if err != nil {
				return err
			}
			switch result := results[0]; {
			case result.Kind != cash.Check:
				a.did("record the balance of %s", spec.Name)
			case result.Account.DifferenceCents == 0:
				a.did("check %s with the bank: it agrees", spec.Name)
			default:
				a.did("check %s with the bank: %s differs from what is logged", spec.Name, display(forecast.Cents(result.Account.DifferenceCents)))
			}
		}
	}
	if doc.CompleteThrough != "" {
		checkpoints, err := a.cash.ListCheckpoints(a.ctx, a.user.ID)
		if err != nil {
			return err
		}
		if len(checkpoints) == 0 || checkpoints[0].CompleteThrough != doc.CompleteThrough {
			if err := a.cash.SetCheckpoint(a.ctx, a.user.ID, doc.CompleteThrough); err != nil {
				return err
			}
			a.did("say transactions are complete through %s", doc.CompleteThrough)
		}
	}
	return nil
}

func given[T any](v T) patch.Field[T] { return patch.Set(v) }

func (a *applying) sources(doc Document) error {
	for _, spec := range doc.IncomeSources {
		existing, err := a.cash.ListIncomeSources(a.ctx, a.user.ID)
		if err != nil {
			return err
		}
		i := running(existing, spec.Name, cash.DateOf(a.service.now()), func(x cash.IncomeSource) (string, cash.Date) { return x.Name, x.EndsOn })
		var source cash.IncomeSource
		switch {
		case i < 0 && spec.AmountCents == 0:
			return apperrors.Validation("there is no income source " + spec.Name)
		case i < 0:
			source, err = a.cash.AddIncomeSource(a.ctx, a.user.ID, cash.IncomeSourceInput{
				Name: spec.Name, Frequency: spec.Frequency, AnchorOn: spec.AnchorOn, SecondDay: spec.SecondDay, AmountCents: spec.AmountCents,
			})
			if err != nil {
				return err
			}
			a.did("add income source %s", spec.Name)
		default:
			source = existing[i]
			if spec.AmountCents == 0 {
				break
			}
			if source.Frequency != spec.Frequency || source.AnchorOn != spec.AnchorOn || source.SecondDay != spec.SecondDay || source.AmountCents != spec.AmountCents {
				err = a.cash.EditIncomeSource(a.ctx, a.user.ID, cash.Ref{ID: source.ID}, cash.IncomeSourcePatch{
					Frequency: given(spec.Frequency), AnchorOn: given(spec.AnchorOn), SecondDay: given(spec.SecondDay), AmountCents: given(spec.AmountCents),
				})
				if err != nil {
					return err
				}
				a.did("change income source %s", spec.Name)
			}
		}
		if spec.Payroll != nil {
			if err := a.payroll(source, *spec.Payroll); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *applying) payroll(source cash.IncomeSource, p Payroll) error {
	p.IncomeSourceID, p.UserID = source.ID, a.user.ID
	if p.WithholdingScale == 0 {
		p.WithholdingScale = 1
	}
	ordered(&p)
	switch {
	case len(p.Salary) == 0:
		return apperrors.Validation("a payroll needs a gross salary")
	case p.RetirementPercent < 0 || p.RetirementPercent > 100:
		return apperrors.Validation("the retirement percent is 0 to 100")
	case p.RetirementPercent > 0 && !p.TaxAtSource && p.RefundMonth == 0:
		return apperrors.Validation("say which month the contribution's tax comes back")
	case p.SharedHouseholdID != nil && !slices.Contains(a.user.HouseholdIDs, *p.SharedHouseholdID):
		return apperrors.Validation("you can only share with a household you belong to")
	}
	for i := range p.Salary {
		if !p.Salary[i].EffectiveOn.Valid() || p.Salary[i].Annual <= 0 {
			return apperrors.Validation("each salary needs a date and a positive amount")
		}
		p.Salary[i].Sureness = sure(p.Salary[i].Sureness)
	}
	for i := range p.Deductions {
		p.Deductions[i].Sureness = sure(p.Deductions[i].Sureness)
	}
	for i := range p.YearToDate {
		p.YearToDate[i].Sureness = sure(p.YearToDate[i].Sureness)
	}
	p.Sureness = sure(p.Sureness)

	data, err := a.repo.Load(a.ctx, a.user.ID, nil)
	if err != nil {
		return err
	}
	for _, old := range data.Payrolls {
		// The database may order names differently.
		ordered(&old.Payroll)
		if old.IncomeSourceID == source.ID && same(old.Payroll, p) {
			return nil
		}
	}
	if err := a.repo.SavePayroll(a.ctx, p); err != nil {
		return err
	}
	a.did("set the payroll of %s", source.Name)
	if p.SharedHouseholdID != nil {
		a.did("%s is shared with your household: %s", source.Name, sharingWarning)
	}
	return nil
}

func ordered(p *Payroll) {
	slices.SortFunc(p.Salary, func(x, y SalaryRate) int { return strings.Compare(string(x.EffectiveOn), string(y.EffectiveOn)) })
	slices.SortFunc(p.Match, func(x, y MatchTier) int { return cmp.Compare(x.UpToPercent, y.UpToPercent) })
	slices.SortFunc(p.Deductions, func(x, y Deduction) int { return strings.Compare(x.Name, y.Name) })
	slices.SortFunc(p.YearToDate, func(x, y YearToDate) int { return strings.Compare(string(x.Through), string(y.Through)) })
}

// running finds the record of a name that has not ended, preferring one with no
// end at all. It is -1 if there is none.
func running[T any](items []T, name string, today cash.Date, of func(T) (string, cash.Date)) int {
	found := -1
	for i, item := range items {
		n, ends := of(item)
		if !strings.EqualFold(n, name) || (ends != "" && ends < today) {
			continue
		}
		if ends == "" {
			return i
		}
		found = i
	}
	return found
}

func sure(s Sureness) Sureness {
	if s.Confidence == "" {
		s.Confidence = Confirmed
	}
	return s
}

func (a *applying) costs(doc Document) error {
	for _, spec := range doc.PlannedCosts {
		existing, err := a.cash.ListPlannedCosts(a.ctx, a.user.ID)
		if err != nil {
			return err
		}
		i := running(existing, spec.Name, cash.DateOf(a.service.now()), func(x cash.PlannedCost) (string, cash.Date) { return x.Name, x.EndsOn })
		if i < 0 {
			input := cash.PlannedCostInput{
				Name: spec.Name, Kind: spec.Kind, AmountCents: spec.AmountCents, Varies: spec.Varies, FirstDueOn: spec.FirstDueOn, Every: spec.Every,
				EndsOn: spec.EndsOn, CategoryCode: spec.CategoryCode, HouseholdID: spec.HouseholdID, Statement: spec.StatementNames,
				SaveUp: spec.SaveUp, BudgetMonthOffset: spec.BudgetMonthOffset, Notes: spec.Notes,
			}
			if spec.PaidFrom != "" {
				input.PaidFrom = &cash.Ref{Name: spec.PaidFrom}
			}
			saved, err := a.cash.AddPlannedCost(a.ctx, a.user.ID, input)
			if err != nil {
				return err
			}
			a.did("add %s %s", costWord(saved.PlannedCost), spec.Name)
			a.budgets(saved)
			continue
		}
		cost := existing[i]
		var edit cash.PlannedCostPatch
		changed := false
		if cost.PriceOn(max(cash.DateOf(a.service.now()), cost.FirstDueOn)) != spec.AmountCents {
			edit.AmountCents, changed = given(spec.AmountCents), true
		}
		if cost.FirstDueOn != spec.FirstDueOn {
			edit.FirstDueOn, changed = given(spec.FirstDueOn), true
		}
		if !same(cost.Every, spec.Every) {
			edit.Every, changed = patch.Clear[cash.Every](), true
			if spec.Every != nil {
				edit.Every = given(*spec.Every)
			}
		}
		if spec.Kind != "" && cost.Kind != spec.Kind {
			edit.Kind, changed = given(spec.Kind), true
		}
		if cost.Varies != spec.Varies {
			edit.Varies, changed = given(spec.Varies), true
		}
		if cost.EndsOn != spec.EndsOn {
			edit.EndsOn, changed = given(spec.EndsOn), true
		}
		if !slices.Equal(cost.Statement, spec.StatementNames) && len(cost.Statement)+len(spec.StatementNames) > 0 {
			edit.Statement, changed = given(spec.StatementNames), true
		}
		if !same(cost.SaveUp, spec.SaveUp) {
			edit.SaveUp, changed = patch.Clear[bool](), true
			if spec.SaveUp != nil {
				edit.SaveUp = given(*spec.SaveUp)
			}
		}
		if cost.Notes != spec.Notes {
			edit.Notes, changed = given(spec.Notes), true
		}
		if changed {
			saved, err := a.cash.EditPlannedCost(a.ctx, a.user.ID, cash.Ref{ID: cost.ID}, edit)
			if err != nil {
				return err
			}
			a.did("change %s %s", costWord(saved.PlannedCost), spec.Name)
			a.budgets(saved)
		}
	}
	return nil
}

func costWord(c cash.PlannedCost) string {
	if c.Kind == cash.OneOff {
		return "planned cost"
	}
	return string(c.Kind)
}

// budgets lists the budget lines that followed a payment.
func (a *applying) budgets(saved cash.SavedCost) {
	for _, line := range saved.Budgets {
		a.did("%s in the %s budget for %s goes from %s to %s", line.Line, line.Budget, line.Month[:7],
			display(forecast.Cents(line.BeforeCents)), display(forecast.Cents(line.AfterCents)))
	}
}

func (a *applying) goals(doc Document) error {
	for _, spec := range doc.Goals {
		if err := a.goal(spec); err != nil {
			return err
		}
	}
	if len(doc.Goals) == 0 {
		return nil
	}
	f, err := a.load()
	if err != nil {
		return err
	}
	registered := map[int64]bool{}
	for _, g := range activeGoals(f.data.Goals) {
		if g.AccountID == nil {
			continue
		}
		if was, ok := registered[*g.AccountID]; ok && was != g.Registered {
			return apperrors.Validation("goals saved in one account must agree on whether it is registered: " + g.Name)
		}
		registered[*g.AccountID] = g.Registered
	}
	return nil
}

// keepHeld earmarks an account's money to the goal that had it to itself, when
// another joins: without that, sharing the account would forget what it holds.
// It returns that goal and the amount, or nothing.
func keepHeld(ctx context.Context, repo Repository, f facts, joining Goal) (holder string, held forecast.Cents, err error) {
	if joining.AccountID == nil || joining.Status == Done {
		return "", 0, nil
	}
	var others []Goal
	for _, g := range activeGoals(f.data.Goals) {
		if g.ID != joining.ID && g.AccountID != nil && *g.AccountID == *joining.AccountID {
			others = append(others, g)
		}
	}
	today := cash.DateOf(f.now)
	if len(others) != 1 {
		return "", 0, nil
	}
	if _, marked := earmarked(f, others[0].ID, today); marked {
		return "", 0, nil
	}
	for _, account := range f.snapshot.Accounts {
		if account.ID == *joining.AccountID && account.Balance != nil && account.Balance.AmountCents > 0 {
			held = forecast.Cents(account.Balance.AmountCents)
			err = repo.InsertEarmark(ctx, Earmark{GoalID: others[0].ID, Amount: held, On: today, Note: "held before the account was shared"})
			return others[0].Name, held, err
		}
	}
	return "", 0, nil
}

// joins reports whether a goal enters an account it was not part of.
func joins(before, after Goal) bool {
	return after.AccountID != nil && after.Status != Done &&
		(before.Status == Done || before.AccountID == nil || *before.AccountID != *after.AccountID)
}

func (a *applying) goal(spec GoalSpec) error {
	name := strings.TrimSpace(spec.Name)
	if name == "" {
		return apperrors.Validation("a goal needs a name")
	}
	f, err := a.load()
	if err != nil {
		return err
	}
	named := func(done bool) int {
		return slices.IndexFunc(f.data.Goals, func(g Goal) bool { return strings.EqualFold(g.Name, name) && (g.Status == Done) == done })
	}
	// An unfinished goal comes first; a finished one is reached only by saying so.
	i := named(false)
	if i < 0 && spec.Status == Done {
		i = named(true)
	}
	goal := Goal{Name: name, Status: Active, PaysShortfall: true, Priority: len(activeGoals(f.data.Goals)) + 1}
	if i >= 0 {
		goal = f.data.Goals[i]
	}
	before := goal
	before.Parts = slices.Clone(goal.Parts)

	if spec.RenameTo != "" {
		goal.Name = strings.TrimSpace(spec.RenameTo)
	}
	if spec.Kind != "" {
		goal.Kind = spec.Kind
	}
	if spec.Priority != nil {
		goal.Priority = *spec.Priority
	}
	if spec.Parts != nil {
		goal.Parts = slices.Clone(spec.Parts)
		for i := range goal.Parts {
			goal.Parts[i].Sureness = sure(goal.Parts[i].Sureness)
		}
	}
	if spec.Spend != "" {
		goal.Spend, goal.SpendOn = spec.Spend, forecast.Month{}
	}
	if !spec.SpendOn.IsZero() {
		goal.SpendOn = spec.SpendOn
	}
	if spec.Advance != nil {
		goal.Advance = spec.Advance
		if spec.Advance.Amount == 0 {
			goal.Advance = nil
		}
	}
	if spec.MonthlyCost != nil {
		goal.MonthlyCost = *spec.MonthlyCost
	}
	if spec.PaysShortfall != nil {
		goal.PaysShortfall = *spec.PaysShortfall
	}
	if spec.Account != nil {
		goal.AccountID = nil
		if *spec.Account != "" {
			j := slices.IndexFunc(f.snapshot.Accounts, func(x cash.AccountState) bool { return strings.EqualFold(x.Name, *spec.Account) })
			if j < 0 {
				return apperrors.Validation("there is no account " + *spec.Account)
			}
			id := f.snapshot.Accounts[j].ID
			goal.AccountID = &id
		}
	}
	if spec.Registered != nil {
		goal.Registered = *spec.Registered
	}
	if spec.BorrowRank != nil {
		goal.BorrowRank = spec.BorrowRank
		if *spec.BorrowRank == 0 {
			goal.BorrowRank = nil
		}
	}
	if spec.Private != nil {
		goal.Private = *spec.Private
	}
	if spec.Status != "" {
		goal.Status = spec.Status
	}
	if spec.Confidence != "" {
		goal.Confidence = spec.Confidence
	}
	if spec.Note != nil {
		goal.Note = *spec.Note
	}
	goal.Sureness = sure(goal.Sureness)
	if err := validGoal(goal); err != nil {
		return err
	}
	if i < 0 || !same(before, goal) {
		id, err := a.repo.SaveGoal(a.ctx, a.user.ID, goal)
		if err != nil {
			return err
		}
		if i < 0 {
			a.did("add goal %s", goal.Name)
		} else {
			a.did("change goal %s", goal.Name)
		}
		goal.ID = id
	}
	if joins(before, goal) {
		holder, held, err := keepHeld(a.ctx, a.repo, f, goal)
		if err != nil {
			return err
		}
		if holder != "" {
			a.did("earmarked %s already in the account to %s", display(held), holder)
		}
	}

	if spec.Before != nil {
		var ids, old []int64
		for _, costName := range *spec.Before {
			j := running(f.snapshot.Costs, costName, cash.DateOf(a.service.now()), func(c cash.PlannedCost) (string, cash.Date) { return c.Name, c.EndsOn })
			if j < 0 {
				return apperrors.Validation("there is no planned cost " + costName)
			}
			ids = append(ids, f.snapshot.Costs[j].ID)
		}
		slices.Sort(ids)
		for _, p := range f.data.Prerequisites {
			if p.GoalID == goal.ID {
				old = append(old, p.PlannedCostID)
			}
		}
		if !slices.Equal(ids, old) {
			if err := a.repo.SetPrerequisites(a.ctx, goal.ID, ids); err != nil {
				return err
			}
			a.did("set the costs expected before %s", goal.Name)
		}
	}
	for _, follow := range spec.FollowCosts {
		if follow.Remove {
			i := slices.IndexFunc(f.data.FollowCosts, func(c FollowCost) bool {
				return c.GoalID == goal.ID && strings.EqualFold(c.Name, strings.TrimSpace(follow.Name))
			})
			if i < 0 {
				continue
			}
			if err := a.repo.DeleteFollowCost(a.ctx, a.user.ID, f.data.FollowCosts[i].ID); err != nil {
				return err
			}
			a.did("removed the cost %s that followed %s", f.data.FollowCosts[i].Name, goal.Name)
			continue
		}
		cost := FollowCost{
			GoalID: goal.ID, Name: strings.TrimSpace(follow.Name), Amount: follow.Amount, MonthsAfter: follow.MonthsAfter,
			NotBefore: follow.NotBefore, Sureness: sure(Sureness{Confidence: follow.Confidence, Note: follow.Note}),
		}
		if cost.Name == "" || cost.Amount <= 0 || cost.MonthsAfter < 0 {
			return apperrors.Validation("a following cost needs a name, an amount and months that are not negative")
		}
		j := slices.IndexFunc(f.data.FollowCosts, func(c FollowCost) bool { return c.GoalID == goal.ID && strings.EqualFold(c.Name, cost.Name) })
		if j >= 0 {
			cost.ID = f.data.FollowCosts[j].ID
			if same(cost, f.data.FollowCosts[j]) {
				continue
			}
		}
		if _, err := a.repo.SaveFollowCost(a.ctx, a.user.ID, cost); err != nil {
			return err
		}
		a.did("set the cost %s that follows %s", cost.Name, goal.Name)
	}
	return nil
}

func validGoal(g Goal) error {
	switch {
	case g.Kind != Keep && g.Kind != Buy:
		return apperrors.Validation("goal kind is keep or buy")
	case len(g.Parts) == 0:
		return apperrors.Validation("a goal needs a target")
	case g.Status != Active && g.Status != Paused && g.Status != Done:
		return apperrors.Validation("status is active, paused or done")
	case g.Kind == Keep && (g.Spend != "" || !g.SpendOn.IsZero() || g.Advance != nil || g.MonthlyCost != 0):
		return apperrors.Validation("a goal that is kept is never spent")
	case g.Kind == Buy && g.Spend != WhenFunded && g.Spend != InMonth:
		return apperrors.Validation("say whether to spend when funded or in a month")
	case (g.Spend == InMonth) != !g.SpendOn.IsZero():
		return apperrors.Validation("a month goes with spending in a month")
	case g.MonthlyCost < 0 || (g.Advance != nil && (g.Advance.Amount <= 0 || g.Advance.On.IsZero())):
		return apperrors.Validation("amounts cannot be negative and an advance needs its month")
	}
	for _, p := range g.Parts {
		if p.Amount < 0 {
			return apperrors.Validation("amounts cannot be negative")
		}
	}
	return nil
}

func (a *applying) facts(doc Document) error {
	spec := doc.Facts
	if spec == nil {
		return nil
	}
	data, err := a.repo.Load(a.ctx, a.user.ID, nil)
	if err != nil {
		return err
	}
	next := data.Facts
	next.Assumptions = slices.Clone(next.Assumptions)
	var changed []string

	for _, item := range spec.Assumptions {
		item.Sureness = sure(item.Sureness)
		i := slices.IndexFunc(next.Assumptions, func(x Assumption) bool { return x.Name == item.Name })
		switch {
		case item.Value < 0:
			return apperrors.Validation("assumptions cannot be negative")
		case i < 0:
			next.Assumptions = append(next.Assumptions, item)
		case same(next.Assumptions[i], item):
			continue
		default:
			next.Assumptions[i] = item
		}
		changed = append(changed, "assumption "+string(item.Name))
	}
	// replace swaps a group for the given one when they differ.
	note := func(name string, old, new any) {
		if !same(old, new) {
			changed = append(changed, name)
		}
	}
	if spec.CorrectionsOff != nil {
		names := slices.Sorted(slices.Values(*spec.CorrectionsOff))
		for _, name := range names {
			if !slices.Contains(correctionNames, name) {
				return apperrors.Validation("there is no correction " + name)
			}
		}
		old := slices.Sorted(slices.Values(next.CorrectionsOff))
		if !slices.Equal(old, names) {
			changed = append(changed, "corrections")
		}
		next.CorrectionsOff = names
	}
	if spec.Rises != nil {
		var rises []Rise
		for _, r := range *spec.Rises {
			rise := Rise{AnniversaryMonth: r.AnniversaryMonth, FirstYear: r.FirstYear}
			if r.CategoryCode != "" {
				id, err := a.cashRepo.ResolveCategory(a.ctx, nil, r.CategoryCode)
				if err != nil {
					return err
				}
				rise.CategoryID = &id
			}
			for _, rate := range r.Rates {
				rate.Sureness = sure(rate.Sureness)
				rise.Rates = append(rise.Rates, rate)
			}
			rises = append(rises, rise)
		}
		old := slices.Clone(next.Rises)
		for i := range old {
			old[i].ID = 0
		}
		order := func(x, y Rise) int { return int(value(x.CategoryID) - value(y.CategoryID)) }
		slices.SortFunc(old, order)
		slices.SortFunc(rises, order)
		note("yearly rises", old, rises)
		next.Rises = rises
	}
	if spec.Rooms != nil {
		rooms := slices.Clone(*spec.Rooms)
		for i := range rooms {
			rooms[i].Sureness = sure(rooms[i].Sureness)
		}
		slices.SortFunc(rooms, func(x, y Room) int { return strings.Compare(string(y.AsOf), string(x.AsOf)) })
		note("registered room", next.Rooms, rooms)
		next.Rooms = rooms
	}
	if spec.Limits != nil {
		limits := slices.Clone(*spec.Limits)
		for i := range limits {
			limits[i].Sureness = sure(limits[i].Sureness)
		}
		slices.SortFunc(limits, func(x, y YearLimit) int { return x.Year - y.Year })
		note("registered limits", next.Limits, limits)
		next.Limits = limits
	}
	if spec.Refunds != nil {
		var refunds []Refund
		for _, r := range *spec.Refunds {
			r.Sureness = sure(r.Sureness)
			r.ID = 0
			if i := slices.IndexFunc(next.Refunds, func(x Refund) bool { return strings.EqualFold(x.Name, r.Name) }); i >= 0 {
				r.ID = next.Refunds[i].ID
			}
			refunds = append(refunds, r)
		}
		old := slices.Clone(next.Refunds)
		order := func(x, y Refund) int { return strings.Compare(x.Name, y.Name) }
		slices.SortFunc(old, order)
		slices.SortFunc(refunds, order)
		note("refunds", old, refunds)
		next.Refunds = refunds
	}
	if len(changed) == 0 {
		return nil
	}
	if err := a.repo.SaveFacts(a.ctx, a.user.ID, next); err != nil {
		return err
	}
	for _, name := range changed {
		a.did("set %s", name)
	}
	return nil
}

func value(id *int64) int64 {
	if id == nil {
		return 0
	}
	return *id
}

func (a *applying) scenarios(doc Document) error {
	if len(doc.Scenarios) == 0 {
		return nil
	}
	f, err := a.load()
	if err != nil {
		return err
	}
	base, err := build(f, forecast.Month{}, 0, StoredCorrections, false)
	if err != nil {
		return err
	}
	cat := catalog{data: f.data, costs: f.snapshot.Costs, input: base.input}
	for _, spec := range doc.Scenarios {
		item := Scenario{Name: strings.TrimSpace(spec.Name), Note: spec.Note}
		if item.Name == "" {
			return apperrors.Validation("a scenario needs a name")
		}
		if item.Changes, err = cat.resolve(spec.Changes); err != nil {
			return apperrors.Validation("scenario " + item.Name + ": " + apperrors.MessageOf(err))
		}
		if item.Changes == nil {
			item.Changes = []forecast.Change{}
		}
		if _, _, reason := cat.check(item); reason != "" {
			return apperrors.Validation("scenario " + item.Name + ": " + reason)
		}
		old, err := findScenario(f.data.Scenarios, item.Name)
		if err == nil {
			item.ID = old.ID
			if same(old, item) {
				continue
			}
		}
		if _, err := a.repo.SaveScenario(a.ctx, a.user.ID, item); err != nil {
			return err
		}
		if item.ID == 0 {
			a.did("add scenario %s", item.Name)
		} else {
			a.did("change scenario %s", item.Name)
		}
	}
	return nil
}
