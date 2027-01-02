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
	Status              CashStatus
	Owner               string
	Unbudgeted, Free    Figure
	Chequing, CardsOwed Figure
	NetCash             Figure
	Limit               string   // what keeps Free from being higher
	Caveats             []string // warnings that the figures may be high or low
	CaveatPreview       string   // truncated summary shown on collapsed warnings drawer
	Notes               []string // other warnings
	Missing             []string // why there are no figures
	AccountsFreshness   string   // concise summary for the Accounts card header
	CompleteThrough     string   // e.g. "Spending entered through Jan 13"
	Accounts            []AccountRow
	Moves               []string // transfers worth making
	Sum, FreeRows       []SumRow
	ThisMonth           Figure // what FreeRows come to
	Lowest              SumRow // the other figure Free may not pass
	Horizon             string
	Upcoming            []UpcomingItem
	SavingsTotal        string
	Savings             []SavingsRow
	Chart               *Chart
}

type Figure struct {
	Amount   string
	Negative bool
}

// SumRow is one signed term; Sign is "+", "-" or empty for the opening balance.
type SumRow struct{ Label, Sublabel, Sign, Amount string }

type AccountRow struct {
	Name, Freshness string
	Balance         Figure // cards owed are negative
}

type UpcomingItem struct {
	ISODate, Date, Name, Sign, Amount, Note string
	Overdue, Estimate                       bool
}

type SavingsRow struct {
	Name, Amount, Freshness string
	IsPocket                bool
}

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
	if p.Status != appcash.StatusOK || p.UnbudgetedCents == nil || p.FreeCents == nil || p.Limit == nil {
		view := CashView{Status: CashNeedsUpdate}
		for _, reason := range p.Reasons {
			view.Missing = append(view.Missing, sentence(reason.Message))
		}
		return view
	}
	netCash := p.Totals.ChequingCents - p.Totals.CardsCents
	view := CashView{
		Status:     CashOK,
		Unbudgeted: figure(*p.UnbudgetedCents),
		Free:       figure(*p.FreeCents),
		Chequing:   figure(p.Totals.ChequingCents),
		CardsOwed:  figure(p.Totals.CardsCents),
		NetCash:    figure(netCash),
		ThisMonth:  figure(p.Limit.MonthCents),
		Limit:      "Limited by what this month leaves",
		Horizon:    shortDate(p.Horizon, p.Today),
	}
	if p.Limit.By == appcash.LowestPoint {
		view.Limit = "Limited by " + shortDate(p.Limit.LowestOn, p.Today) + " chequing low (" + formatCAD(p.Limit.LowestCents+p.Totals.SavedForBillsCents+p.Totals.CushionCents) + ")"
	}
	lowSub := ""
	switch {
	case p.Totals.SavedForBillsCents > 0 && p.Totals.CushionCents > 0:
		lowSub = "less saved & cushion"
	case p.Totals.SavedForBillsCents > 0:
		lowSub = "less saved"
	case p.Totals.CushionCents > 0:
		lowSub = "less cushion"
	}
	low := p.Limit.LowestCents
	view.Lowest = SumRow{Label: shortDate(p.Limit.LowestOn, p.Today) + " chequing low", Sublabel: lowSub, Amount: formatCAD(max(low, -low))}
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
	if len(view.Caveats) > 0 {
		previews := make([]string, 0, len(view.Caveats))
		for _, c := range view.Caveats {
			if idx := strings.Index(c, ": "); idx > 0 && idx < 16 {
				c = c[idx+2:]
			}
			previews = append(previews, c)
		}
		view.CaveatPreview = strings.Join(previews, " · ")
	}
	view.Sum, view.FreeRows = sumRows(p)
	view.Upcoming = upcoming(p)
	view.Accounts, view.AccountsFreshness = accountRows(p)
	if p.CompleteThrough != "" {
		view.CompleteThrough = "Spending entered through " + shortDate(p.CompleteThrough, p.Today)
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
	var savingsTotal int64
	for _, a := range p.Accounts {
		if (a.Kind == appcash.Savings || a.Kind == appcash.Investment) && a.Balance != nil && a.LastCheck != nil {
			savingsTotal += a.Balance.AmountCents
			view.Savings = append(view.Savings, SavingsRow{Name: a.Name, Amount: formatCAD(a.Balance.AmountCents), Freshness: "checked " + age(appcash.DateOf(a.LastCheck.AsOf), p.Today)})
			for _, pocket := range p.Accounts {
				if pocket.ParentID != nil && *pocket.ParentID == a.ID && pocket.Balance != nil {
					view.Savings = append(view.Savings, SavingsRow{Name: pocket.Name, Amount: formatCAD(pocket.Balance.AmountCents), Freshness: "part of " + a.Name, IsPocket: true})
				}
			}
		}
	}
	if len(view.Savings) > 0 {
		view.SavingsTotal = formatCAD(savingsTotal)
	}
	view.Chart = chart(p)
	return view
}

func figure(cents int64) Figure { return Figure{Amount: formatCAD(cents), Negative: cents < 0} }

// sumRows spells out the two results. Zero terms are left out, except the ones a
// reader expects to find.
func sumRows(p appcash.Position) (unbudgeted, free []SumRow) {
	// term adds cents, which counts for (+1) or against (-1) the result.
	term := func(rows *[]SumRow, label, sublabel string, cents, direction int64, always bool) {
		if cents == 0 && !always {
			return
		}
		value := cents * direction
		row := SumRow{Label: label, Sublabel: sublabel, Sign: "+", Amount: formatCAD(max(value, -value))}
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
				term(&unbudgeted, a.Name+suffix, "", a.Balance.AmountCents, direction, true)
			}
		}
		if !found && kind == appcash.Card {
			term(&unbudgeted, "Cards", "", 0, direction, true)
		}
	}
	balances(appcash.Chequing, 1, "")
	if len(unbudgeted) > 0 && unbudgeted[0].Sign == "+" {
		unbudgeted[0].Sign = ""
	}
	t := p.Totals
	term(&unbudgeted, "Pay still coming", "", t.PayThisMonthCents, 1, true)
	balances(appcash.Card, -1, " owed")
	term(&unbudgeted, "Spending that names no account", "", t.UnassignedCents, -1, false)
	term(&unbudgeted, "Left in budget lines", "", t.UnspentCents, -1, true)

	// Itemize every counted planned cost individually, sorted by due date.
	var counted []appcash.CostItem
	for _, cost := range p.Costs {
		if cost.CountedCents != 0 {
			counted = append(counted, cost)
		}
	}
	slices.SortStableFunc(counted, func(a, b appcash.CostItem) int {
		return strings.Compare(string(a.Date), string(b.Date))
	})
	for _, cost := range counted {
		term(&free, cost.Name, shortDate(cost.Date, p.Today), cost.CountedCents, -1, false)
	}
	term(&free, "Saved for bills and costs", "", t.SavedForBillsCents, -1, false)
	term(&free, "Cushion", "", t.CushionCents, -1, false)
	return unbudgeted, free
}

func upcoming(p appcash.Position) []UpcomingItem {
	var items []UpcomingItem
	add := func(date appcash.Date, name, sign string, cents int64, notes []string, overdue, estimate bool) {
		items = append(items, UpcomingItem{
			ISODate: string(date), Date: date.Time().Format("Jan 2"), Name: name, Sign: sign,
			Amount: formatCAD(cents), Note: strings.Join(notes, ", "), Overdue: overdue, Estimate: estimate,
		})
	}
	for _, pay := range p.Pays {
		if pay.State != appcash.PayComing || pay.Received || pay.Date < p.Today || pay.Date > p.Horizon {
			continue
		}
		var notes []string
		if pay.Date > p.Today.MonthEnd() {
			notes = append(notes, "next month, not counted")
		}
		add(pay.Date, pay.Source+" pay", "+", pay.AmountCents, notes, false, false)
	}
	for _, cost := range p.Costs {
		if cost.Status != appcash.Expected || cost.Date > p.Horizon {
			continue
		}
		var notes []string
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
		add(cost.Date, cost.Name, "-", left, notes, cost.Date < p.Today, cost.Varies)
	}
	slices.SortStableFunc(items, func(a, b UpcomingItem) int { return strings.Compare(a.ISODate, b.ISODate) })
	return items
}

// accountRows builds the chequing and card rows (card balances owed shown as
// negative) and a concise freshness summary for the Accounts card header.
func accountRows(p appcash.Position) ([]AccountRow, string) {
	var rows []AccountRow
	var oldest appcash.Date
	for _, kind := range []appcash.AccountKind{appcash.Chequing, appcash.Card} {
		for _, a := range p.Accounts {
			if a.Kind != kind || a.Balance == nil {
				continue
			}
			bal := a.Balance.AmountCents
			if kind == appcash.Card {
				bal = -bal
			}
			fresh := ""
			if a.LastCheck != nil {
				day := appcash.DateOf(a.LastCheck.AsOf)
				if oldest == "" || day < oldest {
					oldest = day
				}
				fresh = "checked " + age(day, p.Today)
				if a.SinceCheck > 0 {
					fresh += " · " + strconv.Itoa(a.SinceCheck) + " logged since"
				}
			}
			rows = append(rows, AccountRow{Name: a.Name, Freshness: fresh, Balance: figure(bal)})
		}
	}
	summary := ""
	if oldest != "" {
		if oldest == p.Today {
			summary = "Checked " + shortDate(oldest, p.Today)
		} else {
			summary = "Oldest check " + shortDate(oldest, p.Today)
		}
	}
	return rows, summary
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

func splitCaveat(caveat string) (prefix, rest string) {
	if idx := strings.Index(caveat, ": "); idx > 0 && idx < 20 {
		return caveat[:idx+1], caveat[idx+2:]
	}
	return "", caveat
}

func countLabel(n int, singular, plural string) string {
	if n == 1 {
		return "1 " + singular
	}
	return strconv.Itoa(n) + " " + plural
}
