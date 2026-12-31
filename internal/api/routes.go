package api

const (
	APIPrefix = "/v1"
	LivePath  = "/live"

	TransactionsPath        = APIPrefix + "/transactions"
	TransactionsBulkPath    = TransactionsPath + "/bulk"
	TransactionsRestorePath = TransactionsPath + "/restore"
	TransactionPath         = TransactionsPath + "/{id}"

	UsersPath       = APIPrefix + "/users"
	UserPath        = UsersPath + "/{id}"
	UserResolvePath = UsersPath + "/resolve"

	HouseholdsPath       = APIPrefix + "/households"
	HouseholdPath        = HouseholdsPath + "/{id}"
	HouseholdUsersPath   = HouseholdPath + "/users"
	HouseholdResolvePath = HouseholdsPath + "/resolve"

	CategoriesPath = APIPrefix + "/categories"
	CategoryPath   = CategoriesPath + "/{code}"

	MonthlyBudgetsPath = APIPrefix + "/budgets/monthly"
	BudgetReportPath   = APIPrefix + "/budgets/{id}/report"
	BudgetLinesPath    = APIPrefix + "/budgets/{id}/lines"
	BudgetLinePath     = APIPrefix + "/budget-lines/{id}"
	BudgetMovesPath    = APIPrefix + "/budgets/{id}/moves"
	BudgetChangesPath  = APIPrefix + "/budgets/{id}/changes"

	// Cash records are selected by name in the query or body, never in the path.
	CashPath               = APIPrefix + "/cash"
	CashSettingsPath       = CashPath + "/settings"
	CashCheckpointsPath    = CashPath + "/checkpoints"
	CashAccountsPath       = CashPath + "/accounts"
	CashAccountClosePath   = CashAccountsPath + "/close"
	CashAccountCheckPath   = CashAccountsPath + "/check"
	CashAccountAcceptPath  = CashAccountsPath + "/accept"
	CashAccountHistoryPath = CashAccountsPath + "/history"
	CashTransfersPath      = CashPath + "/transfers"
	CashTransferDeletePath = CashTransfersPath + "/delete"
	CashRecurringPath      = CashPath + "/recurring"
	CashSuggestionsPath    = CashRecurringPath + "/suggestions"
	CashPaySourcesPath     = CashPath + "/pay-sources"
	CashPaySourceEndPath   = CashPaySourcesPath + "/end"
	CashPositionPath       = CashPath + "/position"
	CashPaysPath           = CashPath + "/pays"
	CashPaySchedulePath    = CashPaysPath + "/schedule"
	CashPayReceivePath     = CashPaysPath + "/receive"
	CashPayUndoPath        = CashPaysPath + "/undo"
	CashPayWaitingPath     = CashPaysPath + "/waiting"
	CashCostsPath          = CashPath + "/costs"
	CashCostEndPath        = CashCostsPath + "/end"
	CashCostUpcomingPath   = CashCostsPath + "/upcoming"
	CashCostSkipPath       = CashCostsPath + "/skip"
	CashCostChangePath     = CashCostsPath + "/change"
	CashCostLinkPath       = CashCostsPath + "/link"
	CashCostUndoPath       = CashCostsPath + "/undo"
)
