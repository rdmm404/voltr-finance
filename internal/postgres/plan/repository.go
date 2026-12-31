// Package plan is the PostgreSQL adapter for the plan.
package plan

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"rdmm404/voltr-finance/internal/app/cash"
	"rdmm404/voltr-finance/internal/app/forecast"
	appplan "rdmm404/voltr-finance/internal/app/plan"
	"rdmm404/voltr-finance/internal/database/sqlc"
	"rdmm404/voltr-finance/internal/postgres"
	cashpostgres "rdmm404/voltr-finance/internal/postgres/cash"
)

type Repository struct{ db cashpostgres.DB }

func NewRepository(db cashpostgres.DB) *Repository { return &Repository{db: db} }

var _ appplan.Repository = (*Repository)(nil)

func (r *Repository) queries() *sqlc.Queries { return sqlc.New(r.db) }

func (r *Repository) Cash() cash.Repository { return cashpostgres.NewRepository(r.db) }

func (r *Repository) Atomically(ctx context.Context, fn func(appplan.Repository, cash.Repository) error) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return mapError(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit
	if err := fn(&Repository{db: tx}, cashpostgres.NewRepository(tx)); err != nil {
		return err
	}
	return mapError(tx.Commit(ctx))
}

func mapError(err error) error {
	return postgres.MapError(err, postgres.ErrorMapping{
		NotFoundCode: appplan.CodeNotFound, NotFoundMessage: "not found",
		ConflictCode: appplan.CodeConflict, ConflictMessage: "that conflicts with what is already recorded",
	})
}

func found(rows int64, err error) error {
	if err == nil && rows == 0 {
		err = pgx.ErrNoRows
	}
	return mapError(err)
}

// ---- conversions ----

// read collects the first conversion error across many rows.
type read struct{ err error }

func (r *read) scaled(n pgtype.Numeric, places int32) float64 {
	if !n.Valid {
		return 0
	}
	f, err := n.Float64Value()
	if r.err == nil {
		r.err = err
	}
	scale := math.Pow(10, float64(places))
	return math.Round(f.Float64*scale) / scale
}

func (r *read) money(n pgtype.Numeric) forecast.Cents {
	return forecast.Cents(math.Round(r.scaled(n, 2) * 100))
}

func (r *read) rate(n pgtype.Numeric) float64 { return r.scaled(n, 6) }

func decimal(value float64, places int32) pgtype.Numeric {
	return pgtype.Numeric{Int: big.NewInt(int64(math.Round(value * math.Pow(10, float64(places))))), Exp: -places, Valid: true}
}

func money(c forecast.Cents) pgtype.Numeric {
	return pgtype.Numeric{Int: big.NewInt(int64(c)), Exp: -2, Valid: true}
}

// optionalMoney stores zero as NULL.
func optionalMoney(c forecast.Cents) pgtype.Numeric {
	if c == 0 {
		return pgtype.Numeric{}
	}
	return money(c)
}

func date(d cash.Date) pgtype.Date { return pgtype.Date{Time: d.Time(), Valid: d != ""} }

func day(d pgtype.Date) cash.Date {
	if !d.Valid {
		return ""
	}
	return cash.Date(d.Time.Format(time.DateOnly))
}

func monthDate(m forecast.Month) pgtype.Date {
	return pgtype.Date{Time: time.Date(m.Year, m.Month, 1, 0, 0, 0, 0, time.UTC), Valid: !m.IsZero()}
}

func month(d pgtype.Date) forecast.Month {
	if !d.Valid {
		return forecast.Month{}
	}
	return forecast.MonthOf(d.Time)
}

func sureness(confidence, note string) appplan.Sureness {
	return appplan.Sureness{Confidence: appplan.Confidence(confidence), Note: note}
}

func confidence(s appplan.Sureness) string {
	if s.Confidence == "" {
		return string(appplan.Confirmed)
	}
	return string(s.Confidence)
}

func optionalInt16(v int) *int16 {
	if v == 0 {
		return nil
	}
	x := int16(v)
	return &x
}

// ---- load ----

func (r *Repository) Load(ctx context.Context, userID int64, householdIDs []int64) (appplan.Data, error) {
	var data appplan.Data
	var x read
	err := errors.Join(r.loadGoals(ctx, userID, &data, &x), r.loadPayrolls(ctx, userID, householdIDs, &data, &x), r.loadFacts(ctx, userID, &data, &x))
	if err == nil {
		err = r.loadScenarios(ctx, userID, &data)
	}
	if err == nil {
		err = x.err
	}
	return data, mapError(err)
}

func (r *Repository) loadGoals(ctx context.Context, userID int64, data *appplan.Data, x *read) error {
	q := r.queries()
	goals, err := q.ListGoals(ctx, userID)
	if err != nil {
		return err
	}
	parts, err := q.ListGoalParts(ctx, userID)
	if err != nil {
		return err
	}
	for _, g := range goals {
		goal := appplan.Goal{
			ID: g.ID, UserID: g.UserID, Name: g.Name, Kind: appplan.GoalKind(g.Kind), Priority: int(g.Priority),
			SpendOn: month(g.SpendOn), MonthlyCost: x.money(g.MonthlyCost), PaysShortfall: g.PaysShortfall,
			AccountID: g.AccountID, Registered: g.Registered, Private: g.Private, Status: appplan.GoalStatus(g.Status),
			Sureness: sureness(g.Confidence, g.Note),
		}
		if g.SpendRule != nil {
			goal.Spend = appplan.SpendRule(*g.SpendRule)
		}
		if g.AdvanceAmount.Valid {
			goal.Advance = &appplan.Advance{Amount: x.money(g.AdvanceAmount), On: month(g.AdvanceOn)}
		}
		if g.BorrowRank != nil {
			rank := int(*g.BorrowRank)
			goal.BorrowRank = &rank
		}
		for _, p := range parts {
			if p.GoalID == g.ID {
				goal.Parts = append(goal.Parts, appplan.Part{Name: p.Name, Amount: x.money(p.Amount), Sureness: sureness(p.Confidence, p.Note)})
			}
		}
		data.Goals = append(data.Goals, goal)
	}
	earmarks, err := q.ListGoalEarmarks(ctx, userID)
	if err != nil {
		return err
	}
	for _, e := range earmarks {
		data.Earmarks = append(data.Earmarks, appplan.Earmark{ID: e.ID, GoalID: e.GoalID, Amount: x.money(e.Amount), On: day(e.EffectiveOn), Note: e.Note})
	}
	follow, err := q.ListGoalFollowCosts(ctx, userID)
	if err != nil {
		return err
	}
	for _, f := range follow {
		data.FollowCosts = append(data.FollowCosts, appplan.FollowCost{
			ID: f.ID, GoalID: f.GoalID, Name: f.Name, Amount: x.money(f.Amount), MonthsAfter: int(f.MonthsAfter),
			NotBefore: month(f.NotBefore), Sureness: sureness(f.Confidence, f.Note),
		})
	}
	prerequisites, err := q.ListGoalPrerequisites(ctx, userID)
	if err != nil {
		return err
	}
	for _, p := range prerequisites {
		data.Prerequisites = append(data.Prerequisites, appplan.Prerequisite{GoalID: p.GoalID, PlannedCostID: p.PlannedCostID})
	}
	return nil
}

func (r *Repository) loadPayrolls(ctx context.Context, userID int64, householdIDs []int64, data *appplan.Data, x *read) error {
	q := r.queries()
	if householdIDs == nil {
		householdIDs = []int64{}
	}
	rows, err := q.ListVisiblePayrolls(ctx, sqlc.ListVisiblePayrollsParams{UserID: userID, HouseholdIds: householdIDs})
	if err != nil {
		return err
	}
	ids := []int64{}
	for _, row := range rows {
		ids = append(ids, row.Payroll.IncomeSourceID)
	}
	rates, err := q.ListSalaryRates(ctx, ids)
	if err != nil {
		return err
	}
	tiers, err := q.ListMatchTiers(ctx, ids)
	if err != nil {
		return err
	}
	deductions, err := q.ListPayDeductions(ctx, ids)
	if err != nil {
		return err
	}
	totals, err := q.ListPayrollYearToDate(ctx, ids)
	if err != nil {
		return err
	}
	for _, row := range rows {
		p, s := row.Payroll, row.IncomeSource
		out := appplan.SourcePayroll{
			Payroll: appplan.Payroll{
				IncomeSourceID: p.IncomeSourceID, UserID: s.UserID,
				RetirementPercent: x.rate(p.RetirementPercent), RetirementFrom: month(p.RetirementFrom), TaxAtSource: p.TaxAtSource,
				WithholdingScale: x.rate(p.WithholdingScale), SharedHouseholdID: p.SharedHouseholdID,
				Sureness: sureness(p.Confidence, p.Note),
			},
			Source: appplan.PaySource{Name: s.Name, Frequency: cash.Frequency(s.Pattern), AnchorOn: day(s.AnchorOn), EndsOn: day(s.EndsOn)},
		}
		if p.RefundMonth != nil {
			out.RefundMonth = int(*p.RefundMonth)
		}
		if s.SecondDay != nil {
			out.Source.SecondDay = int(*s.SecondDay)
		}
		id := p.IncomeSourceID
		for _, v := range rates {
			if v.IncomeSourceID == id {
				out.Salary = append(out.Salary, appplan.SalaryRate{EffectiveOn: day(v.EffectiveOn), Annual: x.money(v.Annual), Sureness: sureness(v.Confidence, v.Note)})
			}
		}
		for _, v := range tiers {
			if v.IncomeSourceID == id {
				out.Match = append(out.Match, appplan.MatchTier{UpToPercent: x.rate(v.UpToPercent), Rate: x.rate(v.Rate)})
			}
		}
		for _, v := range deductions {
			if v.IncomeSourceID == id {
				out.Deductions = append(out.Deductions, appplan.Deduction{Name: v.Name, PerPay: x.money(v.PerPay), Sureness: sureness(v.Confidence, v.Note)})
			}
		}
		for _, v := range totals {
			if v.IncomeSourceID == id {
				out.YearToDate = append(out.YearToDate, appplan.YearToDate{
					Through: day(v.ThroughOn), Sureness: sureness(v.Confidence, v.Note),
					YearToDate: forecast.YearToDate{
						Gross: x.money(v.Gross), CPP: x.money(v.Cpp), CPP2: x.money(v.Cpp2), EI: x.money(v.Ei),
						RetirementContributions: x.money(v.Retirement), TaxSaved: x.money(v.TaxSaved), LastYearTaxSaved: x.money(v.LastYearTaxSaved),
					},
				})
			}
		}
		data.Payrolls = append(data.Payrolls, out)
	}
	return nil
}

func (r *Repository) loadFacts(ctx context.Context, userID int64, data *appplan.Data, x *read) error {
	q := r.queries()
	f := &data.Facts
	assumptions, err := q.ListPlanAssumptions(ctx, userID)
	if err != nil {
		return err
	}
	for _, a := range assumptions {
		f.Assumptions = append(f.Assumptions, appplan.Assumption{Name: appplan.AssumptionName(a.Name), Value: x.scaled(a.Value, 4), Sureness: sureness(a.Confidence, a.Note)})
	}
	if f.CorrectionsOff, err = q.ListPlanCorrectionsOff(ctx, userID); err != nil {
		return err
	}
	rises, err := q.ListSpendingRises(ctx, userID)
	if err != nil {
		return err
	}
	rates, err := q.ListSpendingRiseRates(ctx, userID)
	if err != nil {
		return err
	}
	for _, v := range rises {
		rise := appplan.Rise{ID: v.ID, CategoryID: v.CategoryID, AnniversaryMonth: int(v.AnniversaryMonth), FirstYear: int(v.FirstYear)}
		for _, rate := range rates {
			if rate.SpendingRiseID == v.ID {
				rise.Rates = append(rise.Rates, appplan.RiseRate{FromYear: int(rate.FromYear), Percent: x.rate(rate.Percent), Sureness: sureness(rate.Confidence, rate.Note)})
			}
		}
		f.Rises = append(f.Rises, rise)
	}
	rooms, err := q.ListRegisteredRooms(ctx, userID)
	if err != nil {
		return err
	}
	for _, v := range rooms {
		f.Rooms = append(f.Rooms, appplan.Room{AsOf: day(v.AsOf), Amount: x.money(v.Amount), WithdrawnThisYear: x.money(v.WithdrawnThisYear), Sureness: sureness(v.Confidence, v.Note)})
	}
	limits, err := q.ListRegisteredLimits(ctx, userID)
	if err != nil {
		return err
	}
	for _, v := range limits {
		f.Limits = append(f.Limits, appplan.YearLimit{Year: int(v.Year), Amount: x.money(v.Amount), Sureness: sureness(v.Confidence, v.Note)})
	}
	refunds, err := q.ListYearlyRefunds(ctx, userID)
	if err != nil {
		return err
	}
	for _, v := range refunds {
		f.Refunds = append(f.Refunds, appplan.Refund{ID: v.ID, Name: v.Name, Month: int(v.Month), Amount: x.money(v.Amount), PhaseOut: x.money(v.PhaseOut), Sureness: sureness(v.Confidence, v.Note)})
	}
	return nil
}

func (r *Repository) loadScenarios(ctx context.Context, userID int64, data *appplan.Data) error {
	rows, err := r.queries().ListScenarios(ctx, userID)
	if err != nil {
		return err
	}
	for _, row := range rows {
		s := appplan.Scenario{ID: row.ID, Name: row.Name, Note: row.Note}
		// A row that no longer parses marks its own scenario, not the list.
		if s.Changes, err = forecast.ParseChanges(row.Changes); err != nil {
			s.Changes, s.Broken = []forecast.Change{}, "its stored changes can no longer be read"
		}
		data.Scenarios = append(data.Scenarios, s)
	}
	return nil
}

// ---- writes ----

func (r *Repository) SaveGoal(ctx context.Context, userID int64, g appplan.Goal) (int64, error) {
	q := r.queries()
	p := sqlc.InsertGoalParams{
		UserID: userID, Name: g.Name, Kind: string(g.Kind), Priority: int32(g.Priority), SpendOn: monthDate(g.SpendOn),
		MonthlyCost: money(g.MonthlyCost), PaysShortfall: g.PaysShortfall, AccountID: g.AccountID, Registered: g.Registered,
		Private: g.Private, Status: string(g.Status), Confidence: confidence(g.Sureness), Note: g.Note,
	}
	if g.Spend != "" {
		rule := string(g.Spend)
		p.SpendRule = &rule
	}
	if g.Advance != nil {
		p.AdvanceAmount, p.AdvanceOn = money(g.Advance.Amount), monthDate(g.Advance.On)
	}
	if g.BorrowRank != nil {
		rank := int16(*g.BorrowRank)
		p.BorrowRank = &rank
	}
	id := g.ID
	var err error
	if id == 0 {
		id, err = q.InsertGoal(ctx, p)
	} else {
		err = found(q.UpdateGoal(ctx, sqlc.UpdateGoalParams{
			ID: id, UserID: userID, Name: p.Name, Kind: p.Kind, Priority: p.Priority, SpendRule: p.SpendRule, SpendOn: p.SpendOn,
			AdvanceAmount: p.AdvanceAmount, AdvanceOn: p.AdvanceOn, MonthlyCost: p.MonthlyCost, PaysShortfall: p.PaysShortfall,
			AccountID: p.AccountID, Registered: p.Registered, BorrowRank: p.BorrowRank, Private: p.Private, Status: p.Status,
			Confidence: p.Confidence, Note: p.Note,
		}))
	}
	if err != nil {
		return 0, mapError(err)
	}
	if err := q.DeleteGoalParts(ctx, id); err != nil {
		return 0, mapError(err)
	}
	for i, part := range g.Parts {
		if err := q.InsertGoalPart(ctx, sqlc.InsertGoalPartParams{
			GoalID: id, Position: int16(i), Name: part.Name, Amount: money(part.Amount), Confidence: confidence(part.Sureness), Note: part.Note,
		}); err != nil {
			return 0, mapError(err)
		}
	}
	return id, nil
}

func (r *Repository) DeleteGoal(ctx context.Context, userID, goalID int64) error {
	return found(r.queries().DeleteGoal(ctx, sqlc.DeleteGoalParams{ID: goalID, UserID: userID}))
}

func (r *Repository) LockGoal(ctx context.Context, userID, goalID int64) error {
	_, err := r.queries().LockGoal(ctx, sqlc.LockGoalParams{ID: goalID, UserID: userID})
	return mapError(err)
}

func (r *Repository) InsertEarmark(ctx context.Context, e appplan.Earmark) error {
	return mapError(r.queries().InsertGoalEarmark(ctx, sqlc.InsertGoalEarmarkParams{GoalID: e.GoalID, Amount: money(e.Amount), EffectiveOn: date(e.On), Note: e.Note}))
}

func (r *Repository) SaveFollowCost(ctx context.Context, userID int64, c appplan.FollowCost) (int64, error) {
	id, err := r.queries().UpsertGoalFollowCost(ctx, sqlc.UpsertGoalFollowCostParams{
		UserID: userID, GoalID: c.GoalID, Name: c.Name, Amount: money(c.Amount), MonthsAfter: int32(c.MonthsAfter),
		NotBefore: monthDate(c.NotBefore), Confidence: confidence(c.Sureness), Note: c.Note,
	})
	return id, mapError(err)
}

func (r *Repository) DeleteFollowCost(ctx context.Context, userID, id int64) error {
	return found(r.queries().DeleteGoalFollowCost(ctx, sqlc.DeleteGoalFollowCostParams{ID: id, UserID: userID}))
}

func (r *Repository) SetPrerequisites(ctx context.Context, goalID int64, costIDs []int64) error {
	q := r.queries()
	if err := q.DeleteGoalPrerequisites(ctx, goalID); err != nil {
		return mapError(err)
	}
	for _, id := range costIDs {
		if err := q.InsertGoalPrerequisite(ctx, sqlc.InsertGoalPrerequisiteParams{GoalID: goalID, PlannedCostID: id}); err != nil {
			return mapError(err)
		}
	}
	return nil
}

func (r *Repository) SavePayroll(ctx context.Context, p appplan.Payroll) error {
	q := r.queries()
	id := p.IncomeSourceID
	scale := p.WithholdingScale
	if scale == 0 {
		scale = 1
	}
	err := q.UpsertPayroll(ctx, sqlc.UpsertPayrollParams{
		IncomeSourceID: id, RetirementPercent: decimal(p.RetirementPercent, 2), RetirementFrom: monthDate(p.RetirementFrom),
		TaxAtSource: p.TaxAtSource, RefundMonth: optionalInt16(p.RefundMonth), WithholdingScale: decimal(scale, 6),
		SharedHouseholdID: p.SharedHouseholdID, Confidence: confidence(p.Sureness), Note: p.Note,
	})
	if err == nil {
		err = errors.Join(q.DeleteSalaryRates(ctx, id), q.DeleteMatchTiers(ctx, id), q.DeletePayDeductions(ctx, id), q.DeletePayrollYearToDate(ctx, id))
	}
	for _, v := range p.Salary {
		if err == nil {
			err = q.InsertSalaryRate(ctx, sqlc.InsertSalaryRateParams{IncomeSourceID: id, EffectiveOn: date(v.EffectiveOn), Annual: money(v.Annual), Confidence: confidence(v.Sureness), Note: v.Note})
		}
	}
	for _, v := range p.Match {
		if err == nil {
			err = q.InsertMatchTier(ctx, sqlc.InsertMatchTierParams{IncomeSourceID: id, UpToPercent: decimal(v.UpToPercent, 2), Rate: decimal(v.Rate, 4)})
		}
	}
	for _, v := range p.Deductions {
		if err == nil {
			err = q.InsertPayDeduction(ctx, sqlc.InsertPayDeductionParams{IncomeSourceID: id, Name: v.Name, PerPay: money(v.PerPay), Confidence: confidence(v.Sureness), Note: v.Note})
		}
	}
	for _, v := range p.YearToDate {
		if err == nil {
			err = q.InsertPayrollYearToDate(ctx, sqlc.InsertPayrollYearToDateParams{
				IncomeSourceID: id, ThroughOn: date(v.Through), Gross: money(v.Gross), Cpp: money(v.CPP), Cpp2: money(v.CPP2), Ei: money(v.EI),
				Retirement: money(v.RetirementContributions), TaxSaved: money(v.TaxSaved), LastYearTaxSaved: money(v.LastYearTaxSaved),
				Confidence: confidence(v.Sureness), Note: v.Note,
			})
		}
	}
	return mapError(err)
}

func (r *Repository) SaveFacts(ctx context.Context, userID int64, f appplan.Facts) error {
	q := r.queries()
	err := errors.Join(q.DeletePlanAssumptions(ctx, userID), q.DeletePlanCorrectionsOff(ctx, userID), q.DeleteSpendingRises(ctx, userID),
		q.DeleteRegisteredRooms(ctx, userID), q.DeleteRegisteredLimits(ctx, userID))
	for _, a := range f.Assumptions {
		if err == nil {
			err = q.InsertPlanAssumption(ctx, sqlc.InsertPlanAssumptionParams{UserID: userID, Name: string(a.Name), Value: decimal(a.Value, 4), Confidence: confidence(a.Sureness), Note: a.Note})
		}
	}
	for _, name := range f.CorrectionsOff {
		if err == nil {
			err = q.InsertPlanCorrectionOff(ctx, sqlc.InsertPlanCorrectionOffParams{UserID: userID, Name: name})
		}
	}
	for _, rise := range f.Rises {
		var id int64
		if err == nil {
			id, err = q.InsertSpendingRise(ctx, sqlc.InsertSpendingRiseParams{UserID: userID, CategoryID: rise.CategoryID, AnniversaryMonth: int16(rise.AnniversaryMonth), FirstYear: int32(rise.FirstYear)})
		}
		for _, v := range rise.Rates {
			if err == nil {
				err = q.InsertSpendingRiseRate(ctx, sqlc.InsertSpendingRiseRateParams{SpendingRiseID: id, FromYear: int32(v.FromYear), Percent: decimal(v.Percent, 3), Confidence: confidence(v.Sureness), Note: v.Note})
			}
		}
	}
	for _, v := range f.Rooms {
		if err == nil {
			err = q.InsertRegisteredRoom(ctx, sqlc.InsertRegisteredRoomParams{UserID: userID, AsOf: date(v.AsOf), Amount: money(v.Amount), WithdrawnThisYear: money(v.WithdrawnThisYear), Confidence: confidence(v.Sureness), Note: v.Note})
		}
	}
	for _, v := range f.Limits {
		if err == nil {
			err = q.InsertRegisteredLimit(ctx, sqlc.InsertRegisteredLimitParams{UserID: userID, Year: int32(v.Year), Amount: money(v.Amount), Confidence: confidence(v.Sureness), Note: v.Note})
		}
	}
	if err != nil {
		return mapError(err)
	}

	// Refunds keep their ids, which scenarios refer to.
	existing, err := q.ListYearlyRefunds(ctx, userID)
	if err != nil {
		return mapError(err)
	}
	kept := map[int64]bool{}
	for _, v := range f.Refunds {
		id, err := q.UpsertYearlyRefund(ctx, sqlc.UpsertYearlyRefundParams{
			UserID: userID, Name: v.Name, Month: int16(v.Month), Amount: money(v.Amount), PhaseOut: optionalMoney(v.PhaseOut),
			Confidence: confidence(v.Sureness), Note: v.Note,
		})
		if err != nil {
			return mapError(err)
		}
		kept[id] = true
	}
	for _, row := range existing {
		if !kept[row.ID] {
			if err := q.DeleteYearlyRefund(ctx, sqlc.DeleteYearlyRefundParams{ID: row.ID, UserID: userID}); err != nil {
				return mapError(err)
			}
		}
	}
	return nil
}

func (r *Repository) SaveScenario(ctx context.Context, userID int64, s appplan.Scenario) (int64, error) {
	changes, err := json.Marshal(s.Changes)
	if err != nil {
		return 0, mapError(err)
	}
	if s.ID == 0 {
		id, err := r.queries().InsertScenario(ctx, sqlc.InsertScenarioParams{UserID: userID, Name: s.Name, Note: s.Note, Changes: changes})
		return id, mapError(err)
	}
	return s.ID, found(r.queries().UpdateScenario(ctx, sqlc.UpdateScenarioParams{ID: s.ID, UserID: userID, Name: s.Name, Note: s.Note, Changes: changes}))
}

func (r *Repository) DeleteScenario(ctx context.Context, userID, id int64) error {
	return found(r.queries().DeleteScenario(ctx, sqlc.DeleteScenarioParams{ID: id, UserID: userID}))
}

func (r *Repository) SaveBaseline(ctx context.Context, userID int64, b appplan.Baseline) (int64, error) {
	q := r.queries()
	inputs, err := json.Marshal(b.Inputs)
	if err != nil {
		return 0, mapError(err)
	}
	id, err := q.InsertPlanSnapshot(ctx, sqlc.InsertPlanSnapshotParams{
		UserID: userID, Name: b.Name, Origin: string(b.Origin), Rough: b.Rough, TakenOn: date(b.TakenOn), Inputs: inputs,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil // another request saved the automatic one first
	}
	if err != nil {
		return 0, mapError(err)
	}
	for _, o := range b.Goals {
		if err := q.InsertPlanSnapshotOutcome(ctx, sqlc.InsertPlanSnapshotOutcomeParams{
			PlanSnapshotID: id, GoalID: o.GoalID, Name: o.Name, Private: o.Private, Target: money(o.Target),
			FundedMonth: monthDate(o.FundedMonth), SpentMonth: monthDate(o.SpentMonth), Shortfall: money(o.Shortfall),
		}); err != nil {
			return 0, mapError(err)
		}
	}
	for _, m := range b.Months {
		target := pgtype.Numeric{}
		if m.SavingsTarget != nil {
			target = money(*m.SavingsTarget)
		}
		if err := q.InsertPlanSnapshotMonth(ctx, sqlc.InsertPlanSnapshotMonthParams{
			PlanSnapshotID: id, Month: monthDate(m.Month), TakeHome: money(m.TakeHome), Spending: money(m.Spending),
			Chequing: money(m.Chequing), Saved: money(m.Saved), SavingsTarget: target,
		}); err != nil {
			return 0, mapError(err)
		}
		for goalID, balance := range m.Goals {
			if err := q.InsertPlanSnapshotGoal(ctx, sqlc.InsertPlanSnapshotGoalParams{PlanSnapshotID: id, Month: monthDate(m.Month), GoalID: goalID, Balance: money(balance)}); err != nil {
				return 0, mapError(err)
			}
		}
	}
	return id, nil
}

func (r *Repository) ListBaselines(ctx context.Context, userID int64) ([]appplan.Baseline, error) {
	q := r.queries()
	rows, err := q.ListPlanSnapshots(ctx, userID)
	if err != nil {
		return nil, mapError(err)
	}
	var x read
	out := []appplan.Baseline{}
	for _, row := range rows {
		b := appplan.Baseline{ID: row.ID, Name: row.Name, Origin: appplan.Origin(row.Origin), Rough: row.Rough, TakenOn: day(row.TakenOn), Goals: []appplan.Outcome{}}
		if err := json.Unmarshal(row.Inputs, &b.Inputs); err != nil {
			return nil, mapError(err)
		}
		months, err := q.ListPlanSnapshotMonths(ctx, row.ID)
		if err != nil {
			return nil, mapError(err)
		}
		goals, err := q.ListPlanSnapshotGoals(ctx, row.ID)
		if err != nil {
			return nil, mapError(err)
		}
		for _, m := range months {
			item := appplan.BaselineMonth{
				Month: month(m.Month), TakeHome: x.money(m.TakeHome), Spending: x.money(m.Spending),
				Chequing: x.money(m.Chequing), Saved: x.money(m.Saved), Goals: map[int64]forecast.Cents{},
			}
			if m.SavingsTarget.Valid {
				target := x.money(m.SavingsTarget)
				item.SavingsTarget = &target
			}
			for _, g := range goals {
				if month(g.Month) == item.Month {
					item.Goals[g.GoalID] = x.money(g.Balance)
				}
			}
			b.Months = append(b.Months, item)
		}
		results, err := q.ListPlanSnapshotOutcomes(ctx, row.ID)
		if err != nil {
			return nil, mapError(err)
		}
		for _, o := range results {
			b.Goals = append(b.Goals, appplan.Outcome{
				GoalID: o.GoalID, Name: o.Name, Private: o.Private, Target: x.money(o.Target),
				FundedMonth: month(o.FundedMonth), SpentMonth: month(o.SpentMonth), Shortfall: x.money(o.Shortfall),
			})
		}
		out = append(out, b)
	}
	return out, mapError(x.err)
}

func (r *Repository) HasBaseline(ctx context.Context, userID int64, origin appplan.Origin, since cash.Date) (bool, error) {
	has, err := r.queries().HasPlanSnapshot(ctx, sqlc.HasPlanSnapshotParams{UserID: userID, Origin: string(origin), Since: date(since)})
	return has, mapError(err)
}

func (r *Repository) Users(ctx context.Context) ([]appplan.User, error) {
	rows, err := r.queries().ListPlanUsers(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]appplan.User, 0, len(rows))
	for _, row := range rows {
		out = append(out, appplan.User{ID: row.ID, HouseholdIDs: row.HouseholdIds})
	}
	return out, nil
}

func (r *Repository) CategoryCodes(ctx context.Context) (map[int64]string, error) {
	rows, err := r.queries().ListCategories(ctx, true)
	if err != nil {
		return nil, mapError(err)
	}
	out := map[int64]string{}
	for _, row := range rows {
		out[row.ID] = row.Code
	}
	return out, nil
}

func (r *Repository) TaxTables(ctx context.Context) (map[int]forecast.TaxTable, error) {
	q := r.queries()
	years, err := q.ListTaxYears(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	brackets, err := q.ListTaxBrackets(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	bands, err := q.ListTaxHealthPremiums(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	var x read
	out := map[int]forecast.TaxTable{}
	for _, y := range years {
		t := forecast.TaxTable{
			CPPRate: x.rate(y.CppRate), CPPBaseRate: x.rate(y.CppBaseRate), CPPExemption: x.money(y.CppExemption), CPPMaximum: x.money(y.CppMaximum),
			YMPE: x.money(y.Ympe), CPP2Rate: x.rate(y.Cpp2Rate), CPP2Maximum: x.money(y.Cpp2Maximum), YAMPE: x.money(y.Yampe),
			EIRate: x.rate(y.EiRate), EIMaximum: x.money(y.EiMaximum), EIInsurable: x.money(y.EiInsurable), EmploymentAmount: x.money(y.EmploymentAmount),
			Federal:    forecast.Jurisdiction{BasicPersonal: x.money(y.FederalBasicAmount)},
			Provincial: forecast.Jurisdiction{BasicPersonal: x.money(y.ProvincialBasicAmount)},
		}
		for _, b := range brackets {
			if b.Year != y.Year {
				continue
			}
			item := forecast.Bracket{Threshold: x.money(b.Threshold), Rate: x.rate(b.Rate), Frozen: b.Frozen}
			switch b.Schedule {
			case "federal":
				t.Federal.Brackets = append(t.Federal.Brackets, item)
			case "provincial":
				t.Provincial.Brackets = append(t.Provincial.Brackets, item)
			case "surtax":
				t.Surtax = append(t.Surtax, item)
			}
		}
		for _, b := range bands {
			if b.Year == y.Year {
				t.HealthPremium = append(t.HealthPremium, forecast.PremiumBand{Over: x.money(b.OverIncome), Base: x.money(b.Base), Rate: x.rate(b.Rate), Maximum: x.money(b.Maximum)})
			}
		}
		out[int(y.Year)] = t
	}
	return out, mapError(x.err)
}

func (r *Repository) Transactions(ctx context.Context, userID int64, householdIDs []int64, since, before time.Time) ([]cash.Transaction, error) {
	if householdIDs == nil {
		householdIDs = []int64{}
	}
	rows, err := r.queries().ListPlanTransactions(ctx, sqlc.ListPlanTransactionsParams{
		UserID: userID, HouseholdIds: householdIDs,
		Since: pgtype.Timestamptz{Time: since, Valid: true}, Before: pgtype.Timestamptz{Time: before, Valid: true},
	})
	if err != nil {
		return nil, mapError(err)
	}
	out := []cash.Transaction{}
	for _, row := range rows {
		out = append(out, cash.Transaction{
			ID: row.ID, AuthorID: row.AuthorID, HouseholdID: row.HouseholdID, CategoryID: row.CategoryID,
			AmountCents: int64(math.Round(float64(row.Amount) * 100)), At: row.TransactionDate.Time,
		})
	}
	return out, nil
}
