package cash

import (
	"context"
	"slices"
	"strings"
	"time"

	appcash "rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
)

// memory is a single-user repository, so the handlers run against the real service.
type memory struct {
	next        int64
	accounts    []appcash.Account
	readings    []appcash.Reading
	transfers   []appcash.Transfer
	spending    []appcash.Transaction
	changes     []appcash.LineChange
	checkpoints []appcash.Date
	sources     []appcash.IncomeSource
	costs       []appcash.PlannedCost
	settings    appcash.Settings
}

func (m *memory) id() int64 { m.next++; return m.next }

func (m *memory) Lock(context.Context, int64, appcash.Rows) error                       { return nil }
func (m *memory) Atomically(_ context.Context, fn func(appcash.Repository) error) error { return fn(m) }
func (m *memory) Load(ctx context.Context, userID int64, _ []int64, _ time.Time) (appcash.Snapshot, error) {
	snapshot := appcash.Snapshot{UserID: 1, Sources: m.sources, Costs: m.costs, Settings: m.settings, Transfers: m.transfers, Transactions: m.spending}
	accounts, _ := m.ListAccounts(ctx, userID)
	for _, a := range accounts {
		if a.ClosedOn != "" {
			if a.Kind == appcash.Pocket {
				snapshot.ClosedPockets = append(snapshot.ClosedPockets, a)
			}
			continue
		}
		state := appcash.AccountState{Account: a}
		for _, r := range m.readings {
			if r.AccountID == a.ID {
				state.Readings = append(state.Readings, r)
			}
		}
		snapshot.Accounts = append(snapshot.Accounts, state)
	}
	return snapshot, nil
}
func (m *memory) ListAccounts(context.Context, int64) ([]appcash.Account, error) {
	out := slices.Clone(m.accounts)
	for i, a := range out {
		if a.ParentID != nil {
			out[i].Parent = out[slices.IndexFunc(out, func(v appcash.Account) bool { return v.ID == *a.ParentID })].Name
		}
	}
	return out, nil
}
func (m *memory) InsertAccount(_ context.Context, _ int64, a appcash.Account) (appcash.Account, error) {
	a.ID = m.id()
	m.accounts = append(m.accounts, a)
	return a, nil
}
func (m *memory) UpdateAccount(_ context.Context, _ int64, a appcash.Account) error {
	i := slices.IndexFunc(m.accounts, func(v appcash.Account) bool { return v.ID == a.ID })
	m.accounts[i] = a
	return nil
}
func (m *memory) InsertReading(_ context.Context, _ int64, r appcash.Reading) error {
	r.ID, r.RecordedAt = m.id(), r.AsOf
	m.readings = append(m.readings, r)
	return nil
}
func (m *memory) ListReadings(context.Context, int64) ([]appcash.Reading, error) {
	return slices.Clone(m.readings), nil
}
func (m *memory) SaveAdjustment(_ context.Context, _, readingID, cents int64, reason string) error {
	r := &m.readings[slices.IndexFunc(m.readings, func(r appcash.Reading) bool { return r.ID == readingID })]
	r.AdjustmentCents, r.Reason = &cents, reason
	if cents == 0 {
		r.AdjustmentCents, r.Reason = nil, ""
	}
	return nil
}
func (m *memory) InsertTransfer(_ context.Context, _ int64, t appcash.Transfer) (appcash.Transfer, error) {
	t.ID = m.id()
	m.transfers = append([]appcash.Transfer{t}, m.transfers...)
	return t, nil
}
func (m *memory) ListTransfers(context.Context, int64) ([]appcash.Transfer, error) {
	return slices.Clone(m.transfers), nil
}
func (m *memory) DeleteTransfer(_ context.Context, _, id int64) error {
	n := len(m.transfers)
	if m.transfers = slices.DeleteFunc(m.transfers, func(t appcash.Transfer) bool { return t.ID == id }); len(m.transfers) == n {
		return apperrors.NotFound(appcash.CodeNotFound, "transfer was not found", nil)
	}
	return nil
}
func (m *memory) SyncBudgets(context.Context, int64, appcash.BudgetSync) ([]appcash.LineChange, error) {
	return m.changes, nil
}
func (m *memory) ListSpending(context.Context, int64, appcash.Date) ([]appcash.Transaction, error) {
	return m.spending, nil
}
func (m *memory) InsertCheckpoint(_ context.Context, _ int64, d appcash.Date) error {
	m.checkpoints = append(m.checkpoints, d)
	return nil
}
func (m *memory) ListCheckpoints(context.Context, int64) ([]appcash.Checkpoint, error) {
	return nil, nil
}
func (m *memory) ListIncomeSources(context.Context, int64) ([]appcash.IncomeSource, error) {
	out := slices.Clone(m.sources)
	for i := range out {
		out[i].Paycheques = slices.Clone(out[i].Paycheques)
	}
	return out, nil
}
func (m *memory) source(id int64) *appcash.IncomeSource {
	return &m.sources[slices.IndexFunc(m.sources, func(v appcash.IncomeSource) bool { return v.ID == id })]
}
func (m *memory) InsertIncomeSource(_ context.Context, _ int64, s appcash.IncomeSource) (appcash.IncomeSource, error) {
	s.ID = m.id()
	m.sources = append(m.sources, s)
	return s, nil
}
func (m *memory) UpdateIncomeSource(_ context.Context, _ int64, s appcash.IncomeSource) error {
	stored := m.source(s.ID)
	s.Paycheques = stored.Paycheques
	*stored = s
	return nil
}
func (m *memory) SavePayroll(_ context.Context, sourceID int64, p appcash.Payroll) error {
	m.source(sourceID).Payroll = p
	return nil
}
func (m *memory) SavePaycheque(ctx context.Context, userID, sourceID int64, p appcash.Paycheque) error {
	_ = m.DeletePaycheque(ctx, userID, sourceID, p.PayOn)
	if p.ID == 0 {
		p.ID = m.id()
	}
	s := m.source(sourceID)
	s.Paycheques = append(s.Paycheques, p)
	return nil
}
func (m *memory) DeletePaycheque(_ context.Context, _, sourceID int64, payOn appcash.Date) error {
	s := m.source(sourceID)
	s.Paycheques = slices.DeleteFunc(s.Paycheques, func(p appcash.Paycheque) bool { return p.PayOn == payOn })
	return nil
}
func (m *memory) ListPlannedCosts(context.Context, int64) ([]appcash.PlannedCost, error) {
	out := slices.Clone(m.costs)
	for i := range out {
		out[i].Occurrences = slices.Clone(out[i].Occurrences)
	}
	return out, nil
}
func (m *memory) cost(id int64) *appcash.PlannedCost {
	return &m.costs[slices.IndexFunc(m.costs, func(v appcash.PlannedCost) bool { return v.ID == id })]
}
func (m *memory) InsertPlannedCost(_ context.Context, _ int64, c appcash.PlannedCost) (appcash.PlannedCost, error) {
	c.ID = m.id()
	m.costs = append(m.costs, c)
	return c, nil
}
func (m *memory) UpdatePlannedCost(_ context.Context, _ int64, c appcash.PlannedCost) error {
	*m.cost(c.ID) = c
	return nil
}
func (m *memory) SaveOccurrence(ctx context.Context, userID, costID int64, o appcash.Occurrence) error {
	_ = m.DeleteOccurrence(ctx, userID, costID, o.DueOn)
	c := m.cost(costID)
	c.Occurrences = append(c.Occurrences, o)
	return nil
}
func (m *memory) DeleteOccurrence(_ context.Context, _, costID int64, dueOn appcash.Date) error {
	c := m.cost(costID)
	c.Occurrences = slices.DeleteFunc(c.Occurrences, func(o appcash.Occurrence) bool { return o.DueOn == dueOn })
	return nil
}
func (m *memory) SetUnlinked(_ context.Context, _, costID, id int64, unlinked bool) error {
	c := m.cost(costID)
	c.Unlinked = slices.DeleteFunc(slices.Clone(c.Unlinked), func(x int64) bool { return x == id })
	if unlinked {
		c.Unlinked = append(c.Unlinked, id)
	}
	return nil
}
func (m *memory) FindTransaction(_ context.Context, _, id int64) (appcash.Transaction, error) {
	i := slices.IndexFunc(m.spending, func(t appcash.Transaction) bool { return t.ID == id })
	if i < 0 {
		return appcash.Transaction{}, apperrors.NotFound(appcash.CodeNotFound, "transaction was not found", nil)
	}
	return m.spending[i], nil
}
func (m *memory) ResolveCategory(_ context.Context, id *int64, code string) (int64, error) {
	if id != nil {
		return *id, nil
	}
	if strings.EqualFold(code, "rent") {
		return 3, nil
	}
	return 0, apperrors.NotFound(apperrors.CodeCategoryNotFound, "category was not found", nil)
}
func (m *memory) IsHouseholdMember(_ context.Context, _, householdID int64) (bool, error) {
	return householdID == 1, nil
}
func (m *memory) GetSettings(context.Context, int64) (appcash.Settings, error) {
	return m.settings, nil
}
func (m *memory) SaveSettings(_ context.Context, _ int64, s appcash.Settings) error {
	m.settings = s
	return nil
}
