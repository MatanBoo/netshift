package io.github.matanboo.netshift

import io.github.matanboo.netshift.data.ApiPaths
import io.github.matanboo.netshift.data.HistoryEvent
import io.github.matanboo.netshift.data.JsonParsers
import io.github.matanboo.netshift.data.OptionalApi
import io.github.matanboo.netshift.data.SseParser
import io.github.matanboo.netshift.data.ApiException
import io.github.matanboo.netshift.logic.CommandBodies
import io.github.matanboo.netshift.logic.HistoryFilter
import io.github.matanboo.netshift.logic.ScreenLogic
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ParitySyncTest {
    @Test
    fun parseFullStatusIncludesWebUiControls() {
        val raw = """
            {
              "mode":"manual",
              "active":"wlan0",
              "active_role":"standby",
              "uptime":"2h",
              "auto_dhcp":false,
              "web_language":"de",
              "trust_usb_tether":true,
              "interfaces":[{"name":"eth0","role":"primary","state":"down","priority":1,"rx_bytes":10,"tx_bytes":5}],
              "cellular_saver":{"enabled":true,"interfaces":["usb0"],"interval_seconds":60},
              "data_cap":{"enabled":true,"limit_value":20,"limit_unit":"GB","action":"pause_failover","used_percent":40},
              "thresholds":{"latency_threshold_ms":90,"packet_loss_threshold":8,"probe_interval":"1s","cooldown":"10s","recovery_window":"20s"},
              "profile":{"current":"gaming","presets":[{"name":"gaming","latency_threshold_ms":80,"packet_loss_threshold":5,"probe_interval":"1s","cooldown":"10s","recovery_window":"20s"}]},
              "load_balance":{"mode":"auto","allow_metered":true,"overflow_mbps":25,"weights":{"eth0":2,"wlan0":1},"splitting":true},
              "vpn":{"mode":"protect","interfaces":[{"name":"wg0","kind":"wireguard","up":true}]},
              "dns":{"mode":"auto","backend":"resolved","servers":["1.1.1.1"],"healthy":true},
              "conntrack":{"mode":"auto","available":true,"detected_bridges":["docker0"]},
              "ipv6":{"mode":"auto","available":true},
              "rp_filter":{"mode":"auto","healthy":true},
              "recovery":{"enabled":true,"after":"30s","cooldown":"120s","scope":"usb","max_attempts":5},
              "network_manager":{"mode":"auto","detected":true,"detected_managers":["NetworkManager"]},
              "hooks":{"enabled":true,"on_failover":"logger hi","timeout":"15s"},
              "speedtest":{"running":false,"results":{"eth0":{"interface":"eth0","download_mbps":90.5,"upload_mbps":20,"ping_ms":12}}},
              "integrations":{"prometheus_enabled":true,"prometheus_url":"/metrics"},
              "config_apply":{"pending":true,"remaining_seconds":42.2,"timeout_seconds":60,"config_path":"/etc/netshift/config.yaml"},
              "failover_test":{"running":true,"remaining_seconds":9},
              "auth":{"enabled":true}
            }
        """.trimIndent()
        val status = JsonParsers.parseStatus(raw)
        assertEquals("manual", status.mode)
        assertFalse(status.autoDhcp)
        assertEquals("de", status.webLanguage)
        assertTrue(status.trustUsbTether)
        assertEquals(60, status.cellularSaver.intervalSeconds)
        assertEquals("pause_failover", status.dataCap.action)
        assertEquals(90.0, status.thresholds.latencyThresholdMs, 0.01)
        assertEquals("gaming", status.profile.current)
        assertEquals("auto", status.loadBalance.mode)
        assertEquals(2, status.loadBalance.weights["eth0"])
        assertEquals("protect", status.vpn.mode)
        assertEquals("wg0", status.vpn.interfaces.first().name)
        assertEquals("resolved", status.dns.backend)
        assertTrue(status.conntrack.detectedBridges.contains("docker0"))
        assertTrue(status.recovery.enabled)
        assertEquals("logger hi", status.hooks.onFailover)
        assertEquals(90.5, status.speedtest.results["eth0"]!!.downloadMbps, 0.01)
        assertTrue(status.failoverTest.running)
        assertTrue(status.authEnabled)
        assertTrue(status.configApply.pending)
        assertEquals(42.2, status.configApply.remainingSeconds, 0.01)
        assertEquals("/etc/netshift/config.yaml", status.configApply.configPath)
    }

    @Test
    fun parseSseSnapshotAndHistory() {
        val raw = """
            {"status":{"mode":"auto","active":"eth0","interfaces":[]},"history":[
              {"time":"2026-12-24T10:00:00Z","from":"eth0","to":"usb0","reason":"down","mode":"auto"},
              {"time":"2026-12-24T11:00:00Z","from":"usb0","to":"eth0","reason":"failback","mode":"auto"}
            ]}
        """.trimIndent()
        val snap = JsonParsers.parseLiveSnapshot(raw)
        assertEquals("eth0", snap.status.active)
        assertEquals("usb0", snap.history.first().from)
    }

    @Test
    fun parseNotificationsDoctorAndMetrics() {
        val notify = JsonParsers.parseNotifications(
            """{"enabled":true,"events":{"failover":true,"failback":false},"discord":{"enabled":true,"webhook_url_set":true},"telegram":{"enabled":false,"chat_id":"1"}}""",
        )
        assertTrue(notify.enabled)
        assertFalse(notify.events.failback)
        assertTrue(notify.channels.first { it.name == "discord" }.secretSet)

        val doctor = JsonParsers.parseDoctor(
            """{"ok":false,"passed":3,"warned":1,"failed":1,"checks":[{"id":"wan","name":"WAN","status":"FAIL","detail":"down"}]}""",
        )
        assertEquals(1, doctor.failed)
        assertEquals("WAN", doctor.checks.first().name)

        val metrics = JsonParsers.parseMetrics(
            """{"range":"24h","interval":"1m","interfaces":[{"name":"eth0","points":[{"avg_latency_ms":12.5,"loss_pct":0.2,"samples":4}]}]}""",
        )
        assertEquals("eth0", metrics.interfaces.first().name)
        assertEquals(12.5, metrics.interfaces.first().points.first().avgLatencyMs, 0.01)
    }

    @Test
    fun sseParserEmitsSnapshotEvents() {
        val parser = SseParser()
        assertEquals(null, parser.push("event: snapshot"))
        assertEquals(null, parser.push("data: {\"status\":{}}"))
        val event = parser.push("")
        assertEquals("snapshot", event!!.event)
        assertTrue(event.data.contains("status"))
        assertEquals(null, parser.push(": ping"))
    }

    @Test
    fun commandBodiesMatchDaemonApi() {
        assertEquals("usb0", JSONObject(CommandBodies.switchTo("usb0")).getString("target"))
        assertTrue(JSONObject(CommandBodies.enabled(true)).getBoolean("enabled"))
        assertEquals("protect", JSONObject(CommandBodies.mode("protect")).getString("mode"))
        val balance = JSONObject(CommandBodies.loadBalance("on", false, 40.0, 80.0, 30, mapOf("eth0" to 2)))
        assertEquals("on", balance.getString("mode"))
        assertEquals(2, balance.getJSONObject("weights").getInt("eth0"))
        val th = JSONObject(CommandBodies.thresholds(150.0, 20.0, "2s", "30s", "60s"))
        assertEquals("2s", th.getString("probe_interval"))
        assertEquals("/api/v1/switch", ApiPaths.SWITCH)
        assertEquals("/api/v1/trust-usb", ApiPaths.TRUST_USB)
        assertEquals("/api/v1/health", ApiPaths.HEALTH_API)
        val auth = JsonParsers.parseAuthStatus(
            """{"required":true,"authenticated":true,"usb_trusted":true,"trust_usb_tether":true}""",
        )
        assertTrue(auth.required)
        assertTrue(auth.authenticated)
        assertTrue(auth.usbTrusted)
        assertTrue(auth.trustUsbTether)
        assertEquals("/api/v1/events", ApiPaths.EVENTS)
        assertEquals("/api/v1/metrics?range=7d", ApiPaths.metrics("7d"))
        assertEquals("/api/v1/history?limit=20", ApiPaths.history(20))
        assertEquals("/api/v1/config/apply", ApiPaths.CONFIG_APPLY)
        assertEquals("/api/v1/support-bundle", ApiPaths.SUPPORT_BUNDLE)
        val apply = JSONObject(CommandBodies.configApply("mode: auto\n", true))
        assertTrue(apply.getBoolean("confirm"))
        assertEquals("60s", apply.getString("timeout"))
        assertEquals("mode: auto\n", apply.getString("yaml"))
        val doc = JsonParsers.parseConfigDocument("""{"path":"/etc/netshift/config.yaml","yaml":"mode: auto"}""")
        assertEquals("mode: auto", doc.yaml)
        val events = JSONObject(CommandBodies.notifyEvents(failover = false, linkUp = true))
        assertFalse(events.getJSONObject("events").getBoolean("failover"))
        assertTrue(events.getJSONObject("events").getBoolean("link_up"))
        val discord = JSONObject(CommandBodies.notifyChannel("discord", true, mapOf("webhook_url" to "https://example.test/hook")))
        assertEquals("https://example.test/hook", discord.getJSONObject("discord").getString("webhook_url"))
        val hook = JSONObject(CommandBodies.notifyChannel("webhook", true, mapOf("url" to "https://example.test", "headers" to "Authorization: Bearer x")))
        assertEquals("Bearer x", hook.getJSONObject("webhook").getJSONObject("headers").getString("Authorization"))
    }

    @Test
    fun optionalEndpointsAndHistoryFilter() {
        assertTrue(OptionalApi.isUnsupported(ApiException(404, "missing")))
        assertFalse(OptionalApi.isUnsupported(ApiException(500, "boom")))
        val events = listOf(
            HistoryEvent("t1", "eth0", "usb0", "primary down", "auto"),
            HistoryEvent("t2", "usb0", "eth0", "failback", "auto"),
            HistoryEvent("t3", "eth0", "wlan0", "manual", "manual"),
        )
        assertEquals(1, HistoryFilter.apply(events, "wlan0", "all").size)
        assertEquals(1, HistoryFilter.apply(events, "", "manual").size)
        assertEquals(listOf("b", "a", "c"), ScreenLogic.movePriority(listOf("a", "b", "c"), 1, -1))
    }
}
