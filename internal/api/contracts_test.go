package api

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestVersionedRouteContracts(t *testing.T) {
	routes := []string{
		TransactionsPath, TransactionsBulkPath, TransactionsRestorePath, TransactionPath,
		UsersPath, UserPath, UserResolvePath,
		HouseholdsPath, HouseholdPath, HouseholdUsersPath, HouseholdResolvePath,
		CategoriesPath, CategoryPath,
		MonthlyBudgetsPath, BudgetReportPath, BudgetLinesPath, BudgetLinePath, BudgetMovesPath, BudgetChangesPath,
		CashSettingsPath, CashCheckpointsPath,
		CashAccountsPath, CashAccountPath, CashAccountClosePath, CashAccountAcceptPath, CashAccountHistoryPath, CashAccountChecksPath,
		CashTransfersPath, CashTransferPath, CashRecurringPath, CashSuggestionsPath,
		CashPaySourcesPath, CashPaySourcePath, CashPaySourceEndPath, CashPaySourcePayrollPath, CashPaySourceSchedulePath,
		CashPositionPath, CashPaysPath, CashPayReceivePath, CashPayUndoPath, CashPayWaitingPath,
		CashCostsPath, CashCostPath, CashCostEndPath, CashCostUpcomingPath,
		CashCostSkipPath, CashCostChangePath, CashCostLinkPath, CashCostUnlinkPath, CashCostUndoPath,
	}
	for _, route := range routes {
		if !strings.HasPrefix(route, APIPrefix+"/") {
			t.Errorf("route %q is outside %s", route, APIPrefix)
		}
	}
	if strings.HasPrefix(LivePath, APIPrefix+"/") {
		t.Fatalf("liveness route %q must be outside authenticated API prefix", LivePath)
	}
}

func TestErrorResponseContract(t *testing.T) {
	encoded, err := json.Marshal(ErrorResponse{Error: Error{Code: "validation_error", Message: "invalid request"}})
	if err != nil {
		t.Fatalf("marshal error response: %v", err)
	}
	if got, want := string(encoded), `{"error":{"code":"validation_error","message":"invalid request"}}`; got != want {
		t.Fatalf("error response = %s, want %s", got, want)
	}
}

func TestBulkResultContractUsesIndexesAndOmitsUnknownID(t *testing.T) {
	result := BulkResult{
		Succeeded: []BulkSucceeded{{Index: 1, ID: 42}},
		Failed:    []BulkFailed{{Index: 0, Error: Error{Code: "validation_error", Message: "amount is required"}}},
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal bulk result: %v", err)
	}
	got := string(encoded)
	if strings.Contains(got, `"id":0`) || !strings.Contains(got, `"index":0`) || !strings.Contains(got, `"index":1`) {
		t.Fatalf("bulk result does not preserve index/optional id contract: %s", got)
	}
}

func TestCollectionContractsEncodeEmptyArrays(t *testing.T) {
	encoded, err := json.Marshal(BulkResult{Succeeded: []BulkSucceeded{}, Failed: []BulkFailed{}})
	if err != nil {
		t.Fatalf("marshal empty bulk result: %v", err)
	}
	if got, want := string(encoded), `{"succeeded":[],"failed":[]}`; got != want {
		t.Fatalf("empty bulk result = %s, want %s", got, want)
	}
}

func TestCashPositionContractKeepsMissingResultsNull(t *testing.T) {
	encoded, err := json.Marshal(CashPosition{Status: CashStatusNeedsUpdate})
	if err != nil {
		t.Fatalf("marshal position: %v", err)
	}
	for _, want := range []string{`"unbudgetedCash":null`, `"freeToSpend":null`, `"limit":null`} {
		if !strings.Contains(string(encoded), want) {
			t.Fatalf("position = %s, want %s", encoded, want)
		}
	}
}

func TestUpdateTransactionNullableContract(t *testing.T) {
	req := UpdateTransactionRequest{
		Description: Some("Groceries"),
		Notes:       Null[string](),
		HouseholdID: Null[int64](),
	}
	encoded, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal update request: %v", err)
	}
	got := string(encoded)
	for _, want := range []string{`"description":"Groceries"`, `"notes":null`, `"householdId":null`} {
		if !strings.Contains(got, want) {
			t.Fatalf("encoded = %s, want %s", got, want)
		}
	}
	for _, omit := range []string{`"categoryId"`, `"categoryCode"`, `"account"`, `"accountId"`, `"budgetMonth"`, `"amount"`, `"on"`, `"at"`} {
		if strings.Contains(got, omit) {
			t.Fatalf("encoded = %s, unexpected field %s", got, omit)
		}
	}

	var decoded UpdateTransactionRequest
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal update request: %v", err)
	}
	if !decoded.Description.Set || decoded.Description.Value == nil || *decoded.Description.Value != "Groceries" {
		t.Fatalf("description = %+v", decoded.Description)
	}
	if !decoded.Notes.Set || decoded.Notes.Value != nil {
		t.Fatalf("notes = %+v", decoded.Notes)
	}
	if !decoded.HouseholdID.Set || decoded.HouseholdID.Value != nil {
		t.Fatalf("householdId = %+v", decoded.HouseholdID)
	}
	if decoded.BudgetMonth.Set || decoded.CategoryID.Set || decoded.Account.Set {
		t.Fatalf("unset fields should remain unset: %+v", decoded)
	}

	bulk := BulkUpdateTransactionsRequest{
		Transactions: []BulkUpdateTransaction{{ID: 7, UpdateTransactionRequest: req}},
	}
	bulkEncoded, err := json.Marshal(bulk)
	if err != nil {
		t.Fatalf("marshal bulk update: %v", err)
	}
	var bulkDecoded BulkUpdateTransactionsRequest
	if err := json.Unmarshal(bulkEncoded, &bulkDecoded); err != nil {
		t.Fatalf("unmarshal bulk update: %v", err)
	}
	if len(bulkDecoded.Transactions) != 1 || bulkDecoded.Transactions[0].ID != 7 || !bulkDecoded.Transactions[0].Notes.Set || bulkDecoded.Transactions[0].Notes.Value != nil || bulkDecoded.Transactions[0].Account.Set {
		t.Fatalf("bulk decoded = %+v", bulkDecoded)
	}
}
