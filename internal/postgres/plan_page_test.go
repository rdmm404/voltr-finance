package postgres_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"rdmm404/voltr-finance/internal/app/forecast"
	appplan "rdmm404/voltr-finance/internal/app/plan"
	postgresplan "rdmm404/voltr-finance/internal/postgres/plan"
)

// TestPlanMatchesPage applies an import document to a real database, forecasts
// its scenarios and compares them with figures from the original page. Neither
// file is in the repository. Everything is rolled back.
//
//	VOLTR_PLAN_DOCUMENT  the import document
//	VOLTR_PLAN_EXPECTED  figures written by forecast/testdata/generate.js
//	VOLTR_PLAN_USER      id of the user to apply it to (default 1)
//
// A case named like a scenario is compared with it, and the case "Default order"
// with the plan itself; other cases are skipped.
func TestPlanMatchesPage(t *testing.T) {
	documentPath, expectedPath := os.Getenv("VOLTR_PLAN_DOCUMENT"), os.Getenv("VOLTR_PLAN_EXPECTED")
	if documentPath == "" || expectedPath == "" {
		t.Skip("set VOLTR_PLAN_DOCUMENT and VOLTR_PLAN_EXPECTED to compare with the page")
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

	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string, into any) {
		t.Helper()
		data, err := os.ReadFile(path)
		ok(err)
		ok(json.Unmarshal(data, into))
	}
	var document appplan.Document
	read(documentPath, &document)
	var expected struct {
		Cases []struct {
			Name string
			Want struct {
				Rows    []map[string]any
				Pays    []map[string]any
				Summary map[string]float64
			}
		}
	}
	read(expectedPath, &expected)

	user := appplan.User{ID: 1}
	if v := os.Getenv("VOLTR_PLAN_USER"); v != "" {
		user.ID, err = strconv.ParseInt(v, 10, 64)
		ok(err)
	}
	rows, err := tx.Query(ctx, `SELECT household_id FROM household_user WHERE user_id = $1`, user.ID)
	ok(err)
	for rows.Next() {
		var id int64
		ok(rows.Scan(&id))
		user.HouseholdIDs = append(user.HouseholdIDs, id)
	}
	ok(rows.Err())

	// The day the document was written for.
	now := time.Date(2026, 12, 24, 17, 0, 0, 0, time.UTC)
	plans := appplan.NewService(postgresplan.NewRepository(tx), func() time.Time { return now })
	_, err = plans.ApplyPlan(ctx, user, document, false)
	ok(err)
	again, err := plans.ApplyPlan(ctx, user, document, false)
	ok(err)
	if len(again) != 0 {
		t.Errorf("a second apply changed %v", again)
	}

	exported, err := plans.Export(ctx, user)
	ok(err)
	unchanged, err := plans.ApplyPlan(ctx, user, exported, false)
	ok(err)
	if len(unchanged) != 0 {
		t.Errorf("applying an export changed %v", unchanged)
	}

	cases, compared, mismatches, worst := 0, 0, 0, 0.0
	for _, tc := range expected.Cases {
		request := appplan.Request{Start: forecast.Month{Year: 2027, Month: 1}, Months: 36, Corrections: appplan.NoCorrections, SkipAhead: true}
		switch {
		case slices.ContainsFunc(document.Scenarios, func(s appplan.ScenarioSpec) bool { return s.Name == tc.Name }):
			request.Scenario = tc.Name
		case tc.Name != "Default order":
			continue
		}
		cases++
		got, err := plans.Forecast(ctx, user, request)
		ok(err)
		// The page has one goal of each shape.
		var bike, trip, buffer string
		for _, g := range document.Goals {
			for key, label := range got.Labels {
				if label.Name != g.Name {
					continue
				}
				switch {
				case g.Kind == appplan.Keep:
					buffer = key
				case g.Spend == appplan.WhenFunded:
					bike = key
				default:
					trip = key
				}
			}
		}
		check := func(what string, value forecast.Cents, want float64) {
			compared++
			d := math.Abs(float64(value)/100 - want)
			worst = max(worst, d)
			if d > 0.01 {
				mismatches++
				if mismatches <= 10 {
					t.Errorf("%s %s: got %.2f, page %.2f", tc.Name, what, float64(value)/100, want)
				}
			}
		}
		if len(got.Result.Months) != len(tc.Want.Rows) || len(got.Result.Paycheques) != len(tc.Want.Pays) {
			t.Fatalf("%s: %d months and %d pays, page has %d and %d", tc.Name,
				len(got.Result.Months), len(got.Result.Paycheques), len(tc.Want.Rows), len(tc.Want.Pays))
		}
		for i, m := range got.Result.Months {
			goals := map[string]forecast.GoalMonth{}
			for _, g := range m.Goals {
				goals[g.Key] = g
			}
			c, j, k := goals[bike], goals[trip], goals[buffer]
			for field, value := range map[string]forecast.Cents{
				"chequing": m.Chequing, "bikeBalance": c.Balance, "tripBalance": j.Balance, "tripProgress": j.Progress,
				"investedBalance": m.InvestedBalance, "spend": m.Spend, "income": m.Income, "second": m.SecondIncome,
				"refund": m.Refund, "recurring": m.RecurringSpend, "overflow": m.Overflow, "overflowBalance": m.OverflowBalance,
				"running": m.RunningCosts, "oneOffs": m.OneOffs, "bikeIn": c.Contribution, "tripIn": j.Contribution,
				"invested": m.Invested, "bufferIn": k.Contribution, "chequingChange": m.ChequingChange, "bikeSpent": c.Spent,
				"bikeShort": c.Shortfall, "tripFromFund": j.FromFund, "tripAdvance": j.Advance, "tripAdvanceShort": j.AdvanceShort,
				"borrowed": m.Borrowed, "borrowedTrip": j.Borrowed, "borrowedBike": c.Borrowed, "borrowedOverflow": m.BorrowedOverflow,
				"deposits": m.RegisteredDeposits, "withdrawals": m.RegisteredWithdraw, "room": m.RegisteredRoom,
				"regular": m.RegularPay, "extra": m.ExtraPay,
			} {
				want, isNumber := tc.Want.Rows[i][field].(float64)
				if !isNumber {
					t.Fatalf("the expected figures have no %q", field)
				}
				check(fmt.Sprintf("month %d %s", i, field), value, want)
			}
		}
		for i, p := range got.Result.Paycheques {
			want, _ := tc.Want.Pays[i]["net"].(float64)
			check(fmt.Sprintf("pay %d", i), p.Net, want)
		}
		s := got.Result.Summary
		check("average take-home", s.AverageTakeHome, tc.Want.Summary["avgNet"])
		check("free cash", s.FreeCash, tc.Want.Summary["free"])
		check("invested at the end", s.InvestedEnd, tc.Want.Summary["invested"])
		check("lowest chequing", s.LowestChequing, tc.Want.Summary["minChequing"])
	}
	if cases == 0 {
		t.Fatal("no case matched the document")
	}
	t.Logf("%d cases, %d figures, %d mismatches, largest difference $%.4f", cases, compared, mismatches, worst)
}
