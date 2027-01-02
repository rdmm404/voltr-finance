package org.voltr.finance.widget.widget

import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.compose.runtime.Composable
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.glance.GlanceId
import androidx.glance.GlanceModifier
import androidx.glance.Image
import androidx.glance.ImageProvider
import androidx.glance.LocalSize
import androidx.glance.action.Action
import androidx.glance.action.ActionParameters
import androidx.glance.action.actionStartActivity
import androidx.glance.action.clickable
import androidx.glance.appwidget.GlanceAppWidget
import androidx.glance.appwidget.SizeMode
import androidx.glance.appwidget.action.ActionCallback
import androidx.glance.appwidget.action.actionRunCallback
import androidx.glance.appwidget.action.actionStartActivity
import androidx.glance.appwidget.cornerRadius
import androidx.glance.appwidget.provideContent
import androidx.glance.background
import androidx.glance.layout.Alignment
import androidx.glance.layout.Box
import androidx.glance.layout.Column
import androidx.glance.layout.ColumnScope
import androidx.glance.layout.Row
import androidx.glance.layout.Spacer
import androidx.glance.layout.fillMaxHeight
import androidx.glance.layout.fillMaxSize
import androidx.glance.layout.fillMaxWidth
import androidx.glance.layout.height
import androidx.glance.layout.padding
import androidx.glance.layout.size
import androidx.glance.layout.width
import androidx.glance.text.FontFamily
import androidx.glance.text.FontWeight
import androidx.glance.text.Text
import androidx.glance.text.TextStyle
import org.voltr.finance.widget.R
import org.voltr.finance.widget.data.CachedCashSnapshot
import org.voltr.finance.widget.data.CashFormatters
import org.voltr.finance.widget.data.CashPositionResponse
import org.voltr.finance.widget.data.CashPositionRepository
import org.voltr.finance.widget.data.WidgetConfig
import org.voltr.finance.widget.data.WidgetStorage
import org.voltr.finance.widget.ui.MainActivity
import org.voltr.finance.widget.ui.VoltrColors

class CashPositionWidget : GlanceAppWidget() {

    override val sizeMode: SizeMode = SizeMode.Responsive(
        setOf(SIZE_2x1, SIZE_3x1, SIZE_4x1, SIZE_2x2, SIZE_3x2, SIZE_4x2),
    )

    override suspend fun provideGlance(context: Context, id: GlanceId) {
        val storage = WidgetStorage(context)
        val config = storage.loadConfig()
        val snapshot = storage.loadSnapshot()

        provideContent {
            val size = LocalSize.current
            val isSingleRow = size.height < SIZE_2x2.height
            val layout = when {
                isSingleRow && size.width >= SIZE_4x1.width -> WidgetLayout.BAR_4x1
                isSingleRow && size.width >= SIZE_3x1.width -> WidgetLayout.BAR_3x1
                isSingleRow -> WidgetLayout.SLIM_2x1
                size.width >= SIZE_4x2.width -> WidgetLayout.WIDE_4x2
                size.width >= SIZE_3x2.width -> WidgetLayout.CARD_3x2
                else -> WidgetLayout.SQUARE_2x2
            }
            WidgetContent(
                config = config,
                snapshot = snapshot,
                layout = layout,
            )
        }
    }

    @Composable
    private fun WidgetContent(
        config: WidgetConfig,
        snapshot: CachedCashSnapshot,
        layout: WidgetLayout,
    ) {
        val openAction = buildOpenAction(config)
        val isSingleRow = layout == WidgetLayout.SLIM_2x1 ||
            layout == WidgetLayout.BAR_3x1 ||
            layout == WidgetLayout.BAR_4x1

        // Outer 1dp border (#313244) wrapping flat Catppuccin surface (#1E1E2E)
        Box(
            modifier = GlanceModifier
                .fillMaxSize()
                .background(VoltrColors.Glance.Line)
                .cornerRadius(4.dp)
                .padding(1.dp)
                .clickable(openAction),
        ) {
            Column(
                modifier = GlanceModifier
                    .fillMaxSize()
                    .background(VoltrColors.Glance.Surface)
                    .cornerRadius(3.dp)
                    .padding(
                        horizontal = if (isSingleRow) 10.dp else 10.dp,
                        vertical = if (isSingleRow) 6.dp else 8.dp,
                    ),
                verticalAlignment = Alignment.Vertical.Top,
            ) {
                if (!config.isConfigured) {
                    UnconfiguredContent()
                } else if (layout == WidgetLayout.BAR_3x1 || layout == WidgetLayout.BAR_4x1) {
                    SingleRowBarContent(snapshot = snapshot, isFourWide = layout == WidgetLayout.BAR_4x1)
                } else {
                    StackedContent(snapshot = snapshot, layout = layout)
                }
            }
        }
    }

    @Composable
    private fun UnconfiguredContent() {
        Text(
            text = "VOLTR CASH",
            style = TextStyle(
                color = VoltrColors.Glance.Muted,
                fontSize = 10.sp,
                fontWeight = FontWeight.Bold,
                fontFamily = FontFamily.Monospace,
            ),
        )
        Spacer(modifier = GlanceModifier.height(4.dp))
        Text(
            text = "Tap to connect",
            style = TextStyle(
                color = VoltrColors.Glance.Accent,
                fontSize = 14.sp,
                fontWeight = FontWeight.Bold,
                fontFamily = FontFamily.Monospace,
            ),
        )
    }

    /**
     * Single-row wide bars (3×1 and 4×1): hero on the left, compact stacked or
     * split breakdown on the right, refresh icon tucked in top-right.
     */
    @Composable
    private fun SingleRowBarContent(
        snapshot: CachedCashSnapshot,
        isFourWide: Boolean,
    ) {
        val state = deriveState(snapshot)
        Row(
            modifier = GlanceModifier.fillMaxSize(),
            verticalAlignment = Alignment.Vertical.CenterVertically,
        ) {
            // Left: status + hero + footer note
            Column(
                modifier = GlanceModifier.defaultWeight().fillMaxHeight(),
                verticalAlignment = Alignment.Vertical.CenterVertically,
            ) {
                Row(verticalAlignment = Alignment.Vertical.CenterVertically) {
                    Text(
                        text = "●",
                        style = TextStyle(color = state.statusColor, fontSize = 8.sp, fontFamily = FontFamily.Monospace),
                    )
                    Spacer(modifier = GlanceModifier.width(4.dp))
                    Text(
                        text = if (isFourWide && state.limitText.isNotEmpty() && !state.isNeedsUpdate) {
                            "FREE · ${state.limitText}"
                        } else {
                            "FREE TO SPEND"
                        },
                        style = TextStyle(
                            color = VoltrColors.Glance.Muted,
                            fontSize = 9.sp,
                            fontWeight = FontWeight.Bold,
                            fontFamily = FontFamily.Monospace,
                        ),
                        maxLines = 1,
                    )
                }
                Text(
                    text = CashFormatters.formatMoney(state.freeRaw, compact = false),
                    style = TextStyle(
                        color = state.amountColor,
                        fontSize = if (isFourWide) 22.sp else 20.sp,
                        fontWeight = FontWeight.Bold,
                        fontFamily = FontFamily.Monospace,
                    ),
                    maxLines = 1,
                )
                val sub = state.compactFooter(showFullWarning = false)
                Text(
                    text = if (sub.isNotEmpty()) "$sub · ${state.updatedLabel}" else state.updatedLabel,
                    style = TextStyle(
                        color = if (sub.isNotEmpty()) state.footerColor else VoltrColors.Glance.Subtle,
                        fontSize = 9.sp,
                        fontFamily = FontFamily.Monospace,
                    ),
                    maxLines = 1,
                )
            }

            if (state.displayPos?.totals != null) {
                Spacer(modifier = GlanceModifier.width(8.dp))
                Box(
                    modifier = GlanceModifier
                        .width(1.dp)
                        .fillMaxHeight()
                        .background(VoltrColors.Glance.Line),
                ) {}
                Spacer(modifier = GlanceModifier.width(8.dp))

                Column(
                    modifier = GlanceModifier.width(if (isFourWide) 128.dp else 104.dp).fillMaxHeight(),
                    verticalAlignment = Alignment.Vertical.CenterVertically,
                ) {
                    StackedMetricRow(
                        label = "CHQ",
                        value = CashFormatters.formatMoney(state.displayPos.totals.chequing, compact = !isFourWide),
                        negative = CashFormatters.isNegative(state.displayPos.totals.chequing),
                        dimmed = state.isNeedsUpdate,
                        valueSize = 11.sp,
                        modifier = GlanceModifier.fillMaxWidth(),
                    )
                    StackedMetricRow(
                        label = if (isFourWide) "CARDS" else "CRD",
                        value = CashFormatters.formatMoney(state.displayPos.totals.cards, compact = !isFourWide),
                        negative = false,
                        dimmed = state.isNeedsUpdate,
                        valueSize = 11.sp,
                        modifier = GlanceModifier.fillMaxWidth(),
                    )
                    StackedMetricRow(
                        label = if (isFourWide) "BUDGET" else "BDG",
                        value = CashFormatters.formatMoney(state.displayPos.budgetLeft, compact = !isFourWide),
                        negative = CashFormatters.isNegative(state.displayPos.budgetLeft),
                        dimmed = state.isNeedsUpdate,
                        valueSize = 11.sp,
                        modifier = GlanceModifier.fillMaxWidth(),
                    )
                }
            }

            Spacer(modifier = GlanceModifier.width(4.dp))
            Box(
                modifier = GlanceModifier
                    .size(22.dp)
                    .clickable(actionRunCallback<RefreshCashAction>()),
                contentAlignment = Alignment.Center,
            ) {
                Image(
                    provider = ImageProvider(R.drawable.ic_refresh),
                    contentDescription = "Refresh cash position",
                    modifier = GlanceModifier.size(14.dp),
                )
            }
        }
    }

    /**
     * Vertical stacked layouts: 2×1 slim, 2×2 square, 3×2 card, 4×2 wide.
     */
    @Composable
    private fun ColumnScope.StackedContent(
        snapshot: CachedCashSnapshot,
        layout: WidgetLayout,
    ) {
        val state = deriveState(snapshot)
        val isSlim = layout == WidgetLayout.SLIM_2x1
        val isWideOrCard = layout == WidgetLayout.CARD_3x2 || layout == WidgetLayout.WIDE_4x2

        // Header row: status dot + FREE TO SPEND + refresh icon
        Row(
            modifier = GlanceModifier.fillMaxWidth(),
            verticalAlignment = Alignment.Vertical.CenterVertically,
        ) {
            Text(
                text = "●",
                style = TextStyle(
                    color = state.statusColor,
                    fontSize = 8.sp,
                    fontFamily = FontFamily.Monospace,
                ),
            )
            Spacer(modifier = GlanceModifier.width(4.dp))
            Text(
                text = "FREE TO SPEND",
                style = TextStyle(
                    color = VoltrColors.Glance.Muted,
                    fontSize = 9.sp,
                    fontWeight = FontWeight.Bold,
                    fontFamily = FontFamily.Monospace,
                ),
                maxLines = 1,
            )
            if (isWideOrCard && state.limitText.isNotEmpty() && !state.isNeedsUpdate) {
                Spacer(modifier = GlanceModifier.width(6.dp))
                Text(
                    text = "· ${state.limitText}",
                    style = TextStyle(
                        color = VoltrColors.Glance.Subtle,
                        fontSize = 9.sp,
                        fontFamily = FontFamily.Monospace,
                    ),
                    maxLines = 1,
                )
            }
            Spacer(modifier = GlanceModifier.defaultWeight())
            Box(
                modifier = GlanceModifier
                    .size(20.dp)
                    .clickable(actionRunCallback<RefreshCashAction>()),
                contentAlignment = Alignment.Center,
            ) {
                Image(
                    provider = ImageProvider(R.drawable.ic_refresh),
                    contentDescription = "Refresh cash position",
                    modifier = GlanceModifier.size(14.dp),
                )
            }
        }

        // Hero number (1 of 4)
        Row(
            modifier = GlanceModifier
                .fillMaxWidth()
                .padding(top = 2.dp, bottom = if (isSlim) 0.dp else 8.dp),
            verticalAlignment = Alignment.Vertical.Bottom,
        ) {
            Text(
                text = CashFormatters.formatMoney(state.freeRaw, compact = false),
                style = TextStyle(
                    color = state.amountColor,
                    fontSize = when (layout) {
                        WidgetLayout.SLIM_2x1 -> 22.sp
                        WidgetLayout.SQUARE_2x2 -> 24.sp
                        WidgetLayout.CARD_3x2 -> 26.sp
                        WidgetLayout.WIDE_4x2 -> 28.sp
                        else -> 22.sp
                    },
                    fontWeight = FontWeight.Bold,
                    fontFamily = FontFamily.Monospace,
                ),
                maxLines = 1,
            )
            if (layout == WidgetLayout.WIDE_4x2 && state.isNeedsUpdate) {
                Spacer(modifier = GlanceModifier.width(8.dp))
                Text(
                    text = "NEEDS UPDATE",
                    style = TextStyle(
                        color = VoltrColors.Glance.Problem,
                        fontSize = 10.sp,
                        fontWeight = FontWeight.Bold,
                        fontFamily = FontFamily.Monospace,
                    ),
                    maxLines = 1,
                )
            }
        }

        // Stacked breakdown rows (2, 3, 4 of 4) evenly distributed across height
        if (!isSlim && state.displayPos?.totals != null) {
            Box(
                modifier = GlanceModifier
                    .fillMaxWidth()
                    .height(1.dp)
                    .background(VoltrColors.Glance.Line),
            ) {}

            val valueSize = when (layout) {
                WidgetLayout.WIDE_4x2 -> 15.sp
                WidgetLayout.CARD_3x2 -> 15.sp
                else -> 14.sp
            }
            Column(
                modifier = GlanceModifier
                    .fillMaxWidth()
                    .defaultWeight(),
            ) {
                StackedMetricRow(
                    label = if (isWideOrCard) "CHEQUING" else "CHQ",
                    value = CashFormatters.formatMoney(state.displayPos.totals.chequing),
                    negative = CashFormatters.isNegative(state.displayPos.totals.chequing),
                    dimmed = state.isNeedsUpdate,
                    valueSize = valueSize,
                    modifier = GlanceModifier.fillMaxWidth().defaultWeight(),
                )
                Box(
                    modifier = GlanceModifier
                        .fillMaxWidth()
                        .height(1.dp)
                        .background(VoltrColors.Glance.Line),
                ) {}
                StackedMetricRow(
                    label = if (isWideOrCard) "CARDS OWED" else "CARDS",
                    value = CashFormatters.formatMoney(state.displayPos.totals.cards),
                    negative = false,
                    dimmed = state.isNeedsUpdate,
                    valueSize = valueSize,
                    modifier = GlanceModifier.fillMaxWidth().defaultWeight(),
                )
                Box(
                    modifier = GlanceModifier
                        .fillMaxWidth()
                        .height(1.dp)
                        .background(VoltrColors.Glance.Line),
                ) {}
                StackedMetricRow(
                    label = if (isWideOrCard) "BUDGET LEFT" else "BUDGET",
                    value = CashFormatters.formatMoney(state.displayPos.budgetLeft),
                    negative = CashFormatters.isNegative(state.displayPos.budgetLeft),
                    dimmed = state.isNeedsUpdate,
                    valueSize = valueSize,
                    modifier = GlanceModifier.fillMaxWidth().defaultWeight(),
                )
            }

            Box(
                modifier = GlanceModifier
                    .fillMaxWidth()
                    .height(1.dp)
                    .background(VoltrColors.Glance.Line),
            ) {}
        } else {
            Spacer(modifier = GlanceModifier.defaultWeight())
        }

        val footerMessage = state.compactFooter(showFullWarning = layout == WidgetLayout.WIDE_4x2)
        Row(
            modifier = GlanceModifier
                .fillMaxWidth()
                .padding(top = if (isSlim) 2.dp else 6.dp),
            verticalAlignment = Alignment.Vertical.CenterVertically,
        ) {
            if (footerMessage.isNotEmpty()) {
                Text(
                    text = footerMessage,
                    style = TextStyle(
                        color = state.footerColor,
                        fontSize = 9.sp,
                        fontFamily = FontFamily.Monospace,
                    ),
                    maxLines = 1,
                    modifier = GlanceModifier.defaultWeight(),
                )
                Spacer(modifier = GlanceModifier.width(4.dp))
            } else {
                Spacer(modifier = GlanceModifier.defaultWeight())
            }
            Text(
                text = state.updatedLabel,
                style = TextStyle(
                    color = VoltrColors.Glance.Subtle,
                    fontSize = 9.sp,
                    fontFamily = FontFamily.Monospace,
                ),
                maxLines = 1,
            )
        }
    }

    @Composable
    private fun StackedMetricRow(
        label: String,
        value: String,
        negative: Boolean,
        dimmed: Boolean,
        valueSize: TextUnit,
        modifier: GlanceModifier = GlanceModifier,
    ) {
        val valueColor = when {
            dimmed -> VoltrColors.Glance.Muted
            negative -> VoltrColors.Glance.Problem
            else -> VoltrColors.Glance.Fg
        }
        Row(
            modifier = modifier,
            verticalAlignment = Alignment.Vertical.CenterVertically,
        ) {
            Text(
                text = label,
                style = TextStyle(
                    color = VoltrColors.Glance.Subtle,
                    fontSize = 10.sp,
                    fontFamily = FontFamily.Monospace,
                ),
                maxLines = 1,
            )
            Spacer(modifier = GlanceModifier.defaultWeight())
            Text(
                text = value,
                style = TextStyle(
                    color = valueColor,
                    fontSize = valueSize,
                    fontWeight = FontWeight.Bold,
                    fontFamily = FontFamily.Monospace,
                ),
                maxLines = 1,
            )
        }
    }

    private data class DerivedWidgetState(
        val current: CashPositionResponse?,
        val displayPos: CashPositionResponse?,
        val isNeedsUpdate: Boolean,
        val freeRaw: String?,
        val limitText: String,
        val statusColor: androidx.glance.unit.ColorProvider,
        val amountColor: androidx.glance.unit.ColorProvider,
        val footerColor: androidx.glance.unit.ColorProvider,
        val updatedLabel: String,
        val hasWarnings: Boolean,
        val hasError: Boolean,
    ) {
        fun compactFooter(showFullWarning: Boolean): String = when {
            isNeedsUpdate -> {
                if (showFullWarning) {
                    current?.reasons?.firstOrNull()?.message?.takeIf { it.isNotBlank() } ?: "Needs update"
                } else {
                    "needs update"
                }
            }
            hasWarnings -> {
                val count = current?.warnings?.size ?: 0
                val first = current?.warnings?.firstOrNull()?.message.orEmpty()
                if (showFullWarning && first.isNotBlank()) {
                    "⚠ $first"
                } else {
                    "⚠ $count ${if (count == 1) "note" else "notes"}"
                }
            }
            hasError -> "offline"
            else -> ""
        }
    }

    private fun deriveState(snapshot: CachedCashSnapshot): DerivedWidgetState {
        val current = snapshot.position
        val displayPos = when {
            current != null && current.isOk -> current
            snapshot.lastKnownOkPosition != null -> snapshot.lastKnownOkPosition
            else -> current
        }
        val isNeedsUpdate = current?.isNeedsUpdate == true
        val freeRaw = displayPos?.freeToSpend
        val isNegative = CashFormatters.isNegative(freeRaw)
        val hasWarnings = current?.warnings?.isNotEmpty() == true
        val hasError = !snapshot.lastError.isNullOrBlank()

        val statusColor = when {
            isNeedsUpdate || isNegative -> VoltrColors.Glance.Problem
            hasWarnings || hasError -> VoltrColors.Glance.Warning
            displayPos?.isOk == true -> VoltrColors.Glance.Success
            else -> VoltrColors.Glance.Subtle
        }
        val amountColor = when {
            isNeedsUpdate -> VoltrColors.Glance.Muted
            isNegative -> VoltrColors.Glance.Problem
            else -> VoltrColors.Glance.Fg
        }
        val footerColor = when {
            isNeedsUpdate -> VoltrColors.Glance.Problem
            hasWarnings || hasError -> VoltrColors.Glance.Warning
            else -> VoltrColors.Glance.Subtle
        }
        val updatedLabel = if (snapshot.fetchedAtMillis > 0L) {
            CashFormatters.formatRelativeTime(snapshot.fetchedAtMillis)
        } else {
            "tap ↻"
        }

        return DerivedWidgetState(
            current = current,
            displayPos = displayPos,
            isNeedsUpdate = isNeedsUpdate,
            freeRaw = freeRaw,
            limitText = CashFormatters.formatLimitSubtitle(displayPos?.limit),
            statusColor = statusColor,
            amountColor = amountColor,
            footerColor = footerColor,
            updatedLabel = updatedLabel,
            hasWarnings = hasWarnings,
            hasError = hasError,
        )
    }

    private fun buildOpenAction(config: WidgetConfig): Action {
        if (!config.isConfigured || config.dashboardUrl.isBlank()) {
            return actionStartActivity<MainActivity>()
        }
        val intent = Intent(Intent.ACTION_VIEW, Uri.parse(config.dashboardUrl.trim())).apply {
            flags = Intent.FLAG_ACTIVITY_NEW_TASK
        }
        return actionStartActivity(intent)
    }

    private enum class WidgetLayout {
        SLIM_2x1,
        BAR_3x1,
        BAR_4x1,
        SQUARE_2x2,
        CARD_3x2,
        WIDE_4x2,
    }

    companion object {
        private val SIZE_2x1 = DpSize(120.dp, 50.dp)
        private val SIZE_3x1 = DpSize(210.dp, 50.dp)
        private val SIZE_4x1 = DpSize(290.dp, 50.dp)
        private val SIZE_2x2 = DpSize(120.dp, 120.dp)
        private val SIZE_3x2 = DpSize(210.dp, 120.dp)
        private val SIZE_4x2 = DpSize(290.dp, 120.dp)
    }
}

class RefreshCashAction : ActionCallback {
    override suspend fun onAction(
        context: Context,
        glanceId: GlanceId,
        parameters: ActionParameters,
    ) {
        CashPositionRepository(context).refresh(updateWidgets = true)
    }
}
