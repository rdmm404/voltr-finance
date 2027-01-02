package cash

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"rdmm404/voltr-finance/internal/cli"
	"rdmm404/voltr-finance/internal/restclient"
)

// TestCLIRestClientHTTPRoundTrip wires the real CLI -> real restclient -> real
// httpapi/cash router + appcash.Service to prove friendly-name resolution,
// numeric-ID REST paths, and JSON payloads agree end to end.
func TestCLIRestClientHTTPRoundTrip(t *testing.T) {
	t.Setenv("VOLTR_USER_ID", "")
	t.Setenv("VOLTR_HOUSEHOLD_ID", "")

	server := httptest.NewServer(router())
	t.Cleanup(server.Close)

	client, err := restclient.New(restclient.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatal(err)
	}
	defaults := cli.Defaults{UserID: 1}

	exec := func(args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := cli.Run(context.Background(), args, strings.NewReader(""), &stdout, &stderr, client, defaults)
		if code != 0 {
			t.Fatalf("cli %v failed (code %d)\nstdout: %s\nstderr: %s", args, code, stdout.String(), stderr.String())
		}
		return stdout.String()
	}

	// 1. Accounts & pockets
	exec("accounts", "add", "Chequing", "--kind", "chequing", "--balance", "2000.00", "--as-of", "2026-03-05T14:00:00Z")
	exec("accounts", "add", "Visa", "--kind", "card", "--payment-day", "25", "--balance", "100.00", "--as-of", "2026-03-05T14:00:00Z")
	exec("accounts", "add", "Savings", "--kind", "savings", "--balance", "500.00", "--as-of", "2026-03-05T14:00:00Z")
	exec("accounts", "add", "Trip", "--pocket-of", "Savings")
	if out := exec("accounts", "list"); !strings.Contains(out, `"name": "Trip"`) || !strings.Contains(out, `"pocketOf": "Savings"`) {
		t.Fatalf("accounts list missing pocket: %s", out)
	}
	exec("accounts", "edit", "Visa", "--payment-day", "28")
	exec("accounts", "check", "Chequing=1990.00", "Visa=100.00")
	exec("accounts", "accept", "Chequing", "--reason", "bank fee")
	if out := exec("accounts", "history", "Chequing"); !strings.Contains(out, `"amount": "1990.00"`) {
		t.Fatalf("accounts history missing check reading: %s", out)
	}

	// 2. Transfers (friendly names -> IDs -> DELETE /v1/cash/transfers/{id})
	trOut := exec("transfers", "add", "50.00", "--from", "Chequing", "--to", "Visa", "--on", "2026-03-08")
	var transfer struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(trOut), &transfer); err != nil || transfer.ID == 0 {
		t.Fatalf("decode transfer add (%v): %s", err, trOut)
	}
	if out := exec("transfers", "list", "--account", "Visa"); !strings.Contains(out, `"amount": "50.00"`) {
		t.Fatalf("transfers list missing transfer: %s", out)
	}
	exec("transfers", "delete", strconv.FormatInt(transfer.ID, 10))

	// 3. Pay sources, payroll, and paydays (covers listPaySources end-to-end)
	exec("pay", "sources", "add", "MainJob", "--frequency", "biweekly", "--anchor", "2026-03-06", "--salary", "104000")
	if out := exec("pay", "sources", "list"); !strings.Contains(out, `"name": "MainJob"`) {
		t.Fatalf("pay sources list missing source: %s", out)
	}
	exec("pay", "sources", "edit", "MainJob", "--name", "PrimaryJob")
	if out := exec("pay", "payroll", "show", "--source", "PrimaryJob"); !strings.Contains(out, `"source": "PrimaryJob"`) {
		t.Fatalf("payroll show unexpected: %s", out)
	}
	exec("pay", "payroll", "set", "--source", "PrimaryJob", "--retirement-percent", "5")
	if out := exec("pay", "list", "--source", "PrimaryJob", "--from", "2026-03-01", "--to", "2026-03-31"); !strings.Contains(out, `"payOn": "2026-03-06"`) {
		t.Fatalf("pay list missing anchor payday: %s", out)
	}
	exec("pay", "receive", "2026-03-06", "--source", "PrimaryJob", "--amount", "2800.00")
	exec("pay", "undo", "2026-03-06", "--source", "PrimaryJob")
	exec("pay", "waiting", "2026-03-06", "--source", "PrimaryJob")

	// 4. Planned costs, recurring, and occurrences (including Parent/Pocket resolution)
	exec("costs", "add", "Spring Trip", "--amount", "300.00", "--due", "2026-03-25", "--from-account", "Visa", "--pocket", "Savings/Trip")
	if out := exec("costs", "list"); !strings.Contains(out, `"name": "Spring Trip"`) {
		t.Fatalf("costs list missing cost: %s", out)
	}
	exec("costs", "edit", "Spring Trip", "--amount", "320.00")
	exec("costs", "skip", "Spring Trip", "2026-03-25")
	exec("costs", "undo", "Spring Trip", "2026-03-25")
	exec("costs", "change", "Spring Trip", "2026-03-25", "--to", "2026-03-27", "--amount", "310.00")
	if out := exec("costs", "upcoming", "--cost", "Spring Trip", "--to", "2026-04-01"); !strings.Contains(out, `"date": "2026-03-27"`) {
		t.Fatalf("costs upcoming missing moved date: %s", out)
	}
	exec("recurring", "add", "Rent", "--amount", "1200.00", "--due", "2026-03-31", "--every", "month", "--category", "rent", "--from-account", "Chequing")
	if out := exec("recurring", "list"); !strings.Contains(out, `"name": "Rent"`) {
		t.Fatalf("recurring list missing Rent: %s", out)
	}
	exec("costs", "end", "Rent", "--last", "2026-04-30")

	// 5. Cash settings, checkpoint, position, and account close
	exec("cash", "settings", "set", "--cushion-amount", "400.00")
	exec("cash", "reviewed", "--through", "2026-03-10")
	if out := exec("cash", "position", "--format", "json"); !strings.Contains(out, `"cushionAmount": "400.00"`) || !strings.Contains(out, `"source": "PrimaryJob"`) || !strings.Contains(out, `"name": "Spring Trip"`) {
		t.Fatalf("cash position unexpected: %s", out)
	}
	exec("pay", "sources", "end", "PrimaryJob", "--last", "2026-03-31")
	exec("costs", "edit", "Spring Trip", "--no-save-up")
	exec("accounts", "close", "Savings/Trip")
}
