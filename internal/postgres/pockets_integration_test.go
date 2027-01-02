package postgres_test

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	appcash "rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/patch"
	postgrescash "rdmm404/voltr-finance/internal/postgres/cash"
)

// pocketBooks is a person with chequing and savings, paid every two weeks, in a
// transaction that is rolled back.
type pocketBooks struct {
	*testing.T
	*appcash.Service
	ctx    context.Context
	user   int64
	now    time.Time
	insert func(sql string, args ...any) int64
}

func newPocketBooks(t *testing.T) *pocketBooks {
	t.Helper()
	if os.Getenv("VOLTR_INTEGRATION_TEST") == "" {
		t.Skip("set VOLTR_INTEGRATION_TEST=1 to run against PostgreSQL")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	b := &pocketBooks{T: t, ctx: ctx, now: time.Date(2027, 1, 4, 17, 0, 0, 0, time.UTC)}
	b.insert = func(sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := tx.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	b.user = b.insert(`INSERT INTO users(name) VALUES($1) RETURNING id`, fmt.Sprintf("Pockets %d", time.Now().UnixNano()))
	b.Service = appcash.NewService(postgrescash.NewRepository(tx), func() time.Time { return b.now })
	opened := appcash.When{At: time.Date(2027, 1, 2, 17, 0, 0, 0, time.UTC)}
	for name, kind := range map[string]appcash.AccountKind{"Chequing": appcash.Chequing, "HISA": appcash.Savings} {
		_, err := b.AddAccount(ctx, b.user, appcash.AccountInput{Name: name, Kind: kind, OpeningCents: ptr(int64(100000)), OpenedAt: opened})
		b.ok(err)
	}
	_, err = b.AddIncomeSource(ctx, b.user, appcash.IncomeSourceInput{Name: "Job", Frequency: appcash.Biweekly, AnchorOn: "2027-01-08", FixedNetCents: ptr(int64(100000))})
	b.ok(err)
	return b
}

func (b *pocketBooks) ok(err error) {
	b.Helper()
	if err != nil {
		b.Fatal(err)
	}
}

func (b *pocketBooks) refused(err error, kind apperrors.Kind, mentions string) {
	b.Helper()
	if !apperrors.IsKind(err, kind) || !strings.Contains(err.Error(), mentions) {
		b.Fatalf("error=%v, want %s about %q", err, kind, mentions)
	}
}

// add plans a cost as if it were added today; the database stamps the real day.
func (b *pocketBooks) add(input appcash.PlannedCostInput) appcash.PlannedCost {
	b.Helper()
	cost, err := b.AddPlannedCost(b.ctx, b.user, input)
	b.ok(err)
	b.insert(`UPDATE planned_cost SET created_at=$2 WHERE id=$1 RETURNING id`, cost.ID, b.now)
	return cost
}

func (b *pocketBooks) edit(cost appcash.PlannedCost, edit appcash.PlannedCostPatch) appcash.PlannedCost {
	b.Helper()
	out, err := b.EditPlannedCost(b.ctx, b.user, appcash.Ref{ID: cost.ID}, edit)
	b.ok(err)
	return out
}

func (b *pocketBooks) move(from, to string, cents int64) {
	b.Helper()
	_, err := b.AddTransfer(b.ctx, b.user, appcash.TransferInput{From: appcash.Ref{Name: from}, To: appcash.Ref{Name: to}, AmountCents: cents})
	b.ok(err)
}

func (b *pocketBooks) paid(on appcash.Date) {
	b.Helper()
	b.now = time.Date(on.Time().Year(), on.Time().Month(), on.Time().Day(), 17, 0, 0, 0, time.UTC)
	b.ok(b.ReceivePay(b.ctx, b.user, appcash.Ref{Name: "job"}, on, 100000, nil, appcash.When{On: on}))
}

// holds lists the open accounts as "name amount".
func (b *pocketBooks) holds(want ...string) {
	b.Helper()
	states, err := b.Accounts(b.ctx, b.user)
	b.ok(err)
	var got []string
	for _, a := range states {
		if a.ClosedOn == "" {
			got = append(got, fmt.Sprintf("%s %d", a.FullName(), a.Balance.AmountCents/100))
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		b.Fatalf("holds %q, want %q", got, want)
	}
}

func insurance() appcash.PlannedCostInput {
	return appcash.PlannedCostInput{Name: "Insurance", AmountCents: 60000, FirstDueOn: "2027-06-10", Every: &appcash.Every{Count: 1, Unit: appcash.Years}}
}

func TestAPayFillsThePocketsAndUndoingItEmptiesThem(t *testing.T) {
	b := newPocketBooks(t)
	cost := b.add(insurance())
	b.holds("Chequing 1000", "Chequing/Insurance 0", "HISA 1000")
	b.paid("2027-01-08")
	b.holds("Chequing 2000", "Chequing/Insurance 120", "HISA 1000")
	// The month's second pay finds it done.
	b.paid("2027-01-22")
	b.holds("Chequing 3000", "Chequing/Insurance 120", "HISA 1000")
	b.ok(b.UndoReceivePay(b.ctx, b.user, appcash.Ref{Name: "job"}, "2027-01-08"))
	b.holds("Chequing 2000", "Chequing/Insurance 0", "HISA 1000")
	b.paid("2027-02-05") // January was missed, so four months are left
	b.holds("Chequing 3000", "Chequing/Insurance 150", "HISA 1000")
	// One added after the pay has arrived gets its share from that pay.
	b.add(appcash.PlannedCostInput{Name: "Bike", AmountCents: 40000, FirstDueOn: "2027-06-01"})
	b.holds("Chequing 3000", "Chequing/Insurance 150", "Chequing/Bike 100", "HISA 1000")

	// Renaming a cost renames its pocket.
	b.edit(cost, appcash.PlannedCostPatch{Name: patch.Set("Home/car cover")})
	b.holds("Chequing 3000", "Chequing/Home-car cover 150", "Chequing/Bike 100", "HISA 1000")
	// Not saving for it any more gives the money back.
	b.edit(cost, appcash.PlannedCostPatch{SaveUp: patch.Set(false)})
	b.holds("Chequing 3000", "Chequing/Bike 100", "HISA 1000")
}

func TestAPocketClosesWhenItsCostIsDone(t *testing.T) {
	b := newPocketBooks(t)
	b.add(appcash.PlannedCostInput{Name: "Bike", AmountCents: 40000, FirstDueOn: "2027-03-20"})
	b.paid("2027-01-08")
	b.paid("2027-02-05")
	b.holds("Chequing 3000", "Chequing/Bike 400", "HISA 1000")
	b.now = time.Date(2027, 2, 10, 17, 0, 0, 0, time.UTC)
	states, err := b.Accounts(b.ctx, b.user)
	b.ok(err)
	chequing := states[slices.IndexFunc(states, func(a appcash.AccountState) bool { return a.Kind == appcash.Chequing })].ID
	payment := b.insert(`INSERT INTO transaction(amount,author_id,account_id,transaction_date,created_at,transaction_id) VALUES(350,$1,$2,$3,$3,$4) RETURNING id`,
		b.user, chequing, b.now, fmt.Sprintf("bike-%d", time.Now().UnixNano()))
	b.ok(b.LinkTransactions(b.ctx, b.user, appcash.Ref{Name: "bike"}, "2027-03-20", appcash.Link{TransactionIDs: []int64{payment}}))
	b.holds("Chequing 2650", "Chequing/Bike 50", "HISA 1000") // 50 more is to come
	b.ok(b.LinkTransactions(b.ctx, b.user, appcash.Ref{Name: "bike"}, "2027-03-20", appcash.Link{Close: true}))
	b.holds("Chequing 2650", "HISA 1000")
	// Its name is free again, and undoing the payment opens the same pocket.
	b.ok(b.UndoOccurrence(b.ctx, b.user, appcash.Ref{Name: "bike"}, "2027-03-20"))
	b.holds("Chequing 2650", "Chequing/Bike 350", "HISA 1000")
}

// A card paid for what savings held: the pocket waits for the money to go back.
func TestASavingsPocketStaysOpenWhileItOwesChequing(t *testing.T) {
	b := newPocketBooks(t)
	hisa := appcash.Ref{Name: "HISA"}
	_, err := b.AddAccount(b.ctx, b.user, appcash.AccountInput{Name: "Bike", Kind: appcash.Pocket, PocketOf: &hisa})
	b.ok(err)
	b.add(appcash.PlannedCostInput{Name: "Bike", AmountCents: 40000, FirstDueOn: "2027-03-20", Pocket: &appcash.Ref{Name: "HISA/Bike"}})
	b.move("HISA", "HISA/Bike", 30000)
	states, err := b.Accounts(b.ctx, b.user)
	b.ok(err)
	chequing := states[slices.IndexFunc(states, func(a appcash.AccountState) bool { return a.Kind == appcash.Chequing })].ID
	b.now = time.Date(2027, 1, 5, 17, 0, 0, 0, time.UTC)
	payment := b.insert(`INSERT INTO transaction(amount,author_id,account_id,transaction_date,created_at,transaction_id) VALUES(400,$1,$2,$3,$3,$4) RETURNING id`,
		b.user, chequing, b.now, fmt.Sprintf("owes-%d", time.Now().UnixNano()))
	b.ok(b.LinkTransactions(b.ctx, b.user, appcash.Ref{Name: "bike"}, "2027-03-20", appcash.Link{TransactionIDs: []int64{payment}}))
	b.holds("Chequing 600", "HISA 1000", "HISA/Bike 300")

	b.insert(`INSERT INTO budget(user_id,period_start,period_end) VALUES($1,'2027-01-01','2027-01-31') RETURNING id`, b.user)
	b.ok(b.SetCheckpoint(b.ctx, b.user, "2027-01-05"))
	position, err := b.Position(b.ctx, b.user, nil, b.now)
	b.ok(err)
	if len(position.Transfers) != 1 || !position.Transfers[0].Back || position.Transfers[0].AmountCents != 30000 {
		t.Fatalf("suggested %+v, want 300 back to chequing", position.Transfers)
	}

	// Part of it back leaves the rest owed; all of it closes the pocket.
	b.move("HISA/Bike", "Chequing", 20000)
	b.paid("2027-01-08")
	b.holds("Chequing 1800", "HISA 800", "HISA/Bike 100")
	b.move("HISA/Bike", "Chequing", 10000)
	b.paid("2027-01-22")
	b.holds("Chequing 2900", "HISA 700")
}

// What never goes back is left in savings once the payment is long past.
func TestASavingsPocketClosesWhenNothingCameBackForMonths(t *testing.T) {
	b := newPocketBooks(t)
	hisa := appcash.Ref{Name: "HISA"}
	_, err := b.AddAccount(b.ctx, b.user, appcash.AccountInput{Name: "Bike", Kind: appcash.Pocket, PocketOf: &hisa})
	b.ok(err)
	b.add(appcash.PlannedCostInput{Name: "Bike", AmountCents: 40000, FirstDueOn: "2027-03-20", Pocket: &appcash.Ref{Name: "HISA/Bike"}})
	b.move("HISA", "HISA/Bike", 30000)
	states, err := b.Accounts(b.ctx, b.user)
	b.ok(err)
	chequing := states[slices.IndexFunc(states, func(a appcash.AccountState) bool { return a.Kind == appcash.Chequing })].ID
	payment := b.insert(`INSERT INTO transaction(amount,author_id,account_id,transaction_date,created_at,transaction_id) VALUES(400,$1,$2,$3,$3,$4) RETURNING id`,
		b.user, chequing, b.now, fmt.Sprintf("left-%d", time.Now().UnixNano()))
	b.ok(b.LinkTransactions(b.ctx, b.user, appcash.Ref{Name: "bike"}, "2027-03-20", appcash.Link{TransactionIDs: []int64{payment}}))
	b.paid("2027-02-05")
	b.holds("Chequing 1600", "HISA 1000", "HISA/Bike 300")
	b.paid("2027-04-02") // months count from their first day, so January drops off in April
	b.holds("Chequing 2600", "HISA 1000")
}

func TestPocketNamesRepeatAcrossAccounts(t *testing.T) {
	b := newPocketBooks(t)
	pocket := func(name, of string) error {
		_, err := b.AddAccount(b.ctx, b.user, appcash.AccountInput{Name: name, PocketOf: &appcash.Ref{Name: of}})
		return err
	}
	b.ok(pocket("Trip", "hisa"))
	b.ok(pocket("Trip", "chequing"))
	b.refused(pocket("trip", "hisa"), apperrors.KindConflict, "already exists")
	b.refused(pocket("hisa", "chequing"), apperrors.KindConflict, "already exists")
	_, err := b.AddPlannedCost(b.ctx, b.user, appcash.PlannedCostInput{Name: "Trip", AmountCents: 90000, FirstDueOn: "2027-04-10"})
	b.refused(err, apperrors.KindConflict, "--pocket")
	_, err = b.AddPlannedCost(b.ctx, b.user, appcash.PlannedCostInput{Name: "Trip", AmountCents: 90000, FirstDueOn: "2027-04-10", Pocket: &appcash.Ref{Name: "trip"}})
	b.refused(err, apperrors.KindValidation, "/Trip or ")
	trip := b.add(appcash.PlannedCostInput{Name: "Trip", AmountCents: 90000, FirstDueOn: "2027-04-10", Pocket: &appcash.Ref{Name: "hisa/trip"}})
	// What savings holds for it is logged by a person, in one bank transfer and a split.
	b.paid("2027-01-08")
	b.holds("Chequing 2000", "Chequing/Trip 0", "HISA 1000", "HISA/Trip 0")
	b.move("chequing", "hisa", 50000)
	b.move("hisa", "hisa/trip", 30000)
	b.holds("Chequing 1500", "Chequing/Trip 0", "HISA 1500", "HISA/Trip 300")
	// Saved for in chequing instead, its savings pocket gives the money back and closes.
	b.edit(trip, appcash.PlannedCostPatch{Pocket: patch.Set(appcash.Ref{Name: "chequing/trip"})})
	b.holds("Chequing 1500", "Chequing/Trip 300", "HISA 1500")
}

func TestClosingChequingMovesItsPocketsAlong(t *testing.T) {
	b := newPocketBooks(t)
	b.add(insurance())
	b.paid("2027-01-08")
	closes := func(name string) error {
		_, err := b.CloseAccount(b.ctx, b.user, appcash.Ref{Name: name}, "")
		return err
	}
	b.refused(closes("insurance"), apperrors.KindConflict, "holds")
	b.move("chequing", "hisa", 200000)
	b.ok(closes("chequing"))
	b.holds("HISA 3000")
	_, err := b.AddAccount(b.ctx, b.user, appcash.AccountInput{Name: "Chequing", Kind: appcash.Chequing, OpeningCents: ptr(int64(200000)), OpenedAt: appcash.When{At: b.now}})
	b.ok(err)
	b.holds("HISA 3000", "Chequing 2000", "Chequing/Insurance 0")
	b.paid("2027-01-22")
	b.holds("HISA 3000", "Chequing 3000", "Chequing/Insurance 120")
}
