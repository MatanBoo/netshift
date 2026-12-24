package io.github.matanboo.netshift.data

import org.json.JSONArray
import org.json.JSONObject

object JsonParsers {
    fun parseStatus(raw: String): StatusSnapshot {
        val obj = JSONObject(raw)
        val ifaces = mutableListOf<InterfaceStatus>()
        val arr = obj.optJSONArray("interfaces") ?: JSONArray()
        for (i in 0 until arr.length()) {
            ifaces += parseInterface(arr.getJSONObject(i), i)
        }
        val ordered = ifaces.sortedWith(
            compareBy<InterfaceStatus> { if (it.priority > 0) it.priority else Int.MAX_VALUE }
                .thenBy { ifaces.indexOf(it) },
        )
        val capObj = obj.optJSONObject("data_cap")
        val saverObj = obj.optJSONObject("cellular_saver")
        val lastObj = obj.optJSONObject("last_switch")
        val authObj = obj.optJSONObject("auth")
        return StatusSnapshot(
            mode = obj.optString("mode", "auto"),
            active = obj.optString("active", ""),
            activeRole = obj.optString("active_role", ""),
            uptime = obj.optString("uptime", ""),
            lastSwitch = lastObj?.let {
                LastSwitch(
                    time = it.optString("time"),
                    from = it.optString("from"),
                    to = it.optString("to"),
                    reason = it.optString("reason"),
                    mode = it.optString("mode"),
                )
            },
            interfaces = ordered,
            cellularSaver = CellularSaverStatus(
                enabled = saverObj?.optBoolean("enabled") ?: obj.optBoolean("eco_standby"),
                interfaces = stringList(saverObj?.optJSONArray("interfaces")),
            ),
            dataCap = DataCapStatus(
                enabled = capObj?.optBoolean("enabled") ?: false,
                reached = capObj?.optBoolean("reached") ?: false,
                usedPercent = capObj?.optDouble("used_percent") ?: 0.0,
                usedBytes = capObj?.optLong("used_bytes") ?: 0L,
                limitBytes = capObj?.optLong("limit_bytes") ?: 0L,
                interfaces = stringList(capObj?.optJSONArray("interfaces")),
            ),
            authEnabled = authObj?.optBoolean("enabled") ?: obj.optBoolean("web_auth"),
        )
    }

    fun parseHistory(raw: String): List<HistoryEvent> {
        val obj = JSONObject(raw)
        val arr = obj.optJSONArray("events") ?: JSONArray()
        val out = mutableListOf<HistoryEvent>()
        for (i in 0 until arr.length()) {
            val ev = arr.optJSONObject(i) ?: continue
            out += HistoryEvent(
                time = ev.optString("time"),
                from = ev.optString("from"),
                to = ev.optString("to"),
                reason = ev.optString("reason"),
                mode = ev.optString("mode"),
            )
        }
        return out.asReversed()
    }

    fun parseAuthStatus(raw: String): AuthStatus {
        val obj = JSONObject(raw)
        return AuthStatus(
            required = obj.optBoolean("required"),
            authenticated = obj.optBoolean("authenticated"),
        )
    }

    fun parseError(raw: String): String {
        return try {
            JSONObject(raw).optString("error").ifBlank { raw.trim() }
        } catch (_: Exception) {
            raw.trim()
        }
    }

    private fun parseInterface(obj: JSONObject, index: Int): InterfaceStatus {
        val rx = obj.optLong("rx_bytes")
        val tx = obj.optLong("tx_bytes")
        val total = obj.optLong("total_bytes").let { if (it > 0) it else rx + tx }
        return InterfaceStatus(
            name = obj.optString("name"),
            role = obj.optString("role"),
            state = obj.optString("state", "unknown"),
            lossPct = obj.optDouble("loss_pct"),
            avgLatency = obj.optString("avg_latency"),
            currentLatency = obj.optString("current_latency"),
            currentLatencyMs = obj.optDouble("current_latency_ms"),
            linkUp = obj.optBoolean("link_up"),
            address = obj.optString("address"),
            gateway = obj.optString("gateway"),
            rxBytes = rx,
            txBytes = tx,
            totalBytes = total,
            cellular = obj.optBoolean("cellular"),
            priority = obj.optInt("priority").let { if (it > 0) it else index + 1 },
        )
    }

    private fun stringList(arr: JSONArray?): List<String> {
        if (arr == null) return emptyList()
        val out = mutableListOf<String>()
        for (i in 0 until arr.length()) {
            val value = arr.optString(i)
            if (value.isNotBlank()) out += value
        }
        return out
    }
}
