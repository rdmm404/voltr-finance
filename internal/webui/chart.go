package webui

import (
	"fmt"

	appcash "rdmm404/voltr-finance/internal/app/cash"
)

// Chart is the projected chequing balance as a step line. Positions are
// percentages of the plot, so the server draws it at any width without scripts.
type Chart struct {
	Segments                []Segment
	Days                    []ChartDay
	LowestX, LowestY        string
	ZeroY, CushionY         string // CushionY is empty without a cushion
	Top, Bottom             string
	Start, End              string
	Lowest, LowestDate      string
	Cushion                 string
	PaymentX, Payment       string // the next card payment, empty without a card
	BelowCushion, BelowZero bool
}

type Segment struct{ X1, Y1, X2, Y2 string }

type ChartDay struct{ X, Width, Date, Balance string }

func chart(p appcash.Position) *Chart {
	if p.Projection == nil || len(p.Projection.Days) == 0 {
		return nil
	}
	days, lowest, cushion := p.Projection.Days, p.Projection.Lowest, p.Totals.CushionCents
	// Zero is always in view: how far the balance is from it is the point.
	top, bottom := max(cushion, 0), int64(0)
	for _, day := range days {
		top, bottom = max(top, day.BalanceCents), min(bottom, day.BalanceCents)
	}
	if top == bottom {
		top = bottom + 100
	}
	percent := func(value float64) string { return fmt.Sprintf("%.2f%%", value) }
	y := func(cents int64) string { return percent(float64(top-cents) / float64(top-bottom) * 100) }
	width := 100 / float64(len(days))
	out := &Chart{
		ZeroY: y(0), Top: formatCAD(top), Bottom: formatCAD(bottom),
		Start: shortDate(days[0].Date, p.Today), End: shortDate(days[len(days)-1].Date, p.Today),
		Lowest: formatCAD(lowest.BalanceCents), LowestDate: shortDate(lowest.Date, p.Today), LowestY: y(lowest.BalanceCents),
		BelowZero: lowest.BalanceCents < 0, BelowCushion: cushion > 0 && lowest.BalanceCents < cushion,
	}
	if cushion > 0 {
		out.CushionY, out.Cushion = y(cushion), formatCAD(cushion)
	}
	for i, day := range days {
		left, right := percent(float64(i)*width), percent(float64(i+1)*width)
		level := y(day.BalanceCents)
		if i > 0 {
			out.Segments = append(out.Segments, Segment{X1: left, Y1: y(days[i-1].BalanceCents), X2: left, Y2: level})
		}
		out.Segments = append(out.Segments, Segment{X1: left, Y1: level, X2: right, Y2: level})
		out.Days = append(out.Days, ChartDay{X: left, Width: percent(width), Date: shortDate(day.Date, p.Today), Balance: formatCAD(day.BalanceCents)})
		if len(p.Projection.Payments) > 0 && p.Limit != nil && day.Date == p.Limit.From {
			out.PaymentX, out.Payment = percent((float64(i)+.5)*width), shortDate(day.Date, p.Today)
		}
		if day.Date == lowest.Date {
			out.LowestX = percent((float64(i) + .5) * width)
		}
	}
	return out
}
