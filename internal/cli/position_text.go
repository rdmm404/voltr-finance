package cli

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"rdmm404/voltr-finance/internal/api"
)

// PositionText is what the text form needs to know about the request.
type PositionText struct {
	UserID       int64
	UserFlag     bool // the user came from --user-id, so suggested commands need it
	HouseholdIDs []int64
}

// RenderCashPosition writes short plain lines, without tables or aligned
// columns, for a chat window. A position that needs an update shows no figures.
func RenderCashPosition(w io.Writer, position api.CashPosition, options PositionText) error {
	var out strings.Builder
	if position.Status == api.CashStatusOK && position.WiggleRoom != nil && position.FreeToSpend != nil && position.Totals != nil {
		writeFigures(&out, position, options)
	} else {
		writeNeedsUpdate(&out, position, options)
	}
	_, err := io.WriteString(w, out.String())
	return err
}

func shortDay(value string) string {
	day, err := time.Parse(time.DateOnly, value)
	if err != nil {
		return value
	}
	return day.Format("Mon Jan 2")
}

func age(days int) string {
	switch days {
	case 0:
		return "read today"
	case 1:
		return "1 day old"
	default:
		return fmt.Sprintf("%d days old", days)
	}
}

// term writes one line of the formula, turning a negative amount into the
// opposite sign so that no line needs double-negative reading.
func term(out *strings.Builder, sign, label, amount, note string) {
	if positive, negative := strings.CutPrefix(amount, "-"); negative && sign != "" && sign != "=" {
		amount = positive
		if sign == "+" {
			sign = "-"
		} else {
			sign = "+"
		}
	}
	if sign != "" {
		out.WriteString(sign + " ")
	}
	out.WriteString(label + ": " + amount)
	if note != "" {
		out.WriteString(" (" + note + ")")
	}
	out.WriteString("\n")
}

func balanceAge(account api.CashAccount) string {
	if account.Balance == nil {
		return "no balance"
	}
	return age(account.Balance.AgeDays)
}

// row is term for a line of the formula, which is left out when it is zero.
func row(out *strings.Builder, sign, label, amount, note string) {
	if amount != "0.00" {
		term(out, sign, label, amount, note)
	}
}

// writeFigures gives the answer first and then how it was reached.
func writeFigures(out *strings.Builder, position api.CashPosition, options PositionText) {
	t := *position.Totals
	fmt.Fprintf(out, "Cash position, %s\n\n", shortDay(position.Today))
	fmt.Fprintf(out, "Wiggle room: %s\nFree to spend: %s\n", *position.WiggleRoom, *position.FreeToSpend)
	writeNextPay(out, position)

	warnings := warningLines(position, options)
	if len(options.HouseholdIDs) == 0 {
		warnings = append(warnings, "! No household budget is counted. If there is one, set VOLTR_HOUSEHOLD_ID or pass --household-id.")
	}
	if len(warnings) > 0 {
		out.WriteString("\nWarnings:\n" + strings.Join(warnings, "\n") + "\n")
	}
	out.WriteString("\nHow:\n")
	for _, account := range position.Accounts {
		if account.Kind == "chequing" {
			label := "Chequing"
			if !strings.EqualFold(account.Name, label) {
				label += " " + account.Name
			}
			term(out, "", label, t.Chequing, balanceAge(account))
		}
	}
	row(out, "+", "Pay still coming this month", t.PayThisMonth, "")
	for _, account := range position.Accounts {
		if account.Kind == "card" && account.Balance != nil {
			label := "Card " + account.Name
			if strings.HasPrefix(account.Balance.Amount, "-") {
				label += " credit"
			}
			row(out, "-", label, account.Balance.Amount, balanceAge(account))
		}
	}
	row(out, "-", "Spending logged since those balances", t.LoggedSince, "")
	row(out, "-", "Paid but not yet in a balance", t.PaidSince, "")
	row(out, "-", "Unspent budget", t.UnspentBudget, "")
	row(out, "-", "Set aside from pay", t.SetAside, "")
	term(out, "=", "Wiggle room", *position.WiggleRoom, "")
	row(out, "-", "Planned costs to "+shortDay(position.Horizon), t.PlannedCosts, "")
	row(out, "-", "Cushion", t.Cushion, "")
	term(out, "=", "Free to spend", *position.FreeToSpend, "")
}

// writeNextPay mentions the first pay after this month, which is in neither result.
func writeNextPay(out *strings.Builder, position api.CashPosition) {
	if len(position.Today) < 7 {
		return
	}
	var next *api.CashPay
	for i, pay := range position.Pays {
		if !pay.Received && pay.Date[:min(7, len(pay.Date))] > position.Today[:7] && (next == nil || pay.Date < next.Date) {
			next = &position.Pays[i]
		}
	}
	if next == nil {
		return
	}
	day := next.Date
	if parsed, err := time.Parse(time.DateOnly, next.Date); err == nil {
		day = parsed.Format("Jan 2")
	}
	fmt.Fprintf(out, "Next pay: %s, %s (not counted)\n", day, next.Amount)
}

// quote makes a name safe to paste into a shell command.
func quote(value string) string {
	safe := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("-_.", r) }
	if value != "" && !strings.ContainsFunc(value, func(r rune) bool { return !safe(r) }) {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func or(value, placeholder string) string {
	if value == "" {
		return placeholder
	}
	return value
}

// step is one line of advice about a reason: words, and a command if there is one.
type step struct {
	when, lead, run string
}

// advice says what to do about each notice, in order. A notice with nothing to
// run or say gets no steps.
func advice(position api.CashPosition, notices []api.CashNotice, options PositionText) [][]step {
	user := ""
	if options.UserFlag {
		user = " --user-id " + strconv.FormatInt(options.UserID, 10)
	}
	command := func(format string, args ...any) string {
		return "voltr-finance " + fmt.Sprintf(format, args...) + user
	}

	// One command re-reads every balance that counts, so they share a moment.
	var balances []string
	for _, account := range position.Accounts {
		if account.ClosedOn == "" && (account.Kind == "chequing" || account.Kind == "card") {
			balances = append(balances, quote(account.Name)+"=AMOUNT")
		}
	}

	result := make([][]step, 0, len(notices))
	for _, reason := range notices {
		var steps []step
		source := ""
		if reason.PaySource != "" {
			source = " --source " + quote(reason.PaySource)
		}
		landed := func() step {
			return step{"it landed", "If it landed, run: ", command("pay receive %s --amount AMOUNT --on YYYY-MM-DD%s", or(reason.Date, "DATE"), source)}
		}
		waiting := step{"it has not landed yet", "If it has not landed yet, run: ", command("pay waiting %s%s", or(reason.Date, "DATE"), source)}
		switch reason.Code {
		case "no_chequing_account":
			steps = []step{{"", "Run: ", command("accounts add NAME --kind chequing")}}
		case "missing_balance", "stale_balance", "payday_since_balance":
			// A payday reason about a source but no account is a pay nobody marked received.
			unmarked := reason.PaySource != "" && reason.Account == ""
			if unmarked {
				steps = append(steps, landed())
			}
			if len(balances) > 0 {
				lead := "Run, with what each account shows now: "
				if unmarked {
					lead = "Then, if it landed, run with what each account shows now: "
				}
				steps = append(steps, step{"", lead, command("balances set %s", strings.Join(balances, " "))})
			}
			if unmarked {
				steps = append(steps, waiting)
			}
		case "confirm_pay":
			steps = []step{landed(), waiting}
		case "set_aside_unsure":
			steps = []step{landed()}
		case "card_closed_since_balance", "paid_from_closed_account":
			for _, account := range position.Accounts {
				if account.Kind == "chequing" {
					steps = append(steps, step{"", "Run, with what it shows now: ", command("balances set %s=AMOUNT", quote(account.Name))})
				}
			}
		case "assumed_payment":
			steps = []step{{"that purchase is the payment", "If that is the payment, run: ", command("costs link %s %s --transaction-id %d", quote(or(reason.Cost, "NAME")), or(reason.Date, "DATE"), reason.TransactionID)}}
		case "confirm_payment":
			cost, date := quote(or(reason.Cost, "NAME")), or(reason.Date, "DATE")
			if reason.TransactionID != 0 {
				steps = append(steps, step{"that transaction paid it", "If that transaction paid it, run: ", command("costs link %s %s --transaction-id %d", cost, date, reason.TransactionID)})
			}
			steps = append(steps,
				step{"it is paid", "If it is paid, run: ", command("costs pay %s %s --on YYYY-MM-DD", cost, date)},
				step{"it is not paid yet", "If it is not paid yet, run: ", command("costs change %s %s --to YYYY-MM-DD", cost, date)},
			)
		case "missing_budget":
			month := or(reason.Date, position.Today)
			if len(month) >= 7 {
				month = month[:7]
			}
			household := func(id int64) step {
				return step{"", "Run: ", fmt.Sprintf("voltr-finance budgets get --household-id %d --month %s --create", id, month)}
			}
			personal := step{"", "Run: ", fmt.Sprintf("voltr-finance budgets get --user-id %d --month %s --create", options.UserID, month)}
			switch {
			case reason.HouseholdID != 0:
				steps = []step{household(reason.HouseholdID)}
			case reason.Budget != "":
				steps = []step{personal}
			default:
				// Nobody has budgeted yet, so offer each owner counted.
				for _, id := range slices.Compact(slices.Clone(options.HouseholdIDs)) {
					own := household(id)
					own.when, own.lead = fmt.Sprintf("it is household %d's budget", id), fmt.Sprintf("Household %d budget, run: ", id)
					steps = append(steps, own)
				}
				personal.when, personal.lead = "it is the personal budget", "Personal budget, run: "
				steps = append(steps, personal)
			}
		case "transactions_incomplete":
			steps = []step{{"all missing transactions are logged", "Log any missing transactions, then run: ", command("cash reviewed --through %s", position.Today)}}
		}
		result = append(result, steps)
	}
	return result
}

// addFixes puts the commands of the text form on each reason and warning.
func addFixes(position *api.CashPosition, options PositionText) {
	for _, notices := range [][]api.CashNotice{position.Reasons, position.Warnings} {
		for i, steps := range advice(*position, notices, options) {
			for _, s := range steps {
				if s.run != "" {
					notices[i].Fix = append(notices[i].Fix, api.CashFix{When: s.when, Run: s.run})
				}
			}
		}
	}
}

// warningLines is each warning, followed by what to run about it.
func warningLines(position api.CashPosition, options PositionText) []string {
	var lines []string
	for i, steps := range advice(position, position.Warnings, options) {
		lines = append(lines, "! "+position.Warnings[i].Message)
		for _, s := range steps {
			lines = append(lines, "  "+s.lead+s.run)
		}
	}
	return lines
}

func writeNeedsUpdate(out *strings.Builder, position api.CashPosition, options PositionText) {
	fmt.Fprintf(out, "Cash position, %s: NEEDS UPDATE\n", shortDay(position.Today))
	out.WriteString("Wiggle room and free to spend are unknown until this is done.\n")

	balancesShown := false
	for i, steps := range advice(position, position.Reasons, options) {
		fmt.Fprintf(out, "\n%d. %s\n", i+1, position.Reasons[i].Message)
		for _, s := range steps {
			if strings.Contains(s.run, " balances set ") {
				if balancesShown {
					out.WriteString("The balances command above covers this.\n")
					continue
				}
				balancesShown = true
			}
			out.WriteString(s.lead + s.run + "\n")
		}
	}
	if len(position.Warnings) > 0 {
		out.WriteString("\nAlso:\n" + strings.Join(warningLines(position, options), "\n") + "\n")
	}
}
