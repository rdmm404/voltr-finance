package postgres_test

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	appcash "rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/patch"
	"rdmm404/voltr-finance/internal/app/payroll"
	"rdmm404/voltr-finance/internal/database/sqlc"
	postgrescash "rdmm404/voltr-finance/internal/postgres/cash"
)

// Everything happens in one transaction that is rolled back.
func TestCashAdapterEndToEnd(t *testing.T) {
	if os.Getenv("VOLTR_INTEGRATION_TEST") == "" {
		t.Skip("set VOLTR_INTEGRATION_TEST=1 to run against PostgreSQL")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	insert := func(sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := tx.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	rejects := func(what, sql string, args ...any) {
		t.Helper()
		nested, err := tx.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer nested.Rollback(ctx) //nolint:errcheck
		if _, err := nested.Exec(ctx, sql, args...); err == nil {
			t.Fatalf("%s was accepted", what)
		}
	}
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	kind := func(err error, want apperrors.Kind) {
		t.Helper()
		if !apperrors.IsKind(err, want) {
			t.Fatalf("error=%v, want %s", err, want)
		}
	}
	at := func(value string) time.Time {
		t.Helper()
		parsed, err := time.Parse(time.RFC3339, value)
		ok(err)
		return parsed
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	userID := insert(`INSERT INTO users(name) VALUES($1) RETURNING id`, "Cash "+suffix)
	stranger := insert(`INSERT INTO users(name) VALUES($1) RETURNING id`, "Stranger "+suffix)
	householdID := insert(`INSERT INTO household(name,guild_id) VALUES($1,$2) RETURNING id`, "Cash "+suffix, "cash-"+suffix)
	exec(`INSERT INTO household_user(household_id,user_id) VALUES($1,$2)`, householdID, userID)
	code := "cash-rent-" + suffix
	category := insert(`INSERT INTO category(code,name) VALUES($1,$1) RETURNING id`, code)
	budgetFor := func(start, end string) int64 {
		budget := insert(`INSERT INTO budget(household_id,period_start,period_end) VALUES($1,$2,$3) RETURNING id`, householdID, start, end)
		line := insert(`INSERT INTO budget_line(budget_id,name,allocation_amount,sort_order) VALUES($1,'Rent',2000.50,1) RETURNING id`, budget)
		exec(`INSERT INTO budget_line_category(budget_id,budget_line_id,category_id) VALUES($1,$2,$3)`, budget, line, category)
		return budget
	}
	november := budgetFor("2026-11-01", "2026-11-30")
	december := budgetFor("2026-12-01", "2026-12-31")

	spend := func(amount float64, when string) int64 {
		return insert(`INSERT INTO transaction(amount,author_id,household_id,category_id,transaction_date,created_at,transaction_id)
			VALUES($1,$2,$3,$4,$5,$5,$6) RETURNING id`, amount, userID, householdID, category, at(when), "cash-"+suffix+when)
	}
	onAccount := func(id, account int64) int64 {
		exec(`UPDATE transaction SET account_id=$2 WHERE id=$1`, id, account)
		return id
	}

	// Rule 9: 21:00 on November 30 in Toronto is December in UTC, and stays in
	// November in the budget report as in the cash position.
	spend(9.99, "2026-12-01T02:00:00Z")
	// A date stored as midnight UTC is moved to noon Toronto on that date.
	midnight := spend(1.00, "2026-12-01T00:00:00Z")
	migration, err := os.ReadFile("../../db/migrations/20261224010000_cash_core.sql")
	ok(err)
	exec(regexp.MustCompile(`(?s)UPDATE transaction\nSET transaction_date.*?;`).FindString(string(migration)))
	var moved time.Time
	ok(tx.QueryRow(ctx, `SELECT transaction_date FROM transaction WHERE id=$1`, midnight).Scan(&moved))
	if !moved.Equal(at("2026-12-01T17:00:00Z")) {
		t.Fatalf("midnight row moved to %s", moved.UTC())
	}
	for budget, want := range map[int64]string{november: "9.99", december: "1.00"} {
		lines, err := sqlc.New(tx).ListBudgetReportLines(ctx, budget)
		ok(err)
		value, err := lines[0].ActualAmount.Value()
		ok(err)
		if value != want {
			t.Fatalf("budget %d actual=%v want %s", budget, value, want)
		}
	}
	spend(100.10, "2026-12-15T17:00:00Z")
	deleted := spend(500, "2026-12-16T17:00:00Z")
	exec(`UPDATE transaction SET deleted_at=now() WHERE id=$1`, deleted)

	now := at("2026-12-22T17:00:00Z")
	service := appcash.NewService(postgrescash.NewRepository(tx), func() time.Time { return now })

	// Accounts open from one balance each.
	cents := func(v int64) *int64 { return &v }
	opened := appcash.When{At: at("2026-12-16T17:00:00Z")}
	chequing, err := service.AddAccount(ctx, userID, appcash.AccountInput{Name: "Chequing", Kind: appcash.Chequing, OpeningCents: cents(400000), OpenedAt: opened})
	ok(err)
	card, err := service.AddAccount(ctx, userID, appcash.AccountInput{Name: "Visa", Kind: appcash.Card, OpeningCents: cents(50000), OpenedAt: opened})
	ok(err)
	if card.PaymentDay != 31 {
		t.Fatalf("payment day = %d", card.PaymentDay)
	}
	buffer, err := service.AddAccount(ctx, userID, appcash.AccountInput{Name: "Buffer", Kind: appcash.Savings})
	ok(err)
	_, err = service.AddAccount(ctx, userID, appcash.AccountInput{Name: "visa", Kind: appcash.Card})
	kind(err, apperrors.KindConflict)
	_, err = service.AddAccount(ctx, userID, appcash.AccountInput{Name: "Other", Kind: appcash.Chequing})
	kind(err, apperrors.KindConflict)
	_, err = service.EditAccount(ctx, userID, appcash.Ref{ID: card.ID}, appcash.AccountPatch{Name: patch.Set("Card")})
	ok(err)
	named := func(name string) appcash.Ref { return appcash.Ref{Name: name} }

	// Later spending has to say where it was; nothing goes before the opening.
	kind(service.CheckTransaction(ctx, userID, nil, at("2026-12-18T17:00:00Z"), nil), apperrors.KindValidation)
	kind(service.CheckTransaction(ctx, userID, &card.ID, at("2026-12-15T17:00:00Z"), nil), apperrors.KindValidation)
	kind(service.CheckTransaction(ctx, stranger, &card.ID, at("2026-12-18T17:00:00Z"), nil), apperrors.KindNotFound)
	ok(service.CheckTransaction(ctx, userID, nil, at("2026-12-15T17:00:00Z"), nil))
	ok(service.CheckTransaction(ctx, userID, &card.ID, at("2026-12-18T17:00:00Z"), nil))

	// Paying a card is a transfer. What the bank shows is compared, not taken.
	paid, err := service.AddTransfer(ctx, userID, appcash.TransferInput{From: named("chequing"), To: named("card"), AmountCents: 20000, When: appcash.When{On: "2026-12-18"}})
	ok(err)
	mistake, err := service.AddTransfer(ctx, userID, appcash.TransferInput{From: named("chequing"), To: named("card"), AmountCents: 1, When: appcash.When{On: "2026-12-18"}})
	ok(err)
	kind(service.DeleteTransfer(ctx, stranger, mistake.ID), apperrors.KindNotFound)
	ok(service.DeleteTransfer(ctx, userID, mistake.ID))
	transfers, err := service.ListTransfers(ctx, userID, &appcash.Ref{ID: card.ID})
	ok(err)
	if len(transfers) != 1 || transfers[0].ID != paid.ID || !transfers[0].At.Equal(at("2026-12-18T17:00:00Z")) {
		t.Fatalf("transfers=%+v", transfers)
	}
	onAccount(spend(40, "2026-12-20T17:00:00Z"), card.ID)
	check := func(when appcash.When, chequingCents, cardCents int64) []appcash.CheckResult {
		t.Helper()
		out, err := service.CheckAccounts(ctx, userID, []appcash.ReadingInput{
			{Account: named("chequing"), AmountCents: chequingCents}, {Account: named("card"), AmountCents: cardCents}, {Account: named("buffer"), AmountCents: 900000},
		}, when, "")
		ok(err)
		return out
	}
	results := check(appcash.When{At: at("2026-12-21T17:00:00Z")}, 379000, 34000)
	if results[0].Account.DifferenceCents != -1000 || results[0].Account.Balance.AmountCents != 380000 || results[1].Account.DifferenceCents != 0 || results[2].Kind != appcash.Opening {
		t.Fatalf("results=%+v", results)
	}
	_, err = service.CheckAccounts(ctx, stranger, []appcash.ReadingInput{{Account: appcash.Ref{ID: card.ID}}}, appcash.When{}, "")
	kind(err, apperrors.KindNotFound)
	for _, day := range []appcash.Date{"2026-12-23", "2026-12-20"} { // the future, and before the last check
		_, err = service.CheckAccounts(ctx, userID, []appcash.ReadingInput{{Account: named("card")}}, appcash.When{On: day}, "")
		kind(err, apperrors.KindValidation)
	}
	accept := func(undo bool, balance, difference int64) {
		t.Helper()
		got, err := service.AcceptDifference(ctx, userID, named("chequing"), "a fee", undo)
		ok(err)
		if got.Balance.AmountCents != balance || got.DifferenceCents != difference {
			t.Fatalf("accepted=%+v balance=%+v", got, got.Balance)
		}
	}
	accept(false, 379000, 0)
	accept(true, 380000, -1000)
	accept(false, 379000, 0)
	_, history, err := service.ListReadings(ctx, userID, named("chequing"))
	ok(err)
	if len(history) != 2 || history[0].AmountCents != 379000 || history[0].AdjustmentCents == nil || *history[0].AdjustmentCents != -1000 || history[0].Reason != "a fee" || history[1].Kind != appcash.Opening {
		t.Fatalf("history=%+v", history)
	}

	january := budgetFor("2027-01-01", "2027-01-31")
	ok(service.SetCheckpoint(ctx, userID, "2026-12-18"))
	ok(service.SetCheckpoint(ctx, userID, "2026-12-21"))
	checkpoints, err := service.ListCheckpoints(ctx, userID)
	ok(err)
	if len(checkpoints) != 2 || checkpoints[0].CompleteThrough != "2026-12-21" {
		t.Fatalf("checkpoints=%+v", checkpoints)
	}
	ok(service.SaveSettings(ctx, userID, appcash.Settings{CushionCents: 100000, HorizonDays: 14, MaxAgeDays: 3, CheckDays: 14, SaveFromMonths: 3, SaveMinCents: 5050}))
	if stored, err := service.Settings(ctx, userID); err != nil || stored.SaveMinCents != 5050 {
		t.Fatalf("settings=%+v %v", stored, err)
	}
	kind(service.SaveSettings(ctx, userID, appcash.Settings{HorizonDays: 14, MaxAgeDays: 3, SaveFromMonths: 3}), apperrors.KindValidation)

	// Pay: a schedule loaded twice, then revised.
	_, err = service.AddIncomeSource(ctx, userID, appcash.IncomeSourceInput{Name: "Job", Frequency: appcash.Biweekly, AnchorOn: "2026-12-11", FixedNetCents: cents(250000)})
	ok(err)
	job := appcash.Ref{Name: "job"}
	holiday := int64(260000)
	schedule := []appcash.ScheduledPay{{PayOn: "2026-12-11"}, {PayOn: "2026-12-24", AmountCents: &holiday}, {PayOn: "2027-01-08"}}
	pays := func() []appcash.Payday {
		t.Helper()
		out, err := service.ListPays(ctx, userID, job, "2026-12-01", "2027-01-31")
		ok(err)
		return out
	}
	ok(service.LoadSchedule(ctx, userID, job, schedule))
	ok(service.LoadSchedule(ctx, userID, job, schedule))
	if got := pays(); len(got) != 4 || got[1].PayOn != "2026-12-24" || *got[1].ExpectedCents != 260000 {
		t.Fatalf("pays=%+v", got)
	}
	ok(service.LoadSchedule(ctx, userID, job, []appcash.ScheduledPay{{PayOn: "2026-12-11"}, {PayOn: "2026-12-23", AmountCents: &holiday}, {PayOn: "2027-01-08"}}))
	if got := pays(); len(got) != 4 || got[1].PayOn != "2026-12-23" {
		t.Fatalf("revised pays=%+v", got)
	}
	ok(service.LoadSchedule(ctx, userID, job, schedule))

	// A received pay is never changed by a reload.
	ok(service.ReceivePay(ctx, userID, job, "2026-12-11", 249999, nil, appcash.When{On: "2026-12-11"}))
	ok(service.LoadSchedule(ctx, userID, job, schedule))
	if got := pays()[0]; got.ReceivedCents == nil || *got.ReceivedCents != 249999 || got.ReceivedOn() != "2026-12-11" {
		t.Fatalf("received=%+v", got)
	}
	kind(service.ReceivePay(ctx, userID, job, "2026-12-13", 1, nil, appcash.When{}), apperrors.KindValidation)

	ok(service.EditIncomeSource(ctx, userID, job, appcash.IncomeSourcePatch{FixedNetCents: patch.Set(int64(250000))}))

	// Planned costs. The rent of the 31st is January's, and January's line already
	// has it.
	_, err = service.AddPlannedCost(ctx, userID, appcash.PlannedCostInput{Name: "Festival", AmountCents: 40000, FirstDueOn: "2026-12-30", PaidFrom: &appcash.Ref{Name: "card"}})
	ok(err)
	monthly := &appcash.Every{Count: 1, Unit: appcash.Months}
	line := func(budget int64) (total, recurring string) {
		t.Helper()
		ok(tx.QueryRow(ctx, `SELECT allocation_amount::text, recurring_amount::text FROM budget_line WHERE budget_id=$1`, budget).Scan(&total, &recurring))
		return
	}
	rent := appcash.PlannedCostInput{
		Name: "Rent", AmountCents: 200000, FirstDueOn: "2026-12-31", Every: monthly, Statement: []string{"Landlord", "landlord "},
		CategoryCode: code, HouseholdID: &householdID, BudgetMonthOffset: 1, AlreadyInBudget: true,
	}
	_, err = service.AddPlannedCost(ctx, userID, rent)
	if kind(err, apperrors.KindValidation); !strings.Contains(err.Error(), "its due date in 2026-11") {
		t.Fatal(err)
	}
	rent.AlreadyInBudget = false
	exec(`UPDATE budget_line SET allocation_amount=0.50 WHERE budget_id=$1`, january)
	saved, err := service.AddPlannedCost(ctx, userID, rent)
	ok(err)
	if total, recurring := line(january); total != "2000.50" || recurring != "2000.00" || len(saved.Budgets) != 1 || saved.Budgets[0].RecurringCents != 200000 {
		t.Fatalf("January's line = %s with %s recurring; %+v", total, recurring, saved)
	}
	if total, recurring := line(december); total != "2000.50" || recurring != "0.00" {
		t.Fatalf("December's line = %s with %s recurring", total, recurring)
	}
	_, err = service.AddPlannedCost(ctx, userID, appcash.PlannedCostInput{Name: "rent", AmountCents: 1, FirstDueOn: "2027-01-01"})
	kind(err, apperrors.KindConflict)
	_, err = service.AddPlannedCost(ctx, stranger, appcash.PlannedCostInput{Name: "x", AmountCents: 1, FirstDueOn: "2027-01-01", CategoryCode: code, HouseholdID: &householdID})
	kind(err, apperrors.KindNotFound)
	rentRef, festival := appcash.Ref{Name: "rent"}, appcash.Ref{Name: "festival"}

	position := func() appcash.Position {
		t.Helper()
		p, err := service.Position(ctx, userID, []int64{householdID}, now)
		ok(err)
		if p.Status != appcash.StatusOK {
			t.Fatalf("reasons=%+v", p.Reasons)
		}
		return p
	}
	// 3790 + 2600 (holiday pay) - 340 - (2000.50 - 100.10 - 1.00 - 40).
	const unbudgeted = 379000 + 260000 - 34000 - (200050 - 10010 - 100 - 4000)
	month := func(want int64) {
		t.Helper()
		p := position()
		if *p.UnbudgetedCents != unbudgeted || p.Limit.MonthCents != want || *p.FreeCents != min(want, p.Limit.LowestCents) || p.Limit.From != "2026-12-31" {
			t.Fatalf("unbudgeted=%d free=%d limit=%+v totals=%+v, want month %d", *p.UnbudgetedCents, *p.FreeCents, p.Limit, p.Totals, want)
		}
	}
	month(unbudgeted - 40000 - 200000 - 100000)

	// A new price leaves January's bill, and its line, as they are.
	edited, err := service.EditPlannedCost(ctx, userID, rentRef, appcash.PlannedCostPatch{AmountCents: patch.Set(int64(210000)), PriceFrom: "2027-01-31", Notes: patch.Set("raised")})
	ok(err)
	if len(edited.Budgets) != 0 || len(edited.Prices) != 1 {
		t.Fatalf("edited=%+v", edited)
	}
	// Every price is in one table, the first from the first due date.
	var stored string
	ok(tx.QueryRow(ctx, `SELECT string_agg(p.amount::TEXT || CASE WHEN p.starts_on = c.first_due_on THEN ' first' ELSE ' from ' || p.starts_on END, ', ' ORDER BY p.starts_on)
		FROM planned_cost_price p JOIN planned_cost c ON c.id = p.planned_cost_id WHERE c.id = $1`, edited.ID).Scan(&stored))
	if stored != "2000.00 first, 2100.00 from 2027-01-31" {
		t.Fatalf("prices = %s", stored)
	}
	// Moving the first due date past a later price makes that one the first.
	repriced, err := service.AddPlannedCost(ctx, userID, appcash.PlannedCostInput{Name: "Course", AmountCents: 1000, FirstDueOn: "2027-03-10", Every: monthly})
	ok(err)
	course := appcash.Ref{ID: repriced.ID}
	_, err = service.EditPlannedCost(ctx, userID, course, appcash.PlannedCostPatch{AmountCents: patch.Set(int64(2000)), PriceFrom: "2027-04-10"})
	ok(err)
	_, err = service.EditPlannedCost(ctx, userID, course, appcash.PlannedCostPatch{FirstDueOn: patch.Set(appcash.Date("2027-05-10"))})
	ok(err)
	ok(tx.QueryRow(ctx, `SELECT string_agg(amount || ' from ' || starts_on, ', ' ORDER BY starts_on) FROM planned_cost_price WHERE planned_cost_id = $1`, repriced.ID).Scan(&stored))
	if stored != "20.00 from 2027-05-10" {
		t.Fatalf("prices after the move = %s", stored)
	}
	exec(`DELETE FROM planned_cost WHERE id=$1`, repriced.ID)
	february := budgetFor("2027-02-01", "2027-02-28")
	edited, err = service.EditPlannedCost(ctx, userID, rentRef, appcash.PlannedCostPatch{Notes: patch.Set("raised in the new year")})
	ok(err)
	if total, recurring := line(february); recurring != "2100.00" || total != "4100.50" {
		t.Fatalf("February's line = %s with %s recurring; %+v", total, recurring, edited)
	}
	var changes int
	ok(tx.QueryRow(ctx, `SELECT count(*) FROM budget_change WHERE kind='recurring' AND budget_id = ANY($1)`, []int64{january, february}).Scan(&changes))
	if changes != 2 {
		t.Fatalf("%d changes in the budget history", changes)
	}
	costs, err := service.ListPlannedCosts(ctx, userID)
	ok(err)
	if len(costs) != 2 || costs[0].PaidFromAccountID == nil || costs[1].PriceOn("2026-12-31") != 200000 || costs[1].PriceOn("2027-01-31") != 210000 || !slices.Equal(costs[1].Statement, []string{"Landlord"}) {
		t.Fatalf("costs=%+v", costs)
	}
	items, err := service.Recurring(ctx, userID, []int64{householdID})
	ok(err)
	if len(items) != 1 || items[0].NextDueOn != "2026-12-31" || items[0].State != appcash.StateUpcoming {
		t.Fatalf("recurring=%+v", items)
	}

	// Skip, move and undo.
	ok(service.SkipOccurrence(ctx, userID, festival, "2026-12-30"))
	month(unbudgeted - 200000 - 100000)
	higher := int64(45000)
	ok(service.ChangeOccurrence(ctx, userID, festival, "2026-12-30", "2027-03-01", &higher))
	ok(service.UndoOccurrence(ctx, userID, festival, "2026-12-30"))
	kind(service.SkipOccurrence(ctx, userID, festival, "2026-12-29"), apperrors.KindValidation)
	kind(service.SkipOccurrence(ctx, stranger, festival, "2026-12-30"), apperrors.KindNotFound)

	// Its transactions pay a cost, each of them one cost.
	pay := func(ref appcash.Ref, dueOn appcash.Date, link appcash.Link) error {
		return service.LinkTransactions(ctx, userID, ref, dueOn, link)
	}
	ids := func(ids ...int64) appcash.Link { return appcash.Link{TransactionIDs: ids} }
	due := func(ref appcash.Ref) appcash.CostItem {
		t.Helper()
		items, err := service.Dues(ctx, userID, &ref, "2026-12-31")
		ok(err)
		if len(items) != 1 {
			t.Fatalf("dues=%+v", items)
		}
		return items[0]
	}
	first := onAccount(spend(250, "2026-12-21T18:00:00Z"), card.ID)
	second := onAccount(spend(149, "2026-12-21T19:00:00Z"), card.ID)
	ok(pay(festival, "2026-12-30", ids(first)))
	if got := due(festival); got.Status != appcash.Expected || got.PaidCents != 25000 {
		t.Fatalf("partly paid=%+v", got)
	}
	if p := position(); p.Totals.CardsCents != 34000+25000+14900 || p.Totals.CostsCents != 200000+15000 {
		t.Fatalf("after a part: %+v", p.Totals)
	}
	kind(pay(rentRef, "2026-12-31", ids(first)), apperrors.KindConflict)
	kind(pay(rentRef, "2026-12-31", ids(deleted)), apperrors.KindNotFound)
	ok(pay(festival, "2026-12-30", appcash.Link{TransactionIDs: []int64{second}, Close: true})) // a dollar less than planned
	if got := due(festival); got.Status != appcash.Paid || got.PaidOn != "2026-12-21" || got.PaidCents != 39900 || !slices.Equal(got.TransactionIDs, []int64{first, second}) {
		t.Fatalf("paid=%+v", got)
	}
	// Unlinking one reopens the cost, and it stays unlinked until linked again.
	unlinked := func() []int64 {
		t.Helper()
		costs, err := service.ListPlannedCosts(ctx, userID)
		ok(err)
		return costs[0].Unlinked
	}
	ok(service.UnlinkTransactions(ctx, userID, festival, "2026-12-30", []int64{second}))
	if got := due(festival); got.Status != appcash.Expected || got.PaidCents != 25000 || !slices.Equal(unlinked(), []int64{second}) {
		t.Fatalf("unlinked=%+v %v", got, unlinked())
	}
	kind(service.UnlinkTransactions(ctx, stranger, festival, "2026-12-30", []int64{second}), apperrors.KindNotFound)
	ok(pay(festival, "2026-12-30", appcash.Link{TransactionIDs: []int64{second}, Close: true}))
	if got := due(festival); got.Status != appcash.Paid || len(unlinked()) != 0 {
		t.Fatalf("linked again=%+v %v", got, unlinked())
	}
	// What paid someone else's cost is known, a one-off one too.
	gift := onAccount(spend(5, "2026-12-21T20:00:00Z"), card.ID)
	theirs := insert(`INSERT INTO planned_cost(user_id,name,first_due_on) VALUES($1,'Gift','2026-12-21') RETURNING id`, stranger)
	exec(`INSERT INTO planned_cost_price(planned_cost_id,starts_on,amount) VALUES($1,'2026-12-21',5)`, theirs)
	exec(`INSERT INTO planned_cost_occurrence(planned_cost_id,due_on,status) VALUES($1,'2026-12-21','expected')`, theirs)
	exec(`INSERT INTO planned_cost_payment(transaction_id,planned_cost_id,due_on) VALUES($1,$2,'2026-12-21')`, gift, theirs)
	snapshot, err := postgrescash.NewRepository(tx).Load(ctx, userID, nil, now)
	ok(err)
	if !slices.Equal(snapshot.PaidElsewhere, []int64{gift}) {
		t.Fatalf("paid elsewhere=%v", snapshot.PaidElsewhere)
	}
	exec(`DELETE FROM planned_cost WHERE id=$1`, theirs)
	exec(`DELETE FROM transaction WHERE id=$1`, gift)
	// Deleting one of its transactions takes that part back.
	exec(`UPDATE transaction SET deleted_at=now() WHERE id=$1`, second)
	if got := due(festival); got.PaidCents != 25000 {
		t.Fatalf("after a deletion=%+v", got)
	}
	exec(`UPDATE transaction SET deleted_at=NULL WHERE id=$1`, second)
	logged := first
	_, err = service.EditPlannedCost(ctx, userID, festival, appcash.PlannedCostPatch{FirstDueOn: patch.Set(appcash.Date("2027-01-01"))})
	kind(err, apperrors.KindConflict)
	ended, err := service.EndPlannedCost(ctx, userID, rentRef, "2026-12-01")
	ok(err)
	if total, recurring := line(january); total != "0.50" || recurring != "0.00" || len(ended.Budgets) != 2 {
		t.Fatalf("January's line after the end = %s with %s recurring; %+v", total, recurring, ended)
	}

	ok(service.EndIncomeSource(ctx, userID, job, "2026-12-24"))
	if got := pays(); len(got) != 2 {
		t.Fatalf("pays after the job ends=%+v", got)
	}
	ok(service.ReceivePay(ctx, userID, job, "2026-12-24", 260000, nil, appcash.When{On: "2026-12-22"}))
	kind(service.CloseAccount(ctx, userID, named("card"), ""), apperrors.KindConflict)
	ok(service.CloseAccount(ctx, userID, appcash.Ref{Name: "buffer"}, ""))
	accounts, err := service.ListAccounts(ctx, userID)
	ok(err)
	if len(accounts) != 3 {
		t.Fatalf("accounts=%+v", accounts)
	}

	// A pay said not to have landed is kept until it is received.
	_, err = service.AddIncomeSource(ctx, userID, appcash.IncomeSourceInput{Name: "Side", Frequency: appcash.Monthly, AnchorOn: "2026-12-22", FixedNetCents: cents(1000)})
	ok(err)
	side := appcash.Ref{Name: "side"}
	payday := func() appcash.Payday {
		t.Helper()
		out, err := service.ListPays(ctx, userID, side, "2026-12-22", "2026-12-22")
		ok(err)
		return out[0]
	}
	ok(service.WaitForPay(ctx, userID, side, "2026-12-22"))
	if got := payday(); got.WaitingAsOf == nil || !got.WaitingAsOf.Equal(now) {
		t.Fatalf("waiting=%+v", got)
	}
	rejects("a received pay still waited for", `UPDATE paycheque SET received_at='2026-12-22T17:00:00Z', received_amount=1 WHERE waiting_as_of IS NOT NULL`)
	ok(service.ReceivePay(ctx, userID, side, "2026-12-22", 1000, nil, appcash.When{}))
	if got := payday(); got.WaitingAsOf != nil {
		t.Fatalf("received=%+v", got)
	}
	kind(service.WaitForPay(ctx, userID, side, "2026-12-22"), apperrors.KindValidation)
	kind(service.WaitForPay(ctx, stranger, side, "2026-12-22"), apperrors.KindNotFound)

	// A salary, with its raise and what is held back, comes back as it was saved.
	salary := int64(6_000_000)
	_, err = service.AddIncomeSource(ctx, userID, appcash.IncomeSourceInput{Name: "Office", Frequency: appcash.Biweekly, AnchorOn: "2026-12-18", SalaryCents: &salary})
	ok(err)
	office := appcash.Ref{Name: "office"}
	rrsp, atSource := 5.5, true
	from := appcash.Date("2026-06-01")
	ok(service.EditPayroll(ctx, userID, office, appcash.PayrollPatch{
		RetirementPercent: &rrsp, RetirementFrom: &from, TaxAtSource: &atSource,
		Salaries:   []appcash.SalaryRate{{EffectiveOn: "2027-01-01", AnnualCents: 6_500_000, Note: "raise"}},
		Deductions: []appcash.PayDeduction{{Name: "Insurance", PerPayCents: 1000}},
		Match:      &[]payroll.MatchTier{{UpToPercent: 3, Rate: 1}, {UpToPercent: 5.5, Rate: .5}},
	}))
	var stamped, again time.Time
	stamp := func(into *time.Time) {
		t.Helper()
		ok(tx.QueryRow(ctx, `SELECT min(r.updated_at) FROM salary_rate r JOIN income_source s ON s.id=r.income_source_id WHERE s.user_id=$1`, userID).Scan(into))
	}
	stamp(&stamped)
	ok(service.EditPayroll(ctx, userID, office, appcash.PayrollPatch{Note: ptr("same"), RemoveDeductions: []string{"insurance"}, Match: &[]payroll.MatchTier{{UpToPercent: 5.5, Rate: 1}}}))
	if stamp(&again); !again.Equal(stamped) {
		t.Fatal("an unchanged salary was written again")
	}
	sources, err := service.ListIncomeSources(ctx, userID)
	ok(err)
	want := appcash.Payroll{
		Salaries:          []appcash.SalaryRate{{EffectiveOn: "2026-12-18", AnnualCents: salary}, {EffectiveOn: "2027-01-01", AnnualCents: 6_500_000, Note: "raise"}},
		RetirementPercent: 5.5, RetirementFrom: from, TaxAtSource: true, WithholdingScale: 1, Note: "same", Match: []payroll.MatchTier{{UpToPercent: 5.5, Rate: 1}},
	}
	if got := sources[len(sources)-1]; !reflect.DeepEqual(got.Payroll, want) || got.FixedNetCents != nil {
		t.Fatalf("payroll=%+v", got)
	}
	ok(service.ReceivePay(ctx, userID, office, "2026-12-18", 170000, nil, appcash.When{On: "2026-12-18"}))
	worked, err := service.ListPays(ctx, userID, office, "2026-12-18", "2027-01-15")
	ok(err)
	if len(worked) != 3 || worked[0].GrossCents == nil || *worked[0].GrossCents != 230769 || worked[1].Worked.Gross != 250000 || worked[1].NetCents != worked[1].Worked.Net {
		t.Fatalf("pays=%+v", worked)
	}
	kind(service.EditPayroll(ctx, userID, office, appcash.PayrollPatch{RemoveSalaries: []appcash.Date{"2026-12-18", "2027-01-01"}}), apperrors.KindValidation)
	kind(service.EditPayroll(ctx, stranger, office, appcash.PayrollPatch{Note: ptr("x")}), apperrors.KindNotFound)

	// A pocket is a part of a savings account. The bank sees them as one.
	hisa, err := service.AddAccount(ctx, userID, appcash.AccountInput{Name: "HISA", Kind: appcash.Savings, OpeningCents: cents(500000), OpenedAt: opened})
	ok(err)
	pocket, err := service.AddAccount(ctx, userID, appcash.AccountInput{Name: "Trip pocket", PocketOf: &appcash.Ref{Name: "hisa"}})
	ok(err)
	_, err = service.AddAccount(ctx, stranger, appcash.AccountInput{Name: "Mine", PocketOf: &appcash.Ref{ID: hisa.ID}})
	kind(err, apperrors.KindNotFound)
	_, err = service.AddTransfer(ctx, userID, appcash.TransferInput{From: named("hisa"), To: named("trip pocket"), AmountCents: 60000, When: appcash.When{On: "2026-12-22"}})
	ok(err)
	holds := func(account, pockets int64) {
		t.Helper()
		states, err := service.Accounts(ctx, userID)
		ok(err)
		i := slices.IndexFunc(states, func(a appcash.AccountState) bool { return a.ID == hisa.ID })
		if states[i].Balance.AmountCents != account || states[i].PocketCents != pockets {
			t.Fatalf("hisa=%+v", states[i])
		}
	}
	holds(500000, 60000)

	// Saving for a cost can wait a month, and the change is kept only when asked.
	trip, err := service.AddPlannedCost(ctx, userID, appcash.PlannedCostInput{Name: "Trip", AmountCents: 1000000, FirstDueOn: "2027-10-15", PaidFrom: &appcash.Ref{ID: pocket.ID}})
	ok(err)
	// The database stamps rows with the real day, and saving starts from it.
	exec(`UPDATE planned_cost SET created_at=$2 WHERE id=$1`, trip.ID, now)
	postpone := func(change appcash.Postpone) appcash.Saving {
		t.Helper()
		_, err := service.PostponeSaving(ctx, userID, []int64{householdID}, appcash.Ref{ID: trip.ID}, change)
		ok(err)
		costs, err := service.ListPlannedCosts(ctx, userID)
		ok(err)
		return costs[slices.IndexFunc(costs, func(c appcash.PlannedCost) bool { return c.ID == trip.ID })].Saving
	}
	if got := postpone(appcash.Postpone{}); got != (appcash.Saving{}) {
		t.Fatalf("a look saved %+v", got)
	}
	thisMonth, nextMonth := appcash.DateOf(now).MonthStart(), appcash.DateOf(now).AddMonths(1)
	if got := postpone(appcash.Postpone{Save: true}); got != (appcash.Saving{For: trip.FirstDueOn, PausedFrom: thisMonth, PausedUntil: nextMonth}) {
		t.Fatalf("postponed: %+v", got)
	}
	if got := postpone(appcash.Postpone{Save: true, Spread: true}); got != (appcash.Saving{For: trip.FirstDueOn, From: nextMonth}) {
		t.Fatalf("spread: %+v", got)
	}
	rejects("statement names that are not a list", `UPDATE planned_cost SET statement_names='"x"' WHERE id=$1`, trip.ID)
	rejects("a wait without an end", `UPDATE planned_cost SET save_paused_from='2027-01-01' WHERE id=$1`, trip.ID)
	rejects("a wait for no due date", `UPDATE planned_cost SET save_due_on=NULL WHERE id=$1`, trip.ID)
	if got := postpone(appcash.Postpone{Save: true, Undo: true}); got != (appcash.Saving{}) {
		t.Fatalf("undone: %+v", got)
	}
	later, err := service.EditPlannedCost(ctx, userID, appcash.Ref{ID: trip.ID}, appcash.PlannedCostPatch{SaveFrom: patch.Set(appcash.Date("2027-04-20"))})
	ok(err)
	costs, err = service.ListPlannedCosts(ctx, userID)
	ok(err)
	if later.SaveFrom != "2027-04-01" || !slices.ContainsFunc(costs, func(c appcash.PlannedCost) bool { return c.ID == trip.ID && c.SaveFrom == "2027-04-01" }) {
		t.Fatalf("saved from %s", later.SaveFrom)
	}
	rejects("a start for saving that is off", `UPDATE planned_cost SET save_up=FALSE WHERE id=$1`, trip.ID)
	_, err = service.PostponeSaving(ctx, stranger, nil, appcash.Ref{ID: trip.ID}, appcash.Postpone{})
	kind(err, apperrors.KindNotFound)

	// Emptied and closed, a pocket leaves its account as it was.
	kind(service.CloseAccount(ctx, userID, appcash.Ref{ID: hisa.ID}, ""), apperrors.KindConflict)
	_, err = service.AddTransfer(ctx, userID, appcash.TransferInput{From: named("trip pocket"), To: named("hisa"), AmountCents: 60000, When: appcash.When{On: "2026-12-22"}})
	ok(err)
	kind(service.CloseAccount(ctx, userID, appcash.Ref{ID: pocket.ID}, ""), apperrors.KindConflict) // the trip names it
	_, err = service.EndPlannedCost(ctx, userID, appcash.Ref{ID: trip.ID}, "2026-12-01")
	ok(err)
	ok(service.CloseAccount(ctx, userID, appcash.Ref{ID: pocket.ID}, ""))
	holds(500000, 0)

	// The schema holds the invariants on its own.
	rejects("a pocket in nothing", `INSERT INTO account(user_id,name,kind) VALUES($1,'loose','pocket')`, userID)
	rejects("savings inside an account", `UPDATE account SET parent_account_id=$2 WHERE id=$1`, buffer.ID, chequing.ID)
	rejects("a pocket in someone else's account", `INSERT INTO account(user_id,name,kind,parent_account_id) VALUES($1,'theirs','pocket',$2)`, stranger, buffer.ID)
	rejects("a gross before the pay came", `INSERT INTO paycheque(income_source_id,pay_on,origin,gross_amount) SELECT id,'2027-03-01','manual',1 FROM income_source WHERE user_id=$1 AND name='Office'`, userID)
	rejects("savings from the middle of a month", `UPDATE payroll SET retirement_from='2026-06-02'`)
	rejects("a balance update", `UPDATE account_reading SET amount=0`)
	rejects("a second opening", `INSERT INTO account_reading(account_id,kind,amount,as_of) VALUES($1,'opening',1,now())`, chequing.ID)
	rejects("a transfer to itself", `INSERT INTO account_transfer(user_id,from_account_id,to_account_id,amount,transferred_at) VALUES($1,$2,$2,1,'2026-12-20')`, userID, card.ID)
	rejects("a transfer between two people", `INSERT INTO account_transfer(user_id,from_account_id,to_account_id,amount,transferred_at) VALUES($1,$2,$3,1,'2026-12-20')`, stranger, card.ID, buffer.ID)
	rejects("spending on someone else's account", `UPDATE transaction SET author_id=$1 WHERE id=$2`, stranger, logged)
	rejects("a chequing account with a payment day", `UPDATE account SET payment_day=3 WHERE id=$1`, chequing.ID)
	rejects("a bill that does not repeat", `UPDATE planned_cost SET every_count=NULL, every_unit=NULL WHERE kind='bill'`)
	rejects("a line smaller than its bills", `UPDATE budget_line SET recurring_amount=allocation_amount+1 WHERE budget_id=$1`, january)
	rejects("a checkpoint update", `UPDATE transaction_checkpoint SET complete_through='2027-01-01'`)
	rejects("a receipt without an amount", `UPDATE paycheque SET received_amount=NULL WHERE pay_on='2026-12-24'`)
	rejects("a transaction paying two costs", `INSERT INTO planned_cost_payment(transaction_id,planned_cost_id,due_on) SELECT transaction_id,planned_cost_id,due_on FROM planned_cost_payment WHERE transaction_id=$1`, logged)
	rejects("a budget month without a category", `UPDATE planned_cost SET budget_month_offset=1 WHERE category_id IS NULL AND user_id=$1`, userID)
	rejects("paying from someone else's account", `INSERT INTO planned_cost(user_id,name,first_due_on,paid_from_account_id) VALUES($1,'x','2027-01-01',$2)`, stranger, card.ID)
}

func ptr[T any](v T) *T { return &v }
