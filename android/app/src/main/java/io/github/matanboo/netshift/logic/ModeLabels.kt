package io.github.matanboo.netshift.logic

import io.github.matanboo.netshift.i18n.Strings

object ModeLabels {
    fun control(strings: Strings, mode: String): String = when (mode.lowercase()) {
        "auto" -> strings.t("auto")
        "off" -> strings.t("off")
        "protect" -> strings.t("vpnProtect")
        "on" -> strings.t("on")
        "enabled" -> strings.t("nmEnabled")
        "disabled" -> strings.t("nmDisabled")
        else -> mode.ifBlank { strings.t("unknown") }
    }

    fun event(strings: Strings, mode: String): String = when (mode.lowercase()) {
        "auto" -> strings.t("auto")
        "manual" -> strings.t("manual")
        "test" -> strings.t("testMode")
        "off" -> strings.t("off")
        "on" -> strings.t("on")
        else -> mode.ifBlank { strings.t("unknown") }
    }

    fun balance(strings: Strings, mode: String, splitting: Boolean): String {
        val base = when (mode.lowercase()) {
            "auto" -> strings.t("balanceAuto")
            "on" -> strings.t("balanceOn")
            else -> strings.t("balanceOff")
        }
        return if (splitting) base + strings.t("balanceSplitting") else base
    }
}
