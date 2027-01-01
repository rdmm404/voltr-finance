package cli

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rdmm404/voltr-finance/internal/api"
)

var update = flag.Bool("update", false, "rewrite golden files")

func textAccounts() []api.AccountStatus {
	account := func(name, kind, balance string, age, since int) api.AccountStatus {
		return api.AccountStatus{Account: api.Account{Name: name, Kind: kind}, Balance: &balance, LastCheck: &api.AccountReading{Kind: "check"}, DaysSinceCheck: age, TransactionsSinceCheck: since}
	}
	return []api.AccountStatus{
		account("Chequing", "chequing", "5000.00", 2, 3),
		account("TD Visa", "card", "500.00", 0, 0),
		account("amex", "card", "-20.00", 1, 1),
		account("paid off", "card", "0.00", 0, 0),
		account("buffer", "savings", "9000.00", 1, 0),
	}
}

func TestCashPositionTextGolden(t *testing.T) {
	unbudgeted, free := "6610.00", "1910.00"
	for name, test := range map[string]struct {
		position api.CashPosition
		options  PositionText
	}{
		"position_ok": {
			position: api.CashPosition{
				Status: api.CashStatusOK, Today: "2026-12-22", Horizon: "2027-01-05", UnbudgetedCash: &unbudgeted, FreeToSpend: &free,
				Limit:    &api.CashLimit{By: "lowest_point", Date: "2027-01-07", ThisMonth: "3010.00", LowestPoint: "1910.00", LowestOn: "2027-01-07", From: "2026-12-31"},
				Accounts: textAccounts(),
				Totals: &api.CashTotals{
					Chequing: "5000.00", PayThisMonth: "2500.00", PayAfterMonthEnd: "0.00", Cards: "480.00", Unassigned: "-10.00", SavedForBills: "100.00",
					UnspentBudget: "410.00", PlannedCosts: "2000.00", Cushion: "1500.00",
				},
				ChequingBreakdown: []api.ChequingUse{
					{Kind: "card", Label: "Owed on TD Visa", Amount: "500.00"}, {Kind: "pay_to_come", Label: "Pay still to come this month", Amount: "-2500.00"},
					{Kind: "free", Label: "Free to spend", Amount: "1910.00"},
				},
				SuggestedTransfers: []api.SuggestedTransfer{
					{From: "Chequing", To: "Big trip", Amount: "300.00", Costs: []string{"Trip"}},
					{From: "Big trip", To: "Chequing", Amount: "40.00", Costs: []string{"Hotel", "Trip"}, Back: true},
				},
				Pays: []api.CashPay{
					{PayOn: "2027-01-22", Date: "2027-01-22", Amount: "2500.00"},
					{PayOn: "2026-12-25", Date: "2026-12-25", Amount: "2500.00"},
					{PayOn: "2027-01-08", Date: "2027-01-08", Amount: "2500.00"},
				},
				Warnings: []api.CashNotice{{Code: "overdue_cost", Message: "Bike tax was due 2026-12-15 and no payment is logged", Cost: "Bike tax", Date: "2026-12-15"}},
			},
			options: PositionText{UserID: 1, HouseholdIDs: []int64{2}},
		},
		"position_needs_update": {
			position: api.CashPosition{
				Status: api.CashStatusNeedsUpdate, Today: "2026-12-22", Accounts: textAccounts(),
				// Figures a server might send must not be shown.
				Totals: &api.CashTotals{Chequing: "5000.00", UnspentBudget: "410.00"},
				Reasons: []api.CashNotice{
					{Code: "no_chequing_account", Message: "add a chequing account and record its balance"},
					{Code: "check_due", Message: "check Chequing against the bank: the last check was 2026-12-05", Account: "Chequing"},
					{Code: "missing_balance", Message: "record a balance for TD Visa", Account: "TD Visa"},
					{Code: "confirm_pay", Message: "did the Bob's job pay due 2026-12-20 arrive?", PaySource: "Bob's job", Date: "2026-12-20"},
					{Code: "confirm_payment", Message: "has Bike tax (due 2026-12-15) been paid?", Cost: "Bike tax", Date: "2026-12-15", TransactionID: 41},
					{Code: "missing_budget", Message: "create the Home budget for 2026-12", Date: "2026-12-01", Budget: "Home", HouseholdID: 2},
					{Code: "missing_budget", Message: "create the personal budget for 2026-12", Date: "2026-12-01", Budget: "personal"},
					{Code: "missing_budget", Message: "create a budget for 2026-12", Date: "2026-12-01"},
					{Code: "transactions_incomplete", Message: "transactions are complete only through 2026-12-12", Date: "2026-12-12"},
					{Code: "something_new", Message: "a reason this client does not know"},
				},
				PlannedCosts: []api.CashCostItem{{Name: "Phone plan", Kind: "subscription"}},
				Warnings: []api.CashNotice{
					{Code: "balance_difference", Message: "amex shows 9.50 more than is logged", Account: "amex", Amount: "9.50"},
					{Code: "price_changed", Message: "Phone plan came to 60.00, not 55.00", Cost: "Phone plan", Amount: "60.00", Date: "2026-12-15"},
					{Code: "card_payment_not_logged", Message: "no payment of TD Visa is logged", Account: "TD Visa", Date: "2026-11-30"},
				},
			},
			options: PositionText{UserID: 1, UserFlag: true, HouseholdIDs: []int64{2}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			if err := RenderCashPosition(&out, test.position, test.options); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join("testdata", name+".txt")
			if *update {
				if err := os.WriteFile(path, out.Bytes(), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if out.String() != string(want) {
				t.Fatalf("output:\n%s\nwant:\n%s", out.String(), want)
			}
		})
	}
}

func TestCashPositionTextWarnsWhenNoHouseholdIsCounted(t *testing.T) {
	zero := "0.00"
	var out bytes.Buffer
	position := api.CashPosition{Status: api.CashStatusOK, Today: "2026-12-22", UnbudgetedCash: &zero, FreeToSpend: &zero, Totals: &api.CashTotals{}}
	if err := RenderCashPosition(&out, position, PositionText{UserID: 1}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "No household budget is counted") {
		t.Fatalf("output:\n%s", out.String())
	}
}

func TestNeedsUpdateJSONCarriesTheTextCommands(t *testing.T) {
	position := api.CashPosition{Today: "2026-12-22", Accounts: textAccounts(), Reasons: []api.CashNotice{
		{Code: "check_due", Account: "Chequing"}, {Code: "confirm_pay", Date: "2026-12-20"},
	}}
	options := PositionText{UserID: 1}
	var text bytes.Buffer
	if err := RenderCashPosition(&text, position, options); err != nil {
		t.Fatal(err)
	}
	addFixes(&position, options)
	for i, want := range []int{1, 2} {
		reason := position.Reasons[i]
		if len(reason.Fix) != want {
			t.Fatalf("%s: fix = %+v", reason.Code, reason.Fix)
		}
		for _, fix := range reason.Fix {
			if !strings.Contains(text.String(), fix.Run) {
				t.Fatalf("%q is not in the text:\n%s", fix.Run, text.String())
			}
		}
	}
}

func TestWarningsCarryTheCommandThatSettlesThem(t *testing.T) {
	zero := "0.00"
	position := api.CashPosition{
		Status: api.CashStatusOK, Today: "2026-12-22", UnbudgetedCash: &zero, FreeToSpend: &zero, Totals: &api.CashTotals{},
		Accounts:     []api.AccountStatus{{Account: api.Account{Name: "chequing", Kind: "chequing"}}},
		PlannedCosts: []api.CashCostItem{{Name: "Rent", Kind: "bill"}},
		Warnings: []api.CashNotice{
			{Code: "partly_paid", Cost: "Rent", Date: "2026-12-31"},
			{Code: "savings_check_due", Account: "chequing"},
			{Code: "may_be_paid", Cost: "Rent", Date: "2026-12-31", TransactionID: 7},
			{Code: "pay_waiting", PaySource: "job", Date: "2026-12-22"},
		},
	}
	options := PositionText{UserID: 1, HouseholdIDs: []int64{2}}
	var text bytes.Buffer
	if err := RenderCashPosition(&text, position, options); err != nil {
		t.Fatal(err)
	}
	addFixes(&position, options)
	for i, want := range []string{
		"voltr-finance recurring link Rent 2026-12-31 --close",
		"voltr-finance accounts check chequing=AMOUNT",
		"voltr-finance recurring link Rent 2026-12-31 --transaction-id 7",
		"",
	} {
		fix := position.Warnings[i].Fix
		if want == "" && len(fix) == 0 {
			continue
		}
		if len(fix) == 0 || fix[0].Run != want || !strings.Contains(text.String(), want) {
			t.Fatalf("%s: fix = %+v, text:\n%s", position.Warnings[i].Code, fix, text.String())
		}
	}
}

func TestTransferText(t *testing.T) {
	was, now, left, short := "500.00", "570.00", "20.00", "-3.33"
	result := api.AddedTransfer{
		Transfer: api.Transfer{From: "Insurance", To: "Chequing", Amount: "70.00"},
		Pocket: &api.PocketEffect{
			Name: "Insurance", NextMonth: "2026-04",
			Before: api.PocketSide{In: "240.00", Held: "0.00", NextShare: "120.00", FreeToSpend: &was, NextMonthLeft: &left},
			After:  api.PocketSide{In: "170.00", Held: "0.00", NextShare: "143.33", FreeToSpend: &now, NextMonthLeft: &short},
		},
	}
	var out bytes.Buffer
	if err := RenderTransfer(&out, result); err != nil {
		t.Fatal(err)
	}
	want := `Would move 70.00 from Insurance to Chequing
In Insurance: 170.00, was 240.00
Goes in next, in April: 143.33, was 120.00
Free to spend now: 570.00, was 500.00
Left over in April, after its budgets, costs and saving: -3.33, was 20.00
! April does not have the money for this: it comes up 3.33 short.
Nothing is logged yet. Run it without --preview to log it.
`
	if out.String() != want {
		t.Fatalf("%s", out.String())
	}
}

func TestOverspendingCanBeAcceptedFromEachPocket(t *testing.T) {
	zero, trip, tax := "0.00", "40.00", "25.00"
	pocket := func(id int64, name, of string, short *string) api.AccountStatus {
		return api.AccountStatus{Account: api.Account{ID: id, Name: name, Kind: "pocket", PocketOf: of}, Short: short}
	}
	position := api.CashPosition{
		Status: api.CashStatusOK, Today: "2026-12-22", UnbudgetedCash: &zero, FreeToSpend: &zero, Totals: &api.CashTotals{},
		Accounts: []api.AccountStatus{
			{Account: api.Account{ID: 1, Name: "main", Kind: "chequing"}},
			pocket(2, "Trip", "main", &trip), pocket(3, "Car tax", "main", &tax), pocket(4, "trip", "savings", nil), pocket(5, "Bike", "main", nil),
		},
		Warnings: []api.CashNotice{{Code: "pockets_short", Account: "main", Amount: "65.00"}, {Code: "pocket_gave_too_much", Account: "main/Trip", Amount: "12.00"}},
	}
	addFixes(&position, PositionText{UserID: 1})
	var runs []string
	for _, warning := range position.Warnings {
		for _, fix := range warning.Fix {
			runs = append(runs, fix.Run)
		}
	}
	want := []string{
		"voltr-finance transfers add 40.00 --from main/Trip --to main --notes overspent",
		"voltr-finance transfers add 25.00 --from 'Car tax' --to main --notes overspent",
		"voltr-finance transfers add 12.00 --from main --to main/Trip",
	}
	if !slices.Equal(runs, want) {
		t.Fatalf("%q", runs)
	}
}
