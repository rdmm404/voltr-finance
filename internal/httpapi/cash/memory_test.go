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
	balances    []appcash.Balance
	checkpoints []appcash.Date
	sources     []appcash.IncomeSource
	costs       []appcash.PlannedCost
	settings    appcash.Settings
}

func (m *memory) id() int64 { m.next++; return m.next }

func (m *memory) Lock(context.Context, int64, appcash.Rows) error                       { return nil }
func (m *memory) Atomically(_ context.Context, fn func(appcash.Repository) error) error { return fn(m) }
func (m *memory) Load(context.Context, int64, []int64, time.Time) (appcash.Snapshot, error) {
	snapshot := appcash.Snapshot{Sources: m.sources, Settings: m.settings}
	for _, a := range m.accounts {
		state := appcash.AccountState{Account: a}
		for _, b := range m.balances {
			if b.AccountID == a.ID {
				state.Balance = &b
			}
		}
		snapshot.Accounts = append(snapshot.Accounts, state)
	}
	return snapshot, nil
}
func (m *memory) ListAccounts(context.Context, int64) ([]appcash.Account, error) {
	return slices.Clone(m.accounts), nil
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
func (m *memory) InsertBalance(_ context.Context, _ int64, b appcash.Balance) error {
	m.balances = append(m.balances, b)
	return nil
}
func (m *memory) ListBalances(_ context.Context, _, accountID int64) ([]appcash.Balance, error) {
	var out []appcash.Balance
	for _, b := range m.balances {
		if b.AccountID == accountID {
			out = append([]appcash.Balance{b}, out...)
		}
	}
	return out, nil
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
	s.Paycheques, s.Rules = stored.Paycheques, stored.Rules
	*stored = s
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
func (m *memory) InsertSetAsideRule(_ context.Context, _, sourceID int64, r appcash.SetAsideRule) (appcash.SetAsideRule, error) {
	r.ID = m.id()
	s := m.source(sourceID)
	s.Rules = append(s.Rules, r)
	return r, nil
}
func (m *memory) EndSetAsideRule(_ context.Context, _, ruleID int64, endsOn appcash.Date) error {
	for _, s := range m.sources {
		for i := range s.Rules {
			if s.Rules[i].ID == ruleID {
				s.Rules[i].EndsOn = endsOn
				return nil
			}
		}
	}
	return apperrors.NotFound(appcash.CodeNotFound, "set-aside rule was not found", nil)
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
func (m *memory) FindTransaction(_ context.Context, _, id int64) (appcash.Transaction, error) {
	if id != 77 {
		return appcash.Transaction{}, apperrors.NotFound(appcash.CodeNotFound, "transaction was not found", nil)
	}
	return appcash.Transaction{ID: id, At: time.Date(2026, 3, 2, 17, 0, 0, 0, time.UTC)}, nil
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
