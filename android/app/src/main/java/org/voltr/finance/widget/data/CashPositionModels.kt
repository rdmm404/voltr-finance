package org.voltr.finance.widget.data

import kotlinx.serialization.Serializable

@Serializable
data class CashPositionResponse(
    val status: String,
    val today: String = "",
    val horizon: String = "",
    val freeToSpend: String? = null,
    val unbudgetedCash: String? = null,
    val budgetLeft: String? = null,
    val limit: CashLimit? = null,
    val totals: CashTotals? = null,
    val reasons: List<CashNotice> = emptyList(),
    val warnings: List<CashNotice> = emptyList(),
) {
    val isOk: Boolean get() = status == STATUS_OK
    val isNeedsUpdate: Boolean get() = status == STATUS_NEEDS_UPDATE

    companion object {
        const val STATUS_OK = "ok"
        const val STATUS_NEEDS_UPDATE = "needs_update"
    }
}

@Serializable
data class CashLimit(
    val by: String = "",
    val date: String = "",
    val thisMonth: String = "",
    val lowestPoint: String = "",
    val lowestOn: String = "",
    val from: String = "",
)

@Serializable
data class CashTotals(
    val chequing: String = "0.00",
    val payThisMonth: String = "0.00",
    val payAfterMonthEnd: String = "0.00",
    val cards: String = "0.00",
    val unassigned: String = "0.00",
    val unspentBudget: String = "0.00",
    val plannedCosts: String = "0.00",
    val savedForBills: String = "0.00",
    val cushion: String = "0.00",
    val savings: String = "0.00",
)

@Serializable
data class CashNotice(
    val code: String = "",
    val message: String = "",
    val account: String = "",
    val paySource: String = "",
    val cost: String = "",
    val date: String = "",
    val days: Int = 0,
    val amount: String = "",
)

@Serializable
data class ApiErrorResponse(
    val error: ApiErrorBody? = null,
)

@Serializable
data class ApiErrorBody(
    val code: String = "",
    val message: String = "",
)

@Serializable
data class WidgetConfig(
    val apiBaseUrl: String = DEFAULT_API_BASE_URL,
    val dashboardUrl: String = DEFAULT_DASHBOARD_URL,
    val apiKey: String = "",
    val userId: Long? = null,
    val householdIds: List<Long> = emptyList(),
    val refreshIntervalMinutes: Long = DEFAULT_REFRESH_MINUTES,
) {
    val isConfigured: Boolean
        get() = apiBaseUrl.isNotBlank() && apiKey.isNotBlank() && (userId ?: 0L) > 0L

    companion object {
        const val DEFAULT_API_BASE_URL = "https://finance-api.nautilus.voltr.org"
        const val DEFAULT_DASHBOARD_URL = "https://finance.nautilus.voltr.org"
        const val DEFAULT_REFRESH_MINUTES = 30L
        val ALLOWED_INTERVALS = listOf(15L, 30L, 60L)
    }
}

@Serializable
data class CachedCashSnapshot(
    val position: CashPositionResponse? = null,
    val fetchedAtMillis: Long = 0L,
    val lastKnownOkPosition: CashPositionResponse? = null,
    val lastKnownOkAtMillis: Long = 0L,
    val lastError: String? = null,
)
