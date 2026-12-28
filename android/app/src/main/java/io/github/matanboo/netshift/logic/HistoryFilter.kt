package io.github.matanboo.netshift.logic

import io.github.matanboo.netshift.data.HistoryEvent

object HistoryFilter {
    fun apply(events: List<HistoryEvent>, query: String, mode: String): List<HistoryEvent> {
        val q = query.trim().lowercase()
        val m = mode.trim().lowercase()
        return events.filter { ev ->
            val modeOk = m.isBlank() || m == "all" || ev.mode.equals(m, ignoreCase = true) ||
                (m == "failover" && ev.reason.contains("fail", ignoreCase = true) && !ev.reason.contains("back", ignoreCase = true)) ||
                (m == "failback" && (ev.reason.contains("failback", ignoreCase = true) || ev.reason.contains("recover", ignoreCase = true)))
            val text = listOf(ev.from, ev.to, ev.reason, ev.mode, ev.time).joinToString(" ").lowercase()
            modeOk && (q.isBlank() || text.contains(q))
        }
    }
}
