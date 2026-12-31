// Package cash is the PostgreSQL adapter for the cash position.
package cash

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	appcash "rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/database/sqlc"
	"rdmm404/voltr-finance/internal/postgres"
	"rdmm404/voltr-finance/internal/postgres/recurring"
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
	readings, err := r.ListReadings(ctx, userID)
	if err != nil {
		return snapshot, err
	}
	for _, account := range accounts {
		if account.ClosedOn != "" && account.ClosedOn <= today {
			continue
		}
		state := appcash.AccountState{Account: account}
		for _, reading := range readings {
			if reading.AccountID == account.ID && !reading.AsOf.After(now) {
				state.Readings = append(state.Readings, reading)
			}
		}
		snapshot.Accounts = append(snapshot.Accounts, state)
	}
	if snapshot.Transfers, err = r.ListTransfers(ctx, userID); err != nil {
		return snapshot, err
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
	for _, id := range householdIDs {
		rows, err := r.queries().ListRepeatingCosts(ctx, sqlc.ListRepeatingCostsParams{HouseholdID: &id})
		if err != nil {
			return snapshot, mapError(err)
		}
		shared, err := recurring.Costs(ctx, r.queries(), slices.DeleteFunc(rows, func(c sqlc.PlannedCost) bool { return c.UserID == userID }))
		if err != nil {
			return snapshot, mapError(err)
		}
		snapshot.SharedCosts = append(snapshot.SharedCosts, shared...)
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
		UserID: userID, HouseholdIds: householdIDs, Since: postgres.Instant(&start), LinkedIds: linked,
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
	owners, err := q.ListBudgetOwners(ctx, sqlc.ListBudgetOwnersParams{UserID: userID, HouseholdIds: householdIDs, Today: postgres.Date(today)})
	if err != nil {
		return nil, err
	}
	start, end := postgres.Date(today.MonthStart()), postgres.Date(today.MonthEnd())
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
			var m postgres.Money
			item := appcash.BudgetLine{ID: line.ID, Name: line.Name, AllocationCents: m.Cents(line.AllocationAmount), RecurringCents: m.Cents(line.RecurringAmount)}
			if m.Err != nil {
				return nil, m.Err
			}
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
	account := appcash.Account{ID: row.ID, Name: row.Name, Kind: appcash.AccountKind(row.Kind), ClosedOn: postgres.Day(row.ClosedOn)}
	if row.PaymentDay != nil {
		account.PaymentDay = int(*row.PaymentDay)
	}
	return account
}

func paymentDay(a appcash.Account) *int16 {
	if a.PaymentDay == 0 {
		return nil
	}
	n := int16(a.PaymentDay)
	return &n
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
	row, err := r.queries().InsertCashAccount(ctx, sqlc.InsertCashAccountParams{UserID: userID, Name: a.Name, Kind: string(a.Kind), PaymentDay: paymentDay(a)})
	if err != nil {
		return appcash.Account{}, mapError(err)
	}
	return accountFrom(row), nil
}

func (r *Repository) UpdateAccount(ctx context.Context, userID int64, a appcash.Account) error {
	return found(r.queries().UpdateCashAccount(ctx, sqlc.UpdateCashAccountParams{ID: a.ID, UserID: userID, Name: a.Name, PaymentDay: paymentDay(a), ClosedOn: postgres.Date(a.ClosedOn)}))
}

func (r *Repository) InsertReading(ctx context.Context, userID int64, x appcash.Reading) error {
	return found(r.queries().InsertAccountReading(ctx, sqlc.InsertAccountReadingParams{
		UserID: userID, AccountID: x.AccountID, Kind: string(x.Kind), Amount: postgres.Numeric(&x.AmountCents), AsOf: postgres.Instant(&x.AsOf), Source: x.Source,
	}))
}

func (r *Repository) ListReadings(ctx context.Context, userID int64) ([]appcash.Reading, error) {
	rows, err := r.queries().ListAccountReadings(ctx, userID)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]appcash.Reading, 0, len(rows))
	var m postgres.Money
	for _, row := range rows {
		x := row.AccountReading
		reading := appcash.Reading{
			ID: x.ID, AccountID: x.AccountID, Kind: appcash.ReadingKind(x.Kind), AmountCents: m.Cents(x.Amount),
			AsOf: x.AsOf.Time, Source: x.Source, RecordedAt: x.RecordedAt.Time, AdjustmentCents: m.Optional(row.Adjustment),
		}
		if row.AdjustmentReason != nil {
			reading.Reason = *row.AdjustmentReason
		}
		out = append(out, reading)
	}
	return out, mapError(m.Err)
}

func (r *Repository) SaveAdjustment(ctx context.Context, userID, readingID, cents int64, reason string) error {
	if cents == 0 {
		_, err := r.queries().DeleteAccountAdjustment(ctx, sqlc.DeleteAccountAdjustmentParams{ID: readingID, UserID: userID})
		return mapError(err)
	}
	return found(r.queries().SaveAccountAdjustment(ctx, sqlc.SaveAccountAdjustmentParams{ID: readingID, UserID: userID, Amount: postgres.Numeric(&cents), Reason: reason}))
}

func transferFrom(m *postgres.Money, row sqlc.AccountTransfer) appcash.Transfer {
	return appcash.Transfer{
		ID: row.ID, FromAccountID: row.FromAccountID, ToAccountID: row.ToAccountID, AmountCents: m.Cents(row.Amount),
		On: postgres.Day(row.TransferredOn), At: postgres.Moment(row.TransferredAt), Notes: row.Notes, RecordedAt: row.RecordedAt.Time,
	}
}

func (r *Repository) InsertTransfer(ctx context.Context, userID int64, t appcash.Transfer) (appcash.Transfer, error) {
	row, err := r.queries().InsertAccountTransfer(ctx, sqlc.InsertAccountTransferParams{
		UserID: userID, FromAccountID: t.FromAccountID, ToAccountID: t.ToAccountID, Amount: postgres.Numeric(&t.AmountCents),
		TransferredOn: postgres.Date(t.On), TransferredAt: postgres.Instant(t.At), Notes: t.Notes,
	})
	if err != nil {
		return appcash.Transfer{}, mapError(err)
	}
	var m postgres.Money
	out := transferFrom(&m, row)
	return out, mapError(m.Err)
}

func (r *Repository) ListTransfers(ctx context.Context, userID int64) ([]appcash.Transfer, error) {
	rows, err := r.queries().ListAccountTransfers(ctx, userID)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]appcash.Transfer, 0, len(rows))
	var m postgres.Money
	for _, row := range rows {
		out = append(out, transferFrom(&m, row))
	}
	return out, mapError(m.Err)
}

func (r *Repository) DeleteTransfer(ctx context.Context, userID, id int64) error {
	return found(r.queries().DeleteAccountTransfer(ctx, sqlc.DeleteAccountTransferParams{ID: id, UserID: userID}))
}

func (r *Repository) InsertCheckpoint(ctx context.Context, userID int64, through appcash.Date) error {
	return mapError(r.queries().InsertCheckpoint(ctx, sqlc.InsertCheckpointParams{UserID: userID, CompleteThrough: postgres.Date(through)}))
}

func (r *Repository) ListCheckpoints(ctx context.Context, userID int64) ([]appcash.Checkpoint, error) {
	rows, err := r.queries().ListCheckpoints(ctx, userID)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]appcash.Checkpoint, 0, len(rows))
	for _, row := range rows {
		out = append(out, appcash.Checkpoint{CompleteThrough: postgres.Day(row.CompleteThrough), RecordedAt: row.RecordedAt.Time})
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
	var m postgres.Money
	for _, row := range rows {
		source := appcash.IncomeSource{
			ID: row.ID, Name: row.Name, Frequency: appcash.Frequency(row.Pattern), AnchorOn: postgres.Day(row.AnchorOn),
			AmountCents: m.Cents(row.Amount), EndsOn: postgres.Day(row.EndsOn),
		}
		if row.SecondDay != nil {
			source.SecondDay = int(*row.SecondDay)
		}
		for _, joined := range pays {
			p := joined.Paycheque
			if p.IncomeSourceID != row.ID {
				continue
			}
			var moved int64
			if joined.MovedAmount.Valid {
				moved = m.Cents(joined.MovedAmount)
			}
			source.Paycheques = append(source.Paycheques, appcash.Paycheque{
				ID: p.ID, PayOn: postgres.Day(p.PayOn), Origin: appcash.PayOrigin(p.Origin), ExpectedCents: m.Optional(p.ExpectedAmount),
				ReceivedOn: postgres.Day(p.ReceivedOn), ReceivedAt: postgres.Moment(p.ReceivedAt), ReceivedCents: m.Optional(p.ReceivedAmount),
				SetAsideCents: m.Optional(p.SetAsideAmount), WaitingAsOf: postgres.Moment(p.WaitingAsOf),
				TransferID: p.SetAsideTransferID, MovedOn: postgres.Day(joined.MovedOn), MovedCents: moved,
			})
		}
		for _, rule := range rules {
			if rule.IncomeSourceID == row.ID {
				source.Rules = append(source.Rules, ruleFrom(&m, rule))
			}
		}
		out = append(out, source)
	}
	return out, mapError(m.Err)
}

func ruleFrom(m *postgres.Money, row sqlc.SetAsideRule) appcash.SetAsideRule {
	rule := appcash.SetAsideRule{ID: row.ID, AmountCents: m.Optional(row.Amount), StartsOn: postgres.Day(row.StartsOn), EndsOn: postgres.Day(row.EndsOn)}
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
	n := int16(source.SecondDay)
	return &n
}

func (r *Repository) InsertIncomeSource(ctx context.Context, userID int64, s appcash.IncomeSource) (appcash.IncomeSource, error) {
	row, err := r.queries().InsertIncomeSource(ctx, sqlc.InsertIncomeSourceParams{
		UserID: userID, Name: s.Name, Pattern: string(s.Frequency), AnchorOn: postgres.Date(s.AnchorOn),
		SecondDay: secondDay(s), Amount: postgres.Numeric(&s.AmountCents), EndsOn: postgres.Date(s.EndsOn),
	})
	if err != nil {
		return appcash.IncomeSource{}, mapError(err)
	}
	s.ID = row.ID
	return s, nil
}

func (r *Repository) UpdateIncomeSource(ctx context.Context, userID int64, s appcash.IncomeSource) error {
	return found(r.queries().UpdateIncomeSource(ctx, sqlc.UpdateIncomeSourceParams{
		ID: s.ID, UserID: userID, Name: s.Name, Pattern: string(s.Frequency), AnchorOn: postgres.Date(s.AnchorOn),
		SecondDay: secondDay(s), Amount: postgres.Numeric(&s.AmountCents), EndsOn: postgres.Date(s.EndsOn),
	}))
}

func (r *Repository) SavePaycheque(ctx context.Context, userID, sourceID int64, p appcash.Paycheque) error {
	return found(r.queries().SavePaycheque(ctx, sqlc.SavePaychequeParams{
		UserID: userID, IncomeSourceID: sourceID, PayOn: postgres.Date(p.PayOn), Origin: string(p.Origin),
		ExpectedAmount: postgres.Numeric(p.ExpectedCents), ReceivedOn: postgres.Date(p.ReceivedOn), ReceivedAt: postgres.Instant(p.ReceivedAt),
		ReceivedAmount: postgres.Numeric(p.ReceivedCents), SetAsideAmount: postgres.Numeric(p.SetAsideCents),
		SetAsideTransferID: p.TransferID, WaitingAsOf: postgres.Instant(p.WaitingAsOf),
	}))
}

func (r *Repository) DeletePaycheque(ctx context.Context, userID, sourceID int64, payOn appcash.Date) error {
	return mapError(r.queries().DeletePaycheque(ctx, sqlc.DeletePaychequeParams{UserID: userID, IncomeSourceID: sourceID, PayOn: postgres.Date(payOn)}))
}

func (r *Repository) InsertSetAsideRule(ctx context.Context, userID, sourceID int64, rule appcash.SetAsideRule) (appcash.SetAsideRule, error) {
	params := sqlc.InsertSetAsideRuleParams{
		UserID: userID, IncomeSourceID: sourceID, Amount: postgres.Numeric(rule.AmountCents),
		StartsOn: postgres.Date(rule.StartsOn), EndsOn: postgres.Date(rule.EndsOn),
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
	return found(r.queries().EndSetAsideRule(ctx, sqlc.EndSetAsideRuleParams{UserID: userID, ID: ruleID, EndsOn: postgres.Date(endsOn)}))
}

// ---- planned costs ----

func (r *Repository) ListPlannedCosts(ctx context.Context, userID int64) ([]appcash.PlannedCost, error) {
	rows, err := r.queries().ListPlannedCosts(ctx, userID)
	if err != nil {
		return nil, mapError(err)
	}
	costs, err := recurring.Costs(ctx, r.queries(), rows)
	return costs, mapError(err)
}

// every splits how often a cost repeats into its columns.
func every(cost appcash.PlannedCost) (count *int32, unit *string) {
	if cost.Every == nil {
		return nil, nil
	}
	n, u := int32(cost.Every.Count), string(cost.Every.Unit)
	return &n, &u
}

func (r *Repository) InsertPlannedCost(ctx context.Context, userID int64, c appcash.PlannedCost) (appcash.PlannedCost, error) {
	count, unit := every(c)
	row, err := r.queries().InsertPlannedCost(ctx, sqlc.InsertPlannedCostParams{
		UserID: userID, Name: c.Name, Kind: string(c.Kind), Amount: postgres.Numeric(&c.AmountCents), Varies: c.Varies, FirstDueOn: postgres.Date(c.FirstDueOn),
		EveryCount: count, EveryUnit: unit, SaveUp: c.SaveUp, EndsOn: postgres.Date(c.EndsOn), CategoryID: c.CategoryID, HouseholdID: c.HouseholdID,
		PaidFromAccountID: c.PaidFromAccountID, BudgetMonthOffset: int16(c.BudgetMonthOffset),
		Notes: c.Notes,
	})
	if err != nil {
		return appcash.PlannedCost{}, mapError(err)
	}
	c.ID, c.UserID = row.ID, userID
	return c, r.saveParts(ctx, c)
}

func (r *Repository) UpdatePlannedCost(ctx context.Context, userID int64, c appcash.PlannedCost) error {
	count, unit := every(c)
	err := found(r.queries().UpdatePlannedCost(ctx, sqlc.UpdatePlannedCostParams{
		ID: c.ID, UserID: userID, Name: c.Name, Kind: string(c.Kind), Amount: postgres.Numeric(&c.AmountCents), Varies: c.Varies, FirstDueOn: postgres.Date(c.FirstDueOn),
		EveryCount: count, EveryUnit: unit, SaveUp: c.SaveUp, EndsOn: postgres.Date(c.EndsOn), CategoryID: c.CategoryID, HouseholdID: c.HouseholdID,
		PaidFromAccountID: c.PaidFromAccountID, BudgetMonthOffset: int16(c.BudgetMonthOffset),
		Notes: c.Notes,
	}))
	if err != nil {
		return err
	}
	return r.saveParts(ctx, c)
}

// saveParts replaces a cost's statement names and later prices.
func (r *Repository) saveParts(ctx context.Context, c appcash.PlannedCost) error {
	q := r.queries()
	if err := errors.Join(q.DeletePlannedCostNames(ctx, c.ID), q.DeletePlannedCostPrices(ctx, c.ID)); err != nil {
		return mapError(err)
	}
	for _, name := range c.Statement {
		if err := q.InsertPlannedCostName(ctx, sqlc.InsertPlannedCostNameParams{PlannedCostID: c.ID, Name: name}); err != nil {
			return mapError(err)
		}
	}
	for _, price := range c.Prices {
		if err := q.InsertPlannedCostPrice(ctx, sqlc.InsertPlannedCostPriceParams{PlannedCostID: c.ID, StartsOn: postgres.Date(price.StartsOn), Amount: postgres.Numeric(&price.AmountCents)}); err != nil {
			return mapError(err)
		}
	}
	return nil
}

func (r *Repository) SyncBudgets(ctx context.Context, userID int64, sync appcash.BudgetSync) ([]appcash.LineChange, error) {
	q := r.queries()
	budgets, err := q.ListLaterBudgets(ctx, sqlc.ListLaterBudgetsParams{UserID: userID, Since: postgres.Date(sync.From)})
	if err != nil {
		return nil, mapError(err)
	}
	var out []appcash.LineChange
	for _, budget := range budgets {
		changes, err := recurring.Follow(ctx, q, budget, recurring.Options{AlreadyIn: sync.AlreadyIn, Record: true, Reason: sync.Reason})
		if err != nil {
			return nil, mapError(err)
		}
		out = append(out, changes...)
	}
	return out, nil
}

func (r *Repository) SaveOccurrence(ctx context.Context, userID, costID int64, o appcash.Occurrence) error {
	return found(r.queries().SaveOccurrence(ctx, sqlc.SaveOccurrenceParams{
		UserID: userID, PlannedCostID: costID, DueOn: postgres.Date(o.DueOn), MovedTo: postgres.Date(o.MovedTo), Amount: postgres.Numeric(o.AmountCents),
		Status: string(o.Status), PaidOn: postgres.Date(o.PaidOn), PaidAt: postgres.Instant(o.PaidAt),
		PaidFromAccountID: o.PaidFromAccountID, TransactionID: o.TransactionID,
	}))
}

func (r *Repository) DeleteOccurrence(ctx context.Context, userID, costID int64, dueOn appcash.Date) error {
	return mapError(r.queries().DeleteOccurrence(ctx, sqlc.DeleteOccurrenceParams{UserID: userID, PlannedCostID: costID, DueOn: postgres.Date(dueOn)}))
}

// ---- lookups and settings ----

func transactionFrom(row sqlc.Transaction) appcash.Transaction {
	t := appcash.Transaction{
		ID: row.ID, AuthorID: row.AuthorID, HouseholdID: row.HouseholdID, CategoryID: row.CategoryID, AccountID: row.AccountID,
		// The column is a float; round to the cent as the budget report does.
		AmountCents: postgres.RoundCents(row.Amount), At: row.TransactionDate.Time, RecordedAt: row.CreatedAt.Time,
	}
	if row.Description != nil {
		t.Description = *row.Description
	}
	return t
}

func (r *Repository) ListSpending(ctx context.Context, userID int64, since appcash.Date) ([]appcash.Transaction, error) {
	start := since.Time()
	rows, err := r.queries().ListOwnTransactions(ctx, sqlc.ListOwnTransactionsParams{UserID: userID, Since: postgres.Instant(&start)})
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]appcash.Transaction, 0, len(rows))
	for _, row := range rows {
		out = append(out, transactionFrom(row))
	}
	return out, nil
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
	cushion, err := postgres.Cents(row.Cushion)
	return appcash.Settings{
		CushionCents: cushion, HorizonDays: int(row.HorizonDays), MaxAgeDays: int(row.MaxAgeDays),
		CheckDays: int(row.CheckDays), SaveFromMonths: int(row.SaveFromMonths),
	}, mapError(err)
}

func (r *Repository) SaveSettings(ctx context.Context, userID int64, s appcash.Settings) error {
	return mapError(r.queries().SaveCashSettings(ctx, sqlc.SaveCashSettingsParams{
		UserID: userID, Cushion: postgres.Numeric(&s.CushionCents), HorizonDays: int32(s.HorizonDays), MaxAgeDays: int32(s.MaxAgeDays),
		CheckDays: int32(s.CheckDays), SaveFromMonths: int32(s.SaveFromMonths),
	}))
}
