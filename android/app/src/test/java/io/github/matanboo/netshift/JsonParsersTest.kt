package io.github.matanboo.netshift

import io.github.matanboo.netshift.data.JsonParsers
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class JsonParsersTest {
    @Test
    fun parseStatusOrdersByPriorityAndReadsUsage() {
        val raw = """
            {
              "mode": "auto",
              "active": "usb0",
              "active_role": "backup",
              "uptime": "3h2m",
              "interfaces": [
                {"name":"usb0","role":"backup","state":"up","loss_pct":1.5,"current_latency_ms":42.2,"rx_bytes":2048,"tx_bytes":1024,"total_bytes":3072,"cellular":true,"priority":3},
                {"name":"eth0","role":"primary","state":"down","loss_pct":100,"priority":1},
                {"name":"wlan0","role":"standby","state":"up","loss_pct":0.2,"current_latency":"18ms","priority":2}
              ],
              "cellular_saver": {"enabled": true, "interfaces": ["usb0"]},
              "data_cap": {"enabled": true, "reached": false, "used_percent": 12.5, "interfaces": ["usb0"]},
              "auth": {"enabled": true}
            }
        """.trimIndent()
        val status = JsonParsers.parseStatus(raw)
        assertEquals(listOf("eth0", "wlan0", "usb0"), status.interfaces.map { it.name })
        assertEquals("usb0", status.active)
        assertEquals(3072, status.interfaces.last().totalBytes)
        assertTrue(status.cellularSaver.enabled)
        assertTrue(status.dataCap.enabled)
        assertTrue(status.authEnabled)
    }

    @Test
    fun parseHistoryNewestFirst() {
        val raw = """
            {"events":[
              {"time":"2026-12-24T10:00:00Z","from":"eth0","to":"usb0","reason":"primary down","mode":"auto"},
              {"time":"2026-12-24T11:00:00Z","from":"usb0","to":"eth0","reason":"failback","mode":"auto"}
            ]}
        """.trimIndent()
        val events = JsonParsers.parseHistory(raw)
        assertEquals("usb0", events.first().from)
        assertEquals("eth0", events.first().to)
    }

    @Test
    fun parseAuthStatus() {
        val auth = JsonParsers.parseAuthStatus("""{"required":true,"authenticated":false}""")
        assertTrue(auth.required)
        assertEquals(false, auth.authenticated)
    }
}
