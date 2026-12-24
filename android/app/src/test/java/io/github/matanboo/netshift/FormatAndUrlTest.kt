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
}
