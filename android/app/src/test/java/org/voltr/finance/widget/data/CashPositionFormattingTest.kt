package org.voltr.finance.widget.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class CashPositionFormattingTest {

    @Test
    fun formatsPositiveNegativeAndCompactMoney() {
        assertEquals("$1,245.50", CashFormatters.formatMoney("1245.50"))
        assertEquals("−$84.20", CashFormatters.formatMoney("-84.20"))
        assertEquals("$12.4k", CashFormatters.formatMoney("12400.00", compact = true))
        assertEquals("—", CashFormatters.formatMoney(null))
        assertTrue(CashFormatters.isNegative("-0.01"))
        assertFalse(CashFormatters.isNegative("0.00"))
    }

    @Test
    fun buildsPositionUrlWithMultipleHouseholds() {
        val url = CashPositionApi.buildPositionUrl(
            baseUrl = "https://finance-api.nautilus.voltr.org/",
            userId = 2L,
            householdIds = listOf(1L, 3L),
        )
        assertEquals(
            "https://finance-api.nautilus.voltr.org/v1/cash/position?userId=2&householdId=1&householdId=3",
            url,
        )
    }

    @Test
    fun parsesHouseholdIdListsCleanly() {
        assertEquals(listOf(1L, 2L, 5L), CashFormatters.parseHouseholdIds("1, 2, 2, -1, abc, 5"))
        assertEquals(emptyList<Long>(), CashFormatters.parseHouseholdIds("  "))
    }

    @Test
    fun deserializesOkAndNeedsUpdateResponses() {
        val okJson = """
            {
              "status": "ok",
              "today": "2027-01-02",
              "horizon": "2027-01-31",
              "freeToSpend": "1245.50",
              "unbudgetedCash": "1645.50",
              "budgetLeft": "412.00",
              "limit": {
                "by": "lowest_point",
                "date": "2027-01-14",
                "thisMonth": "1400.00",
                "lowestPoint": "1245.50",
                "lowestOn": "2027-01-14",
                "from": "2027-01-05"
              },
              "totals": {
                "chequing": "3420.00",
                "cards": "680.25"
              },
              "reasons": [],
              "warnings": [{"code": "stale_account", "message": "Visa balance is 2 days old"}]
            }
        """.trimIndent()
        val ok = CashPositionApi.defaultJson.decodeFromString<CashPositionResponse>(okJson)
        assertTrue(ok.isOk)
        assertEquals("1245.50", ok.freeToSpend)
        assertEquals("lowest Jan 14", CashFormatters.formatLimitSubtitle(ok.limit))
        assertEquals(1, ok.warnings.size)

        val staleJson = """
            {
              "status": "needs_update",
              "today": "2027-01-02",
              "freeToSpend": null,
              "reasons": [{"code": "stale_transactions", "message": "Transactions are 4 days old"}],
              "warnings": []
            }
        """.trimIndent()
        val stale = CashPositionApi.defaultJson.decodeFromString<CashPositionResponse>(staleJson)
        assertTrue(stale.isNeedsUpdate)
        assertNull(stale.freeToSpend)
        assertEquals("Transactions are 4 days old", stale.reasons.first().message)
    }

    @Test
    fun formatsRelativeTime() {
        val now = 1_700_000_000_000L
        assertEquals("just now", CashFormatters.formatRelativeTime(now - 20_000L, now))
        assertEquals("5m ago", CashFormatters.formatRelativeTime(now - 5 * 60_000L, now))
        assertEquals("2h ago", CashFormatters.formatRelativeTime(now - 2 * 3_600_000L, now))
        assertEquals("never", CashFormatters.formatRelativeTime(0L, now))
    }
}
