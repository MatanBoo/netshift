package io.github.matanboo.netshift.logic

import org.json.JSONArray
import org.json.JSONObject

object CommandBodies {
    fun switchTo(target: String): String = JSONObject().put("target", target).toString()

    fun enabled(value: Boolean): String = JSONObject().put("enabled", value).toString()

    fun mode(value: String): String = JSONObject().put("mode", value).toString()

    fun modeAndAction(mode: String?, action: String?): String {
        val obj = JSONObject()
        if (!mode.isNullOrBlank()) obj.put("mode", mode)
        if (!action.isNullOrBlank()) obj.put("action", action)
        return obj.toString()
    }

    fun ecoStandby(enabled: Boolean?, interfaces: List<String>?, intervalSeconds: Int?): String {
        val obj = JSONObject()
        if (enabled != null) obj.put("enabled", enabled)
        if (interfaces != null) obj.put("interfaces", JSONArray(interfaces))
        if (intervalSeconds != null) obj.put("interval_seconds", intervalSeconds)
        return obj.toString()
    }

    fun dataCap(
        enabled: Boolean?,
        limitValue: Double?,
        limitUnit: String?,
        interfaces: List<String>?,
        action: String?,
        override: Boolean?,
    ): String {
        val obj = JSONObject()
        if (enabled != null) obj.put("enabled", enabled)
        if (limitValue != null) obj.put("limit_value", limitValue)
        if (limitUnit != null) obj.put("limit_unit", limitUnit)
        if (interfaces != null) obj.put("interfaces", JSONArray(interfaces))
        if (action != null) obj.put("action", action)
        if (override != null) obj.put("override", override)
        return obj.toString()
    }

    fun thresholds(
        latencyMs: Double?,
        lossPct: Double?,
        interval: String?,
        cooldown: String?,
        recovery: String?,
    ): String {
        val obj = JSONObject()
        if (latencyMs != null) obj.put("latency_threshold_ms", latencyMs)
        if (lossPct != null) obj.put("packet_loss_threshold", lossPct)
        if (interval != null) obj.put("probe_interval", interval)
        if (cooldown != null) obj.put("cooldown", cooldown)
        if (recovery != null) obj.put("recovery_window", recovery)
        return obj.toString()
    }

    fun profile(name: String): String = JSONObject().put("profile", name).toString()

    fun loadBalance(
        mode: String?,
        allowMetered: Boolean?,
        overflowMbps: Double?,
        overflowLatencyMs: Double?,
        cooldownSec: Int?,
        weights: Map<String, Int>?,
    ): String {
        val obj = JSONObject()
        if (mode != null) obj.put("mode", mode)
        if (allowMetered != null) obj.put("allow_metered", allowMetered)
        if (overflowMbps != null) obj.put("overflow_mbps", overflowMbps)
        if (overflowLatencyMs != null) obj.put("overflow_latency_ms", overflowLatencyMs)
        if (cooldownSec != null) obj.put("cooldown_sec", cooldownSec)
        if (weights != null) {
            val w = JSONObject()
            weights.forEach { (k, v) -> w.put(k, v) }
            obj.put("weights", w)
        }
        return obj.toString()
    }

    fun recovery(
        enabled: Boolean?,
        after: String?,
        cooldown: String?,
        scope: String?,
        maxAttempts: Int?,
        hookCommand: String?,
        trigger: String?,
    ): String {
        val obj = JSONObject()
        if (enabled != null) obj.put("enabled", enabled)
        if (after != null) obj.put("after", after)
        if (cooldown != null) obj.put("cooldown", cooldown)
        if (scope != null) obj.put("scope", scope)
        if (maxAttempts != null) obj.put("max_attempts", maxAttempts)
        if (hookCommand != null) obj.put("hook_command", hookCommand)
        if (!trigger.isNullOrBlank()) obj.put("trigger", trigger)
        return obj.toString()
    }

    fun hooks(
        enabled: Boolean?,
        onFailover: String?,
        onFailback: String?,
        onDegraded: String?,
        timeout: String?,
        test: String?,
    ): String {
        val obj = JSONObject()
        if (enabled != null) obj.put("enabled", enabled)
        if (onFailover != null) obj.put("on_failover", onFailover)
        if (onFailback != null) obj.put("on_failback", onFailback)
        if (onDegraded != null) obj.put("on_degraded", onDegraded)
        if (timeout != null) obj.put("timeout", timeout)
        if (!test.isNullOrBlank()) obj.put("test", test)
        return obj.toString()
    }

    fun reorder(interfaces: List<String>): String =
        JSONObject().put("interfaces", JSONArray(interfaces)).toString()

    fun speedtest(iface: String): String = JSONObject().put("interface", iface).toString()

    fun failoverTest(seconds: Int): String = JSONObject().put("duration_seconds", seconds).toString()

    fun language(code: String): String = JSONObject().put("language", code).toString()

    fun auth(action: String, password: String, current: String): String {
        return JSONObject()
            .put("action", action)
            .put("password", password)
            .put("current_password", current)
            .toString()
    }

    fun notifyMaster(enabled: Boolean): String = JSONObject().put("enabled", enabled).toString()

    fun notifyChannelEnabled(channel: String, enabled: Boolean): String {
        return JSONObject().put(channel, JSONObject().put("enabled", enabled)).toString()
    }

    fun notifyTest(channel: String): String = JSONObject().put("channel", channel).toString()

    fun notifyEvents(
        failover: Boolean? = null,
        failback: Boolean? = null,
        manual: Boolean? = null,
        linkDown: Boolean? = null,
        linkUp: Boolean? = null,
    ): String {
        val events = JSONObject()
        if (failover != null) events.put("failover", failover)
        if (failback != null) events.put("failback", failback)
        if (manual != null) events.put("manual", manual)
        if (linkDown != null) events.put("link_down", linkDown)
        if (linkUp != null) events.put("link_up", linkUp)
        return JSONObject().put("events", events).toString()
    }

    fun notifyChannel(channel: String, enabled: Boolean, fields: Map<String, String>): String {
        val body = JSONObject().put("enabled", enabled)
        fields.forEach { (key, value) ->
            if (key == "headers") {
                val headers = JSONObject()
                value.lineSequence().forEach { line ->
                    val trimmed = line.trim()
                    if (trimmed.isNotEmpty()) {
                        val name = trimmed.substringBefore(':').trim()
                        val headerValue = trimmed.substringAfter(':', "").trim()
                        if (name.isNotBlank()) headers.put(name, headerValue)
                    }
                }
                body.put("headers", headers)
            } else if (key == "port" || key == "priority" && channel == "gotify") {
                body.put(key, value.toIntOrNull() ?: value)
            } else if (value.isNotBlank()) {
                body.put(key, value)
            }
        }
        return JSONObject().put(channel, body).toString()
    }

    fun yaml(text: String): String = JSONObject().put("yaml", text).toString()

    fun configApply(yaml: String, safe: Boolean): String {
        return JSONObject()
            .put("yaml", yaml)
            .put("confirm", safe)
            .put("timeout", "60s")
            .toString()
    }
}
