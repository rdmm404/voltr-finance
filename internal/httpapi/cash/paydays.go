package cash

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"rdmm404/voltr-finance/internal/api"
	appcash "rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/httpapi"
)

type payKey struct {
	source int64
	payOn  appcash.Date
}

// payStates returns the state the position gives each pay.
func (h *Handler) payStates(ctx context.Context, userID int64) (func(int64, appcash.Payday) appcash.PayState, error) {
	position, err := h.service.Position(ctx, userID, nil, h.now())
	if err != nil {
		return nil, err
	}
	states := map[payKey]appcash.PayState{}
	for _, item := range position.Pays {
		states[payKey{item.IncomeSourceID, item.PayOn}] = item.State
	}
	return func(source int64, item appcash.Payday) appcash.PayState {
		if state, ok := states[payKey{source, item.PayOn}]; ok {
			return state
		}
		// The position drops only settled pays of earlier months and pays past
		// the range it projects.
		switch {
		case item.ReceivedAt != nil:
			return appcash.PayInBalance
		case item.PayOn < h.today():
			return appcash.PayAssumed
		}
		return appcash.PayComing
	}, nil
}

// ignored reports a pay the pattern gives before its first real payday.
func ignored(source appcash.IncomeSource, item appcash.Payday) bool {
	return item.ID == 0 && item.PayOn < source.AnchorOn
}

func pay(source appcash.IncomeSource, item appcash.Payday, state appcash.PayState) api.Pay {
	gross := item.GrossCents
	if gross == nil && item.Worked != nil && item.ReceivedAt == nil {
		gross = &item.Worked.Gross
	}
	result := api.Pay{
		PaySourceID: source.ID, Source: source.Name, PayOn: string(item.PayOn), State: string(state), ExpectedAmount: money(item.NetCents), GrossAmount: optionalMoney(gross),
		FromSchedule: item.Origin == appcash.OriginSchedule,
		ReceivedOn:   string(item.ReceivedOn()), ReceivedAmount: optionalMoney(item.ReceivedCents), WaitingAsOf: item.WaitingAsOf,
	}
	if item.ReceivedAt != nil {
		result.ReceivedAt = appcash.Exact(*item.ReceivedAt)
	}
	return result
}

func (h *Handler) listPays(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	paySourceID, err := httpapi.QueryInt64(request, "paySourceId")
	if err != nil {
		httpapi.WriteValidationError(w, err.Error())
		return
	}
	query := request.URL.Query()
	result, err := h.pays(request.Context(), userID, paySourceID, query.Get("from"), query.Get("to"))
	h.reply(w, request, http.StatusOK, result, err)
}

// pays lists paydays, by default from the start of this month to 60 days ahead.
func (h *Handler) pays(ctx context.Context, userID int64, paySourceID *int64, fromValue, toValue string) ([]api.Pay, error) {
	from, err := date("from", fromValue)
	if err != nil {
		return nil, err
	}
	to, err := date("to", toValue)
	if err != nil {
		return nil, err
	}
	if from == "" {
		from = h.today().MonthStart()
	}
	if to == "" {
		to = max(h.today(), from).AddDays(60)
	}
	var sources []appcash.IncomeSource
	if paySourceID != nil {
		source, err := h.sourceByID(ctx, userID, *paySourceID)
		if err != nil {
			return nil, err
		}
		sources = append(sources, source)
	} else {
		items, err := h.service.ListIncomeSources(ctx, userID)
		if err != nil {
			return nil, err
		}
		// Ended sources still have pays in a range that reaches back far enough.
		for _, item := range items {
			if item.EndsOn == "" || item.EndsOn >= from {
				sources = append(sources, item)
			}
		}
	}
	state, err := h.payStates(ctx, userID)
	if err != nil {
		return nil, err
	}
	result := []api.Pay{}
	for _, source := range sources {
		items, err := h.service.ListPays(ctx, userID, appcash.Ref{ID: source.ID}, from, to)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if !ignored(source, item) {
				result = append(result, pay(source, item, state(source.ID, item)))
			}
		}
	}
	slices.SortStableFunc(result, func(a, b api.Pay) int { return strings.Compare(a.PayOn, b.PayOn) })
	return result, nil
}

func (h *Handler) loadSchedule(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	sourceID, ok := h.pathID(w, request)
	if !ok {
		return
	}
	var body api.LoadPayScheduleRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	result, err := h.load(request.Context(), userID, sourceID, body)
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) load(ctx context.Context, userID, sourceID int64, body api.LoadPayScheduleRequest) (api.LoadedPaySchedule, error) {
	var result api.LoadedPaySchedule
	if len(body.Pays) == 0 {
		return result, apperrors.Validation("the schedule is empty")
	}
	items := make([]appcash.ScheduledPay, 0, len(body.Pays))
	for _, entry := range body.Pays {
		on, err := requiredDate("date", entry.Date)
		if err != nil {
			return result, err
		}
		item := appcash.ScheduledPay{PayOn: on}
		if entry.Amount != nil {
			amount, err := parseMoney("amount for "+entry.Date, *entry.Amount)
			if err != nil {
				return result, err
			}
			item.AmountCents = &amount
		}
		items = append(items, item)
		if result.First == "" || entry.Date < result.First {
			result.First = entry.Date
		}
		result.Last = max(result.Last, entry.Date)
	}
	source, err := h.sourceByID(ctx, userID, sourceID)
	if err != nil {
		return result, err
	}
	result.PaySourceID, result.Source, result.Count = source.ID, source.Name, len(items)
	return result, h.service.LoadSchedule(ctx, userID, appcash.Ref{ID: source.ID}, items)
}

// markPay applies a write to one payday and returns it as it now stands.
func (h *Handler) markPay(ctx context.Context, userID, sourceID int64, on appcash.Date, write func(appcash.Ref, appcash.Date) error) (api.Pay, error) {
	source, err := h.sourceByID(ctx, userID, sourceID)
	if err != nil {
		return api.Pay{}, err
	}
	ref := appcash.Ref{ID: source.ID}
	if err := write(ref, on); err != nil {
		return api.Pay{}, err
	}
	items, err := h.service.ListPays(ctx, userID, ref, on, on)
	if err != nil {
		return api.Pay{}, err
	}
	if len(items) == 0 {
		// Undoing a pay added by hand leaves no payday at all.
		items = []appcash.Payday{{Paycheque: appcash.Paycheque{PayOn: on}}}
	}
	state, err := h.payStates(ctx, userID)
	if err != nil {
		return api.Pay{}, err
	}
	return pay(source, items[0], state(source.ID, items[0])), nil
}

func (h *Handler) receivePay(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	sourceID, ok := h.pathID(w, request)
	if !ok {
		return
	}
	payOn, ok := h.pathDate(w, request)
	if !ok {
		return
	}
	var body api.ReceivePayRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	ctx := request.Context()
	var result api.Pay
	amount, err := parseMoney("amount", body.Amount)
	gross, grossErr := optionalCents("gross", body.Gross)
	if err == nil {
		err = grossErr
	}
	at, whenErr := when(body.On, body.At)
	if err == nil {
		err = whenErr
	}
	if err == nil {
		result, err = h.markPay(ctx, userID, sourceID, payOn, func(ref appcash.Ref, payOn appcash.Date) error {
			return h.service.ReceivePay(ctx, userID, ref, payOn, amount, gross, at)
		})
	}
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) undoPay(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	sourceID, ok := h.pathID(w, request)
	if !ok {
		return
	}
	payOn, ok := h.pathDate(w, request)
	if !ok {
		return
	}
	ctx := request.Context()
	result, err := h.markPay(ctx, userID, sourceID, payOn, func(ref appcash.Ref, payOn appcash.Date) error {
		return h.service.UndoReceivePay(ctx, userID, ref, payOn)
	})
	h.reply(w, request, http.StatusOK, result, err)
}

func (h *Handler) waitForPay(w http.ResponseWriter, request *http.Request) {
	userID, ok := h.queryUser(w, request)
	if !ok {
		return
	}
	sourceID, ok := h.pathID(w, request)
	if !ok {
		return
	}
	payOn, ok := h.pathDate(w, request)
	if !ok {
		return
	}
	ctx := request.Context()
	result, err := h.markPay(ctx, userID, sourceID, payOn, func(ref appcash.Ref, payOn appcash.Date) error {
		return h.service.WaitForPay(ctx, userID, ref, payOn)
	})
	h.reply(w, request, http.StatusOK, result, err)
}
