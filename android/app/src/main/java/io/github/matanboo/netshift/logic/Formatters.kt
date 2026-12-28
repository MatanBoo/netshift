package io.github.matanboo.netshift.logic

import io.github.matanboo.netshift.data.InterfaceStatus
import java.util.Locale

object Formatters {
    fun bytes(n: Long): String {
        val value = if (n < 0) 0.0 else n.toDouble()
        val gb = 1024.0 * 1024.0 * 1024.0
        val mb = 1024.0 * 1024.0
        val kb = 1024.0
        return when {
            value >= gb -> String.format(Locale.US, "%.2f GB", value / gb)
            value >= mb -> String.format(Locale.US, "%.1f MB", value / mb)
            value >= kb -> String.format(Locale.US, "%.0f KB", value / kb)
            else -> "${n.coerceAtLeast(0)} B"
        }
    }

    fun latency(iface: InterfaceStatus?): String {
        if (iface == null) return "—"
        if (iface.currentLatency.isNotBlank()) {
            return iface.currentLatency.removeSuffix("ms").let { raw ->
                val num = raw.toDoubleOrNull()
                if (num != null) String.format(Locale.US, "%.0f", num) else raw
            }
        }
        if (iface.currentLatencyMs > 0.0) {
            return String.format(Locale.US, "%.0f", iface.currentLatencyMs)
        }
        return "—"
    }

    fun latencyLabel(iface: InterfaceStatus?): String {
        val value = latency(iface)
        return if (value == "—") value else "$value\u00A0ms"
    }

    fun loss(pct: Double): String = String.format(Locale.US, "%.1f%%", pct)

    fun whenShort(iso: String): String {
        if (iso.isBlank()) return "—"
        val clock = iso.substringAfter('T', "")
        if (clock.length >= 8) return clock.take(8)
        return iso
    }

    fun ltr(value: String): String {
        if (value.isBlank() || value == "—" || value == "-") return value
        return "\u2066$value\u2069"
    }
}
