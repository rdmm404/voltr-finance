// Package cash is the PostgreSQL adapter for the cash position.
package cash

import (
	"context"
	"errors"
	"math"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	appcash "rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/database/sqlc"
	"rdmm404/voltr-finance/internal/postgres"
)

// DB is a pool, or a transaction whose writes the caller may discard.
type DB interface {
	sqlc.DBTX
	Begin(context.Context) (pgx.Tx, error)
}

type Repository struct{ db DB }

func NewRepository(db DB) *Repository { return &Repository{db: db} }

var _ appcash.Repository = (*Repository)(nil)

func (r *Repository) queries() *sqlc.Queries { return sqlc.New(r.db) }

func (r *Repository) Atomically(ctx context.Context, fn func(appcash.Repository) error) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return mapError(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit
	if err := fn(&Repository{db: tx}); err != nil {
		return err
	}
	return mapError(tx.Commit(ctx))
}

func mapError(err error) error {
	return postgres.MapError(err, postgres.ErrorMapping{
		NotFoundCode: appcash.CodeNotFound, NotFoundMessage: "not found",
		ConflictCode: appcash.CodeConflict, ConflictMessage: "that conflicts with what is already recorded",
	})
}

// found turns an update that matched nothing into a not-found error.
func found(rows int64, err error) error {
	if err == nil && rows == 0 {
		err = pgx.ErrNoRows
	}
	return mapError(err)
}

func (r *Repository) Lock(ctx context.Context, userID int64, rows appcash.Rows) error {
	q := r.queries()
	lock := map[appcash.Rows]func(context.Context, int64) error{
		appcash.AccountRows: q.LockCashAccounts, appcash.IncomeSourceRows: q.LockIncomeSources,
		appcash.PlannedCostRows: q.LockPlannedCosts, appcash.SettingsRows: q.LockCashSettings,
	}[rows]
	return mapError(lock(ctx, userID))
}

// ---- snapshot ----

func (r *Repository) Load(ctx context.Context, userID int64, householdIDs []int64, now time.Time) (appcash.Snapshot, error) {
	// One consistent view: a half-applied update must not change the numbers.
	var tx pgx.Tx
	var err error
	if pool, ok := r.db.(*pgxpool.Pool); ok {
		tx, err = pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	} else {
		tx, err = r.db.Begin(ctx)
	}
	if err != nil {
		return appcash.Snapshot{}, mapError(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // read only
	snapshot, err := (&Repository{db: tx}).load(ctx, userID, householdIDs, now)
	return snapshot, mapError(err)
}

func (r *Repository) load(ctx context.Context, userID int64, householdIDs []int64, now time.Time) (appcash.Snapshot, error) {
	snapshot := appcash.Snapshot{UserID: userID}
	today := appcash.DateOf(now)
	if householdIDs == nil {
		householdIDs = []int64{}
	}
	var err error
	if snapshot.Settings, err = r.GetSettings(ctx, userID); err != nil {
		return snapshot, err
	}

	accounts, err := r.ListAccounts(ctx, userID)
	if err != nil {
		return snapshot, err
	}
	for _, account := range accounts {
		closed := account.ClosedOn != "" && account.ClosedOn <= today
		if closed && account.Kind != appcash.Card {
			continue
		}
		state := appcash.AccountState{Account: account}
		rows, err := r.queries().ListLatestBalances(ctx, sqlc.ListLatestBalancesParams{AccountID: account.ID, Now: instant(&now)})
		if err != nil {
			return snapshot, err
		}
		for i, row := range rows {
			balance, err := balanceFrom(row)
			if err != nil {
				return snapshot, err
			}
			if i == 0 {
				state.Balance = &balance
			} else {
				state.Previous = &balance
			}
		}
		if closed {
			snapshot.ClosedCards = append(snapshot.ClosedCards, state)
		} else {
			snapshot.Accounts = append(snapshot.Accounts, state)
		}
	}

	checkpoints, err := r.ListCheckpoints(ctx, userID)
	if err != nil {
		return snapshot, err
	}
	if len(checkpoints) > 0 {
		snapshot.CompleteThrough = checkpoints[0].CompleteThrough
	}
	if snapshot.Sources, err = r.ListIncomeSources(ctx, userID); err != nil {
		return snapshot, err
	}
	if snapshot.Costs, err = r.ListPlannedCosts(ctx, userID); err != nil {
		return snapshot, err
	}
	if snapshot.Budgets, err = r.budgets(ctx, userID, householdIDs, today); err != nil {
		return snapshot, err
	}
	next, err := r.budgets(ctx, userID, householdIDs, today.AddMonths(1))
	if err != nil {
		return snapshot, err
	}
	for _, budget := range next {
		// An owner's first ever budget does not repeat anything this month.
		if !budget.Missing {
			snapshot.NextBudgets = append(snapshot.NextBudgets, budget)
		}
	}

	// Transactions reach back far enough to find what paid an old cost.
	since := today.AddMonths(-2)
	linked := []int64{}
	for _, cost := range snapshot.Costs {
		since = min(since, cost.FirstDueOn.AddMonths(-1))
		for _, o := range cost.Occurrences {
			if o.TransactionID != nil {
				linked = append(linked, *o.TransactionID)
			}
		}
	}
	start := since.Time()
	rows, err := r.queries().ListCashTransactions(ctx, sqlc.ListCashTransactionsParams{
		UserID: userID, HouseholdIds: householdIDs, Since: instant(&start), LinkedIds: linked,
	})
	if err != nil {
		return snapshot, err
	}
	for _, row := range rows {
		snapshot.Transactions = append(snapshot.Transactions, transactionFrom(row))
	}
	return snapshot, nil
}

func (r *Repository) budgets(ctx context.Context, userID int64, householdIDs []int64, today appcash.Date) ([]appcash.Budget, error) {
	q := r.queries()
	owners, err := q.ListBudgetOwners(ctx, sqlc.ListBudgetOwnersParams{UserID: userID, HouseholdIds: householdIDs, Today: date(today)})
	if err != nil {
		return nil, err
	}
	start, end := date(today.MonthStart()), date(today.MonthEnd())
	var budgets []appcash.Budget
	for _, owner := range owners {
		budget := appcash.Budget{HouseholdID: owner.HouseholdID, Name: owner.Name}
		var row sqlc.Budget
		if owner.HouseholdID != nil {
			row, err = q.GetHouseholdBudgetByPeriod(ctx, sqlc.GetHouseholdBudgetByPeriodParams{HouseholdID: *owner.HouseholdID, PeriodStart: start, PeriodEnd: end})
		} else {
			row, err = q.GetUserBudgetByPeriod(ctx, sqlc.GetUserBudgetByPeriodParams{UserID: userID, PeriodStart: start, PeriodEnd: end})
		}
		if errors.Is(err, pgx.ErrNoRows) {
			budget.Missing = true
			budgets = append(budgets, budget)
			continue
		}
		if err != nil {
			return nil, err
		}
		lines, err := q.ListBudgetLines(ctx, row.ID)
		if err != nil {
			return nil, err
		}
		categories, err := q.ListBudgetLineCategories(ctx, row.ID)
		if err != nil {
			return nil, err
		}
		for _, line := range lines {
			amount, err := cents(line.AllocationAmount)
			if err != nil {
				return nil, err
			}
			item := appcash.BudgetLine{ID: line.ID, Name: line.Name, AllocationCents: amount}
			for _, category := range categories {
				if category.BudgetLineID == line.ID {
					item.CategoryIDs = append(item.CategoryIDs, category.CategoryID)
				}
			}
			budget.Lines = append(budget.Lines, item)
		}
		budgets = append(budgets, budget)
	}
	return budgets, nil
}

// ---- accounts, balances, checkpoints ----

func accountFrom(row sqlc.Account) appcash.Account {
	return appcash.Account{ID: row.ID, Name: row.Name, Kind: appcash.AccountKind(row.Kind), ClosedOn: day(row.ClosedOn)}
}

func (r *Repository) ListAccounts(ctx context.Context, userID int64) ([]appcash.Account, error) {
	rows, err := r.queries().ListCashAccounts(ctx, userID)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]appcash.Account, 0, len(rows))
	for _, row := range rows {
		out = append(out, accountFrom(row))
	}
	return out, nil
}

func (r *Repository) InsertAccount(ctx context.Context, userID int64, a appcash.Account) (appcash.Account, error) {
	row, err := r.queries().InsertCashAccount(ctx, sqlc.InsertCashAccountParams{UserID: userID, Name: a.Name, Kind: string(a.Kind)})
	if err != nil {
		return appcash.Account{}, mapError(err)
	}
	return accountFrom(row), nil
}

func (r *Repository) UpdateAccount(ctx context.Context, userID int64, a appcash.Account) error {
	return found(r.queries().UpdateCashAccount(ctx, sqlc.UpdateCashAccountParams{ID: a.ID, UserID: userID, Name: a.Name, ClosedOn: date(a.ClosedOn)}))
}

func balanceFrom(row sqlc.BalanceSnapshot) (appcash.Balance, error) {
	amount, err := cents(row.Amount)
	return appcash.Balance{AccountID: row.AccountID, AmountCents: amount, AsOf: row.AsOf.Time, Source: row.Source}, err
}

func (r *Repository) InsertBalance(ctx context.Context, userID int64, b appcash.Balance) error {
	return found(r.queries().InsertBalanceSnapshot(ctx, sqlc.InsertBalanceSnapshotParams{
		UserID: userID, AccountID: b.AccountID, Amount: numeric(&b.AmountCents), AsOf: instant(&b.AsOf), Source: b.Source,
	}))
}

func (r *Repository) ListBalances(ctx context.Context, userID, accountID int64) ([]appcash.Balance, error) {
	rows, err := r.queries().ListAccountBalances(ctx, sqlc.ListAccountBalancesParams{UserID: userID, AccountID: accountID})
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]appcash.Balance, 0, len(rows))
	for _, row := range rows {
		balance, err := balanceFrom(row)
		if err != nil {
			return nil, mapError(err)
		}
		out = append(out, balance)
	}
	return out, nil
}

func (r *Repository) InsertCheckpoint(ctx context.Context, userID int64, through appcash.Date) error {
	return mapError(r.queries().InsertCheckpoint(ctx, sqlc.InsertCheckpointParams{UserID: userID, CompleteThrough: date(through)}))
}

func (r *Repository) ListCheckpoints(ctx context.Context, userID int64) ([]appcash.Checkpoint, error) {
	rows, err := r.queries().ListCheckpoints(ctx, userID)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]appcash.Checkpoint, 0, len(rows))
	for _, row := range rows {
		out = append(out, appcash.Checkpoint{CompleteThrough: day(row.CompleteThrough), RecordedAt: row.RecordedAt.Time})
	}
	return out, nil
}

// ---- income ----

func (r *Repository) ListIncomeSources(ctx context.Context, userID int64) ([]appcash.IncomeSource, error) {
	q := r.queries()
	rows, err := q.ListIncomeSources(ctx, userID)
	if err != nil {
		return nil, mapError(err)
	}
	pays, err := q.ListUserPaycheques(ctx, userID)
	if err != nil {
		return nil, mapError(err)
	}
	rules, err := q.ListUserSetAsideRules(ctx, userID)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]appcash.IncomeSource, 0, len(rows))
	var m money
	for _, row := range rows {
		source := appcash.IncomeSource{
			ID: row.ID, Name: row.Name, Frequency: appcash.Frequency(row.Pattern), AnchorOn: day(row.AnchorOn),
			AmountCents: m.cents(row.Amount), EndsOn: day(row.EndsOn),
		}
		if row.SecondDay != nil {
			source.SecondDay = int(*row.SecondDay)
		}
		for _, p := range pays {
			if p.IncomeSourceID != row.ID {
				continue
			}
			source.Paycheques = append(source.Paycheques, appcash.Paycheque{
				ID: p.ID, PayOn: day(p.PayOn), Origin: appcash.PayOrigin(p.Origin), ExpectedCents: m.optional(p.ExpectedAmount),
				ReceivedOn: day(p.ReceivedOn), ReceivedAt: moment(p.ReceivedAt), ReceivedCents: m.optional(p.ReceivedAmount),
				SetAsideCents: m.optional(p.SetAsideAmount), MovedOn: day(p.MovedOn), MovedAt: moment(p.MovedAt), WaitingAsOf: moment(p.WaitingAsOf),
			})
		}
		for _, rule := range rules {
			if rule.IncomeSourceID == row.ID {
				source.Rules = append(source.Rules, ruleFrom(&m, rule))
			}
		}
		out = append(out, source)
	}
	return out, mapError(m.err)
}

func ruleFrom(m *money, row sqlc.SetAsideRule) appcash.SetAsideRule {
	rule := appcash.SetAsideRule{ID: row.ID, AmountCents: m.optional(row.Amount), StartsOn: day(row.StartsOn), EndsOn: day(row.EndsOn)}
	if row.PayOfMonth != nil {
		n := int(*row.PayOfMonth)
		rule.PayOfMonth = &n
	}
	return rule
}

func secondDay(source appcash.IncomeSource) *int16 {
	if source.SecondDay == 0 {
		return nil
	}
	day := int16(source.SecondDay)
	return &day
}

func (r *Repository) InsertIncomeSource(ctx context.Context, userID int64, s appcash.IncomeSource) (appcash.IncomeSource, error) {
	row, err := r.queries().InsertIncomeSource(ctx, sqlc.InsertIncomeSourceParams{
		UserID: userID, Name: s.Name, Pattern: string(s.Frequency), AnchorOn: date(s.AnchorOn),
		SecondDay: secondDay(s), Amount: numeric(&s.AmountCents), EndsOn: date(s.EndsOn),
	})
	if err != nil {
		return appcash.IncomeSource{}, mapError(err)
	}
	s.ID = row.ID
	return s, nil
}

func (r *Repository) UpdateIncomeSource(ctx context.Context, userID int64, s appcash.IncomeSource) error {
	return found(r.queries().UpdateIncomeSource(ctx, sqlc.UpdateIncomeSourceParams{
		ID: s.ID, UserID: userID, Name: s.Name, Pattern: string(s.Frequency), AnchorOn: date(s.AnchorOn),
		SecondDay: secondDay(s), Amount: numeric(&s.AmountCents), EndsOn: date(s.EndsOn),
	}))
}

func (r *Repository) SavePaycheque(ctx context.Context, userID, sourceID int64, p appcash.Paycheque) error {
	return found(r.queries().SavePaycheque(ctx, sqlc.SavePaychequeParams{
		UserID: userID, IncomeSourceID: sourceID, PayOn: date(p.PayOn), Origin: string(p.Origin),
		ExpectedAmount: numeric(p.ExpectedCents), ReceivedOn: date(p.ReceivedOn), ReceivedAt: instant(p.ReceivedAt),
		ReceivedAmount: numeric(p.ReceivedCents), SetAsideAmount: numeric(p.SetAsideCents),
		MovedOn: date(p.MovedOn), MovedAt: instant(p.MovedAt), WaitingAsOf: instant(p.WaitingAsOf),
	}))
}

func (r *Repository) DeletePaycheque(ctx context.Context, userID, sourceID int64, payOn appcash.Date) error {
	return mapError(r.queries().DeletePaycheque(ctx, sqlc.DeletePaychequeParams{UserID: userID, IncomeSourceID: sourceID, PayOn: date(payOn)}))
}

func (r *Repository) InsertSetAsideRule(ctx context.Context, userID, sourceID int64, rule appcash.SetAsideRule) (appcash.SetAsideRule, error) {
	params := sqlc.InsertSetAsideRuleParams{
		UserID: userID, IncomeSourceID: sourceID, Amount: numeric(rule.AmountCents),
		StartsOn: date(rule.StartsOn), EndsOn: date(rule.EndsOn),
	}
	if rule.PayOfMonth != nil {
		n := int16(*rule.PayOfMonth)
		params.PayOfMonth = &n
	}
	row, err := r.queries().InsertSetAsideRule(ctx, params)
	if err != nil {
		return appcash.SetAsideRule{}, mapError(err)
	}
	rule.ID = row.ID
	return rule, nil
}

func (r *Repository) EndSetAsideRule(ctx context.Context, userID, ruleID int64, endsOn appcash.Date) error {
	return found(r.queries().EndSetAsideRule(ctx, sqlc.EndSetAsideRuleParams{UserID: userID, ID: ruleID, EndsOn: date(endsOn)}))
}

// ---- planned costs ----

func (r *Repository) ListPlannedCosts(ctx context.Context, userID int64) ([]appcash.PlannedCost, error) {
	q := r.queries()
	rows, err := q.ListPlannedCosts(ctx, userID)
	if err != nil {
		return nil, mapError(err)
	}
	occurrences, err := q.ListUserOccurrences(ctx, userID)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]appcash.PlannedCost, 0, len(rows))
	var m money
	for _, row := range rows {
		cost := appcash.PlannedCost{
			ID: row.ID, Name: row.Name, AmountCents: m.cents(row.Amount), FirstDueOn: day(row.FirstDueOn), EndsOn: day(row.EndsOn),
			CategoryID: row.CategoryID, HouseholdID: row.HouseholdID, PaidFromAccountID: row.PaidFromAccountID,
			BudgetMonthOffset: int(row.BudgetMonthOffset), Confidence: appcash.Confidence(row.Confidence), Notes: row.Notes,
		}
		if row.EveryMonths != nil {
			n := int(*row.EveryMonths)
			cost.EveryMonths = &n
		}
		for _, o := range occurrences {
			if o.PlannedCostID != row.ID {
				continue
			}
			cost.Occurrences = append(cost.Occurrences, appcash.Occurrence{
				DueOn: day(o.DueOn), MovedTo: day(o.MovedTo), AmountCents: m.optional(o.Amount),
				Status: appcash.OccurrenceStatus(o.Status), PaidOn: day(o.PaidOn), PaidAt: moment(o.PaidAt),
				PaidFromAccountID: o.PaidFromAccountID, TransactionID: o.TransactionID,
			})
		}
		out = append(out, cost)
	}
	return out, mapError(m.err)
}

func everyMonths(cost appcash.PlannedCost) *int32 {
	if cost.EveryMonths == nil {
		return nil
	}
	n := int32(*cost.EveryMonths)
	return &n
}

func (r *Repository) InsertPlannedCost(ctx context.Context, userID int64, c appcash.PlannedCost) (appcash.PlannedCost, error) {
	row, err := r.queries().InsertPlannedCost(ctx, sqlc.InsertPlannedCostParams{
		UserID: userID, Name: c.Name, Amount: numeric(&c.AmountCents), FirstDueOn: date(c.FirstDueOn),
		EveryMonths: everyMonths(c), EndsOn: date(c.EndsOn), CategoryID: c.CategoryID, HouseholdID: c.HouseholdID,
		PaidFromAccountID: c.PaidFromAccountID, BudgetMonthOffset: int16(c.BudgetMonthOffset),
		Confidence: string(c.Confidence), Notes: c.Notes,
	})
	if err != nil {
		return appcash.PlannedCost{}, mapError(err)
	}
	c.ID = row.ID
	return c, nil
}

func (r *Repository) UpdatePlannedCost(ctx context.Context, userID int64, c appcash.PlannedCost) error {
	return found(r.queries().UpdatePlannedCost(ctx, sqlc.UpdatePlannedCostParams{
		ID: c.ID, UserID: userID, Name: c.Name, Amount: numeric(&c.AmountCents), FirstDueOn: date(c.FirstDueOn),
		EveryMonths: everyMonths(c), EndsOn: date(c.EndsOn), CategoryID: c.CategoryID, HouseholdID: c.HouseholdID,
		PaidFromAccountID: c.PaidFromAccountID, BudgetMonthOffset: int16(c.BudgetMonthOffset),
		Confidence: string(c.Confidence), Notes: c.Notes,
	}))
}

func (r *Repository) SaveOccurrence(ctx context.Context, userID, costID int64, o appcash.Occurrence) error {
	return found(r.queries().SaveOccurrence(ctx, sqlc.SaveOccurrenceParams{
		UserID: userID, PlannedCostID: costID, DueOn: date(o.DueOn), MovedTo: date(o.MovedTo), Amount: numeric(o.AmountCents),
		Status: string(o.Status), PaidOn: date(o.PaidOn), PaidAt: instant(o.PaidAt),
		PaidFromAccountID: o.PaidFromAccountID, TransactionID: o.TransactionID,
	}))
}

func (r *Repository) DeleteOccurrence(ctx context.Context, userID, costID int64, dueOn appcash.Date) error {
	return mapError(r.queries().DeleteOccurrence(ctx, sqlc.DeleteOccurrenceParams{UserID: userID, PlannedCostID: costID, DueOn: date(dueOn)}))
}

// ---- lookups and settings ----

func transactionFrom(row sqlc.Transaction) appcash.Transaction {
	t := appcash.Transaction{
		ID: row.ID, AuthorID: row.AuthorID, HouseholdID: row.HouseholdID, CategoryID: row.CategoryID,
		// The column is a float; round to the cent as the budget report does.
		AmountCents: roundCents(row.Amount), At: row.TransactionDate.Time, RecordedAt: row.CreatedAt.Time,
	}
	if row.Description != nil {
		t.Description = *row.Description
	}
	return t
}

func (r *Repository) FindTransaction(ctx context.Context, userID, id int64) (appcash.Transaction, error) {
	row, err := r.queries().FindCashTransaction(ctx, sqlc.FindCashTransactionParams{UserID: userID, ID: id})
	if err != nil {
		return appcash.Transaction{}, postgres.MapError(err, postgres.ErrorMapping{
			NotFoundCode: apperrors.CodeTransactionNotFound, NotFoundMessage: "transaction not found",
		})
	}
	return transactionFrom(row), nil
}

func (r *Repository) ResolveCategory(ctx context.Context, id *int64, code string) (int64, error) {
	var row sqlc.Category
	var err error
	if id != nil {
		row, err = r.queries().GetActiveCategoryById(ctx, *id)
	} else {
		row, err = r.queries().GetActiveCategoryByCode(ctx, code)
	}
	if err != nil {
		return 0, postgres.MapError(err, postgres.ErrorMapping{
			NotFoundCode: apperrors.CodeCategoryNotFound, NotFoundMessage: "category not found",
		})
	}
	return row.ID, nil
}

func (r *Repository) IsHouseholdMember(ctx context.Context, userID, householdID int64) (bool, error) {
	ok, err := r.queries().IsHouseholdMember(ctx, sqlc.IsHouseholdMemberParams{UserID: userID, HouseholdID: householdID})
	return ok, mapError(err)
}

func (r *Repository) GetSettings(ctx context.Context, userID int64) (appcash.Settings, error) {
	row, err := r.queries().GetCashSettings(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return appcash.DefaultSettings(), nil
	}
	if err != nil {
		return appcash.Settings{}, mapError(err)
	}
	cushion, err := cents(row.Cushion)
	return appcash.Settings{CushionCents: cushion, HorizonDays: int(row.HorizonDays), MaxAgeDays: int(row.MaxAgeDays)}, mapError(err)
}

func (r *Repository) SaveSettings(ctx context.Context, userID int64, s appcash.Settings) error {
	return mapError(r.queries().SaveCashSettings(ctx, sqlc.SaveCashSettingsParams{
		UserID: userID, Cushion: numeric(&s.CushionCents), HorizonDays: int32(s.HorizonDays), MaxAgeDays: int32(s.MaxAgeDays),
	}))
}

// ---- conversions ----

func numeric(value *int64) pgtype.Numeric {
	if value == nil {
		return pgtype.Numeric{}
	}
	return pgtype.Numeric{Int: big.NewInt(*value), Exp: -2, Valid: true}
}

// cents converts a NUMERIC(12,2) without going through floating point.
func cents(n pgtype.Numeric) (int64, error) {
	if !n.Valid || n.NaN || n.Int == nil {
		return 0, errors.New("invalid amount")
	}
	value := n.Int.Int64()
	for exp := n.Exp + 2; exp != 0; {
		if exp > 0 {
			value, exp = value*10, exp-1
		} else {
			value, exp = value/10, exp+1
		}
	}
	return value, nil
}

// money collects the first conversion error across many rows.
type money struct{ err error }

func (m *money) cents(n pgtype.Numeric) int64 {
	value, err := cents(n)
	if m.err == nil {
		m.err = err
	}
	return value
}

func (m *money) optional(n pgtype.Numeric) *int64 {
	if !n.Valid {
		return nil
	}
	value := m.cents(n)
	return &value
}

func roundCents(amount float32) int64 { return int64(math.Round(float64(amount) * 100)) }

func day(d pgtype.Date) appcash.Date {
	if !d.Valid {
		return ""
	}
	return appcash.Date(d.Time.Format(time.DateOnly))
}

func date(d appcash.Date) pgtype.Date { return pgtype.Date{Time: d.Time(), Valid: d != ""} }

func moment(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}

func instant(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *t, Valid: true}
}
