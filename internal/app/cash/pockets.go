package cash

import (
	"context"
	"slices"
	"strings"
	"time"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
)

// moving runs a write that may change what is in the pockets.
func (s *Service) moving(ctx context.Context, userID int64, fn func(Repository) error) error {
	return s.atomically(ctx, func(repo Repository) error {
		for _, rows := range []Rows{AccountRows, IncomeSourceRows, PlannedCostRows} {
			if err := repo.Lock(ctx, userID, rows); err != nil {
				return err
			}
		}
		return fn(repo)
	})
}

// FullName tells a pocket from others of the same name: "savings/trip".
func (a Account) FullName() string {
	if a.Parent == "" {
		return a.Name
	}
	return a.Parent + "/" + a.Name
}

// Names is what to call each account: the full name where the plain one could
// mean another.
func Names(accounts []Account) map[int64]string {
	names := make(map[int64]string, len(accounts))
	for _, a := range accounts {
		names[a.ID] = a.Name
		for _, b := range accounts {
			if strings.EqualFold(a.Name, b.Name) && !strings.EqualFold(a.FullName(), b.FullName()) && (b.ClosedOn == "" || a.ClosedOn != "") {
				names[a.ID] = a.FullName()
			}
		}
	}
	return names
}

// match finds the account a person means. Open ones win over closed ones, and a
// pocket's name alone is enough while only one has it.
func (ref Ref) match(accounts []Account) (Account, error) {
	name := strings.TrimSpace(ref.Name)
	var open, closed []Account
	for _, a := range accounts {
		switch {
		case ref.ID != 0:
			if a.ID == ref.ID {
				return a, nil
			}
		case !strings.EqualFold(a.Name, name) && !strings.EqualFold(a.FullName(), name):
		case a.ClosedOn == "":
			open = append(open, a)
		default:
			closed = append(closed, a)
		}
	}
	found := append(open, closed...)
	if len(open) > 1 {
		var names []string
		for _, a := range open {
			names = append(names, a.FullName())
		}
		return Account{}, apperrors.Validation("there is more than one " + name + ": say " + strings.Join(names, " or "))
	}
	if len(found) == 0 {
		return Account{}, notFound("account")
	}
	return found[0], nil
}

// freeName reports why an account cannot have a name. Pockets only share theirs
// with pockets of another account.
func freeName(account Account, accounts []Account) error {
	if strings.Contains(account.Name, "/") {
		return apperrors.Validation("an account name has no slash: savings/trip is the pocket trip of savings")
	}
	for _, a := range accounts {
		if a.ID == account.ID || a.ClosedOn != "" || !strings.EqualFold(a.Name, account.Name) {
			continue
		}
		if a.ParentID == nil || account.ParentID == nil || *a.ParentID == *account.ParentID {
			return conflict("an account or pocket named " + a.Name + " already exists")
		}
	}
	return nil
}

// pocketName is the one a cost's pocket gets.
func pocketName(cost string) string { return strings.ReplaceAll(cost, "/", "-") }

// keepIn says where money for a cost is saved up, and by which account it is
// paid. Naming a pocket as the payer means both.
func keepIn(accounts []Account, cost *PlannedCost, pocket, paidFrom *Ref) error {
	usable := func(ref Ref) (Account, error) {
		account, err := ref.match(accounts)
		if err == nil && account.ClosedOn != "" {
			err = apperrors.Validation(account.Name + " is closed")
		}
		return account, err
	}
	if paidFrom != nil {
		account, err := usable(*paidFrom)
		if err != nil {
			return err
		}
		cost.PaidFromAccountID = &account.ID
		if account.Kind == Pocket {
			if pocket != nil {
				return apperrors.Validation("say either the pocket it is saved in or the account that pays it there, not two pockets")
			}
			cost.PocketID, cost.PaidFromAccountID = &account.ID, account.ParentID
		}
	}
	if pocket != nil {
		account, err := usable(*pocket)
		if err != nil {
			return err
		}
		if account.Kind != Pocket {
			return apperrors.Validation(account.Name + " is not a pocket")
		}
		cost.PocketID = &account.ID
	}
	return nil
}

// validPocket reports why a cost cannot be saved up for in its pocket.
func validPocket(cost PlannedCost, accounts []Account) error {
	find := func(id *int64) *Account {
		i := slices.IndexFunc(accounts, func(a Account) bool { return id != nil && a.ID == *id })
		if i < 0 {
			return nil
		}
		return &accounts[i]
	}
	pocket, payer := find(cost.PocketID), find(cost.PaidFromAccountID)
	switch {
	case pocket == nil:
		return nil
	case cost.SaveUp != nil && !*cost.SaveUp:
		return apperrors.Validation("either save up for it in a pocket or not at all")
	case payer != nil && !payer.spends() && payer.ID != *pocket.ParentID:
		return apperrors.Validation(cost.Name + " is paid from " + payer.Name + ", so its pocket has to be there too")
	}
	return nil
}

// arrange gives every cost that is saved up for in chequing a pocket there, and
// closes the pockets whose costs are done. strict is a cost whose pocket must not
// be left out because of its name.
func (s *Service) arrange(ctx context.Context, repo Repository, userID, strict int64) error {
	c, err := s.standing(ctx, repo, userID, s.now())
	if err != nil {
		return err
	}
	accounts, err := repo.ListAccounts(ctx, userID)
	if err != nil {
		return err
	}
	readings, err := repo.ListReadings(ctx, userID)
	if err != nil {
		return err
	}
	byID := func(id int64) *Account {
		return &accounts[slices.IndexFunc(accounts, func(a Account) bool { return a.ID == id })]
	}
	chequing := slices.IndexFunc(accounts, func(a Account) bool { return a.Kind == Chequing && a.ClosedOn == "" })
	busy := map[int64]bool{}
	for _, cost := range c.in.Costs {
		if !c.savesUp(cost) {
			continue
		}
		if cost.PocketID != nil {
			pocket := byID(*cost.PocketID)
			if pocket.ClosedOn == "" {
				busy[pocket.ID] = true
				continue
			}
			again := *pocket
			again.ClosedOn = ""
			if byID(*pocket.ParentID).ClosedOn == "" && freeName(again, accounts) == nil {
				if err := repo.UpdateAccount(ctx, userID, again); err != nil {
					return err
				}
				pocket.ClosedOn, busy[pocket.ID] = "", true
				continue
			}
		}
		if payer := cost.PaidFromAccountID; chequing < 0 || (payer != nil && !byID(*payer).spends()) {
			continue // the savings account that pays it has the money
		}
		opening := slices.IndexFunc(readings, func(r Reading) bool { return r.AccountID == accounts[chequing].ID && r.Kind == Opening })
		if opening < 0 {
			continue
		}
		pocket := Account{Name: pocketName(cost.Name), Kind: Pocket, ParentID: &accounts[chequing].ID, Parent: accounts[chequing].Name}
		if err := freeName(pocket, accounts); err != nil {
			if cost.ID != strict {
				continue
			}
			return conflict("there is already an account or pocket named " + pocket.Name + ": give the cost another name, or save for it in that pocket with --pocket")
		}
		if pocket, err = repo.InsertAccount(ctx, userID, pocket); err != nil {
			return err
		}
		pocket.Parent = accounts[chequing].Name
		if err := repo.InsertReading(ctx, userID, Reading{AccountID: pocket.ID, Kind: Opening, AsOf: readings[opening].AsOf, Source: "manual"}); err != nil {
			return err
		}
		cost.PocketID = &pocket.ID
		if err := repo.UpdatePlannedCost(ctx, userID, cost); err != nil {
			return err
		}
		accounts, busy[pocket.ID] = append(accounts, pocket), true
	}
	for _, cost := range c.in.Costs {
		if cost.PocketID == nil || busy[*cost.PocketID] {
			continue
		}
		pocket := byID(*cost.PocketID)
		if pocket.ClosedOn == "" && c.owesBack(*pocket) {
			continue
		}
		if pocket.ClosedOn == "" {
			if err := s.empty(ctx, repo, userID, *pocket, c.recorded[pocket.ID], cost.Name+" is done"); err != nil {
				return err
			}
			pocket.ClosedOn = s.today()
			if err := repo.UpdateAccount(ctx, userID, *pocket); err != nil {
				return err
			}
		}
		if cost.SaveUp != nil && !*cost.SaveUp {
			cost.PocketID = nil
			if err := repo.UpdatePlannedCost(ctx, userID, cost); err != nil {
				return err
			}
		}
	}
	return nil
}

// owesBack reports a pocket in savings that holds money for something chequing or
// a card paid. It stays open, so the transfer back can still be suggested.
func (c *calculation) owesBack(pocket Account) bool {
	state, bank := c.holder(&pocket.ID)
	if state == nil || bank == nil || bank.spends() || c.recorded[pocket.ID] <= 0 {
		return false
	}
	owed, _ := c.owedBy(*state)
	return owed > 0
}

// empty moves what is left in a pocket back to its account.
func (s *Service) empty(ctx context.Context, repo Repository, userID int64, pocket Account, cents int64, why string) error {
	if cents <= 0 {
		return nil
	}
	_, err := repo.InsertTransfer(ctx, userID, Transfer{FromAccountID: pocket.ID, ToAccountID: *pocket.ParentID, AmountCents: cents, At: Noon(s.today()), Notes: why})
	return err
}

// standing loads a user's records as of a moment, with costs matched and accounts
// settled, far enough ahead to tell which costs are done.
func (s *Service) standing(ctx context.Context, repo Repository, userID int64, now time.Time) (*calculation, error) {
	snapshot, err := s.shared(ctx, repo, userID)
	if err != nil {
		return nil, err
	}
	c := newCalculation(snapshot, now)
	for _, cost := range snapshot.Costs {
		if !cost.Repeats() {
			c.until = max(c.until, cost.FirstDueOn)
		} else if cost.EndsOn != "" {
			c.until = max(c.until, min(cost.EndsOn, c.today.AddMonths(cost.Every.months()+2)))
		}
	}
	c.match()
	c.settle()
	return c, nil
}

// savesUp reports a cost with something left to pay that is saved up for.
func (c *calculation) savesUp(cost PlannedCost) bool {
	next, ok := c.next(cost, "")
	if !ok || (cost.SaveUp != nil && !*cost.SaveUp) {
		return false
	}
	if cost.PocketID != nil {
		return true
	}
	// One that is due in the month it was added has no month to be saved up in.
	return c.in.Settings.Saves(cost, next.cents) && (cost.Repeats() || monthsBetween(cost.saveStart(next.on), next.on) > 0)
}

// fill puts this month's shares in the pockets of chequing, out of the last pay
// that arrived this month, or out of the one given.
func (s *Service) fill(ctx context.Context, repo Repository, userID int64, pay *Paycheque) error {
	if pay == nil {
		sources, err := repo.ListIncomeSources(ctx, userID)
		if err != nil {
			return err
		}
		for _, source := range sources {
			for _, p := range source.Paycheques {
				if p.ReceivedAt != nil && p.ReceivedOn().MonthStart() == s.today().MonthStart() && (pay == nil || p.ReceivedAt.After(*pay.ReceivedAt)) {
					pay = &p
				}
			}
		}
	}
	if pay == nil || pay.ReceivedAt == nil {
		return nil
	}
	c, err := s.standing(ctx, repo, userID, *pay.ReceivedAt)
	if err != nil {
		return err
	}
	chequing := c.chequing()
	if chequing == nil || chequing.Opening() == nil || pay.ReceivedAt.Before(chequing.Opening().AsOf) {
		return nil
	}
	for _, t := range c.fills() {
		t.PaychequeID, t.At, t.Notes = &pay.ID, *pay.ReceivedAt, "saved from the pay of "+string(pay.PayOn)
		if _, err := repo.InsertTransfer(ctx, userID, t); err != nil {
			return err
		}
	}
	return nil
}

// unfill takes back what a pay put in the pockets.
func unfill(ctx context.Context, repo Repository, userID, paychequeID int64) error {
	transfers, err := repo.ListTransfers(ctx, userID)
	if err != nil {
		return err
	}
	for _, t := range transfers {
		if t.PaychequeID != nil && *t.PaychequeID == paychequeID {
			if err := repo.DeleteTransfer(ctx, userID, t.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// keepPockets puts back what changing a cost did to the pockets: what was paid
// for it before stays paid out of where it came from.
func (s *Service) keepPockets(ctx context.Context, repo Repository, userID int64, before *calculation) error {
	after, err := s.standing(ctx, repo, userID, s.now())
	if err != nil {
		return err
	}
	for _, a := range after.p.Accounts {
		moved := after.recorded[a.ID] - before.recorded[a.ID]
		if a.Kind != Pocket || moved == 0 {
			continue
		}
		t := Transfer{FromAccountID: a.ID, ToAccountID: *a.ParentID, AmountCents: moved, At: Noon(s.today()), Notes: "paid before the pocket changed"}
		if moved < 0 {
			t.FromAccountID, t.ToAccountID, t.AmountCents = t.ToAccountID, t.FromAccountID, -moved
		}
		// On the day of the last payment, so that it is no move of this month.
		for _, d := range slices.Concat(before.dues, after.dues) {
			for _, paid := range d.payments {
				if d.cost.PocketID != nil && *d.cost.PocketID == a.ID {
					t.At = paid.At
				}
			}
		}
		if _, err := repo.InsertTransfer(ctx, userID, t); err != nil {
			return err
		}
	}
	return nil
}

// effect compares a pocket before and after a move.
func (s *Service) effect(before, after Snapshot, pocket Account) *PocketEffect {
	run := func(in Snapshot) PocketSide {
		c := newCalculation(in, s.now())
		c.run()
		return c.side(pocket.ID)
	}
	return &PocketEffect{PocketID: pocket.ID, Pocket: pocket.FullName(), Before: run(before), After: run(after), Next: s.today().AddMonths(1)}
}

// rearranged gives a cost that was written its pocket, fills it if this month's
// pay has come already, and returns the cost as it is then.
func (s *Service) rearranged(ctx context.Context, repo Repository, userID, costID, strict int64) (PlannedCost, error) {
	if err := s.arrange(ctx, repo, userID, strict); err != nil {
		return PlannedCost{}, err
	}
	if err := s.fill(ctx, repo, userID, nil); err != nil {
		return PlannedCost{}, err
	}
	return findCost(ctx, repo, userID, Ref{ID: costID})
}

// follow keeps the pocket of an edited cost in step: one of its own takes its new
// name, and one it left keeps what it held and closes if it is for nothing else.
func (s *Service) follow(ctx context.Context, repo Repository, userID int64, before, cost PlannedCost, accounts []Account, stood *calculation) error {
	if before.PocketID == nil {
		if cost.PocketID == nil {
			return nil
		}
		return s.keepPockets(ctx, repo, userID, stood)
	}
	i := slices.IndexFunc(accounts, func(a Account) bool { return a.ID == *before.PocketID })
	shared := slices.ContainsFunc(stood.in.Costs, func(x PlannedCost) bool {
		return x.ID != cost.ID && sameID(x.PocketID, before.PocketID) && stood.savesUp(x)
	})
	pocket := accounts[i]
	if !sameID(before.PocketID, cost.PocketID) {
		if err := s.keepPockets(ctx, repo, userID, stood); err != nil || shared || pocket.ClosedOn != "" {
			return err
		}
		if err := s.empty(ctx, repo, userID, pocket, stood.recorded[pocket.ID], cost.Name+" is saved up elsewhere"); err != nil {
			return err
		}
		pocket.ClosedOn = s.today()
		return repo.UpdateAccount(ctx, userID, pocket)
	}
	if before.Name == cost.Name || shared || pocket.Name != pocketName(before.Name) {
		return nil
	}
	pocket.Name = pocketName(cost.Name)
	if err := freeName(pocket, accounts); err != nil {
		return err
	}
	return repo.UpdateAccount(ctx, userID, pocket)
}
