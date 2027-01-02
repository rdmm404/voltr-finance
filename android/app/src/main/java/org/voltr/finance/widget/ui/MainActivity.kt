package org.voltr.finance.widget.ui

import android.appwidget.AppWidgetManager
import android.content.ComponentName
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.launch
import org.voltr.finance.widget.data.CachedCashSnapshot
import org.voltr.finance.widget.data.CashFormatters
import org.voltr.finance.widget.data.CashPositionRepository
import org.voltr.finance.widget.data.WidgetConfig
import org.voltr.finance.widget.widget.CashPositionWidgetReceiver
import org.voltr.finance.widget.worker.CashRefreshWorker

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val repository = CashPositionRepository(applicationContext)
        setContent {
            Surface(
                modifier = Modifier.fillMaxSize(),
                color = VoltrColors.Bg,
            ) {
                VoltrCashScreen(repository = repository)
            }
        }
    }
}

private val SharpShape = RoundedCornerShape(2.dp)

@Composable
private fun VoltrCashScreen(repository: CashPositionRepository) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val initialConfig = remember { repository.loadConfig() }

    var apiBaseUrl by remember { mutableStateOf(initialConfig.apiBaseUrl) }
    var dashboardUrl by remember { mutableStateOf(initialConfig.dashboardUrl) }
    var apiKey by remember { mutableStateOf(initialConfig.apiKey) }
    var showApiKey by remember { mutableStateOf(false) }
    var userIdText by remember { mutableStateOf(initialConfig.userId?.toString().orEmpty()) }
    var householdIdsText by remember { mutableStateOf(initialConfig.householdIds.joinToString(", ")) }
    var refreshInterval by remember { mutableLongStateOf(initialConfig.refreshIntervalMinutes) }

    var snapshot by remember { mutableStateOf(repository.loadSnapshot()) }
    var isRefreshing by remember { mutableStateOf(false) }
    var statusBanner by remember { mutableStateOf<Pair<String, Color>?>(null) }

    val canPinWidget = remember {
        AppWidgetManager.getInstance(context).isRequestPinAppWidgetSupported
    }

    fun buildConfig(): WidgetConfig = WidgetConfig(
        apiBaseUrl = apiBaseUrl.trim(),
        dashboardUrl = dashboardUrl.trim(),
        apiKey = apiKey.trim(),
        userId = userIdText.trim().toLongOrNull(),
        householdIds = CashFormatters.parseHouseholdIds(householdIdsText),
        refreshIntervalMinutes = refreshInterval,
    )

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(VoltrColors.Bg)
            .statusBarsPadding()
            .imePadding()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 15.dp, vertical = 14.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        // Header bar
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column {
                Text(
                    text = "Voltr Cash",
                    color = VoltrColors.Fg,
                    fontSize = 20.sp,
                    fontWeight = FontWeight.Bold,
                    fontFamily = FontFamily.Monospace,
                    letterSpacing = (-0.5).sp,
                )
                Text(
                    text = "Home-screen cash position widget",
                    color = VoltrColors.Muted,
                    fontSize = 12.sp,
                    fontFamily = FontFamily.Monospace,
                )
            }
            if (dashboardUrl.isNotBlank()) {
                OutlinedButton(
                    onClick = {
                        val intent = Intent(Intent.ACTION_VIEW, Uri.parse(dashboardUrl.trim()))
                        context.startActivity(intent)
                    },
                    shape = SharpShape,
                    border = BorderStroke(1.dp, VoltrColors.Line),
                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                ) {
                    Text(
                        text = "Open web",
                        color = VoltrColors.Accent,
                        fontSize = 12.sp,
                        fontFamily = FontFamily.Monospace,
                    )
                }
            }
        }

        // Live preview card
        CashPreviewPanel(
            snapshot = snapshot,
            isRefreshing = isRefreshing,
            onRefresh = {
                scope.launch {
                    isRefreshing = true
                    statusBanner = null
                    val result = repository.refresh(updateWidgets = true)
                    snapshot = result.snapshot
                    statusBanner = if (result.succeeded) {
                        "Synced cash position" to VoltrColors.Success
                    } else {
                        (result.errorMessage ?: "Refresh failed") to VoltrColors.Problem
                    }
                    isRefreshing = false
                }
            },
        )

        statusBanner?.let { (message, color) ->
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(VoltrColors.Surface, SharpShape)
                    .border(1.dp, color, SharpShape)
                    .padding(horizontal = 12.dp, vertical = 8.dp),
            ) {
                Text(
                    text = message,
                    color = color,
                    fontSize = 12.sp,
                    fontFamily = FontFamily.Monospace,
                )
            }
        }

        // Pin widget button
        if (canPinWidget) {
            OutlinedButton(
                onClick = {
                    val manager = AppWidgetManager.getInstance(context)
                    val provider = ComponentName(context, CashPositionWidgetReceiver::class.java)
                    val pinned = manager.requestPinAppWidget(provider, null, null)
                    statusBanner = if (pinned) {
                        "Widget pin dialog opened" to VoltrColors.Success
                    } else {
                        "Launcher declined pin request — add from widget picker" to VoltrColors.Warning
                    }
                },
                modifier = Modifier.fillMaxWidth(),
                shape = SharpShape,
                border = BorderStroke(1.dp, VoltrColors.Accent),
                contentPadding = PaddingValues(vertical = 10.dp),
            ) {
                Text(
                    text = "Add widget to home screen",
                    color = VoltrColors.Accent,
                    fontSize = 13.sp,
                    fontWeight = FontWeight.Bold,
                    fontFamily = FontFamily.Monospace,
                )
            }
        }

        // Settings panel
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .background(VoltrColors.Surface, SharpShape)
                .border(1.dp, VoltrColors.Line, SharpShape)
                .padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text(
                text = "Connection",
                color = VoltrColors.Fg,
                fontSize = 15.sp,
                fontWeight = FontWeight.Bold,
                fontFamily = FontFamily.Monospace,
            )

            MonoTextField(
                label = "API URL",
                value = apiBaseUrl,
                onValueChange = { apiBaseUrl = it },
                placeholder = WidgetConfig.DEFAULT_API_BASE_URL,
            )

            MonoTextField(
                label = "API Key (read-only recommended)",
                value = apiKey,
                onValueChange = { apiKey = it },
                placeholder = "Bearer token",
                isSecret = !showApiKey,
                trailingText = if (showApiKey) "Hide" else "Show",
                onTrailingClick = { showApiKey = !showApiKey },
            )

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                MonoTextField(
                    label = "User ID",
                    value = userIdText,
                    onValueChange = { userIdText = it.filter { ch -> ch.isDigit() } },
                    placeholder = "1",
                    keyboardType = KeyboardType.Number,
                    modifier = Modifier.weight(1f),
                )
                MonoTextField(
                    label = "Household IDs",
                    value = householdIdsText,
                    onValueChange = { householdIdsText = it },
                    placeholder = "1 (optional)",
                    modifier = Modifier.weight(1.4f),
                )
            }

            MonoTextField(
                label = "Dashboard URL (opened on tap)",
                value = dashboardUrl,
                onValueChange = { dashboardUrl = it },
                placeholder = WidgetConfig.DEFAULT_DASHBOARD_URL,
            )

            // Refresh interval selector
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(
                    text = "Background refresh",
                    color = VoltrColors.Muted,
                    fontSize = 11.sp,
                    fontFamily = FontFamily.Monospace,
                )
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    WidgetConfig.ALLOWED_INTERVALS.forEach { minutes ->
                        val selected = refreshInterval == minutes
                        Box(
                            modifier = Modifier
                                .background(
                                    if (selected) VoltrColors.Accent else VoltrColors.Raised,
                                    SharpShape,
                                )
                                .border(
                                    1.dp,
                                    if (selected) VoltrColors.Accent else VoltrColors.Line,
                                    SharpShape,
                                )
                                .clickable { refreshInterval = minutes }
                                .padding(horizontal = 12.dp, vertical = 7.dp),
                        ) {
                            Text(
                                text = "${minutes}m",
                                color = if (selected) VoltrColors.OnAccent else VoltrColors.Fg,
                                fontSize = 12.sp,
                                fontWeight = if (selected) FontWeight.Bold else FontWeight.Normal,
                                fontFamily = FontFamily.Monospace,
                            )
                        }
                    }
                }
            }

            Spacer(modifier = Modifier.height(4.dp))

            Button(
                onClick = {
                    val cfg = buildConfig()
                    if (!cfg.isConfigured) {
                        statusBanner = "Enter API URL, API key, and a valid User ID" to VoltrColors.Warning
                        return@Button
                    }
                    repository.saveConfig(cfg)
                    CashRefreshWorker.schedule(context, cfg.refreshIntervalMinutes)
                    scope.launch {
                        isRefreshing = true
                        statusBanner = null
                        val result = repository.refresh(updateWidgets = true)
                        snapshot = result.snapshot
                        statusBanner = if (result.succeeded) {
                            "Saved & synced (${cfg.refreshIntervalMinutes}m refresh)" to VoltrColors.Success
                        } else {
                            "Saved, but fetch failed: ${result.errorMessage}" to VoltrColors.Problem
                        }
                        isRefreshing = false
                    }
                },
                enabled = !isRefreshing,
                modifier = Modifier.fillMaxWidth(),
                shape = SharpShape,
                colors = ButtonDefaults.buttonColors(
                    containerColor = VoltrColors.Accent,
                    contentColor = VoltrColors.OnAccent,
                    disabledContainerColor = VoltrColors.Hover,
                    disabledContentColor = VoltrColors.Subtle,
                ),
                contentPadding = PaddingValues(vertical = 12.dp),
            ) {
                Text(
                    text = if (isRefreshing) "Testing connection…" else "Save & test connection",
                    fontSize = 13.sp,
                    fontWeight = FontWeight.Bold,
                    fontFamily = FontFamily.Monospace,
                )
            }
        }
    }
}

@Composable
private fun CashPreviewPanel(
    snapshot: CachedCashSnapshot,
    isRefreshing: Boolean,
    onRefresh: () -> Unit,
) {
    val current = snapshot.position
    val displayPos = when {
        current != null && current.isOk -> current
        snapshot.lastKnownOkPosition != null -> snapshot.lastKnownOkPosition
        else -> current
    }
    val isNeedsUpdate = current?.isNeedsUpdate == true
    val freeRaw = displayPos?.freeToSpend
    val isNegative = CashFormatters.isNegative(freeRaw)

    val statusDotColor = when {
        isNeedsUpdate || isNegative -> VoltrColors.Problem
        current?.warnings?.isNotEmpty() == true -> VoltrColors.Warning
        displayPos?.isOk == true -> VoltrColors.Success
        else -> VoltrColors.Subtle
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .background(VoltrColors.Surface, SharpShape)
            .border(1.dp, VoltrColors.Line, SharpShape)
            .padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    text = "●",
                    color = statusDotColor,
                    fontSize = 10.sp,
                    fontFamily = FontFamily.Monospace,
                )
                Spacer(modifier = Modifier.width(6.dp))
                Text(
                    text = "FREE TO SPEND",
                    color = VoltrColors.Muted,
                    fontSize = 11.sp,
                    fontWeight = FontWeight.Bold,
                    fontFamily = FontFamily.Monospace,
                )
            }
            Text(
                text = if (isRefreshing) "refreshing…" else "↻ refresh",
                color = VoltrColors.Accent,
                fontSize = 12.sp,
                fontFamily = FontFamily.Monospace,
                modifier = Modifier.clickable(enabled = !isRefreshing) { onRefresh() },
            )
        }

        Text(
            text = CashFormatters.formatMoney(freeRaw),
            color = when {
                isNeedsUpdate -> VoltrColors.Muted
                isNegative -> VoltrColors.Problem
                else -> VoltrColors.Fg
            },
            fontSize = 30.sp,
            fontWeight = FontWeight.Bold,
            fontFamily = FontFamily.Monospace,
            letterSpacing = (-0.8).sp,
        )

        val limitText = CashFormatters.formatLimitSubtitle(displayPos?.limit)
        if (limitText.isNotEmpty() && !isNeedsUpdate) {
            Text(
                text = limitText,
                color = VoltrColors.Subtle,
                fontSize = 12.sp,
                fontFamily = FontFamily.Monospace,
            )
        }

        if (displayPos?.totals != null) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(VoltrColors.Raised, SharpShape)
                    .padding(horizontal = 10.dp, vertical = 8.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                PreviewStat("CHEQUING", CashFormatters.formatMoney(displayPos.totals.chequing), CashFormatters.isNegative(displayPos.totals.chequing))
                PreviewStat("CARDS OWED", CashFormatters.formatMoney(displayPos.totals.cards), false)
                PreviewStat("BUDGET LEFT", CashFormatters.formatMoney(displayPos.budgetLeft), CashFormatters.isNegative(displayPos.budgetLeft))
            }
        }

        if (isNeedsUpdate) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(VoltrColors.Raised, SharpShape)
                    .border(1.dp, VoltrColors.Problem, SharpShape)
                    .padding(10.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Text(
                    text = "NEEDS UPDATE",
                    color = VoltrColors.Problem,
                    fontSize = 11.sp,
                    fontWeight = FontWeight.Bold,
                    fontFamily = FontFamily.Monospace,
                )
                current?.reasons?.take(3)?.forEach { reason ->
                    Text(
                        text = "• ${reason.message}",
                        color = VoltrColors.Fg,
                        fontSize = 12.sp,
                        fontFamily = FontFamily.Monospace,
                    )
                }
            }
        } else if (current?.warnings?.isNotEmpty() == true) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(VoltrColors.Raised, SharpShape)
                    .border(1.dp, VoltrColors.Warning, SharpShape)
                    .padding(10.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Text(
                    text = "⚠ ${current.warnings.size} ${if (current.warnings.size == 1) "NOTE" else "NOTES"}",
                    color = VoltrColors.Warning,
                    fontSize = 11.sp,
                    fontWeight = FontWeight.Bold,
                    fontFamily = FontFamily.Monospace,
                )
                current.warnings.take(2).forEach { warning ->
                    Text(
                        text = "• ${warning.message}",
                        color = VoltrColors.Muted,
                        fontSize = 12.sp,
                        fontFamily = FontFamily.Monospace,
                    )
                }
            }
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = snapshot.lastError?.let { "offline: $it" } ?: "",
                color = VoltrColors.Warning,
                fontSize = 11.sp,
                fontFamily = FontFamily.Monospace,
                modifier = Modifier.weight(1f),
            )
            Text(
                text = "updated ${CashFormatters.formatRelativeTime(snapshot.fetchedAtMillis)}",
                color = VoltrColors.Subtle,
                fontSize = 11.sp,
                fontFamily = FontFamily.Monospace,
            )
        }
    }
}

@Composable
private fun PreviewStat(label: String, value: String, negative: Boolean) {
    Column {
        Text(
            text = label,
            color = VoltrColors.Subtle,
            fontSize = 10.sp,
            fontFamily = FontFamily.Monospace,
        )
        Text(
            text = value,
            color = if (negative) VoltrColors.Problem else VoltrColors.Fg,
            fontSize = 13.sp,
            fontWeight = FontWeight.Bold,
            fontFamily = FontFamily.Monospace,
        )
    }
}

@Composable
private fun MonoTextField(
    label: String,
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier,
    isSecret: Boolean = false,
    keyboardType: KeyboardType = KeyboardType.Text,
    trailingText: String? = null,
    onTrailingClick: (() -> Unit)? = null,
) {
    Column(modifier = modifier, verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(
            text = label,
            color = VoltrColors.Muted,
            fontSize = 11.sp,
            fontFamily = FontFamily.Monospace,
        )
        OutlinedTextField(
            value = value,
            onValueChange = onValueChange,
            singleLine = true,
            modifier = Modifier.fillMaxWidth(),
            shape = SharpShape,
            textStyle = TextStyle(
                color = VoltrColors.Fg,
                fontSize = 13.sp,
                fontFamily = FontFamily.Monospace,
            ),
            placeholder = {
                Text(
                    text = placeholder,
                    color = VoltrColors.Subtle,
                    fontSize = 13.sp,
                    fontFamily = FontFamily.Monospace,
                )
            },
            visualTransformation = if (isSecret) PasswordVisualTransformation() else VisualTransformation.None,
            keyboardOptions = KeyboardOptions(keyboardType = keyboardType),
            trailingIcon = if (trailingText != null && onTrailingClick != null) {
                {
                    Text(
                        text = trailingText,
                        color = VoltrColors.Accent,
                        fontSize = 11.sp,
                        fontFamily = FontFamily.Monospace,
                        modifier = Modifier
                            .clickable { onTrailingClick() }
                            .padding(horizontal = 8.dp),
                    )
                }
            } else {
                null
            },
            colors = OutlinedTextFieldDefaults.colors(
                focusedBorderColor = VoltrColors.Accent,
                unfocusedBorderColor = VoltrColors.Line,
                focusedContainerColor = VoltrColors.Bg,
                unfocusedContainerColor = VoltrColors.Bg,
                cursorColor = VoltrColors.Accent,
            ),
        )
    }
}
