package org.voltr.finance.widget.data

import android.content.Context
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json

class WidgetStorage(
    context: Context,
    private val json: Json = CashPositionApi.defaultJson,
) {
    private val prefs = context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)

    fun loadConfig(): WidgetConfig {
        val apiBaseUrl = prefs.getString(KEY_API_BASE_URL, WidgetConfig.DEFAULT_API_BASE_URL)
            ?.takeIf { it.isNotBlank() } ?: WidgetConfig.DEFAULT_API_BASE_URL
        val dashboardUrl = prefs.getString(KEY_DASHBOARD_URL, WidgetConfig.DEFAULT_DASHBOARD_URL)
            ?.takeIf { it.isNotBlank() } ?: WidgetConfig.DEFAULT_DASHBOARD_URL
        val encryptedKey = prefs.getString(KEY_API_KEY_ENC, "").orEmpty()
        val apiKey = if (encryptedKey.isNotEmpty()) SecretBox.decrypt(encryptedKey) else ""
        val userId = if (prefs.contains(KEY_USER_ID)) prefs.getLong(KEY_USER_ID, -1L).takeIf { it > 0L } else null
        val householdRaw = prefs.getString(KEY_HOUSEHOLD_IDS, "").orEmpty()
        val refreshMinutes = prefs.getLong(KEY_REFRESH_MINUTES, WidgetConfig.DEFAULT_REFRESH_MINUTES)
            .let { if (it in WidgetConfig.ALLOWED_INTERVALS) it else WidgetConfig.DEFAULT_REFRESH_MINUTES }

        return WidgetConfig(
            apiBaseUrl = apiBaseUrl,
            dashboardUrl = dashboardUrl,
            apiKey = apiKey,
            userId = userId,
            householdIds = CashFormatters.parseHouseholdIds(householdRaw),
            refreshIntervalMinutes = refreshMinutes,
        )
    }

    fun saveConfig(config: WidgetConfig) {
        val encryptedKey = if (config.apiKey.isNotBlank()) SecretBox.encrypt(config.apiKey.trim()) else ""
        prefs.edit().apply {
            putString(KEY_API_BASE_URL, config.apiBaseUrl.trim())
            putString(KEY_DASHBOARD_URL, config.dashboardUrl.trim())
            putString(KEY_API_KEY_ENC, encryptedKey)
            if (config.userId != null && config.userId > 0L) {
                putLong(KEY_USER_ID, config.userId)
            } else {
                remove(KEY_USER_ID)
            }
            putString(KEY_HOUSEHOLD_IDS, config.householdIds.joinToString(","))
            putLong(KEY_REFRESH_MINUTES, config.refreshIntervalMinutes)
        }.apply()
    }

    fun loadSnapshot(): CachedCashSnapshot {
        val raw = prefs.getString(KEY_SNAPSHOT_JSON, null) ?: return CachedCashSnapshot()
        return runCatching { json.decodeFromString<CachedCashSnapshot>(raw) }
            .getOrDefault(CachedCashSnapshot())
    }

    fun saveSnapshot(snapshot: CachedCashSnapshot) {
        prefs.edit()
            .putString(KEY_SNAPSHOT_JSON, json.encodeToString(snapshot))
            .apply()
    }

    companion object {
        private const val PREFS_NAME = "voltr_cash_widget_store"
        private const val KEY_API_BASE_URL = "api_base_url"
        private const val KEY_DASHBOARD_URL = "dashboard_url"
        private const val KEY_API_KEY_ENC = "api_key_enc"
        private const val KEY_USER_ID = "user_id"
        private const val KEY_HOUSEHOLD_IDS = "household_ids"
        private const val KEY_REFRESH_MINUTES = "refresh_minutes"
        private const val KEY_SNAPSHOT_JSON = "snapshot_json"
    }
}
