package postgres_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	appcash "rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/patch"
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
	if len(transfers) != 1 || transfers[0].ID != paid.ID || transfers[0].On != "2026-12-18" || transfers[0].At != nil {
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
	ok(service.SaveSettings(ctx, userID, appcash.Settings{CushionCents: 100000, HorizonDays: 14, MaxAgeDays: 3, CheckDays: 14, SaveFromMonths: 3}))
	kind(service.SaveSettings(ctx, userID, appcash.Settings{HorizonDays: 14, MaxAgeDays: 3, SaveFromMonths: 3}), apperrors.KindValidation)

	// Pay: a schedule loaded twice, then revised.
	_, err = service.AddIncomeSource(ctx, userID, appcash.IncomeSourceInput{Name: "Job", Frequency: appcash.Biweekly, AnchorOn: "2026-12-11", AmountCents: 250000})
	ok(err)
	job := appcash.Ref{Name: "job"}
	holiday := int64(260000)
	schedule := []appcash.ScheduledPay{{PayOn: "2026-12-11"}, {PayOn: "2026-12-24", AmountCents: &holiday}, {PayOn: "2027-01-08"}}
	pays := func() []appcash.Paycheque {
		t.Helper()
		out, err := service.ListPaycheques(ctx, userID, job, "2026-12-01", "2027-01-31")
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
	ok(service.ReceivePay(ctx, userID, job, "2026-12-11", 249999, appcash.When{On: "2026-12-11"}))
	ok(service.LoadSchedule(ctx, userID, job, schedule))
	if got := pays()[0]; got.ReceivedCents == nil || *got.ReceivedCents != 249999 || got.ReceivedAt != nil {
		t.Fatalf("received=%+v", got)
	}
	kind(service.ReceivePay(ctx, userID, job, "2026-12-13", 1, appcash.When{}), apperrors.KindValidation)

	// Set-asides: a choice blocks a schedule that drops its date.
	amount := int64(30000)
	kind(service.MarkSetAsideMoved(ctx, userID, job, "2026-12-24", nil, &appcash.When{}), apperrors.KindValidation)
	ok(service.ChooseSetAside(ctx, userID, job, "2026-12-24", &amount))
	kind(service.LoadSchedule(ctx, userID, job, []appcash.ScheduledPay{{PayOn: "2026-12-11"}, {PayOn: "2027-01-08"}}), apperrors.KindConflict)
	rule, err := service.AddSetAsideRule(ctx, userID, job, appcash.SetAsideRule{AmountCents: &amount, StartsOn: "2027-02-01"})
	ok(err)
	ok(service.EndSetAsideRule(ctx, userID, rule.ID, "2027-02-28"))
	kind(service.EndSetAsideRule(ctx, stranger, rule.ID, "2027-02-28"), apperrors.KindNotFound)
	rules, err := service.ListSetAsideRules(ctx, userID, job)
	ok(err)
	if len(rules) != 1 || rules[0].EndsOn != "2027-02-28" {
		t.Fatalf("rules=%+v", rules)
	}
	ok(service.EditIncomeSource(ctx, userID, job, appcash.IncomeSourcePatch{AmountCents: patch.Set(int64(250000))}))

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
	// 3790 + 2600 (holiday pay) - 340 - (2000.50 - 100.10 - 1.00 - 40) - 300 set aside.
	const unbudgeted = 379000 + 260000 - 34000 - (200050 - 10010 - 100 - 4000) - 30000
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

	// Pay, skip, move and undo.
	ok(service.PayOccurrence(ctx, userID, festival, "2026-12-30", appcash.Payment{When: appcash.When{On: "2026-12-19"}}))
	// Nothing logged paid it, so the card owes it instead of the plan holding it.
	if p := position(); p.Totals.CardsCents != 34000+40000 || p.Totals.CostsCents != 200000 || p.Limit.MonthCents != unbudgeted-40000-200000-100000 {
		t.Fatalf("after paying: %+v limit %+v", p.Totals, p.Limit)
	}
	ok(service.UndoOccurrence(ctx, userID, festival, "2026-12-30"))
	ok(service.SkipOccurrence(ctx, userID, festival, "2026-12-30"))
	month(unbudgeted - 200000 - 100000)
	higher := int64(45000)
	ok(service.ChangeOccurrence(ctx, userID, festival, "2026-12-30", "2027-03-01", &higher))
	ok(service.UndoOccurrence(ctx, userID, festival, "2026-12-30"))
	kind(service.SkipOccurrence(ctx, userID, festival, "2026-12-29"), apperrors.KindValidation)
	kind(service.SkipOccurrence(ctx, stranger, festival, "2026-12-30"), apperrors.KindNotFound)

	// Linking a logged transaction marks the cost paid, once.
	logged := onAccount(spend(399.00, "2026-12-21T18:00:00Z"), card.ID)
	ok(service.LinkTransaction(ctx, userID, festival, "2026-12-30", logged))
	kind(service.LinkTransaction(ctx, userID, rentRef, "2026-12-31", logged), apperrors.KindConflict)
	kind(service.LinkTransaction(ctx, userID, rentRef, "2026-12-31", deleted), apperrors.KindNotFound)
	occurrences, err := service.ListOccurrences(ctx, userID, festival, "2027-01-31")
	ok(err)
	if len(occurrences) != 1 || occurrences[0].Status != appcash.Paid || occurrences[0].PaidOn != "2026-12-21" {
		t.Fatalf("occurrences=%+v", occurrences)
	}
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
	// The set-aside leaves as a transfer, which may be undone.
	ok(service.ReceivePay(ctx, userID, job, "2026-12-24", 260000, appcash.When{On: "2026-12-22"}))
	ok(service.MarkSetAsideMoved(ctx, userID, job, "2026-12-24", nil, &appcash.When{}))
	moved24 := pays()[1]
	if moved24.TransferID == nil || moved24.MovedOn != "2026-12-22" || moved24.MovedCents != 30000 {
		t.Fatalf("moved=%+v", moved24)
	}
	states, err := service.Accounts(ctx, userID)
	ok(err)
	held := map[string]int64{}
	for _, a := range states {
		held[a.Name] = a.Balance.AmountCents
	}
	if held["Chequing"] != 379000+260000-30000 || held["Buffer"] != 930000 {
		t.Fatalf("after the set-aside: %v", held)
	}
	ok(service.DeleteTransfer(ctx, userID, *moved24.TransferID))
	if got := pays()[1]; got.TransferID != nil {
		t.Fatalf("still moved: %+v", got)
	}
	kind(service.CloseAccount(ctx, userID, named("card"), ""), apperrors.KindConflict)
	ok(service.CloseAccount(ctx, userID, appcash.Ref{Name: "buffer"}, ""))
	accounts, err := service.ListAccounts(ctx, userID)
	ok(err)
	if len(accounts) != 3 {
		t.Fatalf("accounts=%+v", accounts)
	}

	// A pay said not to have landed is kept until it is received.
	_, err = service.AddIncomeSource(ctx, userID, appcash.IncomeSourceInput{Name: "Side", Frequency: appcash.Monthly, AnchorOn: "2026-12-22", AmountCents: 1000})
	ok(err)
	side := appcash.Ref{Name: "side"}
	due := func() appcash.Paycheque {
		t.Helper()
		out, err := service.ListPaycheques(ctx, userID, side, "2026-12-22", "2026-12-22")
		ok(err)
		return out[0]
	}
	ok(service.WaitForPay(ctx, userID, side, "2026-12-22"))
	if got := due(); got.WaitingAsOf == nil || !got.WaitingAsOf.Equal(now) {
		t.Fatalf("waiting=%+v", got)
	}
	rejects("a received pay still waited for", `UPDATE paycheque SET received_on='2026-12-22', received_amount=1 WHERE waiting_as_of IS NOT NULL`)
	ok(service.ReceivePay(ctx, userID, side, "2026-12-22", 1000, appcash.When{}))
	if got := due(); got.WaitingAsOf != nil {
		t.Fatalf("received=%+v", got)
	}
	kind(service.WaitForPay(ctx, userID, side, "2026-12-22"), apperrors.KindValidation)
	kind(service.WaitForPay(ctx, stranger, side, "2026-12-22"), apperrors.KindNotFound)

	// The schema holds the invariants on its own.
	rejects("a balance update", `UPDATE account_reading SET amount=0`)
	rejects("a second opening", `INSERT INTO account_reading(account_id,kind,amount,as_of) VALUES($1,'opening',1,now())`, chequing.ID)
	rejects("a transfer to itself", `INSERT INTO account_transfer(user_id,from_account_id,to_account_id,amount,transferred_on) VALUES($1,$2,$2,1,'2026-12-20')`, userID, card.ID)
	rejects("a transfer between two people", `INSERT INTO account_transfer(user_id,from_account_id,to_account_id,amount,transferred_on) VALUES($1,$2,$3,1,'2026-12-20')`, stranger, card.ID, buffer.ID)
	rejects("spending on someone else's account", `UPDATE transaction SET author_id=$1 WHERE id=$2`, stranger, logged)
	rejects("a chequing account with a payment day", `UPDATE account SET payment_day=3 WHERE id=$1`, chequing.ID)
	rejects("a bill that does not repeat", `UPDATE planned_cost SET every_count=NULL, every_unit=NULL WHERE kind='bill'`)
	rejects("a line smaller than its bills", `UPDATE budget_line SET recurring_amount=allocation_amount+1 WHERE budget_id=$1`, january)
	rejects("a checkpoint update", `UPDATE transaction_checkpoint SET complete_through='2027-01-01'`)
	rejects("a receipt without an amount", `UPDATE paycheque SET received_amount=NULL WHERE pay_on='2026-12-24'`)
	rejects("paid without a day", `UPDATE planned_cost_occurrence SET paid_on=NULL WHERE status='paid'`)
	rejects("a budget month without a category", `UPDATE planned_cost SET budget_month_offset=1 WHERE category_id IS NULL AND user_id=$1`, userID)
	rejects("paying from someone else's account", `INSERT INTO planned_cost(user_id,name,amount,first_due_on,paid_from_account_id) VALUES($1,'x',1,'2027-01-01',$2)`, stranger, card.ID)
}
