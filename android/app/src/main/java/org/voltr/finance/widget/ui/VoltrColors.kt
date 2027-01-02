package org.voltr.finance.widget.ui

import androidx.compose.ui.graphics.Color
import androidx.glance.unit.ColorProvider

/**
 * Catppuccin Mocha design tokens matching Voltr Finance's web UI
 * (internal/webui/assets/input.css).
 */
object VoltrColors {
    val Bg = Color(0xFF181825)
    val Surface = Color(0xFF1E1E2E)
    val Raised = Color(0xFF2A2B3D)
    val Hover = Color(0xFF313244)
    val Line = Color(0xFF313244)

    val Fg = Color(0xFFCDD6F4)
    val Muted = Color(0xFFA6ADC8)
    val Subtle = Color(0xFF7F849C)

    val Accent = Color(0xFFBD93F9)
    val OnAccent = Color(0xFF11111B)

    val Success = Color(0xFFA6E3A1)
    val Warning = Color(0xFFF9E2AF)
    val Problem = Color(0xFFF38BA8)

    object Glance {
        val Bg = ColorProvider(VoltrColors.Bg)
        val Surface = ColorProvider(VoltrColors.Surface)
        val Raised = ColorProvider(VoltrColors.Raised)
        val Line = ColorProvider(VoltrColors.Line)
        val Fg = ColorProvider(VoltrColors.Fg)
        val Muted = ColorProvider(VoltrColors.Muted)
        val Subtle = ColorProvider(VoltrColors.Subtle)
        val Accent = ColorProvider(VoltrColors.Accent)
        val OnAccent = ColorProvider(VoltrColors.OnAccent)
        val Success = ColorProvider(VoltrColors.Success)
        val Warning = ColorProvider(VoltrColors.Warning)
        val Problem = ColorProvider(VoltrColors.Problem)
    }
}
