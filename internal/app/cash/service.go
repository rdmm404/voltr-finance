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

// When is an instant if it is known, else a day, else today.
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

// mark resolves when something happened: its day, and the instant only if given.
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
		on = DateOf(now) // when it was typed is not when it happened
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

// AccountInput is a new account. An investment has no opening balance: its
// amount is its first value.
type AccountInput struct {
	Name         string
	Kind         AccountKind
	PaymentDay   int // cards; the last day of the month when zero
	OpeningCents *int64
	OpenedAt     When
}

func (s *Service) AddAccount(ctx context.Context, userID int64, input AccountInput) (Account, error) {
	name, err := cleanName(input.Name)
	if err != nil {
		return Account{}, err
	}
	if !slices.Contains([]AccountKind{Chequing, Card, Savings, Investment}, input.Kind) {
		return Account{}, apperrors.Validation("account kind is chequing, card, savings or investment")
	}
	account := Account{Name: name, Kind: input.Kind, PaymentDay: input.PaymentDay}
	if input.Kind == Card && input.PaymentDay == 0 {
		account.PaymentDay = LastDay
	}
	if err := validPaymentDay(account); err != nil {
		return Account{}, err
	}
	err = s.atomically(ctx, func(repo Repository) error {
		items, err := repo.ListAccounts(ctx, userID)
		if err != nil {
			return err
		}
		for _, a := range items {
			if strings.EqualFold(a.Name, name) {
				return conflict("an account with that name already exists")
			}
			if account.Kind == Chequing && a.Kind == Chequing && a.ClosedOn == "" {
				return conflict("close the current chequing account first")
			}
		}
		if account, err = repo.InsertAccount(ctx, userID, account); err != nil || input.OpeningCents == nil {
			return err
		}
		_, err = s.read(ctx, repo, userID, []ReadingInput{{Account: Ref{ID: account.ID}, AmountCents: *input.OpeningCents}}, input.OpenedAt, "manual")
		return err
	})
	return account, err
}

func validPaymentDay(a Account) error {
	if a.Kind != Card && a.PaymentDay != 0 {
		return apperrors.Validation("only a card has a payment day")
	}
	if a.Kind == Card && (a.PaymentDay < 1 || a.PaymentDay > 31) {
		return apperrors.Validation("the payment day is 1 to 31; 31 is the last day of any month")
	}
	return nil
}

type AccountPatch struct {
	Name       patch.Field[string]
	PaymentDay patch.Field[int]
}

func (s *Service) EditAccount(ctx context.Context, userID int64, ref Ref, edit AccountPatch) (Account, error) {
	var account Account
	err := s.changing(ctx, userID, AccountRows, func(repo Repository) error {
		var err error
		if account, err = findAccount(ctx, repo, userID, ref); err != nil {
			return err
		}
		apply(edit.Name, &account.Name)
		apply(edit.PaymentDay, &account.PaymentDay)
		if account.Name, err = cleanName(account.Name); err != nil {
			return err
		}
		if err := validPaymentDay(account); err != nil {
			return err
		}
		return repo.UpdateAccount(ctx, userID, account)
	})
	return account, err
}

// settled is a user's accounts with their balances worked out.
func (s *Service) settled(ctx context.Context, repo Repository, userID int64) (Snapshot, error) {
	now := s.now()
	snapshot, err := repo.Load(ctx, userID, nil, now)
	if err == nil {
		Settle(&snapshot, now)
	}
	return snapshot, err
}

// Accounts are the open accounts with their balances, last checks and
// differences.
func (s *Service) Accounts(ctx context.Context, userID int64) ([]AccountState, error) {
	snapshot, err := s.settled(ctx, s.repo, userID)
	return nonNil(snapshot.Accounts), apperrors.Normalize(err)
}

// CloseAccount stops an account counting from the given day (today if empty). It
// cannot take a debt with it.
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
		snapshot, err := s.settled(ctx, repo, userID)
		if err != nil {
			return err
		}
		for _, a := range snapshot.Accounts {
			if a.ID != account.ID || a.Balance == nil {
				continue
			}
			if owed := a.Balance.AmountCents; a.Kind == Card && owed > 0 {
				return conflict(a.Name + " still owes " + money(owed) + ": log its last payment as a transfer first")
			} else if a.Kind != Card && owed < 0 {
				return conflict(a.Name + " is overdrawn by " + money(-owed) + ": log what covers it first")
			}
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
			return conflict("payments still to come name that account: " + strings.Join(named, ", ") +
				". Give each another with --from-account, or end it")
		}
		account.ClosedOn = on
		return repo.UpdateAccount(ctx, userID, account)
	})
}

// stillOpen reports a cost with a due date that is not paid or skipped.
func stillOpen(cost PlannedCost) bool {
	last := cost.EndsOn
	if last == "" {
		if cost.Repeats() {
			return true
		}
		last = cost.FirstDueOn
	}
	return slices.ContainsFunc(occurrences(cost, last), func(o Occurrence) bool { return o.Status == Expected })
}

// ---- bank checks ----

type ReadingInput struct {
	Account     Ref
	AmountCents int64 // on cards, positive is owed
}

// CheckResult is what one reading came to.
type CheckResult struct {
	Kind    ReadingKind  `json:"kind"`
	Account AccountState `json:"account"`
}

// CheckAccounts records what the bank shows, all or none, at one moment. The
// first reading of an account is its opening balance; later ones are compared
// with what is logged and change nothing. An investment just takes the value.
func (s *Service) CheckAccounts(ctx context.Context, userID int64, readings []ReadingInput, when When, source string) ([]CheckResult, error) {
	var out []CheckResult
	err := s.changing(ctx, userID, AccountRows, func(repo Repository) error {
		var err error
		out, err = s.read(ctx, repo, userID, readings, when, source)
		return err
	})
	return out, err
}

func (s *Service) read(ctx context.Context, repo Repository, userID int64, readings []ReadingInput, when When, source string) ([]CheckResult, error) {
	on, at, err := s.mark(when)
	if err != nil {
		return nil, err
	}
	// A reading needs an instant: a bare past day is read as its noon.
	asOf := Noon(on)
	switch {
	case at != nil:
		asOf = *at
	case on == s.today():
		asOf = s.now()
	}
	if source == "" {
		source = "manual"
	}
	if source != "manual" && source != "import" {
		return nil, apperrors.Validation("source is manual or import")
	}
	if len(readings) == 0 {
		return nil, apperrors.Validation("at least one balance is required")
	}
	before, err := s.settled(ctx, repo, userID)
	if err != nil {
		return nil, err
	}
	kinds := map[int64]ReadingKind{}
	var order []int64
	for _, input := range readings {
		account, err := findAccount(ctx, repo, userID, input.Account)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(before.Accounts, func(a AccountState) bool { return a.ID == account.ID })
		if i < 0 || kinds[account.ID] != "" {
			return nil, apperrors.Validation("each balance needs a different open account")
		}
		kind := Check
		switch state := before.Accounts[i]; {
		case account.Kind == Investment:
			kind = Value
		case state.Opening() == nil:
			kind = Opening
		}
		if last := before.Accounts[i].LastCheck; last != nil && asOf.Before(last.AsOf) {
			return nil, apperrors.Validation(account.Name + " was already checked on " + string(DateOf(last.AsOf)) + ": a check cannot go back before that")
		}
		kinds[account.ID] = kind
		order = append(order, account.ID)
		if err := repo.InsertReading(ctx, userID, Reading{AccountID: account.ID, Kind: kind, AmountCents: input.AmountCents, AsOf: asOf, Source: source}); err != nil {
			return nil, err
		}
	}
	after, err := s.settled(ctx, repo, userID)
	if err != nil {
		return nil, err
	}
	var out []CheckResult
	for _, id := range order {
		for _, a := range after.Accounts {
			if a.ID == id {
				out = append(out, CheckResult{Kind: kinds[id], Account: a})
			}
		}
	}
	return out, nil
}

// AcceptDifference stops asking about what the last check found, by counting it
// from then on. Undo takes that back.
func (s *Service) AcceptDifference(ctx context.Context, userID int64, ref Ref, reason string, undo bool) (AccountState, error) {
	var out AccountState
	err := s.changing(ctx, userID, AccountRows, func(repo Repository) error {
		account, err := findAccount(ctx, repo, userID, ref)
		if err != nil {
			return err
		}
		find := func() (AccountState, error) {
			snapshot, err := s.settled(ctx, repo, userID)
			for _, a := range snapshot.Accounts {
				if a.ID == account.ID {
					return a, err
				}
			}
			if err == nil {
				err = apperrors.Validation(account.Name + " is closed")
			}
			return AccountState{}, err
		}
		state, err := find()
		if err != nil {
			return err
		}
		if state.LastCheck == nil || state.LastCheck.Kind != Check {
			return apperrors.Validation(account.Name + " has not been compared with the bank yet")
		}
		amount := int64(0)
		if state.LastCheck.AdjustmentCents != nil {
			amount = *state.LastCheck.AdjustmentCents
		}
		switch {
		case undo && amount == 0:
			return apperrors.Validation("the last check of " + account.Name + " has no accepted difference")
		case undo:
			amount = 0
		case state.DifferenceCents == 0:
			return apperrors.Validation("the last check of " + account.Name + " has no difference to accept")
		default:
			amount += state.DifferenceCents
		}
		if err := repo.SaveAdjustment(ctx, userID, state.LastCheck.ID, amount, strings.TrimSpace(reason)); err != nil {
			return err
		}
		out, err = find()
		return err
	})
	return out, err
}

// ListReadings returns an account's openings, checks and values, newest first.
func (s *Service) ListReadings(ctx context.Context, userID int64, ref Ref) (Account, []Reading, error) {
	account, err := findAccount(ctx, s.repo, userID, ref)
	if err != nil {
		return Account{}, nil, apperrors.Normalize(err)
	}
	items, err := s.repo.ListReadings(ctx, userID)
	if err != nil {
		return Account{}, nil, apperrors.Normalize(err)
	}
	out := slices.DeleteFunc(items, func(r Reading) bool { return r.AccountID != account.ID })
	slices.Reverse(out)
	return account, nonNil(out), nil
}

// CheckTransaction says whether a transaction may be written: spending after the
// author's accounts were opened has to name one, and nothing on an account may
// come before its opening. unchanged is the account it already names, which may
// have been closed since.
func (s *Service) CheckTransaction(ctx context.Context, authorID int64, accountID *int64, at time.Time, unchanged *int64) error {
	accounts, err := s.repo.ListAccounts(ctx, authorID)
	if err != nil {
		return apperrors.Normalize(err)
	}
	readings, err := s.repo.ListReadings(ctx, authorID)
	if err != nil {
		return apperrors.Normalize(err)
	}
	opened := func(id int64) *Reading {
		for i := range readings {
			if readings[i].AccountID == id && readings[i].Kind == Opening {
				return &readings[i]
			}
		}
		return nil
	}
	day, exact := DateOf(at), &at
	if dayOnly(at) {
		exact = nil
	}
	if accountID == nil {
		var names []string
		required := false
		for _, a := range accounts {
			if r := opened(a.ID); r != nil && a.ClosedOn == "" && a.Kind != Investment {
				names = append(names, a.Name)
				required = required || (a.Kind != Savings && DateOf(r.AsOf) < day)
			}
		}
		if required {
			return apperrors.Validation("say which account it used: " + strings.Join(names, ", "))
		}
		return nil
	}
	i := slices.IndexFunc(accounts, func(a Account) bool { return a.ID == *accountID })
	if i < 0 {
		return notFound("account")
	}
	account := accounts[i]
	if sameID(accountID, unchanged) && account.ClosedOn != "" {
		return nil
	}
	return onAccount(account, opened(account.ID), day, exact)
}

// onAccount reports why something cannot be recorded on an account, if so.
func onAccount(account Account, opening *Reading, on Date, at *time.Time) error {
	switch {
	case account.ClosedOn != "":
		return apperrors.Validation(account.Name + " is closed")
	case account.Kind == Investment:
		return apperrors.Validation(account.Name + " is an investment: only transfers go in and out of it")
	case opening == nil:
		return apperrors.Validation("record the opening balance of " + account.Name + " first")
	}
	if after, tie := follows(*opening, on, at); !after && !tie {
		return apperrors.Validation(account.Name + " starts from its balance of " + string(DateOf(opening.AsOf)) + ", which already holds what came before: leave the account out")
	}
	return nil
}

// ResolveAccount finds one of a user's accounts by id or name.
func (s *Service) ResolveAccount(ctx context.Context, userID int64, ref Ref) (Account, error) {
	account, err := findAccount(ctx, s.repo, userID, ref)
	if err != nil && apperrors.CodeOf(err) == CodeNotFound {
		var names []string
		if items, listErr := s.repo.ListAccounts(ctx, userID); listErr == nil {
			for _, a := range items {
				if a.ClosedOn == "" {
					names = append(names, a.Name)
				}
			}
		}
		if len(names) > 0 {
			return account, apperrors.NotFound(CodeNotFound, "there is no account "+strings.TrimSpace(ref.Name)+"; the open ones are "+strings.Join(names, ", "), nil)
		}
	}
	return account, apperrors.Normalize(err)
}

// ---- transfers ----

type TransferInput struct {
	From, To    Ref
	AmountCents int64
	When        When
	Notes       string
}

// AddTransfer logs money moved between two of the user's accounts.
func (s *Service) AddTransfer(ctx context.Context, userID int64, input TransferInput) (Transfer, error) {
	var out Transfer
	err := s.changing(ctx, userID, AccountRows, func(repo Repository) error {
		var err error
		out, err = s.transfer(ctx, repo, userID, input)
		return err
	})
	return out, err
}

func (s *Service) transfer(ctx context.Context, repo Repository, userID int64, input TransferInput) (Transfer, error) {
	on, at, err := s.mark(input.When)
	if err != nil {
		return Transfer{}, err
	}
	if input.AmountCents <= 0 {
		return Transfer{}, apperrors.Validation("the amount must be positive")
	}
	readings, err := repo.ListReadings(ctx, userID)
	if err != nil {
		return Transfer{}, err
	}
	out := Transfer{AmountCents: input.AmountCents, On: on, At: at, Notes: strings.TrimSpace(input.Notes)}
	for _, side := range []struct {
		ref Ref
		id  *int64
	}{{input.From, &out.FromAccountID}, {input.To, &out.ToAccountID}} {
		account, err := findAccount(ctx, repo, userID, side.ref)
		if err != nil {
			return Transfer{}, err
		}
		*side.id = account.ID
		if account.Kind == Investment && account.ClosedOn == "" {
			continue
		}
		i := slices.IndexFunc(readings, func(r Reading) bool { return r.AccountID == account.ID && r.Kind == Opening })
		var opening *Reading
		if i >= 0 {
			opening = &readings[i]
		}
		if opening != nil {
			if after, tie := follows(*opening, on, at); !after && !tie {
				return Transfer{}, apperrors.Validation(account.Name + " starts from its balance of " + string(DateOf(opening.AsOf)) + ", which already holds this transfer")
			}
		}
		if err := onAccount(account, opening, on, at); err != nil {
			return Transfer{}, err
		}
	}
	if out.FromAccountID == out.ToAccountID {
		return Transfer{}, apperrors.Validation("a transfer needs two different accounts")
	}
	return repo.InsertTransfer(ctx, userID, out)
}

// ListTransfers returns the newest first, for one account if ref is set.
func (s *Service) ListTransfers(ctx context.Context, userID int64, ref *Ref) ([]Transfer, error) {
	items, err := s.repo.ListTransfers(ctx, userID)
	if err != nil {
		return nil, apperrors.Normalize(err)
	}
	if ref != nil {
		account, err := findAccount(ctx, s.repo, userID, *ref)
		if err != nil {
			return nil, apperrors.Normalize(err)
		}
		items = slices.DeleteFunc(items, func(t Transfer) bool { return t.FromAccountID != account.ID && t.ToAccountID != account.ID })
	}
	return nonNil(items), nil
}

// DeleteTransfer removes one logged by mistake. A set-aside it moved counts
// again.
func (s *Service) DeleteTransfer(ctx context.Context, userID, id int64) error {
	return apperrors.Normalize(s.repo.DeleteTransfer(ctx, userID, id))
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
	if settings.CheckDays < 1 || settings.SaveFromMonths < 1 || settings.SaveFromMonths > 120 {
		return apperrors.Validation("days between checks is at least 1, and saving starts at 1 to 120 months")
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
	return p.ReceivedOn == "" && p.SetAsideCents == nil && p.TransferID == nil && p.WaitingAsOf == nil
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
			if row.SetAsideCents != nil || row.TransferID != nil {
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

// MarkSetAsideMoved logs the transfer that took a set-aside out of chequing. The
// destination may be left out when there is only one it could be. A nil when
// deletes the transfer.
func (s *Service) MarkSetAsideMoved(ctx context.Context, userID int64, ref Ref, payOn Date, to *Ref, when *When) error {
	return s.changing(ctx, userID, AccountRows, func(repo Repository) error {
		if err := repo.Lock(ctx, userID, IncomeSourceRows); err != nil {
			return err
		}
		source, err := findSource(ctx, repo, userID, ref)
		if err != nil {
			return err
		}
		pay, err := touchPay(source, payOn)
		if err != nil {
			return err
		}
		if when == nil {
			if pay.TransferID == nil {
				return nil
			}
			// Deleting the transfer clears it from the pay.
			if err := repo.DeleteTransfer(ctx, userID, *pay.TransferID); err != nil {
				return err
			}
			pay.TransferID, pay.MovedOn, pay.MovedCents = nil, "", 0
			if pay.Origin == OriginManual && untouched(pay) && pay.ExpectedCents == nil {
				return repo.DeletePaycheque(ctx, userID, source.ID, pay.PayOn)
			}
			return nil
		}
		if pay.TransferID != nil {
			return conflict("that set-aside has already moved: undo it first")
		}
		// Moving money nothing sets aside would silently go unaccounted.
		amount := setAsideFor(source, pay)
		if amount == 0 {
			return apperrors.Validation("nothing is set aside from that pay: choose an amount first")
		}
		accounts, err := repo.ListAccounts(ctx, userID)
		if err != nil {
			return err
		}
		from, savings := Ref{}, []Account{}
		for _, a := range accounts {
			if a.ClosedOn == "" && a.Kind == Chequing {
				from.ID = a.ID
			}
			if a.ClosedOn == "" && (a.Kind == Savings || a.Kind == Investment) {
				savings = append(savings, a)
			}
		}
		if from.ID == 0 {
			return apperrors.Validation("add your chequing account first")
		}
		if to == nil {
			if len(savings) != 1 {
				return apperrors.Validation("say which account it moved to")
			}
			to = &Ref{ID: savings[0].ID}
		}
		transfer, err := s.transfer(ctx, repo, userID, TransferInput{From: from, To: *to, AmountCents: amount, When: *when, Notes: "Set aside from the pay of " + string(payOn)})
		if err != nil {
			return err
		}
		pay.TransferID = &transfer.ID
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
	Kind              CostKind // one_off, or a subscription when it repeats
	AmountCents       int64
	Varies            bool
	FirstDueOn        Date
	Every             *Every
	EndsOn            Date
	CategoryID        *int64
	CategoryCode      string
	HouseholdID       *int64
	PaidFrom          *Ref // chequing when absent
	Statement         []string
	SaveUp            *bool
	BudgetMonthOffset int
	Notes             string
	// AlreadyInBudget takes the payment out of the hand-set part of its line
	// instead of raising the total.
	AlreadyInBudget bool
}

type PlannedCostPatch struct {
	Name        patch.Field[string]
	Kind        patch.Field[CostKind]
	AmountCents patch.Field[int64]
	// PriceFrom is when a repeating payment's new amount starts; the next unpaid
	// date when empty.
	PriceFrom         Date
	Varies            patch.Field[bool]
	FirstDueOn        patch.Field[Date]
	Every             patch.Field[Every]
	EndsOn            patch.Field[Date]
	CategoryID        patch.Field[int64]
	HouseholdID       patch.Field[int64]
	PaidFrom          patch.Field[Ref]
	Statement         patch.Field[[]string]
	SaveUp            patch.Field[bool]
	BudgetMonthOffset patch.Field[int]
	Notes             patch.Field[string]
}

func validCost(ctx context.Context, repo Repository, userID int64, cost PlannedCost) error {
	switch {
	case cost.AmountCents <= 0 || !cost.FirstDueOn.Valid():
		return apperrors.Validation("a positive amount and a due date are required")
	case !slices.Contains([]CostKind{OneOff, Bill, Subscription}, cost.Kind):
		return apperrors.Validation("the kind is one_off, bill or subscription")
	case cost.Every != nil && !cost.Every.valid():
		return apperrors.Validation("a payment repeats every 1 to 120 weeks, months or years")
	case (cost.Kind == OneOff) != (cost.Every == nil):
		return apperrors.Validation("a bill or subscription repeats, and a one-off cost does not")
	case cost.Every == nil && (len(cost.Statement) > 0 || cost.SaveUp != nil):
		return apperrors.Validation("statement names and saving up are for bills and subscriptions")
	case cost.EndsOn != "" && (!cost.EndsOn.Valid() || cost.EndsOn < cost.FirstDueOn):
		return apperrors.Validation("the end date must not be before the first due date")
	case cost.BudgetMonthOffset != 0 && cost.BudgetMonthOffset != 1:
		return apperrors.Validation("the budget month offset is 0 or 1")
	case cost.CategoryID == nil && (cost.HouseholdID != nil || cost.BudgetMonthOffset != 0):
		return apperrors.Validation("a household or budget month needs a category")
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
			return conflict("a planned cost or recurring payment with that name already exists")
		}
	}
	return nil
}

// statementNames drops blanks and repeats.
func statementNames(names []string) []string {
	var out []string
	for _, name := range names {
		name = strings.TrimSpace(name)
		if words(name) != "" && !slices.ContainsFunc(out, func(x string) bool { return words(x) == words(name) }) {
			out = append(out, name)
		}
	}
	return out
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

// SavedCost is a cost as stored and what it did to the budgets.
type SavedCost struct {
	PlannedCost
	Budgets []LineChange `json:"budgetChanges"`
	Notes   []string     `json:"remarks,omitempty"`
}

func (s *Service) AddPlannedCost(ctx context.Context, userID int64, input PlannedCostInput) (SavedCost, error) {
	name, err := cleanName(input.Name)
	if err != nil {
		return SavedCost{}, err
	}
	cost := PlannedCost{
		Name: name, Kind: input.Kind, AmountCents: input.AmountCents, Varies: input.Varies, FirstDueOn: input.FirstDueOn, Every: input.Every,
		EndsOn: input.EndsOn, CategoryID: input.CategoryID, HouseholdID: input.HouseholdID, Statement: statementNames(input.Statement),
		SaveUp: input.SaveUp, BudgetMonthOffset: input.BudgetMonthOffset, Notes: input.Notes, CreatedOn: s.today(),
	}
	if cost.Kind == "" {
		cost.Kind = OneOff
		if cost.Repeats() {
			cost.Kind = Bill
		}
	}
	// Every past date of a repeating cost counts as unpaid, so a distant start is a mistake.
	if cost.Repeats() && cost.FirstDueOn.Valid() && DaysBetween(cost.FirstDueOn, s.today()) > 31 {
		return SavedCost{}, apperrors.Validation("start a repeating payment from its next or latest due date")
	}
	var out SavedCost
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
		if input.AlreadyInBudget {
			if out.Notes, err = s.alreadyInBudget(cost); err != nil {
				return err
			}
		}
		if cost, err = repo.InsertPlannedCost(ctx, userID, cost); err != nil {
			return err
		}
		out.PlannedCost = cost
		sync := BudgetSync{From: s.today().MonthStart(), Reason: "added " + cost.Name}
		if input.AlreadyInBudget {
			sync.AlreadyIn = cost.ID
		}
		return s.sync(ctx, repo, userID, cost, sync, &out.Budgets)
	})
	return out, err
}

// alreadyInBudget says whether a payment can be taken out of the hand-set part
// of a line. One due every month has to be in this month's budget: next month's
// would otherwise copy a hand-set part that still holds it.
func (s *Service) alreadyInBudget(cost PlannedCost) ([]string, error) {
	switch due, _ := DueIn(cost, s.today()); {
	case !cost.Repeats():
		return nil, apperrors.Validation("only a bill or subscription can already be in the budget")
	case cost.CategoryID == nil:
		return nil, apperrors.Validation("say its category, so its budget line is known")
	case due > 0:
		return nil, nil
	case !cost.Every.rarerThan(2):
		return nil, apperrors.Validation("this month's budget does not pay for it yet: start it from its due date in " + string(s.today().AddMonths(-cost.BudgetMonthOffset))[:7])
	}
	return []string{"It is not due this month, so nothing was taken out of the hand-set part of its line"}, nil
}

// sync brings this and later months' budgets in line with a changed payment.
func (s *Service) sync(ctx context.Context, repo Repository, userID int64, cost PlannedCost, sync BudgetSync, into *[]LineChange) error {
	*into = []LineChange{}
	if !cost.Repeats() || cost.CategoryID == nil {
		return nil
	}
	return s.syncAll(ctx, repo, userID, sync, into)
}

func (s *Service) syncAll(ctx context.Context, repo Repository, userID int64, sync BudgetSync, into *[]LineChange) error {
	changes, err := repo.SyncBudgets(ctx, userID, sync)
	*into = nonNil(changes)
	return err
}

func optional[T any](field patch.Field[T], target **T) {
	if field.Present() {
		*target = field.Value()
	}
}

func (s *Service) EditPlannedCost(ctx context.Context, userID int64, ref Ref, edit PlannedCostPatch) (SavedCost, error) {
	var out SavedCost
	err := s.changing(ctx, userID, PlannedCostRows, func(repo Repository) error {
		cost, err := findCost(ctx, repo, userID, ref)
		if err != nil {
			return err
		}
		before := cost
		// Moving the dates would orphan what was marked and revive past ones as unpaid.
		if (edit.FirstDueOn.Present() || edit.Every.Present()) && len(cost.Occurrences) > 0 {
			return conflict("this cost has marked occurrences: end it and add a new one to change its dates")
		}
		apply(edit.Name, &cost.Name)
		apply(edit.Kind, &cost.Kind)
		apply(edit.Varies, &cost.Varies)
		apply(edit.FirstDueOn, &cost.FirstDueOn)
		apply(edit.EndsOn, &cost.EndsOn)
		optional(edit.Every, &cost.Every)
		optional(edit.SaveUp, &cost.SaveUp)
		optional(edit.CategoryID, &cost.CategoryID)
		optional(edit.HouseholdID, &cost.HouseholdID)
		apply(edit.BudgetMonthOffset, &cost.BudgetMonthOffset)
		apply(edit.Notes, &cost.Notes)
		if edit.Statement.Present() {
			cost.Statement = nil
			if names := edit.Statement.Value(); names != nil {
				cost.Statement = statementNames(*names)
			}
		}
		if edit.Every.Present() && !edit.Kind.Present() {
			switch {
			case cost.Every == nil:
				cost.Kind = OneOff
			case cost.Kind == OneOff:
				cost.Kind = Bill
			}
		}
		if edit.AmountCents.Present() && edit.AmountCents.Value() != nil {
			if err := s.reprice(ctx, repo, userID, &cost, *edit.AmountCents.Value(), edit.PriceFrom); err != nil {
				return err
			}
		} else if edit.PriceFrom != "" {
			return apperrors.Validation("say the new amount")
		}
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
		if err := repo.UpdatePlannedCost(ctx, userID, cost); err != nil {
			return err
		}
		out.PlannedCost, out.Budgets = cost, []LineChange{}
		if !before.Repeats() && !cost.Repeats() {
			return nil
		}
		return s.syncAll(ctx, repo, userID, BudgetSync{From: s.today().MonthStart(), Reason: "changed " + cost.Name}, &out.Budgets)
	})
	return out, err
}

// reprice changes what a cost comes to. A repeating payment keeps its old price
// for what came before.
func (s *Service) reprice(ctx context.Context, repo Repository, userID int64, cost *PlannedCost, cents int64, from Date) error {
	if cents <= 0 {
		return apperrors.Validation("the amount must be positive")
	}
	if !cost.Repeats() {
		if from != "" {
			return apperrors.Validation("only a bill or subscription has a price that starts on a date")
		}
		cost.AmountCents = cents
		return nil
	}
	if month := s.today().MonthStart(); from != "" && from < month && cost.FirstDueOn < month {
		return apperrors.Validation("past months keep the price they had: start the new one this month or later")
	}
	if from == "" {
		snapshot, err := repo.Load(ctx, userID, nil, s.now())
		if err != nil {
			return err
		}
		c := newCalculation(snapshot, s.now())
		c.match()
		from = s.today()
		if next, o, ok := c.next(*cost, s.today().MonthStart()); ok {
			from = min(next, o.DueOn)
		}
	}
	if !from.Valid() {
		return apperrors.Validation("the date the price starts is not a date")
	}
	if from <= cost.FirstDueOn {
		cost.AmountCents = cents
		cost.Prices = slices.DeleteFunc(slices.Clone(cost.Prices), func(p Price) bool { return p.StartsOn <= cost.FirstDueOn })
		return nil
	}
	prices := slices.DeleteFunc(slices.Clone(cost.Prices), func(p Price) bool { return p.StartsOn == from })
	prices = append(prices, Price{StartsOn: from, AmountCents: cents})
	slices.SortFunc(prices, func(a, b Price) int { return compareDates(a.StartsOn, b.StartsOn) })
	cost.Prices = prices
	return nil
}

// EndPlannedCost drops occurrences after a day. Ending before the first due date
// cancels the cost.
func (s *Service) EndPlannedCost(ctx context.Context, userID int64, ref Ref, endsOn Date) (SavedCost, error) {
	if !endsOn.Valid() {
		return SavedCost{}, apperrors.Validation("the end date is required")
	}
	var out SavedCost
	err := s.changing(ctx, userID, PlannedCostRows, func(repo Repository) error {
		cost, err := findCost(ctx, repo, userID, ref)
		if err != nil {
			return err
		}
		cost.EndsOn = endsOn
		if err := repo.UpdatePlannedCost(ctx, userID, cost); err != nil {
			return err
		}
		out.PlannedCost = cost
		return s.sync(ctx, repo, userID, cost, BudgetSync{From: s.today().MonthStart(), Reason: "ended " + cost.Name}, &out.Budgets)
	})
	return out, err
}

// ---- bills and subscriptions ----

// Recurring lists every bill and subscription with its state.
func (s *Service) Recurring(ctx context.Context, userID int64, householdIDs []int64) ([]RecurringItem, error) {
	snapshot, err := s.repo.Load(ctx, userID, householdIDs, s.now())
	if err != nil {
		return nil, apperrors.Normalize(err)
	}
	return Recurring(snapshot, s.now()), nil
}

// suggestMonths is how far back suggestions look: far enough for two yearly
// charges.
const suggestMonths = 14

// Suggestions lists charges that look like bills or subscriptions nobody added.
func (s *Service) Suggestions(ctx context.Context, userID int64) ([]Suggestion, error) {
	snapshot, err := s.repo.Load(ctx, userID, nil, s.now())
	if err != nil {
		return nil, apperrors.Normalize(err)
	}
	if snapshot.Transactions, err = s.repo.ListSpending(ctx, userID, s.today().AddMonths(-suggestMonths)); err != nil {
		return nil, apperrors.Normalize(err)
	}
	return Suggest(snapshot, s.now()), nil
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
			err = repo.DeleteOccurrence(ctx, userID, cost.ID, dueOn)
		} else {
			err = repo.SaveOccurrence(ctx, userID, cost.ID, occurrence)
		}
		if err != nil {
			return err
		}
		// Skipping one payment, or changing its amount, changes its month's budget.
		var changes []LineChange
		return s.sync(ctx, repo, userID, cost, BudgetSync{From: s.today().MonthStart(), Reason: "changed " + cost.Name + " due " + string(dueOn)}, &changes)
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
