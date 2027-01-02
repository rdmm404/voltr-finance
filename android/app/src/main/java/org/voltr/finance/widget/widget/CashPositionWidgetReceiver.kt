package org.voltr.finance.widget.widget

import android.content.Context
import androidx.glance.appwidget.GlanceAppWidget
import androidx.glance.appwidget.GlanceAppWidgetReceiver
import org.voltr.finance.widget.data.WidgetStorage
import org.voltr.finance.widget.worker.CashRefreshWorker

class CashPositionWidgetReceiver : GlanceAppWidgetReceiver() {
    override val glanceAppWidget: GlanceAppWidget = CashPositionWidget()

    override fun onEnabled(context: Context) {
        super.onEnabled(context)
        val config = WidgetStorage(context).loadConfig()
        if (config.isConfigured) {
            CashRefreshWorker.schedule(context, config.refreshIntervalMinutes)
        }
    }

    override fun onDisabled(context: Context) {
        super.onDisabled(context)
        CashRefreshWorker.cancel(context)
    }
}
