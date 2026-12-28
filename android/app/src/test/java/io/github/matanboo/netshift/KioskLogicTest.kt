package io.github.matanboo.netshift

import io.github.matanboo.netshift.data.ApiException
import io.github.matanboo.netshift.logic.ConnectProblem
import io.github.matanboo.netshift.logic.ConnectionErrors
import io.github.matanboo.netshift.logic.NightSchedule
import io.github.matanboo.netshift.logic.SubnetScan
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.net.ConnectException
import java.net.SocketTimeoutException

class KioskLogicTest {
    @Test
    fun nightWindowWrapsMidnight() {
        assertTrue(NightSchedule.inWindow(23, 22, 7))
        assertTrue(NightSchedule.inWindow(3, 22, 7))
        assertFalse(NightSchedule.inWindow(12, 22, 7))
        assertTrue(NightSchedule.inWindow(10, 9, 17))
        assertFalse(NightSchedule.inWindow(18, 9, 17))
    }

    @Test
    fun dimYieldsToTapAndAlerts() {
        assertTrue(
            NightSchedule.shouldDim(false, true, 23, 22, 7, 0, 1000, false),
        )
        assertFalse(
            NightSchedule.shouldDim(false, true, 23, 22, 7, 5000, 1000, false),
        )
        assertFalse(
            NightSchedule.shouldDim(true, false, 12, 22, 7, 0, 1000, true),
        )
    }

    @Test
    fun classifiesConnectionFailures() {
        assertEquals(ConnectProblem.AUTH, ConnectionErrors.classify(ApiException(401, "nope")))
        assertEquals(ConnectProblem.TIMEOUT, ConnectionErrors.classify(SocketTimeoutException("timeout")))
        assertEquals(ConnectProblem.REFUSED, ConnectionErrors.classify(ConnectException("Connection refused")))
    }

    @Test
    fun subnetScanSkipsOwnAddressAndKeepsPort() {
        val urls = SubnetScan.candidateUrls(listOf("192.168.42.129"), extraUrls = listOf("http://10.0.0.5:8085"))
        assertEquals("http://10.0.0.5:8085", urls.first())
        assertTrue(urls.contains("http://192.168.42.1:8085"))
        assertFalse(urls.contains("http://192.168.42.129:8085"))
    }
}
