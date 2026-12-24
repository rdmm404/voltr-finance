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
	Status        CashStatus
	Owner         string
	Wiggle, Free  Figure
	Caveats       []string // warnings that the figures may be high or low
	Notes         []string // other warnings
	Missing       []string // why there are no figures
	Fresh         []string
	Sum, FreeRows []SumRow
	Horizon       string
	Upcoming      []UpcomingItem
	Savings       []SavingsRow
	Chart         *Chart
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
	return mapCash(position), nil
}

func mapCash(p appcash.Position) CashView {
	recorded := slices.ContainsFunc(p.Accounts, func(a appcash.AccountState) bool { return a.Balance != nil })
	if !recorded {
		return CashView{Status: CashFirstRun}
	}
	if p.Status != appcash.StatusOK || p.WiggleCents == nil || p.FreeCents == nil {
		view := CashView{Status: CashNeedsUpdate}
		for _, reason := range p.Reasons {
			view.Missing = append(view.Missing, sentence(reason.Message))
		}
		return view
	}
	view := CashView{
		Status: CashOK,
		Wiggle: figure(*p.WiggleCents), Free: figure(*p.FreeCents),
		Fresh:   freshness(p),
		Horizon: shortDate(p.Horizon, p.Today),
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
	for _, a := range p.Accounts {
		if (a.Kind == appcash.Savings || a.Kind == appcash.Investment) && a.Balance != nil {
			view.Savings = append(view.Savings, SavingsRow{Name: a.Name, Amount: formatCAD(a.Balance.AmountCents), Freshness: age(appcash.DateOf(a.Balance.AsOf), p.Today)})
		}
	}
	view.Chart = chart(p)
	return view
}

func figure(cents int64) Figure { return Figure{Amount: formatCAD(cents), Negative: cents < 0} }

// sumRows spells out the two results. Zero terms are left out, except the ones a
// reader expects to find.
func sumRows(p appcash.Position) (wiggle, free []SumRow) {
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
				term(&wiggle, a.Name+suffix, a.Balance.AmountCents, direction, true)
			}
		}
		if !found && kind == appcash.Card {
			term(&wiggle, "Cards", 0, direction, true)
		}
	}
	balances(appcash.Chequing, 1, "")
	if len(wiggle) > 0 && wiggle[0].Sign == "+" {
		wiggle[0].Sign = ""
	}
	t := p.Totals
	term(&wiggle, "Pay still coming", t.PayThisMonthCents, 1, true)
	balances(appcash.Card, -1, " owed")
	term(&wiggle, "Spending logged since", t.LoggedSinceCents, -1, false)
	term(&wiggle, "Paid since", t.PaidSinceCents, -1, false)
	term(&wiggle, "Unspent budget", t.UnspentCents, -1, true)
	term(&wiggle, "Set aside", t.SetAsideCents, -1, false)
	term(&free, "Planned costs to "+shortDate(p.Horizon, p.Today), t.CostsCents, -1, false)
	term(&free, "Cushion", t.CushionCents, -1, false)
	return wiggle, free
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
		if cost.Confidence != appcash.Confirmed {
			notes = append(notes, "estimate")
		}
		switch {
		case cost.CoveredByBudgetCents >= cost.AmountCents:
			notes = append(notes, "in this month's budget")
		case cost.CoveredByBudgetCents > 0:
			notes = append(notes, formatCAD(cost.CoveredByBudgetCents)+" in this month's budget")
		}
		add(cost.Date, cost.Name, "-", cost.AmountCents, notes, cost.Date < p.Today)
	}
	slices.SortStableFunc(items, func(a, b UpcomingItem) int { return strings.Compare(a.ISODate, b.ISODate) })
	return items
}

// freshness says when the counted balances were taken: once if they are all from
// today, else account by account.
func freshness(p appcash.Position) []string {
	var lines []string
	allToday := true
	// Chequing first, as in the sum.
	accounts := slices.Clone(p.Accounts)
	slices.SortStableFunc(accounts, func(a, b appcash.AccountState) int {
		rank := func(kind appcash.AccountKind) int {
			if kind == appcash.Chequing {
				return 0
			}
			return 1
		}
		return rank(a.Kind) - rank(b.Kind)
	})
	for _, a := range accounts {
		if (a.Kind != appcash.Chequing && a.Kind != appcash.Card) || a.Balance == nil {
			continue
		}
		day := appcash.DateOf(a.Balance.AsOf)
		allToday = allToday && day == p.Today
		lines = append(lines, a.Name+": "+age(day, p.Today))
	}
	if allToday {
		lines = []string{"Balances from today"}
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
