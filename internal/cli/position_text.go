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

// command is one to run, for the same user.
func (o PositionText) command(format string, args ...any) string {
	line := "voltr-finance " + fmt.Sprintf(format, args...)
	if o.UserFlag {
		line += " --user-id " + strconv.FormatInt(o.UserID, 10)
	}
	return line
}

// RenderCashPosition writes short plain lines, without tables or aligned
// columns, for a chat window. A position that needs an update shows no figures.
func RenderCashPosition(w io.Writer, position api.CashPosition, options PositionText) error {
	var out strings.Builder
	if position.Status == api.CashStatusOK && position.UnbudgetedCash != nil && position.FreeToSpend != nil && position.Totals != nil {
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

// checked says how long ago the bank last agreed or disagreed with a balance.
func checked(account api.AccountStatus) string {
	if account.Balance == nil || account.LastCheck == nil {
		return "no balance"
	}
	ago := fmt.Sprintf("%d days ago", account.DaysSinceCheck)
	switch account.DaysSinceCheck {
	case 0:
		ago = "today"
	case 1:
		ago = "yesterday"
	}
	return fmt.Sprintf("checked %s, %d logged since", ago, account.TransactionsSinceCheck)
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
	fmt.Fprintf(out, "Free to spend: %s\n", *position.FreeToSpend)
	writeLimit(out, position)
	fmt.Fprintf(out, "Unbudgeted cash: %s\n", *position.UnbudgetedCash)
	writeNextPay(out, position)

	warnings := warningLines(position, options)
	if len(options.HouseholdIDs) == 0 {
		warnings = append(warnings, "! No household budget is counted. If there is one, set VOLTR_HOUSEHOLD_ID or pass --household-id.")
	}
	if len(warnings) > 0 {
		out.WriteString("\nWarnings:\n" + strings.Join(warnings, "\n") + "\n")
	}
	writeBreakdown(out, position)
	writeTransfers(out, position, options)
	out.WriteString("\nHow:\n")
	for _, account := range position.Accounts {
		if account.Kind == "chequing" {
			label := "Chequing"
			if !strings.EqualFold(account.Name, label) {
				label += " " + account.Name
			}
			term(out, "", label, t.Chequing, checked(account))
		}
	}
	row(out, "+", "Pay still coming this month", t.PayThisMonth, "")
	for _, account := range position.Accounts {
		if account.Kind == "card" && account.Balance != nil {
			label := "Card " + account.Name
			if strings.HasPrefix(*account.Balance, "-") {
				label += " credit"
			}
			row(out, "-", label, *account.Balance, checked(account))
		}
	}
	row(out, "-", "Spending that names no account", t.Unassigned, "")
	row(out, "-", "Left in budget lines", t.UnspentBudget, "")
	term(out, "=", "Unbudgeted cash", *position.UnbudgetedCash, "")
	row(out, "-", "Planned costs to "+shortDay(position.Horizon), t.PlannedCosts, "")
	row(out, "-", "Saved for bills and costs", t.SavedForBills, "")
	row(out, "-", "Cushion", t.Cushion, "")
	if l := position.Limit; l != nil {
		term(out, "=", "Left this month", l.ThisMonth, "")
		term(out, "", "Lowest chequing from "+shortDay(l.From)+", less the same saved money and cushion", l.LowestPoint, "on "+shortDay(l.LowestOn))
		out.WriteString("Free to spend is the smaller of those two.\n")
	}
}

// writeBreakdown lists where the money in chequing is going.
func writeBreakdown(out *strings.Builder, position api.CashPosition) {
	if len(position.ChequingBreakdown) == 0 {
		return
	}
	fmt.Fprintf(out, "\nWhere the %s in chequing is going:\n", position.Totals.Chequing)
	for _, use := range position.ChequingBreakdown {
		fmt.Fprintf(out, "%s: %s\n", use.Label, use.Amount)
	}
}

func writeTransfers(out *strings.Builder, position api.CashPosition, options PositionText) {
	for i, t := range position.SuggestedTransfers {
		if i == 0 {
			out.WriteString("\nWorth moving:\n")
		}
		why := "for " + strings.Join(t.Costs, ", ")
		switch {
		case len(t.Costs) == 0:
			why = "it holds less than its pockets should"
		case t.Back:
			why = "chequing or a card paid " + strings.Join(t.Costs, ", ")
		}
		fmt.Fprintf(out, "%s from %s to %s (%s)\n  Once it is moved, run: %s\n", t.Amount, t.From, t.To, why, transferCommand(t, options))
	}
}

func transferCommand(t api.SuggestedTransfer, options PositionText) string {
	return options.command("transfers add %s --from %s --to %s", t.Amount, quote(t.From), quote(t.To))
}

// writeLimit says what keeps free to spend from being higher.
func writeLimit(out *strings.Builder, position api.CashPosition) {
	switch l := position.Limit; {
	case l == nil:
	case l.By == "lowest_point":
		fmt.Fprintf(out, "Limited by the lowest point ahead, %s\n", shortDay(l.Date))
	default:
		fmt.Fprintf(out, "Limited by what is left this month, to %s\n", shortDay(l.Date))
	}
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

// pocketName is the plain name, or savings/trip when there is another trip.
func pocketName(account api.AccountStatus, accounts []api.AccountStatus) string {
	for _, a := range accounts {
		if a.ID != account.ID && strings.EqualFold(a.Name, account.Name) {
			return account.PocketOf + "/" + account.Name
		}
	}
	return account.Name
}

// quote makes a name safe to paste into a shell command.
func quote(value string) string {
	safe := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("-_./", r) }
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
	command := options.command

	// One command checks every account that is due, so they share a moment.
	chequing := "CHEQUING"
	var balances []string
	for _, account := range position.Accounts {
		if account.Kind == "chequing" {
			chequing = quote(account.Name)
		}
		if slices.ContainsFunc(notices, func(n api.CashNotice) bool {
			return n.Account == account.Name && slices.Contains([]string{"missing_balance", "check_due", "savings_check_due"}, n.Code)
		}) {
			balances = append(balances, quote(account.Name)+"=AMOUNT")
		}
	}
	// Bills and subscriptions have their own commands.
	group := func(cost string) string {
		for _, item := range position.PlannedCosts {
			if item.Name == cost && item.Kind != "one_off" {
				return "recurring"
			}
		}
		return "costs"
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
			steps = []step{{"", "Run: ", command("accounts add NAME --kind chequing --balance AMOUNT")}}
		case "missing_balance", "check_due", "savings_check_due":
			steps = []step{{"", "Run, with what the bank shows now: ", command("accounts check %s", strings.Join(balances, " "))}}
		case "balance_difference":
			steps = []step{
				{"something was not logged", "Log what is missing. The difference goes away by itself.", ""},
				{"nobody knows what it was", "To count it without an explanation, run: ", command("accounts accept %s --reason WHY", quote(or(reason.Account, "NAME")))},
			}
		case "pockets_short":
			steps = []step{{"the next money in puts it back", "Do nothing, and the next money in puts it back.", ""}}
			for _, a := range position.Accounts {
				if a.Short != nil && a.PocketOf == reason.Account {
					pocket := pocketName(a, position.Accounts)
					steps = append(steps, step{"to accept the overspending and take it out of " + pocket, "To take it out of " + pocket + " for good, run: ",
						command("transfers add %s --from %s --to %s --notes overspent", *a.Short, quote(pocket), quote(reason.Account))})
				}
			}
		case "pocket_gave_too_much":
			for _, a := range position.Accounts {
				if pocket := pocketName(a, position.Accounts); a.PocketOf != "" && pocket == reason.Account {
					steps = []step{{"", "Run: ", command("transfers add %s --from %s --to %s", or(reason.Amount, "AMOUNT"), quote(a.PocketOf), quote(pocket))}}
				}
			}
		case "transactions_without_account", "taken_as_in_opening":
			steps = []step{{"", "For each one under unassigned in the JSON form, run: ", "voltr-finance transactions update --id ID --account NAME"}}
		case "card_payment_not_logged":
			steps = []step{{"it is paid", "If it is paid, run: ", command("transfers add AMOUNT --from %s --to %s --on YYYY-MM-DD", chequing, quote(or(reason.Account, "CARD")))}}
		case "price_changed":
			steps = []step{{"that is the new price", "If that is its new price, run: ", command("recurring price %s %s --from %s", quote(or(reason.Cost, "NAME")), or(reason.Amount, "AMOUNT"), or(reason.Date, "DATE"))}}
		case "confirm_pay":
			steps = []step{landed(), waiting}
		case "confirm_payment", "may_be_paid", "partly_paid", "overdue_cost":
			cost, date := quote(or(reason.Cost, "NAME")), or(reason.Date, "DATE")
			link := func(rest string) string { return command("%s link %s %s %s", group(reason.Cost), cost, date, rest) }
			switch {
			case reason.TransactionID != 0:
				steps = append(steps, step{"that transaction paid it", "If that transaction paid it, run: ", link(fmt.Sprintf("--transaction-id %d", reason.TransactionID))},
					step{"it did not", "If it did not, run: ", command("%s unlink %s %s --transaction-id %d", group(reason.Cost), cost, date, reason.TransactionID)})
			case reason.Code == "partly_paid":
				steps = append(steps, step{"nothing more is coming", "If nothing more is coming, run: ", link("--close")})
			}
			if reason.Code != "may_be_paid" && reason.TransactionID == 0 {
				steps = append(steps, step{"it is paid", "If it is paid, log the transaction and run: ", link("--transaction-id ID")})
			}
			if reason.Code == "confirm_payment" {
				steps = append(steps, step{"it is not paid yet", "If it is not paid yet, run: ", command("%s change %s %s --to YYYY-MM-DD", group(reason.Cost), cost, date)})
			}
			if reason.Code == "confirm_payment" || reason.Code == "overdue_cost" {
				steps = append(steps, step{"someone else paid it, or it is not due this time", "If someone else paid it, or it is not due this time, run: ", command("%s skip %s %s", group(reason.Cost), cost, date)})
			}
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
	for i, t := range position.SuggestedTransfers {
		position.SuggestedTransfers[i].Run = transferCommand(t, options)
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
	out.WriteString("Unbudgeted cash and free to spend are unknown until this is done.\n")

	checkShown := false
	for i, steps := range advice(position, position.Reasons, options) {
		fmt.Fprintf(out, "\n%d. %s\n", i+1, position.Reasons[i].Message)
		for _, s := range steps {
			if strings.Contains(s.run, " accounts check ") {
				if checkShown {
					out.WriteString("The check above covers this.\n")
					continue
				}
				checkShown = true
			}
			out.WriteString(s.lead + s.run + "\n")
		}
	}
	if len(position.Warnings) > 0 {
		out.WriteString("\nAlso:\n" + strings.Join(warningLines(position, options), "\n") + "\n")
	}
}

// RenderTransfer writes what a transfer did, or would do, to a pocket.
func RenderTransfer(w io.Writer, t api.AddedTransfer) error {
	var out strings.Builder
	verb := "Would move"
	if t.Logged {
		verb = "Moved"
	}
	fmt.Fprintf(&out, "%s %s from %s to %s\n", verb, t.Amount, t.From, t.To)
	line := func(label, before, after string) {
		if before == after {
			fmt.Fprintf(&out, "%s: %s\n", label, after)
		} else {
			fmt.Fprintf(&out, "%s: %s, was %s\n", label, after, before)
		}
	}
	if p := t.Pocket; p != nil {
		month := p.NextMonth
		if day, err := time.Parse("2006-01", month); err == nil {
			month = day.Format("January")
		}
		line("In "+p.Name, p.Before.In, p.After.In)
		if p.Before.Held != "0.00" || p.After.Held != "0.00" {
			line("Still held for it in chequing this month", p.Before.Held, p.After.Held)
		}
		line("Goes in next, in "+month, p.Before.NextShare, p.After.NextShare)
		if p.Before.FreeToSpend != nil && p.After.FreeToSpend != nil {
			line("Free to spend now", *p.Before.FreeToSpend, *p.After.FreeToSpend)
		}
		if before, after := p.Before.NextMonthLeft, p.After.NextMonthLeft; before == nil || after == nil {
			fmt.Fprintf(&out, "No pay is known for %s, so whether it fits is unknown.\n", month)
		} else {
			line("Left over in "+month+", after its budgets, costs and saving", *before, *after)
			if short, negative := strings.CutPrefix(*after, "-"); negative {
				fmt.Fprintf(&out, "! %s does not have the money for this: it comes up %s short.\n", month, short)
			}
		}
	}
	if !t.Logged {
		out.WriteString("Nothing is logged yet. Run it without --preview to log it.\n")
	}
	_, err := io.WriteString(w, out.String())
	return err
}
