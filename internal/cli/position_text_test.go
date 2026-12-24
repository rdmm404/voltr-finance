package cli

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rdmm404/voltr-finance/internal/api"
)

var update = flag.Bool("update", false, "rewrite golden files")

func textAccounts() []api.CashAccount {
	balance := func(amount string, age int) *api.CashBalance { return &api.CashBalance{Amount: amount, AgeDays: age} }
	return []api.CashAccount{
		{Name: "Chequing", Kind: "chequing", Balance: balance("5000.00", 2)},
		{Name: "TD Visa", Kind: "card", Balance: balance("500.00", 0)},
		{Name: "amex", Kind: "card", Balance: balance("-20.00", 1)},
		{Name: "paid off", Kind: "card", Balance: balance("0.00", 0)},
		{Name: "buffer", Kind: "savings", Balance: balance("9000.00", 1)},
	}
}

func TestCashPositionTextGolden(t *testing.T) {
	wiggle, free := "6310.00", "2810.00"
	for name, test := range map[string]struct {
		position api.CashPosition
		options  PositionText
	}{
		"position_ok": {
			position: api.CashPosition{
				Status: api.CashStatusOK, Today: "2026-12-22", Horizon: "2027-01-05", WiggleRoom: &wiggle, FreeToSpend: &free,
				Accounts: textAccounts(),
				Totals: &api.CashTotals{
					Chequing: "5000.00", PayThisMonth: "2500.00", PayAfterMonthEnd: "0.00", Cards: "480.00", LoggedSince: "-10.00", PaidSince: "0.00",
					UnspentBudget: "410.00", SetAside: "300.00", SetAsideAfterMonthEnd: "0.00", PlannedCosts: "2000.00", Cushion: "1500.00",
				},
				Pays: []api.CashPay{
					{PayOn: "2027-01-22", Date: "2027-01-22", Amount: "2500.00"},
					{PayOn: "2026-12-25", Date: "2026-12-25", Amount: "2500.00"},
					{PayOn: "2027-01-08", Date: "2027-01-08", Amount: "2500.00"},
				},
				Warnings: []api.CashNotice{{Code: "overdue_cost", Message: "Bike tax was due 2026-12-15 and is still marked unpaid"}},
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
					{Code: "stale_balance", Message: "record a new balance for Chequing: the last one is from 2026-12-17", Account: "Chequing"},
					{Code: "missing_balance", Message: "record a balance for TD Visa", Account: "TD Visa"},
					{Code: "payday_since_balance", Message: "Job was due to pay on 2026-12-18: record the receipt and a new chequing balance", PaySource: "Job", Date: "2026-12-18"},
					{Code: "confirm_pay", Message: "did the Bob's job pay due 2026-12-20 arrive?", PaySource: "Bob's job", Date: "2026-12-20"},
					{Code: "confirm_payment", Message: "has Bike tax (due 2026-12-15) been paid?", Cost: "Bike tax", Date: "2026-12-15", TransactionID: 41},
					{Code: "missing_budget", Message: "create the Home budget for 2026-12", Date: "2026-12-01", Budget: "Home", HouseholdID: 2},
					{Code: "missing_budget", Message: "create the personal budget for 2026-12", Date: "2026-12-01", Budget: "personal"},
					{Code: "missing_budget", Message: "create a budget for 2026-12", Date: "2026-12-01"},
					{Code: "transactions_incomplete", Message: "transactions are complete only through 2026-12-12", Date: "2026-12-12"},
					{Code: "something_new", Message: "a reason this client does not know"},
				},
				Warnings: []api.CashNotice{{Code: "balances_apart", Message: "amex and chequing were not recorded together"}},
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
	position := api.CashPosition{Status: api.CashStatusOK, Today: "2026-12-22", WiggleRoom: &zero, FreeToSpend: &zero, Totals: &api.CashTotals{}}
	if err := RenderCashPosition(&out, position, PositionText{UserID: 1}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "No household budget is counted") {
		t.Fatalf("output:\n%s", out.String())
	}
}

func TestNeedsUpdateJSONCarriesTheTextCommands(t *testing.T) {
	position := api.CashPosition{Today: "2026-12-22", Accounts: textAccounts(), Reasons: []api.CashNotice{
		{Code: "stale_balance", Account: "Chequing"}, {Code: "confirm_pay", Date: "2026-12-20"},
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
		Status: api.CashStatusOK, Today: "2026-12-22", WiggleRoom: &zero, FreeToSpend: &zero, Totals: &api.CashTotals{},
		Accounts: []api.CashAccount{{Name: "chequing", Kind: "chequing"}, {Name: "old", Kind: "card", ClosedOn: "2026-12-21"}},
		Warnings: []api.CashNotice{
			{Code: "set_aside_unsure", PaySource: "job", Date: "2026-12-11"},
			{Code: "card_closed_since_balance", Account: "old", Date: "2026-12-21"},
			{Code: "assumed_payment", Cost: "Rent", Date: "2026-12-31", TransactionID: 7},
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
		"voltr-finance pay receive 2026-12-11 --amount AMOUNT --on YYYY-MM-DD --source job",
		"voltr-finance balances set chequing=AMOUNT",
		"voltr-finance costs link Rent 2026-12-31 --transaction-id 7",
		"",
	} {
		fix := position.Warnings[i].Fix
		if want == "" && len(fix) == 0 {
			continue
		}
		if len(fix) != 1 || fix[0].Run != want || !strings.Contains(text.String(), want) {
			t.Fatalf("%s: fix = %+v, text:\n%s", position.Warnings[i].Code, fix, text.String())
		}
	}
}
