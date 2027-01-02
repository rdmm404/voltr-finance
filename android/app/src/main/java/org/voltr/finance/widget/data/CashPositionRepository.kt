package org.voltr.finance.widget.data

import android.content.Context
import androidx.glance.appwidget.updateAll
import org.voltr.finance.widget.widget.CashPositionWidget

data class RefreshResult(
    val snapshot: CachedCashSnapshot,
    val errorMessage: String? = null,
) {
    val succeeded: Boolean get() = errorMessage == null
}

class CashPositionRepository(
    private val context: Context,
    private val storage: WidgetStorage = WidgetStorage(context),
    private val api: CashPositionApi = CashPositionApi(),
    private val clock: () -> Long = { System.currentTimeMillis() },
) {
    fun loadConfig(): WidgetConfig = storage.loadConfig()

    fun saveConfig(config: WidgetConfig) = storage.saveConfig(config)

    fun loadSnapshot(): CachedCashSnapshot = storage.loadSnapshot()

    suspend fun refresh(updateWidgets: Boolean = true): RefreshResult {
        val config = storage.loadConfig()
        val previous = storage.loadSnapshot()
        if (!config.isConfigured) {
            return RefreshResult(previous, "Configure API URL, key, and user ID first.")
        }
        return try {
            val fresh = api.fetchCashPosition(config)
            val now = clock()
            val updated = CachedCashSnapshot(
                position = fresh,
                fetchedAtMillis = now,
                lastKnownOkPosition = if (fresh.isOk) fresh else previous.lastKnownOkPosition,
                lastKnownOkAtMillis = if (fresh.isOk) now else previous.lastKnownOkAtMillis,
                lastError = null,
            )
            storage.saveSnapshot(updated)
            if (updateWidgets) {
                CashPositionWidget().updateAll(context)
            }
            RefreshResult(updated, null)
        } catch (e: Exception) {
            val message = e.message ?: "Failed to refresh cash position"
            val failed = previous.copy(lastError = message)
            storage.saveSnapshot(failed)
            if (updateWidgets) {
                CashPositionWidget().updateAll(context)
            }
            RefreshResult(failed, message)
        }
    }
}
