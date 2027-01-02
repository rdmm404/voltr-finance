package org.voltr.finance.widget.data

import java.math.BigDecimal
import java.text.NumberFormat
import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.util.Locale

object CashFormatters {
    private val currencyFormat: NumberFormat
        get() = NumberFormat.getCurrencyInstance(Locale.US).apply {
            minimumFractionDigits = 2
            maximumFractionDigits = 2
        }

    private val shortDateFormatter = DateTimeFormatter.ofPattern("MMM d", Locale.US)

    fun parseAmount(raw: String?): BigDecimal? {
        if (raw.isNullOrBlank()) return null
        return runCatching { BigDecimal(raw.trim()) }.getOrNull()
    }

    fun isNegative(raw: String?): Boolean {
        val value = parseAmount(raw) ?: return false
        return value.signum() < 0
    }

    fun formatMoney(raw: String?, compact: Boolean = false): String {
        val value = parseAmount(raw) ?: return "—"
        val absValue = value.abs()
        val formatted = if (compact && absValue >= BigDecimal("10000")) {
            val thousands = absValue.divide(BigDecimal("1000"))
            String.format(Locale.US, "$%.1fk", thousands.toDouble())
        } else {
            currencyFormat.format(absValue)
        }
        return if (value.signum() < 0) "−$formatted" else formatted
    }

    fun formatLimitSubtitle(limit: CashLimit?): String {
        if (limit == null) return ""
        val dateText = formatShortDate(limit.date)
        return when (limit.by) {
            "lowest_point" -> if (dateText.isNotEmpty()) "lowest $dateText" else "lowest point"
            "this_month" -> if (dateText.isNotEmpty()) "through $dateText" else "this month"
            else -> dateText
        }
    }

    fun formatShortDate(isoDate: String?): String {
        if (isoDate.isNullOrBlank()) return ""
        return runCatching {
            LocalDate.parse(isoDate.trim()).format(shortDateFormatter)
        }.getOrDefault(isoDate)
    }

    fun formatRelativeTime(timestampMillis: Long, nowMillis: Long = System.currentTimeMillis()): String {
        if (timestampMillis <= 0L) return "never"
        val deltaSec = ((nowMillis - timestampMillis) / 1000L).coerceAtLeast(0L)
        return when {
            deltaSec < 60L -> "just now"
            deltaSec < 3600L -> "${deltaSec / 60L}m ago"
            deltaSec < 86_400L -> "${deltaSec / 3600L}h ago"
            else -> "${deltaSec / 86_400L}d ago"
        }
    }

    fun parseHouseholdIds(raw: String): List<Long> {
        return raw.split(",", " ", ";")
            .map { it.trim() }
            .filter { it.isNotEmpty() }
            .mapNotNull { it.toLongOrNull() }
            .filter { it > 0L }
            .distinct()
    }
}
