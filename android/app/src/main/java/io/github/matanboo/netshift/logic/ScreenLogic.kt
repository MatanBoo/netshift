package io.github.matanboo.netshift.logic

import io.github.matanboo.netshift.data.FeatureSupport
import io.github.matanboo.netshift.data.StatusSnapshot

enum class AppTab { DASHBOARD, LINKS, NETWORK, EVENTS, SETTINGS }

object ScreenLogic {
    fun visibleTabs(): List<AppTab> = AppTab.entries

    fun showLoadBalance(status: StatusSnapshot?, support: FeatureSupport): Boolean {
        if (!support.balance) return false
        return status?.loadBalance != null
    }

    fun showVpn(support: FeatureSupport): Boolean = support.vpn

    fun unsupportedLabel(supported: Boolean, fallback: String): String {
        return if (supported) fallback else "unsupported"
    }

    fun movePriority(names: List<String>, index: Int, delta: Int): List<String> {
        if (index !in names.indices) return names
        val target = (index + delta).coerceIn(0, names.lastIndex)
        if (target == index) return names
        val copy = names.toMutableList()
        val item = copy.removeAt(index)
        copy.add(target, item)
        return copy
    }
}
