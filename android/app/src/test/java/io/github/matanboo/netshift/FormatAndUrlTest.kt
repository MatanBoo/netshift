package io.github.matanboo.netshift

import io.github.matanboo.netshift.logic.Formatters
import io.github.matanboo.netshift.logic.UrlNormalizer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class FormatAndUrlTest {
    @Test
    fun normalizeAddsHttpAndStripsSlash() {
        assertEquals("http://192.168.1.106:8085", UrlNormalizer.normalize("192.168.1.106:8085/"))
        assertEquals("http://debianserver.tail5c878b.ts.net:8085", UrlNormalizer.normalize("http://debianserver.tail5c878b.ts.net:8085/"))
        assertTrue(UrlNormalizer.isPlausible("http://10.0.0.2:8085"))
    }

    @Test
    fun bytesMatchDashboardUnits() {
        assertEquals("1 KB", Formatters.bytes(1024))
        assertEquals("1.5 MB", Formatters.bytes((1.5 * 1024 * 1024).toLong()))
        assertEquals("2.00 GB", Formatters.bytes(2L * 1024 * 1024 * 1024))
    }

    @Test
    fun historyClockFromNanosecondTimestamps() {
        assertEquals("19:31:34", Formatters.whenShort("2026-12-24T19:31:34.556327962Z"))
    }

    @Test
    fun latencyLabelKeepsUnitOnTheSameLine() {
        val iface = io.github.matanboo.netshift.data.InterfaceStatus(
            name = "eth0",
            role = "primary",
            state = "up",
            lossPct = 0.0,
            avgLatency = "6ms",
            currentLatency = "6ms",
            currentLatencyMs = 6.0,
            linkUp = true,
            address = "",
            gateway = "",
            rxBytes = 0,
            txBytes = 0,
            totalBytes = 0,
            cellular = false,
            priority = 1,
        )
        assertEquals("6\u00A0ms", Formatters.latencyLabel(iface))
        assertEquals("—", Formatters.latencyLabel(null))
    }

    @Test
    fun ltrIsolatesMetricValuesWithoutChangingDashes() {
        assertEquals("\u20668 ms\u2069", Formatters.ltr("8 ms"))
        assertEquals("\u206634.03 GB\u2069", Formatters.ltr("34.03 GB"))
        assertEquals("—", Formatters.ltr("—"))
        assertEquals("", Formatters.ltr(""))
        assertEquals("1 KB", Formatters.bytes(1024))
    }
}
