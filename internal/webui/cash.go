package webui

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	appcash "rdmm404/voltr-finance/internal/app/cash"
	apphouseholds "rdmm404/voltr-finance/internal/app/households"
)

type CashReader interface {
	Position(context.Context, int64, []int64, time.Time) (appcash.Position, error)
	Recurring(context.Context, int64, []int64) ([]appcash.RecurringItem, error)
}

type CashStatus string

const (
	CashOK          CashStatus = "ok"
	CashNeedsUpdate CashStatus = "needs_update"
	CashFirstRun    CashStatus = "first_run"
	CashUnavailable CashStatus = "unavailable"
)

// CashView is the cash panel. Amounts are filled in only when Status is ok.
type CashView struct {
	Status           CashStatus
	Owner            string
	Unbudgeted, Free Figure
	Limit            string   // what keeps Free from being higher
	Caveats          []string // warnings that the figures may be high or low
	Notes            []string // other warnings
	Missing          []string // why there are no figures
	Fresh            []string
	Uses             []SumRow // where the money in chequing is going
	Chequing         Figure   // what Uses come to
	Moves            []string // transfers worth making
	Sum, FreeRows    []SumRow
	ThisMonth        Figure // what FreeRows come to
	Lowest           SumRow // the other figure Free may not pass
	Horizon          string
	Upcoming         []UpcomingItem
	Recurring        *RecurringView
	Savings          []SavingsRow
	Chart            *Chart
}

type Figure struct {
	Amount   string
	Negative bool
}

// SumRow is one signed term; Sign is "+", "-" or empty for the opening balance.
type SumRow struct{ Label, Sign, Amount string }

type UpcomingItem struct {
	ISODate, Date, Name, Sign, Amount, Note string
	Overdue                                 bool
}

// RecurringView is the bills and subscriptions that have not ended.
type RecurringView struct {
	Month, Year string
	Items       []RecurringRow
}

type RecurringRow struct {
	Name, Amount, Every, Note string
	State                     string // empty when there is nothing to say
	Problem                   bool
}

type SavingsRow struct{ Name, Amount, Freshness string }

// cash loads the panel. A failure is reported in the panel, never for the page.
func (d *Dashboard) cash(ctx context.Context, userID int64, owner string, households []apphouseholds.Household) *CashView {
	view, err := d.loadCash(ctx, userID, households)
	if err != nil {
		d.logger.ErrorContext(ctx, "load cash position", "error", err)
		view = CashView{Status: CashUnavailable}
	}
	view.Owner = owner
	return &view
}

func (d *Dashboard) loadCash(ctx context.Context, userID int64, households []apphouseholds.Household) (CashView, error) {
	// The position covers the user's own households, whichever one is on screen.
	var mine []int64
	for _, household := range households {
		members, err := d.services.Households.ListUsers(ctx, household.ID)
		if err != nil {
			return CashView{}, fmt.Errorf("list household members: %w", err)
		}
		if slices.ContainsFunc(members, func(u apphouseholds.User) bool { return u.ID == userID }) {
			mine = append(mine, household.ID)
		}
	}
	position, err := d.services.Cash.Position(ctx, userID, mine, d.now())
	if err != nil {
		return CashView{}, err
	}
	view := mapCash(position)
	payments, err := d.services.Cash.Recurring(ctx, userID, mine)
	if err != nil {
		return CashView{}, err
	}
	view.Recurring = recurring(payments, position.Today)
	return view, nil
}

func recurring(items []appcash.RecurringItem, today appcash.Date) *RecurringView {
	var view RecurringView
	var month, year int64
	for _, item := range items {
		if item.State == appcash.StateEnded {
			continue
		}
		month, year = month+item.MonthCents, year+item.YearCents
		row := RecurringRow{Name: item.Name, Amount: formatCAD(item.PriceCents), Every: "every " + string(item.Every.Unit)}
		if item.Every.Count > 1 {
			row.Every = fmt.Sprintf("every %d %ss", item.Every.Count, item.Every.Unit)
		}
		if item.Varies {
			row.Amount = "about " + row.Amount
		}
		var notes []string
		if item.NextDueOn != "" {
			notes = append(notes, "next "+shortDate(item.NextDueOn, today))
		}
		switch item.State {
		case appcash.StateLate:
			row.State, row.Problem = "late since "+shortDate(item.DueOn, today), true
		case appcash.StatePartly:
			row.State = formatCAD(item.PaidSoFar) + " paid of the one due " + shortDate(item.DueOn, today)
		case appcash.StateUnknown:
			row.State = "due " + shortDate(item.DueOn, today) + ", spending not entered that far"
		case appcash.StateDueSoon:
			row.State = "due soon"
		case appcash.StatePaid:
			notes = append(notes, "paid "+shortDate(item.LastPaidOn, today))
		}
		if item.Saved != nil && !item.Saved.Counted {
			notes = append(notes, formatCAD(item.Saved.SavedCents)+" saved")
			if item.Saved.HeldCents > 0 {
				notes = append(notes, formatCAD(item.Saved.HeldCents)+" more this month")
			}
		}
		if item.NoBudgetLine {
			notes = append(notes, "in no budget line")
		}
		row.Note = strings.Join(notes, ", ")
		view.Items = append(view.Items, row)
	}
	if len(view.Items) == 0 {
		return nil
	}
	view.Month, view.Year = formatCAD(month), formatCAD(year)
	return &view
}

func mapCash(p appcash.Position) CashView {
	recorded := slices.ContainsFunc(p.Accounts, func(a appcash.AccountState) bool { return a.Balance != nil })
	if !recorded {
		return CashView{Status: CashFirstRun}
	}
	if p.Status != appcash.StatusOK || p.UnbudgetedCents == nil || p.FreeCents == nil || p.Limit == nil {
		view := CashView{Status: CashNeedsUpdate}
		for _, reason := range p.Reasons {
			view.Missing = append(view.Missing, sentence(reason.Message))
		}
		return view
	}
	view := CashView{
		Status:     CashOK,
		Unbudgeted: figure(*p.UnbudgetedCents), Free: figure(*p.FreeCents), ThisMonth: figure(p.Limit.MonthCents),
		Limit:   "Limited by what this month leaves",
		Fresh:   freshness(p),
		Horizon: shortDate(p.Horizon, p.Today),
	}
	if p.Limit.By == appcash.LowestPoint {
		view.Limit = "Limited by chequing's lowest point ahead, " + shortDate(p.Limit.LowestOn, p.Today)
	}
	low := p.Limit.LowestCents
	view.Lowest = SumRow{Label: "Chequing on " + shortDate(p.Limit.LowestOn, p.Today) + ", its lowest from the next card payment, less money saved for bills and costs and the cushion", Amount: formatCAD(max(low, -low))}
	if low < 0 {
		view.Lowest.Sign = "-"
	}
	for _, warning := range p.Warnings {
		if caveat := p.Caveat(warning); caveat != "" {
			view.Caveats = append(view.Caveats, sentence(caveat))
		} else {
			view.Notes = append(view.Notes, sentence(warning.Message))
		}
	}
	view.Sum, view.FreeRows = sumRows(p)
	view.Upcoming = upcoming(p)
	view.Chequing = figure(p.Totals.ChequingCents)
	for _, use := range p.Breakdown {
		row := SumRow{Label: use.Label, Amount: formatCAD(max(use.AmountCents, -use.AmountCents))}
		if use.AmountCents < 0 {
			row.Sign = "-"
		}
		view.Uses = append(view.Uses, row)
	}
	for _, t := range p.Transfers {
		why := "for " + strings.Join(t.Costs, ", ")
		switch {
		case len(t.Costs) == 0:
			why = "which holds less than its pockets should"
		case t.Back:
			why = "since chequing or a card paid " + strings.Join(t.Costs, ", ")
		}
		view.Moves = append(view.Moves, "Move "+formatCAD(t.AmountCents)+" from "+t.From+" to "+t.To+", "+why)
	}
	for _, a := range p.Accounts {
		if (a.Kind == appcash.Savings || a.Kind == appcash.Investment) && a.Balance != nil && a.LastCheck != nil {
			view.Savings = append(view.Savings, SavingsRow{Name: a.Name, Amount: formatCAD(a.Balance.AmountCents), Freshness: "checked " + age(appcash.DateOf(a.LastCheck.AsOf), p.Today)})
			for _, pocket := range p.Accounts {
				if pocket.ParentID != nil && *pocket.ParentID == a.ID && pocket.Balance != nil {
					view.Savings = append(view.Savings, SavingsRow{Name: pocket.Name, Amount: formatCAD(pocket.Balance.AmountCents), Freshness: "part of " + a.Name})
				}
			}
		}
	}
	view.Chart = chart(p)
	return view
}

func figure(cents int64) Figure { return Figure{Amount: formatCAD(cents), Negative: cents < 0} }

// sumRows spells out the two results. Zero terms are left out, except the ones a
// reader expects to find.
func sumRows(p appcash.Position) (unbudgeted, free []SumRow) {
	// term adds cents, which counts for (+1) or against (-1) the result.
	term := func(rows *[]SumRow, label string, cents, direction int64, always bool) {
		if cents == 0 && !always {
			return
		}
		value := cents * direction
		row := SumRow{Label: label, Sign: "+", Amount: formatCAD(max(value, -value))}
		if value < 0 || (value == 0 && direction < 0) {
			row.Sign = "-"
		}
		*rows = append(*rows, row)
	}
	balances := func(kind appcash.AccountKind, direction int64, suffix string) {
		found := false
		for _, a := range p.Accounts {
			if a.Kind == kind && a.Balance != nil {
				found = true
				term(&unbudgeted, a.Name+suffix, a.Balance.AmountCents, direction, true)
			}
		}
		if !found && kind == appcash.Card {
			term(&unbudgeted, "Cards", 0, direction, true)
		}
	}
	balances(appcash.Chequing, 1, "")
	if len(unbudgeted) > 0 && unbudgeted[0].Sign == "+" {
		unbudgeted[0].Sign = ""
	}
	t := p.Totals
	term(&unbudgeted, "Pay still coming", t.PayThisMonthCents, 1, true)
	balances(appcash.Card, -1, " owed")
	term(&unbudgeted, "Spending that names no account", t.UnassignedCents, -1, false)
	term(&unbudgeted, "Left in budget lines", t.UnspentCents, -1, true)
	term(&free, "Planned costs to "+shortDate(p.Horizon, p.Today), t.CostsCents, -1, false)
	term(&free, "Saved for bills and costs", t.SavedForBillsCents, -1, false)
	term(&free, "Cushion", t.CushionCents, -1, false)
	return unbudgeted, free
}

func upcoming(p appcash.Position) []UpcomingItem {
	var items []UpcomingItem
	add := func(date appcash.Date, name, sign string, cents int64, notes []string, overdue bool) {
		items = append(items, UpcomingItem{ISODate: string(date), Date: date.Time().Format("Jan 2"), Name: name, Sign: sign,
			Amount: formatCAD(cents), Note: strings.Join(notes, ", "), Overdue: overdue})
	}
	for _, pay := range p.Pays {
		if pay.State != appcash.PayComing || pay.Received || pay.Date < p.Today || pay.Date > p.Horizon {
			continue
		}
		var notes []string
		if pay.Date > p.Today.MonthEnd() {
			notes = append(notes, "next month, not counted")
		}
		add(pay.Date, pay.Source+" pay", "+", pay.AmountCents, notes, false)
	}
	for _, cost := range p.Costs {
		if cost.Status != appcash.Expected || cost.Date > p.Horizon {
			continue
		}
		var notes []string
		if cost.Varies {
			notes = append(notes, "estimate")
		}
		left := max(cost.AmountCents-cost.PaidCents, 0)
		if cost.PaidCents > 0 {
			notes = append(notes, formatCAD(cost.PaidCents)+" of "+formatCAD(cost.AmountCents)+" paid")
		}
		switch {
		case cost.CoveredByBudgetCents >= left:
			notes = append(notes, "in this month's budget")
		case cost.CoveredByBudgetCents > 0:
			notes = append(notes, formatCAD(cost.CoveredByBudgetCents)+" in this month's budget")
		}
		add(cost.Date, cost.Name, "-", left, notes, cost.Date < p.Today)
	}
	slices.SortStableFunc(items, func(a, b UpcomingItem) int { return strings.Compare(a.ISODate, b.ISODate) })
	return items
}

// freshness says when each counted account was last checked against the bank.
func freshness(p appcash.Position) []string {
	var lines []string
	for _, kind := range []appcash.AccountKind{appcash.Chequing, appcash.Card} {
		for _, a := range p.Accounts {
			if a.Kind != kind || a.LastCheck == nil {
				continue
			}
			line := a.Name + ": checked " + age(appcash.DateOf(a.LastCheck.AsOf), p.Today)
			if a.SinceCheck > 0 {
				line += ", " + strconv.Itoa(a.SinceCheck) + " logged since"
			}
			lines = append(lines, line)
		}
	}
	if p.CompleteThrough != "" {
		lines = append(lines, "Spending entered through "+shortDate(p.CompleteThrough, p.Today))
	}
	return lines
}

func age(day, today appcash.Date) string {
	switch days := int(today.Time().Sub(day.Time()).Hours() / 24); days {
	case 0:
		return "today"
	case 1:
		return shortDate(day, today) + ", 1 day ago"
	default:
		return shortDate(day, today) + ", " + strconv.Itoa(days) + " days ago"
	}
}

// shortDate leaves the year out when it is this year.
func shortDate(day, today appcash.Date) string {
	if len(day) >= 4 && len(today) >= 4 && day[:4] != today[:4] {
		return day.Time().Format("Jan 2, 2006")
	}
	return day.Time().Format("Jan 2")
}

var isoDate = regexp.MustCompile(`\b\d{4}-\d{2}(-\d{2})?\b`)

// sentence makes a core message read as one: capitalised, with dates in words.
func sentence(message string) string {
	message = isoDate.ReplaceAllStringFunc(message, func(value string) string {
		if day, err := time.Parse(time.DateOnly, value); err == nil {
			return day.Format("Jan 2")
		}
		if month, err := time.Parse("2006-01", value); err == nil {
			return month.Format("January")
		}
		return value
	})
	first, size := utf8.DecodeRuneInString(message)
	return string(unicode.ToUpper(first)) + message[size:]
}
