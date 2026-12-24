package cash

import (
	"context"
	"slices"
	"strings"
	"time"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/patch"
)

const (
	CodeNotFound apperrors.Code = "cash_not_found"
	CodeConflict apperrors.Code = "cash_conflict"
)

// Ref selects a record by id, or else by name, ignoring case.
type Ref struct {
	ID   int64
	Name string
}

// When is an instant if it is known, else a day, else now.
type When struct {
	At time.Time
	On Date
}

type Checkpoint struct {
	CompleteThrough Date      `json:"completeThrough"`
	RecordedAt      time.Time `json:"recordedAt"`
}

type Service struct {
	repo Repository
	now  func() time.Time
}

func NewService(repo Repository, now func() time.Time) *Service {
	return &Service{repo: repo, now: now}
}

// Position is the whole cash answer as of now.
func (s *Service) Position(ctx context.Context, userID int64, householdIDs []int64, now time.Time) (Position, error) {
	if userID <= 0 {
		return Position{}, apperrors.Validation("user is required")
	}
	snapshot, err := s.repo.Load(ctx, userID, householdIDs, now)
	if err != nil {
		return Position{}, apperrors.Normalize(err)
	}
	return Calculate(snapshot, now), nil
}

func (s *Service) today() Date { return DateOf(s.now()) }

// mark resolves when something happened: its day, and the instant only if known.
func (s *Service) mark(when When) (Date, *time.Time, error) {
	now := s.now()
	on, at := when.On, (*time.Time)(nil)
	switch {
	case !when.At.IsZero():
		instant := when.At
		on, at = DateOf(instant), &instant
		// Midnight or noon to the second is how a day alone gets written.
		if dayOnly(instant) {
			at = nil
			if on > DateOf(now) {
				return "", nil, apperrors.Validation("that has not happened yet")
			}
		}
	case on == "":
		on, at = DateOf(now), &now
	case !on.Valid():
		return "", nil, apperrors.Validation("dates are YYYY-MM-DD")
	}
	if on > DateOf(now) || (at != nil && at.After(now)) {
		return "", nil, apperrors.Validation("that has not happened yet")
	}
	return on, at, nil
}

func (s *Service) atomically(ctx context.Context, fn func(Repository) error) error {
	return apperrors.Normalize(s.repo.Atomically(ctx, fn))
}

func notFound(what string) error { return apperrors.NotFound(CodeNotFound, what+" was not found", nil) }
func conflict(message string) error {
	return apperrors.Conflict(CodeConflict, message, nil)
}

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", apperrors.Validation("a name is required")
	}
	return name, nil
}

// ---- accounts and balances ----

// changing runs a read-then-write on rows no one else may change meanwhile.
func (s *Service) changing(ctx context.Context, userID int64, rows Rows, fn func(Repository) error) error {
	return s.atomically(ctx, func(repo Repository) error {
		if err := repo.Lock(ctx, userID, rows); err != nil {
			return err
		}
		return fn(repo)
	})
}

func (s *Service) ListAccounts(ctx context.Context, userID int64) ([]Account, error) {
	items, err := s.repo.ListAccounts(ctx, userID)
	return items, apperrors.Normalize(err)
}

func findAccount(ctx context.Context, repo Repository, userID int64, ref Ref) (Account, error) {
	items, err := repo.ListAccounts(ctx, userID)
	if err != nil {
		return Account{}, err
	}
	for _, a := range items {
		if (ref.ID != 0 && a.ID == ref.ID) || (ref.ID == 0 && strings.EqualFold(a.Name, strings.TrimSpace(ref.Name))) {
			return a, nil
		}
	}
	return Account{}, notFound("account")
}

func (s *Service) AddAccount(ctx context.Context, userID int64, name string, kind AccountKind) (Account, error) {
	name, err := cleanName(name)
	if err != nil {
		return Account{}, err
	}
	if !slices.Contains([]AccountKind{Chequing, Card, Savings, Investment}, kind) {
		return Account{}, apperrors.Validation("account kind is chequing, card, savings or investment")
	}
	var created Account
	err = s.atomically(ctx, func(repo Repository) error {
		items, err := repo.ListAccounts(ctx, userID)
		if err != nil {
			return err
		}
		for _, a := range items {
			if strings.EqualFold(a.Name, name) {
				return conflict("an account with that name already exists")
			}
			if kind == Chequing && a.Kind == Chequing && a.ClosedOn == "" {
				return conflict("close the current chequing account first")
			}
		}
		created, err = repo.InsertAccount(ctx, userID, Account{Name: name, Kind: kind})
		return err
	})
	return created, err
}

func (s *Service) RenameAccount(ctx context.Context, userID int64, ref Ref, name string) error {
	name, err := cleanName(name)
	if err != nil {
		return err
	}
	return s.changing(ctx, userID, AccountRows, func(repo Repository) error {
		account, err := findAccount(ctx, repo, userID, ref)
		if err != nil {
			return err
		}
		account.Name = name
		return repo.UpdateAccount(ctx, userID, account)
	})
}

// CloseAccount stops an account counting from the given day (today if empty).
func (s *Service) CloseAccount(ctx context.Context, userID int64, ref Ref, on Date) error {
	if on == "" {
		on = s.today()
	}
	if !on.Valid() || on > s.today() {
		return apperrors.Validation("the closing date must not be in the future")
	}
	return s.changing(ctx, userID, AccountRows, func(repo Repository) error {
		account, err := findAccount(ctx, repo, userID, ref)
		if err != nil {
			return err
		}
		// A cost still to be paid from it would be left naming nothing.
		if err := repo.Lock(ctx, userID, PlannedCostRows); err != nil {
			return err
		}
		costs, err := repo.ListPlannedCosts(ctx, userID)
		if err != nil {
			return err
		}
		var named []string
		for _, cost := range costs {
			if cost.PaidFromAccountID != nil && *cost.PaidFromAccountID == account.ID && stillOpen(cost) {
				named = append(named, cost.Name)
			}
		}
		if len(named) > 0 {
			return conflict("costs still to be paid name that account: " + strings.Join(named, ", ") +
				". Give each another with costs edit NAME --from-account ACCOUNT, or end it with costs end")
		}
		account.ClosedOn = on
		return repo.UpdateAccount(ctx, userID, account)
	})
}

// stillOpen reports a cost with a due date that is not paid or skipped.
func stillOpen(cost PlannedCost) bool {
	last := cost.EndsOn
	if last == "" {
		if cost.EveryMonths != nil {
			return true
		}
		last = cost.FirstDueOn
	}
	return slices.ContainsFunc(occurrences(cost, last), func(o Occurrence) bool { return o.Status == Expected })
}

type BalanceInput struct {
	Account     Ref
	AmountCents int64 // on cards, positive is owed
}

// RecordBalances appends balances taken at the same moment, all or none.
func (s *Service) RecordBalances(ctx context.Context, userID int64, balances []BalanceInput, when When, source string) error {
	on, at, err := s.mark(when)
	if err != nil {
		return err
	}
	// A balance needs an instant: a bare past day is read as its noon.
	var asOf time.Time
	switch {
	case at != nil:
		asOf = *at
	case on == s.today():
		asOf = s.now()
	default:
		asOf = Noon(on)
	}
	if source == "" {
		source = "manual"
	}
	if source != "manual" && source != "import" {
		return apperrors.Validation("source is manual or import")
	}
	if len(balances) == 0 {
		return apperrors.Validation("at least one balance is required")
	}
	return s.atomically(ctx, func(repo Repository) error {
		seen := map[int64]bool{}
		for _, input := range balances {
			account, err := findAccount(ctx, repo, userID, input.Account)
			if err != nil {
				return err
			}
			if account.ClosedOn != "" || seen[account.ID] {
				return apperrors.Validation("each balance needs a different open account")
			}
			seen[account.ID] = true
			if err := repo.InsertBalance(ctx, userID, Balance{AccountID: account.ID, AmountCents: input.AmountCents, AsOf: asOf, Source: source}); err != nil {
				return err
			}
		}
		return nil
	})
}

// ListBalances returns an account's history, newest first.
func (s *Service) ListBalances(ctx context.Context, userID int64, ref Ref) ([]Balance, error) {
	account, err := findAccount(ctx, s.repo, userID, ref)
	if err != nil {
		return nil, apperrors.Normalize(err)
	}
	items, err := s.repo.ListBalances(ctx, userID, account.ID)
	return items, apperrors.Normalize(err)
}

// SetCheckpoint says that every transaction up to and including a day is entered.
func (s *Service) SetCheckpoint(ctx context.Context, userID int64, through Date) error {
	if through == "" {
		through = s.today()
	}
	if !through.Valid() || through > s.today() {
		return apperrors.Validation("the checkpoint must not be in the future")
	}
	return apperrors.Normalize(s.repo.InsertCheckpoint(ctx, userID, through))
}

// ListCheckpoints returns them newest first; the first one is in force.
func (s *Service) ListCheckpoints(ctx context.Context, userID int64) ([]Checkpoint, error) {
	items, err := s.repo.ListCheckpoints(ctx, userID)
	return items, apperrors.Normalize(err)
}

// ---- settings ----

func (s *Service) Settings(ctx context.Context, userID int64) (Settings, error) {
	settings, err := s.repo.GetSettings(ctx, userID)
	return settings, apperrors.Normalize(err)
}

func (s *Service) SaveSettings(ctx context.Context, userID int64, settings Settings) error {
	if err := validSettings(settings); err != nil {
		return err
	}
	return apperrors.Normalize(s.repo.SaveSettings(ctx, userID, settings))
}

// ChangeSettings edits the stored settings, so that two changes to different
// ones both last.
func (s *Service) ChangeSettings(ctx context.Context, userID int64, change func(*Settings)) (Settings, error) {
	var settings Settings
	err := s.changing(ctx, userID, SettingsRows, func(repo Repository) error {
		var err error
		if settings, err = repo.GetSettings(ctx, userID); err != nil {
			return err
		}
		change(&settings)
		if err := validSettings(settings); err != nil {
			return err
		}
		return repo.SaveSettings(ctx, userID, settings)
	})
	return settings, err
}

func validSettings(settings Settings) error {
	if settings.CushionCents < 0 || settings.HorizonDays < 0 || settings.HorizonDays > 366 || settings.MaxAgeDays < 0 {
		return apperrors.Validation("cushion and ages must not be negative, and the horizon is at most 366 days")
	}
	return nil
}

// ---- income sources ----

type IncomeSourceInput struct {
	Name        string
	Frequency   Frequency
	AnchorOn    Date
	SecondDay   int
	AmountCents int64
}

type IncomeSourcePatch struct {
	Name        patch.Field[string]
	Frequency   patch.Field[Frequency]
	AnchorOn    patch.Field[Date]
	SecondDay   patch.Field[int]
	AmountCents patch.Field[int64]
}

func validSource(source IncomeSource) error {
	if _, ok := patternTolerance[source.Frequency]; !ok {
		return apperrors.Validation("frequency is weekly, biweekly, semimonthly or monthly")
	}
	if !source.AnchorOn.Valid() || source.AmountCents <= 0 {
		return apperrors.Validation("an anchor payday and a positive amount are required")
	}
	if (source.Frequency == Semimonthly) != (source.SecondDay != 0) || source.SecondDay < 0 || source.SecondDay > 31 {
		return apperrors.Validation("a second day of month (1-31) is for semimonthly pay only")
	}
	return nil
}

func (s *Service) ListIncomeSources(ctx context.Context, userID int64) ([]IncomeSource, error) {
	items, err := s.repo.ListIncomeSources(ctx, userID)
	return items, apperrors.Normalize(err)
}

func findSource(ctx context.Context, repo Repository, userID int64, ref Ref) (IncomeSource, error) {
	items, err := repo.ListIncomeSources(ctx, userID)
	if err != nil {
		return IncomeSource{}, err
	}
	// An open source wins over an ended one of the same name.
	found, ok := IncomeSource{}, false
	for _, item := range items {
		if ref.ID != 0 && item.ID == ref.ID {
			return item, nil
		}
		if ref.ID == 0 && strings.EqualFold(item.Name, strings.TrimSpace(ref.Name)) && (!ok || item.EndsOn == "") {
			found, ok = item, true
		}
	}
	if !ok {
		return IncomeSource{}, notFound("income source")
	}
	return found, nil
}

func nameTaken(ctx context.Context, repo Repository, userID int64, name string, except int64) error {
	items, err := repo.ListIncomeSources(ctx, userID)
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.ID != except && item.EndsOn == "" && strings.EqualFold(item.Name, name) {
			return conflict("an income source with that name already exists")
		}
	}
	return nil
}

func (s *Service) AddIncomeSource(ctx context.Context, userID int64, input IncomeSourceInput) (IncomeSource, error) {
	name, err := cleanName(input.Name)
	if err != nil {
		return IncomeSource{}, err
	}
	source := IncomeSource{Name: name, Frequency: input.Frequency, AnchorOn: input.AnchorOn, SecondDay: input.SecondDay, AmountCents: input.AmountCents}
	if err := validSource(source); err != nil {
		return IncomeSource{}, err
	}
	err = s.atomically(ctx, func(repo Repository) error {
		if err := nameTaken(ctx, repo, userID, name, 0); err != nil {
			return err
		}
		source, err = repo.InsertIncomeSource(ctx, userID, source)
		return err
	})
	return source, err
}

func apply[T any](field patch.Field[T], target *T) {
	if !field.Present() {
		return
	}
	var zero T
	if field.Value() == nil {
		*target = zero
		return
	}
	*target = *field.Value()
}

func (s *Service) EditIncomeSource(ctx context.Context, userID int64, ref Ref, edit IncomeSourcePatch) error {
	return s.changing(ctx, userID, IncomeSourceRows, func(repo Repository) error {
		source, err := findSource(ctx, repo, userID, ref)
		if err != nil {
			return err
		}
		apply(edit.Name, &source.Name)
		apply(edit.Frequency, &source.Frequency)
		apply(edit.AnchorOn, &source.AnchorOn)
		apply(edit.SecondDay, &source.SecondDay)
		apply(edit.AmountCents, &source.AmountCents)
		if source.Name, err = cleanName(source.Name); err != nil {
			return err
		}
		if err := validSource(source); err != nil {
			return err
		}
		if err := nameTaken(ctx, repo, userID, source.Name, source.ID); err != nil {
			return err
		}
		return repo.UpdateIncomeSource(ctx, userID, source)
	})
}

// untouched reports a row that records nothing a person did to that pay.
func untouched(p Paycheque) bool {
	return p.ReceivedOn == "" && p.SetAsideCents == nil && p.MovedOn == "" && p.WaitingAsOf == nil
}

// EndIncomeSource stops pays after a last payday and drops untouched rows beyond it.
func (s *Service) EndIncomeSource(ctx context.Context, userID int64, ref Ref, lastPayOn Date) error {
	if !lastPayOn.Valid() {
		return apperrors.Validation("the last payday is required")
	}
	return s.changing(ctx, userID, IncomeSourceRows, func(repo Repository) error {
		source, err := findSource(ctx, repo, userID, ref)
		if err != nil {
			return err
		}
		source.EndsOn = lastPayOn
		for _, pay := range source.Paycheques {
			if pay.PayOn > lastPayOn && untouched(pay) {
				if err := repo.DeletePaycheque(ctx, userID, source.ID, pay.PayOn); err != nil {
					return err
				}
			}
		}
		return repo.UpdateIncomeSource(ctx, userID, source)
	})
}

// ---- paycheques ----

// ScheduledPay is one line of a payroll calendar; a nil amount follows the source.
type ScheduledPay struct {
	PayOn       Date
	AmountCents *int64
}

// LoadSchedule replaces the expected, untouched pays between the first and last
// date given. Received pays are never changed.
func (s *Service) LoadSchedule(ctx context.Context, userID int64, ref Ref, pays []ScheduledPay) error {
	if len(pays) == 0 {
		return apperrors.Validation("the schedule is empty")
	}
	loaded := map[Date]*int64{}
	first, last := pays[0].PayOn, pays[0].PayOn
	for _, pay := range pays {
		if _, twice := loaded[pay.PayOn]; twice || !pay.PayOn.Valid() || (pay.AmountCents != nil && *pay.AmountCents < 0) {
			return apperrors.Validation("a schedule needs distinct dates and amounts that are not negative")
		}
		loaded[pay.PayOn] = pay.AmountCents
		first, last = min(first, pay.PayOn), max(last, pay.PayOn)
	}
	return s.changing(ctx, userID, IncomeSourceRows, func(repo Repository) error {
		source, err := findSource(ctx, repo, userID, ref)
		if err != nil {
			return err
		}
		existing := map[Date]Paycheque{}
		for _, row := range source.Paycheques {
			existing[row.PayOn] = row
			if _, kept := loaded[row.PayOn]; kept || row.PayOn < first || row.PayOn > last || row.ReceivedOn != "" {
				continue
			}
			if row.SetAsideCents != nil || row.MovedOn != "" {
				return conflict("the pay on " + string(row.PayOn) + " carries a set-aside choice and is not in the new schedule: clear it first")
			}
			if row.Origin == OriginSchedule {
				if err := repo.DeletePaycheque(ctx, userID, source.ID, row.PayOn); err != nil {
					return err
				}
			}
		}
		for _, pay := range pays {
			row, ok := existing[pay.PayOn]
			if ok && row.ReceivedOn != "" {
				continue
			}
			row.PayOn, row.Origin, row.ExpectedCents = pay.PayOn, OriginSchedule, pay.AmountCents
			if err := repo.SavePaycheque(ctx, userID, source.ID, row); err != nil {
				return err
			}
		}
		return nil
	})
}

// ListPaycheques returns stored and derived pays between two days.
func (s *Service) ListPaycheques(ctx context.Context, userID int64, ref Ref, from, to Date) ([]Paycheque, error) {
	if !from.Valid() || !to.Valid() || to < from || DaysBetween(from, to) > 1100 {
		return nil, apperrors.Validation("give a date range of at most three years")
	}
	source, err := findSource(ctx, s.repo, userID, ref)
	if err != nil {
		return nil, apperrors.Normalize(err)
	}
	out := []Paycheque{}
	for _, pay := range pays(source, from, to) {
		if pay.PayOn >= from && pay.PayOn <= to {
			out = append(out, pay.Paycheque)
		}
	}
	return out, nil
}

// touchPay returns the stored row for a pay, or the derived one ready to store.
// A date that is neither becomes a manual pay, unless it is close enough to a
// real payday that it is probably a mistake.
func touchPay(source IncomeSource, payOn Date) (Paycheque, error) {
	if !payOn.Valid() {
		return Paycheque{}, apperrors.Validation("the payday is required")
	}
	window := patternTolerance[source.Frequency]
	near := Date("")
	for _, pay := range pays(source, payOn.AddDays(-window), payOn.AddDays(window)) {
		if pay.PayOn == payOn {
			return pay.Paycheque, nil
		}
		if gap := DaysBetween(pay.PayOn, payOn); max(gap, -gap) <= window && !pay.beforeAnchor {
			near = pay.PayOn
		}
	}
	if near != "" {
		return Paycheque{}, apperrors.Validation("no pay on that date; the nearby payday is " + string(near))
	}
	return Paycheque{PayOn: payOn, Origin: OriginManual}, nil
}

func (s *Service) editPay(ctx context.Context, userID int64, ref Ref, payOn Date, edit func(*Paycheque)) error {
	return s.changing(ctx, userID, IncomeSourceRows, func(repo Repository) error {
		source, err := findSource(ctx, repo, userID, ref)
		if err != nil {
			return err
		}
		pay, err := touchPay(source, payOn)
		if err != nil {
			return err
		}
		edit(&pay)
		// A row that no longer says anything goes back to being derived.
		if pay.Origin == OriginManual && untouched(pay) && pay.ExpectedCents == nil {
			if pay.ID == 0 {
				return nil
			}
			return repo.DeletePaycheque(ctx, userID, source.ID, pay.PayOn)
		}
		return repo.SavePaycheque(ctx, userID, source.ID, pay)
	})
}

// ReceivePay records that a pay landed. PayOn names the payday it was for.
func (s *Service) ReceivePay(ctx context.Context, userID int64, ref Ref, payOn Date, amountCents int64, when When) error {
	on, at, err := s.mark(when)
	if err != nil {
		return err
	}
	if amountCents < 0 {
		return apperrors.Validation("the amount received must not be negative")
	}
	return s.editPay(ctx, userID, ref, payOn, func(p *Paycheque) {
		p.ReceivedOn, p.ReceivedAt, p.ReceivedCents, p.WaitingAsOf = on, at, &amountCents, nil
	})
}

func (s *Service) UndoReceivePay(ctx context.Context, userID int64, ref Ref, payOn Date) error {
	return s.editPay(ctx, userID, ref, payOn, func(p *Paycheque) { p.ReceivedOn, p.ReceivedAt, p.ReceivedCents = "", nil, nil })
}

// WaitForPay records that, as of now, a due pay has not landed.
func (s *Service) WaitForPay(ctx context.Context, userID int64, ref Ref, payOn Date) error {
	now := s.now()
	if payOn.Valid() && payOn > DateOf(now) {
		return apperrors.Validation("that pay is not due until " + string(payOn))
	}
	received := false
	err := s.editPay(ctx, userID, ref, payOn, func(p *Paycheque) {
		if received = p.ReceivedOn != ""; !received {
			p.WaitingAsOf = &now
		}
	})
	if err == nil && received {
		return apperrors.Validation("that pay is marked received: undo that first if it has not landed")
	}
	return err
}

// ChooseSetAside fixes what is set aside from one pay: 0 is "not this time" and
// nil goes back to the rules.
func (s *Service) ChooseSetAside(ctx context.Context, userID int64, ref Ref, payOn Date, amountCents *int64) error {
	if amountCents != nil && *amountCents < 0 {
		return apperrors.Validation("a set-aside must not be negative")
	}
	return s.editPay(ctx, userID, ref, payOn, func(p *Paycheque) { p.SetAsideCents = amountCents })
}

// MarkSetAsideMoved records that the money left chequing; nil undoes it.
func (s *Service) MarkSetAsideMoved(ctx context.Context, userID int64, ref Ref, payOn Date, when *When) error {
	var on Date
	var at *time.Time
	if when != nil {
		var err error
		if on, at, err = s.mark(*when); err != nil {
			return err
		}
	}
	return s.changing(ctx, userID, IncomeSourceRows, func(repo Repository) error {
		source, err := findSource(ctx, repo, userID, ref)
		if err != nil {
			return err
		}
		pay, err := touchPay(source, payOn)
		if err != nil {
			return err
		}
		// Moving money nothing sets aside would silently go unaccounted.
		if on != "" && setAsideFor(source, pay) == 0 {
			return apperrors.Validation("nothing is set aside from that pay: choose an amount first")
		}
		pay.MovedOn, pay.MovedAt = on, at
		if pay.Origin == OriginManual && untouched(pay) && pay.ExpectedCents == nil {
			if pay.ID == 0 {
				return nil
			}
			return repo.DeletePaycheque(ctx, userID, source.ID, pay.PayOn)
		}
		return repo.SavePaycheque(ctx, userID, source.ID, pay)
	})
}

// ---- set-aside rules ----

func (s *Service) AddSetAsideRule(ctx context.Context, userID int64, source Ref, rule SetAsideRule) (SetAsideRule, error) {
	if rule.StartsOn == "" {
		rule.StartsOn = s.today()
	}
	if !rule.StartsOn.Valid() || (rule.EndsOn != "" && (!rule.EndsOn.Valid() || rule.EndsOn < rule.StartsOn)) {
		return rule, apperrors.Validation("rule dates are invalid")
	}
	if rule.PayOfMonth != nil && (*rule.PayOfMonth < 1 || *rule.PayOfMonth > 5) {
		return rule, apperrors.Validation("the pay of the month is 1 to 5")
	}
	if rule.AmountCents != nil && *rule.AmountCents <= 0 {
		return rule, apperrors.Validation("the amount must be positive, or absent for the whole pay")
	}
	var created SetAsideRule
	err := s.atomically(ctx, func(repo Repository) error {
		found, err := findSource(ctx, repo, userID, source)
		if err != nil {
			return err
		}
		created, err = repo.InsertSetAsideRule(ctx, userID, found.ID, rule)
		return err
	})
	return created, err
}

// EndSetAsideRule stops a rule applying to pays after a day.
func (s *Service) EndSetAsideRule(ctx context.Context, userID, ruleID int64, endsOn Date) error {
	if !endsOn.Valid() {
		return apperrors.Validation("the end date is required")
	}
	return apperrors.Normalize(s.repo.EndSetAsideRule(ctx, userID, ruleID, endsOn))
}

func (s *Service) ListSetAsideRules(ctx context.Context, userID int64, source Ref) ([]SetAsideRule, error) {
	found, err := findSource(ctx, s.repo, userID, source)
	if err != nil {
		return nil, apperrors.Normalize(err)
	}
	return nonNil(found.Rules), nil
}

// ---- planned costs ----

type PlannedCostInput struct {
	Name              string
	AmountCents       int64
	FirstDueOn        Date
	EveryMonths       *int
	EndsOn            Date
	CategoryID        *int64
	CategoryCode      string
	HouseholdID       *int64
	PaidFrom          *Ref // chequing when absent
	BudgetMonthOffset int
	Confidence        Confidence
	Notes             string
}

type PlannedCostPatch struct {
	Name              patch.Field[string]
	AmountCents       patch.Field[int64]
	FirstDueOn        patch.Field[Date]
	EveryMonths       patch.Field[int]
	CategoryID        patch.Field[int64]
	HouseholdID       patch.Field[int64]
	PaidFrom          patch.Field[Ref]
	BudgetMonthOffset patch.Field[int]
	Confidence        patch.Field[Confidence]
	Notes             patch.Field[string]
}

func validCost(ctx context.Context, repo Repository, userID int64, cost PlannedCost) error {
	switch {
	case cost.AmountCents <= 0 || !cost.FirstDueOn.Valid():
		return apperrors.Validation("a positive amount and a due date are required")
	case cost.EveryMonths != nil && (*cost.EveryMonths < 1 || *cost.EveryMonths > 120):
		return apperrors.Validation("every_months is 1 to 120, or absent for a one-off")
	case cost.EndsOn != "" && (!cost.EndsOn.Valid() || cost.EndsOn < cost.FirstDueOn):
		return apperrors.Validation("the end date must not be before the first due date")
	case cost.BudgetMonthOffset != 0 && cost.BudgetMonthOffset != 1:
		return apperrors.Validation("the budget month offset is 0 or 1")
	case cost.CategoryID == nil && (cost.HouseholdID != nil || cost.BudgetMonthOffset != 0):
		return apperrors.Validation("a household or budget month needs a category")
	case !slices.Contains([]Confidence{Confirmed, Assumed, Rough}, cost.Confidence):
		return apperrors.Validation("confidence is confirmed, assumed or rough")
	}
	if cost.HouseholdID != nil {
		member, err := repo.IsHouseholdMember(ctx, userID, *cost.HouseholdID)
		if err != nil {
			return err
		}
		if !member {
			return notFound("household")
		}
	}
	items, err := repo.ListPlannedCosts(ctx, userID)
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.ID != cost.ID && item.EndsOn == "" && cost.EndsOn == "" && strings.EqualFold(item.Name, cost.Name) {
			return conflict("a planned cost with that name already exists")
		}
	}
	return nil
}

func (s *Service) ListPlannedCosts(ctx context.Context, userID int64) ([]PlannedCost, error) {
	items, err := s.repo.ListPlannedCosts(ctx, userID)
	return items, apperrors.Normalize(err)
}

func findCost(ctx context.Context, repo Repository, userID int64, ref Ref) (PlannedCost, error) {
	items, err := repo.ListPlannedCosts(ctx, userID)
	if err != nil {
		return PlannedCost{}, err
	}
	found, ok := PlannedCost{}, false
	for _, item := range items {
		if ref.ID != 0 && item.ID == ref.ID {
			return item, nil
		}
		if ref.ID == 0 && strings.EqualFold(item.Name, strings.TrimSpace(ref.Name)) && (!ok || item.EndsOn == "") {
			found, ok = item, true
		}
	}
	if !ok {
		return PlannedCost{}, notFound("planned cost")
	}
	return found, nil
}

func (s *Service) AddPlannedCost(ctx context.Context, userID int64, input PlannedCostInput) (PlannedCost, error) {
	name, err := cleanName(input.Name)
	if err != nil {
		return PlannedCost{}, err
	}
	cost := PlannedCost{
		Name: name, AmountCents: input.AmountCents, FirstDueOn: input.FirstDueOn, EveryMonths: input.EveryMonths,
		EndsOn: input.EndsOn, CategoryID: input.CategoryID, HouseholdID: input.HouseholdID,
		BudgetMonthOffset: input.BudgetMonthOffset, Confidence: input.Confidence, Notes: input.Notes,
	}
	if cost.Confidence == "" {
		cost.Confidence = Confirmed
	}
	// Every past date of a repeating cost counts as unpaid, so a distant start is a mistake.
	if cost.EveryMonths != nil && cost.FirstDueOn.Valid() && DaysBetween(cost.FirstDueOn, s.today()) > 31 {
		return PlannedCost{}, apperrors.Validation("start a repeating cost from its next or latest due date")
	}
	err = s.atomically(ctx, func(repo Repository) error {
		if input.CategoryID != nil || input.CategoryCode != "" {
			id, err := repo.ResolveCategory(ctx, input.CategoryID, input.CategoryCode)
			if err != nil {
				return err
			}
			cost.CategoryID = &id
		}
		if err := validCost(ctx, repo, userID, cost); err != nil {
			return err
		}
		if input.PaidFrom != nil {
			account, err := findAccount(ctx, repo, userID, *input.PaidFrom)
			if err != nil {
				return err
			}
			cost.PaidFromAccountID = &account.ID
		}
		cost, err = repo.InsertPlannedCost(ctx, userID, cost)
		return err
	})
	return cost, err
}

func optional[T any](field patch.Field[T], target **T) {
	if field.Present() {
		*target = field.Value()
	}
}

func (s *Service) EditPlannedCost(ctx context.Context, userID int64, ref Ref, edit PlannedCostPatch) error {
	return s.changing(ctx, userID, PlannedCostRows, func(repo Repository) error {
		cost, err := findCost(ctx, repo, userID, ref)
		if err != nil {
			return err
		}
		// Moving the dates would orphan what was marked and revive past ones as unpaid.
		if (edit.FirstDueOn.Present() || edit.EveryMonths.Present()) && len(cost.Occurrences) > 0 {
			return conflict("this cost has marked occurrences: end it and add a new one to change its dates")
		}
		apply(edit.Name, &cost.Name)
		apply(edit.AmountCents, &cost.AmountCents)
		apply(edit.FirstDueOn, &cost.FirstDueOn)
		optional(edit.EveryMonths, &cost.EveryMonths)
		optional(edit.CategoryID, &cost.CategoryID)
		optional(edit.HouseholdID, &cost.HouseholdID)
		apply(edit.BudgetMonthOffset, &cost.BudgetMonthOffset)
		apply(edit.Confidence, &cost.Confidence)
		apply(edit.Notes, &cost.Notes)
		if cost.Name, err = cleanName(cost.Name); err != nil {
			return err
		}
		if edit.CategoryID.Present() && cost.CategoryID != nil {
			if _, err := repo.ResolveCategory(ctx, cost.CategoryID, ""); err != nil {
				return err
			}
		}
		if edit.PaidFrom.Present() {
			cost.PaidFromAccountID = nil
			if ref := edit.PaidFrom.Value(); ref != nil {
				account, err := findAccount(ctx, repo, userID, *ref)
				if err != nil {
					return err
				}
				cost.PaidFromAccountID = &account.ID
			}
		}
		if err := validCost(ctx, repo, userID, cost); err != nil {
			return err
		}
		return repo.UpdatePlannedCost(ctx, userID, cost)
	})
}

// EndPlannedCost drops occurrences after a day. Ending before the first due date
// cancels the cost.
func (s *Service) EndPlannedCost(ctx context.Context, userID int64, ref Ref, endsOn Date) error {
	if !endsOn.Valid() {
		return apperrors.Validation("the end date is required")
	}
	return s.changing(ctx, userID, PlannedCostRows, func(repo Repository) error {
		cost, err := findCost(ctx, repo, userID, ref)
		if err != nil {
			return err
		}
		cost.EndsOn = endsOn
		return repo.UpdatePlannedCost(ctx, userID, cost)
	})
}

// ---- occurrences ----

// Payment says how an occurrence was paid. Everything is optional.
type Payment struct {
	When          When
	AmountCents   *int64
	Account       *Ref // what paid; chequing when absent
	TransactionID *int64
}

func (s *Service) editOccurrence(ctx context.Context, userID int64, ref Ref, dueOn Date, edit func(Repository, PlannedCost, *Occurrence) error) error {
	return s.changing(ctx, userID, PlannedCostRows, func(repo Repository) error {
		cost, err := findCost(ctx, repo, userID, ref)
		if err != nil {
			return err
		}
		occurrence := Occurrence{DueOn: dueOn, Status: Expected}
		i := slices.IndexFunc(cost.Occurrences, func(o Occurrence) bool { return o.DueOn == dueOn })
		switch {
		case i >= 0:
			occurrence = cost.Occurrences[i]
		case !dueOn.Valid() || !isDue(cost, dueOn):
			return apperrors.Validation("that is not a due date of this cost")
		}
		if err := edit(repo, cost, &occurrence); err != nil {
			return err
		}
		if occurrence.Status == Expected && occurrence.MovedTo == "" && occurrence.AmountCents == nil {
			return repo.DeleteOccurrence(ctx, userID, cost.ID, dueOn)
		}
		return repo.SaveOccurrence(ctx, userID, cost.ID, occurrence)
	})
}

func linkable(ctx context.Context, repo Repository, userID int64, cost PlannedCost, dueOn Date, transactionID int64) (Transaction, error) {
	t, err := repo.FindTransaction(ctx, userID, transactionID)
	if err != nil {
		return t, err
	}
	items, err := repo.ListPlannedCosts(ctx, userID)
	if err != nil {
		return t, err
	}
	for _, item := range items {
		for _, o := range item.Occurrences {
			if o.TransactionID != nil && *o.TransactionID == transactionID && (item.ID != cost.ID || o.DueOn != dueOn) {
				return t, conflict("that transaction already pays another cost")
			}
		}
	}
	return t, nil
}

// PayOccurrence marks a due date paid. A linked transaction dates the payment
// unless a time is given.
func (s *Service) PayOccurrence(ctx context.Context, userID int64, ref Ref, dueOn Date, payment Payment) error {
	if payment.AmountCents != nil && *payment.AmountCents <= 0 {
		return apperrors.Validation("the amount paid must be positive")
	}
	return s.editOccurrence(ctx, userID, ref, dueOn, func(repo Repository, cost PlannedCost, o *Occurrence) error {
		when := payment.When
		if payment.TransactionID != nil {
			t, err := linkable(ctx, repo, userID, cost, dueOn, *payment.TransactionID)
			if err != nil {
				return err
			}
			// Rent logged ahead is dated after it was paid; never date a payment in the future.
			if when.At.IsZero() && when.On == "" {
				when.On = min(DateOf(t.At), s.today())
			}
			o.TransactionID = payment.TransactionID
		}
		on, at, err := s.mark(when)
		if err != nil {
			return err
		}
		o.Status, o.PaidOn, o.PaidAt = Paid, on, at
		if payment.AmountCents != nil {
			o.AmountCents = payment.AmountCents
		}
		o.PaidFromAccountID = nil
		if payment.Account != nil {
			account, err := findAccount(ctx, repo, userID, *payment.Account)
			if err != nil {
				return err
			}
			o.PaidFromAccountID = &account.ID
		}
		return nil
	})
}

// LinkTransaction says which logged transaction paid a due date, marking it paid.
func (s *Service) LinkTransaction(ctx context.Context, userID int64, ref Ref, dueOn Date, transactionID int64) error {
	return s.editOccurrence(ctx, userID, ref, dueOn, func(repo Repository, cost PlannedCost, o *Occurrence) error {
		t, err := linkable(ctx, repo, userID, cost, dueOn, transactionID)
		if err != nil {
			return err
		}
		o.TransactionID = &transactionID
		if o.Status != Paid {
			o.Status, o.PaidOn, o.PaidAt = Paid, min(DateOf(t.At), s.today()), nil
		}
		return nil
	})
}

func (s *Service) SkipOccurrence(ctx context.Context, userID int64, ref Ref, dueOn Date) error {
	return s.editOccurrence(ctx, userID, ref, dueOn, func(_ Repository, _ PlannedCost, o *Occurrence) error {
		o.Status, o.PaidOn, o.PaidAt, o.PaidFromAccountID, o.TransactionID = Skipped, "", nil, nil, nil
		return nil
	})
}

// ChangeOccurrence moves a due date or changes its amount; an empty value keeps
// what was there.
func (s *Service) ChangeOccurrence(ctx context.Context, userID int64, ref Ref, dueOn, movedTo Date, amountCents *int64) error {
	if (movedTo != "" && !movedTo.Valid()) || (amountCents != nil && *amountCents <= 0) {
		return apperrors.Validation("give a valid date and a positive amount")
	}
	return s.editOccurrence(ctx, userID, ref, dueOn, func(_ Repository, _ PlannedCost, o *Occurrence) error {
		if movedTo != "" {
			o.MovedTo = movedTo
		}
		if amountCents != nil {
			o.AmountCents = amountCents
		}
		return nil
	})
}

// ResetOccurrence puts a due date's day and amount back to the rule.
func (s *Service) ResetOccurrence(ctx context.Context, userID int64, ref Ref, dueOn Date) error {
	return s.editOccurrence(ctx, userID, ref, dueOn, func(_ Repository, _ PlannedCost, o *Occurrence) error {
		o.MovedTo, o.AmountCents = "", nil
		return nil
	})
}

// UndoOccurrence forgets everything said about a due date.
func (s *Service) UndoOccurrence(ctx context.Context, userID int64, ref Ref, dueOn Date) error {
	return s.editOccurrence(ctx, userID, ref, dueOn, func(_ Repository, _ PlannedCost, o *Occurrence) error {
		*o = Occurrence{DueOn: dueOn, Status: Expected}
		return nil
	})
}

// ListOccurrences returns derived and touched due dates up to a day.
func (s *Service) ListOccurrences(ctx context.Context, userID int64, ref Ref, to Date) ([]Occurrence, error) {
	if !to.Valid() || DaysBetween(s.today(), to) > 1100 {
		return nil, apperrors.Validation("give an end date within three years")
	}
	cost, err := findCost(ctx, s.repo, userID, ref)
	if err != nil {
		return nil, apperrors.Normalize(err)
	}
	return occurrences(cost, to), nil
}
