package transactions

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"rdmm404/voltr-finance/internal/api"
	appcash "rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	apppatch "rdmm404/voltr-finance/internal/app/patch"
	apptransactions "rdmm404/voltr-finance/internal/app/transactions"
	"rdmm404/voltr-finance/internal/httpapi"
)

type Service interface {
	Create(context.Context, apptransactions.CreateInput) (apptransactions.Transaction, error)
	CreateBatch(context.Context, []apptransactions.CreateInput) apptransactions.BulkResult
	Get(context.Context, int64, bool) (apptransactions.Transaction, error)
	GetMany(context.Context, []int64, bool) ([]apptransactions.Transaction, error)
	List(context.Context, apptransactions.ListFilter) ([]apptransactions.Transaction, error)
	Update(context.Context, apptransactions.UpdateInput) (apptransactions.Transaction, error)
	UpdateBatch(context.Context, []apptransactions.UpdateInput) apptransactions.BulkResult
	DeleteBatch(context.Context, []int64, int64, *string) apptransactions.BulkResult
	RestoreBatch(context.Context, []int64, int64) apptransactions.BulkResult
}

type Handler struct {
	service Service
	support *httpapi.HandlerSupport
}

func New(service Service, support ...*httpapi.HandlerSupport) *Handler {
	return &Handler{service: service, support: httpapi.HandlerSupportOrDefault(support...)}
}

func (h *Handler) Register(router *httpapi.Router) {
	router.HandleFunc(http.MethodPost, api.TransactionsPath, h.create)
	router.HandleFunc(http.MethodGet, api.TransactionsPath, h.list)
	router.HandleFunc(http.MethodDelete, api.TransactionsPath, h.deleteBatch)
	router.HandleFunc(http.MethodPost, api.TransactionsBulkPath, h.createBatch)
	router.HandleFunc(http.MethodPatch, api.TransactionsBulkPath, h.updateBatch)
	router.HandleFunc(http.MethodPost, api.TransactionsRestorePath, h.restoreBatch)
	router.HandleFunc(http.MethodGet, api.TransactionPath, h.get)
	router.HandleFunc(http.MethodPatch, api.TransactionPath, h.update)
}

func (h *Handler) create(w http.ResponseWriter, request *http.Request) {
	var body api.CreateTransactionRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	item, err := h.service.Create(request.Context(), createInput(body))
	if err != nil {
		h.support.Fail(w, request, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusCreated, transaction(item))
}

func (h *Handler) createBatch(w http.ResponseWriter, request *http.Request) {
	var body api.BulkCreateTransactionsRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	inputs := make([]apptransactions.CreateInput, 0, len(body.Transactions))
	for _, item := range body.Transactions {
		inputs = append(inputs, createInput(item))
	}
	httpapi.WriteJSON(w, http.StatusOK, bulkResult(h.service.CreateBatch(request.Context(), inputs)))
}

func (h *Handler) get(w http.ResponseWriter, request *http.Request) {
	id, err := httpapi.ParsePathID(request, "id")
	if err != nil {
		httpapi.WriteValidationError(w, err.Error())
		return
	}
	query, err := getQuery(request)
	if err != nil {
		httpapi.WriteValidationError(w, err.Error())
		return
	}
	item, err := h.service.Get(request.Context(), id, query.IncludeDeleted)
	if err != nil {
		h.support.Fail(w, request, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, transaction(item))
}

func (h *Handler) list(w http.ResponseWriter, request *http.Request) {
	ids, filter, err := listQuery(request)
	if err != nil {
		httpapi.WriteValidationError(w, err.Error())
		return
	}
	var items []apptransactions.Transaction
	if len(ids) > 0 {
		items, err = h.service.GetMany(request.Context(), ids, filter.IncludeDeleted)
	} else {
		items, err = h.service.List(request.Context(), filter)
	}
	if err != nil {
		h.support.Fail(w, request, err)
		return
	}
	response := make([]api.Transaction, 0, len(items))
	for _, item := range items {
		response = append(response, transaction(item))
	}
	httpapi.WriteJSON(w, http.StatusOK, response)
}

func (h *Handler) update(w http.ResponseWriter, request *http.Request) {
	id, err := httpapi.ParsePathID(request, "id")
	if err != nil {
		httpapi.WriteValidationError(w, err.Error())
		return
	}
	var body api.UpdateTransactionRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	input, err := updateInput(id, body)
	if err != nil {
		httpapi.WriteValidationError(w, err.Error())
		return
	}
	item, err := h.service.Update(request.Context(), input)
	if err != nil {
		h.support.Fail(w, request, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, transaction(item))
}

func (h *Handler) updateBatch(w http.ResponseWriter, request *http.Request) {
	var body api.BulkUpdateTransactionsRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	inputs := make([]apptransactions.UpdateInput, 0, len(body.Transactions))
	for _, item := range body.Transactions {
		input, err := updateInput(item.ID, item.UpdateTransactionRequest)
		if err != nil {
			httpapi.WriteValidationError(w, err.Error())
			return
		}
		inputs = append(inputs, input)
	}
	httpapi.WriteJSON(w, http.StatusOK, bulkResult(h.service.UpdateBatch(request.Context(), inputs)))
}

func (h *Handler) deleteBatch(w http.ResponseWriter, request *http.Request) {
	var body api.DeleteTransactionsRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, bulkResult(h.service.DeleteBatch(request.Context(), body.IDs, body.DeletedByUserID, body.Reason)))
}

func (h *Handler) restoreBatch(w http.ResponseWriter, request *http.Request) {
	var body api.RestoreTransactionsRequest
	if !h.support.Decode(w, request, &body) {
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, bulkResult(h.service.RestoreBatch(request.Context(), body.IDs, body.RestoredByUserID)))
}

func createInput(body api.CreateTransactionRequest) apptransactions.CreateInput {
	return apptransactions.CreateInput{
		Amount:       body.Amount,
		On:           body.On,
		At:           body.At,
		BudgetMonth:  body.BudgetMonth,
		Description:  body.Description,
		Notes:        body.Notes,
		CategoryID:   body.CategoryID,
		CategoryCode: body.CategoryCode,
		HouseholdID:  body.HouseholdID,
		Account:      account(body.AccountID, body.Account),
		Author:       identity(body.Author),
	}
}

func account(id *int64, name *string) *apptransactions.AccountSelector {
	if id == nil && name == nil {
		return nil
	}
	return &apptransactions.AccountSelector{ID: id, Name: name}
}

func nullablePatch[T any](field api.Nullable[T]) apppatch.Field[T] {
	if !field.Set {
		return apppatch.Unchanged[T]()
	}
	if field.Value == nil {
		return apppatch.Clear[T]()
	}
	return apppatch.Set(*field.Value)
}

func categoryPatch(id api.Nullable[int64], code api.Nullable[string]) (apppatch.Field[apptransactions.CategorySelector], error) {
	idCleared := id.Set && id.Value == nil
	codeCleared := code.Set && code.Value == nil
	if (idCleared && code.Value != nil) || (codeCleared && id.Value != nil) {
		return apppatch.Field[apptransactions.CategorySelector]{}, fmt.Errorf("categoryId and categoryCode cannot both set and clear category")
	}
	if id.Value != nil || code.Value != nil {
		return apppatch.Set(apptransactions.CategorySelector{ID: id.Value, Code: code.Value}), nil
	}
	if idCleared || codeCleared {
		return apppatch.Clear[apptransactions.CategorySelector](), nil
	}
	return apppatch.Unchanged[apptransactions.CategorySelector](), nil
}

func accountPatch(id api.Nullable[int64], name api.Nullable[string]) (apppatch.Field[apptransactions.AccountSelector], error) {
	idCleared := id.Set && id.Value == nil
	nameCleared := name.Set && name.Value == nil
	if (idCleared && name.Value != nil) || (nameCleared && id.Value != nil) {
		return apppatch.Field[apptransactions.AccountSelector]{}, fmt.Errorf("accountId and account cannot both set and clear account")
	}
	if id.Value != nil || name.Value != nil {
		return apppatch.Set(apptransactions.AccountSelector{ID: id.Value, Name: name.Value}), nil
	}
	if idCleared || nameCleared {
		return apppatch.Clear[apptransactions.AccountSelector](), nil
	}
	return apppatch.Unchanged[apptransactions.AccountSelector](), nil
}

func updateInput(id int64, body api.UpdateTransactionRequest) (apptransactions.UpdateInput, error) {
	category, err := categoryPatch(body.CategoryID, body.CategoryCode)
	if err != nil {
		return apptransactions.UpdateInput{}, err
	}
	accounts, err := accountPatch(body.AccountID, body.Account)
	if err != nil {
		return apptransactions.UpdateInput{}, err
	}
	input := apptransactions.UpdateInput{
		ID:          id,
		Amount:      body.Amount,
		On:          body.On,
		At:          body.At,
		BudgetMonth: nullablePatch(body.BudgetMonth),
		Description: nullablePatch(body.Description),
		Notes:       nullablePatch(body.Notes),
		Category:    category,
		HouseholdID: nullablePatch(body.HouseholdID),
		Account:     accounts,
	}
	if body.Author != nil {
		value := identity(*body.Author)
		input.Author = &value
	}
	return input, nil
}

func identity(value api.IdentitySelector) apptransactions.IdentitySelector {
	return apptransactions.IdentitySelector{UserID: value.UserID, Name: value.Name}
}

func transaction(item apptransactions.Transaction) api.Transaction {
	result := api.Transaction{
		ID:              item.ID,
		Amount:          apptransactions.FormatCents(item.AmountCents),
		TransactionDate: item.TransactionDate,
		AuthorID:        item.AuthorID,
		AuthorName:      item.AuthorName,
		HouseholdID:     item.HouseholdID,
		HouseholdName:   item.HouseholdName,
		AccountID:       item.AccountID,
		AccountName:     item.AccountName,
		Description:     item.Description,
		Notes:           item.Notes,
		CreatedAt:       item.CreatedAt,
		UpdatedAt:       item.UpdatedAt,
		DeletedAt:       item.DeletedAt,
		DeleteReason:    item.DeleteReason,
	}
	if item.BudgetMonth != "" {
		month := string(item.BudgetMonth[:7])
		result.BudgetMonth = &month
	}
	if item.Category != nil {
		result.Category = &api.CategoryRef{ID: item.Category.ID, Code: item.Category.Code, Name: item.Category.Name}
	}
	return result
}

func bulkResult(result apptransactions.BulkResult) api.BulkResult {
	response := api.BulkResult{Succeeded: make([]api.BulkSucceeded, 0, len(result.Succeeded)), Failed: make([]api.BulkFailed, 0, len(result.Failed))}
	for _, item := range result.Succeeded {
		response.Succeeded = append(response.Succeeded, api.BulkSucceeded{Index: item.Index, ID: item.ID})
	}
	for _, item := range result.Failed {
		response.Failed = append(response.Failed, api.BulkFailed{Index: item.Index, ID: item.ID, Error: api.Error{Code: string(apperrors.CodeOf(item.Error)), Message: apperrors.MessageOf(item.Error)}})
	}
	return response
}

func getQuery(request *http.Request) (api.GetTransactionQuery, error) {
	includeDeleted, err := httpapi.QueryBool(request, "includeDeleted", false)
	return api.GetTransactionQuery{IncludeDeleted: includeDeleted}, err
}

func listQuery(request *http.Request) ([]int64, apptransactions.ListFilter, error) {
	values := request.URL.Query()
	ids, err := parseIDs(values["ids"])
	if err != nil {
		return nil, apptransactions.ListFilter{}, err
	}
	authorID, err := httpapi.QueryInt64(request, "authorId")
	if err != nil {
		return nil, apptransactions.ListFilter{}, err
	}
	householdID, err := httpapi.QueryInt64(request, "householdId")
	if err != nil {
		return nil, apptransactions.ListFilter{}, err
	}
	from, err := parseDateBound(values.Get("fromDate"), "fromDate", false)
	if err != nil {
		return nil, apptransactions.ListFilter{}, err
	}
	to, err := parseDateBound(values.Get("toDate"), "toDate", true)
	if err != nil {
		return nil, apptransactions.ListFilter{}, err
	}
	limit, err := httpapi.QueryInt(request, "limit", 100)
	if err != nil || limit < 1 || limit > 1000 {
		return nil, apptransactions.ListFilter{}, fmt.Errorf("limit must be between 1 and 1000")
	}
	offset, err := httpapi.QueryInt(request, "offset", 0)
	if err != nil || offset < 0 {
		return nil, apptransactions.ListFilter{}, fmt.Errorf("offset must be a non-negative integer")
	}
	includeDeleted, err := httpapi.QueryBool(request, "includeDeleted", false)
	if err != nil {
		return nil, apptransactions.ListFilter{}, err
	}
	onlyDeleted, err := httpapi.QueryBool(request, "onlyDeleted", false)
	if err != nil {
		return nil, apptransactions.ListFilter{}, err
	}
	sortBy, order := values.Get("sort"), values.Get("sortOrder")
	if sortBy == "" {
		sortBy = "transaction_date"
	}
	if order == "" {
		order = "desc"
	}
	if !oneOf(sortBy, "transaction_date", "created_at", "amount", "id") {
		return nil, apptransactions.ListFilter{}, fmt.Errorf("unsupported sort field")
	}
	if !oneOf(order, "asc", "desc") {
		return nil, apptransactions.ListFilter{}, fmt.Errorf("sortOrder must be asc or desc")
	}
	return ids, apptransactions.ListFilter{
		AuthorID: authorID, HouseholdID: householdID, Account: httpapi.QueryString(request, "account"), FromDate: from, ToDate: to,
		Search: httpapi.QueryString(request, "search"), Sort: sortBy, SortOrder: order,
		Limit: int32(limit), Offset: int32(offset), IncludeDeleted: includeDeleted, OnlyDeleted: onlyDeleted,
	}, nil
}

func parseIDs(values []string) ([]int64, error) {
	var ids []int64
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			if strings.TrimSpace(part) == "" {
				continue
			}
			id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
			if err != nil || id < 1 {
				return nil, fmt.Errorf("ids must contain positive integers")
			}
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func parseDateBound(value, name string, endOfDay bool) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	if len(value) == len(time.DateOnly) && appcash.Date(value).Valid() {
		day := appcash.Date(value)
		var bound time.Time
		if endOfDay {
			bound = appcash.EndOfDay(day)
		} else {
			bound = appcash.StartOfDay(day)
		}
		return &bound, nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return nil, fmt.Errorf("%s must use YYYY-MM-DD or RFC3339 format", name)
	}
	return &parsed, nil
}

func oneOf(value string, choices ...string) bool {
	for _, choice := range choices {
		if value == choice {
			return true
		}
	}
	return false
}
