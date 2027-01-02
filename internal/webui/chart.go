package webui

import (
	"encoding/json"
	"fmt"

	appcash "rdmm404/voltr-finance/internal/app/cash"
)

// Chart is the projected chequing balance rendered with Chart.js.
type Chart struct {
	Days                    []ChartDay
	Start, End              string
	Lowest, LowestDate      string
	Cushion                 string
	HasCushion              bool
	Payment                 string // the next card payment, empty without a card
	BelowCushion, BelowZero bool
	HasEvents               bool
	DataJSON                string
}

type ChartDay struct {
	Date       string
	Balance    string
	Change     string
	ChangeSign string // "+", "-", or ""
	IsLowest   bool
	IsPayment  bool
	HasEvents  bool
	Events     []ChartEvent
}

type ChartEvent struct {
	Label  string `json:"label"`
	Sign   string `json:"sign"`
	Amount string `json:"amount"`
}

type chartPayload struct {
	Labels       []string          `json:"labels"`
	Balances     []float64         `json:"balances"`
	BalanceText  []string          `json:"balanceText"`
	Changes      []string          `json:"changes"`
	ChangeSigns  []string          `json:"changeSigns"`
	Events       [][]ChartEvent    `json:"events"`
	LowestIndex  int               `json:"lowestIndex"`
	PaymentIndex int               `json:"paymentIndex"` // -1 if none
	Cushion      *float64          `json:"cushion,omitempty"`
}

func chart(p appcash.Position) *Chart {
	if p.Projection == nil || len(p.Projection.Days) == 0 {
		return nil
	}
	days, lowest, cushion := p.Projection.Days, p.Projection.Lowest, p.Totals.CushionCents
	out := &Chart{
		Start:        shortDate(days[0].Date, p.Today),
		End:          shortDate(days[len(days)-1].Date, p.Today),
		Lowest:       formatCAD(lowest.BalanceCents),
		LowestDate:   shortDate(lowest.Date, p.Today),
		BelowZero:    lowest.BalanceCents < 0,
		BelowCushion: cushion > 0 && lowest.BalanceCents < cushion,
	}
	payload := chartPayload{
		Labels:       make([]string, 0, len(days)),
		Balances:     make([]float64, 0, len(days)),
		BalanceText:  make([]string, 0, len(days)),
		Changes:      make([]string, 0, len(days)),
		ChangeSigns:  make([]string, 0, len(days)),
		Events:       make([][]ChartEvent, 0, len(days)),
		LowestIndex:  -1,
		PaymentIndex: -1,
	}
	if cushion > 0 {
		out.HasCushion = true
		out.Cushion = formatCAD(cushion)
		c := float64(cushion) / 100
		payload.Cushion = &c
	}

	for i, day := range days {
		dateLabel := shortDate(day.Date, p.Today)
		balLabel := formatCAD(day.BalanceCents)

		isLowest := day.Date == lowest.Date
		isPayment := len(p.Projection.Payments) > 0 && p.Limit != nil && day.Date == p.Limit.From
		if isLowest && payload.LowestIndex == -1 {
			payload.LowestIndex = i
		}
		if isPayment {
			out.Payment = dateLabel
			payload.PaymentIndex = i
		}

		var changeCents int64
		if i > 0 {
			changeCents = day.BalanceCents - days[i-1].BalanceCents
		} else {
			for _, ev := range day.Events {
				changeCents += ev.AmountCents
			}
		}
		changeSign, changeStr := "", ""
		if changeCents > 0 {
			changeSign, changeStr = "+", "+"+formatCAD(changeCents)
		} else if changeCents < 0 {
			changeSign, changeStr = "-", "−"+formatCAD(-changeCents)
		}

		events := make([]ChartEvent, 0, len(day.Events))
		for _, ev := range day.Events {
			if ev.AmountCents == 0 {
				continue
			}
			sign := "+"
			amt := ev.AmountCents
			if amt < 0 {
				sign = "-"
				amt = -amt
			}
			events = append(events, ChartEvent{
				Label:  ev.Label,
				Sign:   sign,
				Amount: formatCAD(amt),
			})
		}
		if len(events) > 0 {
			out.HasEvents = true
		}

		out.Days = append(out.Days, ChartDay{
			Date:       dateLabel,
			Balance:    balLabel,
			Change:     changeStr,
			ChangeSign: changeSign,
			IsLowest:   isLowest,
			IsPayment:  isPayment,
			HasEvents:  len(events) > 0,
			Events:     events,
		})

		payload.Labels = append(payload.Labels, dateLabel)
		payload.Balances = append(payload.Balances, float64(day.BalanceCents)/100)
		payload.BalanceText = append(payload.BalanceText, balLabel)
		payload.Changes = append(payload.Changes, changeStr)
		payload.ChangeSigns = append(payload.ChangeSigns, changeSign)
		payload.Events = append(payload.Events, events)
	}

	if raw, err := json.Marshal(payload); err == nil {
		out.DataJSON = string(raw)
	} else {
		out.DataJSON = fmt.Sprintf(`{"labels":[],"balances":[],"balanceText":[],"changes":[],"changeSigns":[],"events":[],"lowestIndex":-1,"paymentIndex":-1}`)
	}
	return out
}
