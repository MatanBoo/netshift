package io.github.matanboo.netshift

import io.github.matanboo.netshift.logic.UsbAutoConnect
import io.github.matanboo.netshift.logic.UsbLink
import io.github.matanboo.netshift.logic.UsbScan
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class UsbScanTest {
    @Test
    fun detectsUsbInterfaceNames() {
        assertTrue(UsbScan.isUsbInterface("rndis0"))
        assertTrue(UsbScan.isUsbInterface("usb0"))
        assertTrue(UsbScan.isUsbInterface("ncm0"))
        assertTrue(UsbScan.isUsbInterface("eth0"))
        assertFalse(UsbScan.isUsbInterface("wlan0"))
        assertFalse(UsbScan.isUsbInterface("rmnet0"))
    }

    @Test
    fun prefersNeighborsAndLikelyUsbPeersOnSlash24() {
        val urls = UsbScan.candidateUrls(
            links = listOf(UsbLink("rndis0", "192.168.42.129", 24)),
            neighbors = listOf("192.168.42.173"),
        )
        assertEquals("http://192.168.42.173:8085", urls.first())
        assertTrue(urls.contains("http://192.168.42.1:8085"))
        assertFalse(urls.contains("http://192.168.42.129:8085"))
        assertEquals(253, urls.size)
    }

    @Test
    fun parsesArpNeighborsForUsbInterface() {
        val table = """
            IP address       HW type     Flags       HW address            Mask     Device
            192.168.42.173   0x1         0x2         aa:bb:cc:dd:ee:ff     *        rndis0
            192.168.1.1      0x1         0x2         11:22:33:44:55:66     *        wlan0
        """.trimIndent()
        assertEquals(listOf("192.168.42.173"), UsbScan.parseArp(table, "rndis0"))
    }

    @Test
    fun autoConnectSkipsPasswordWhenUsbTrusted() {
        assertEquals(
            UsbAutoConnect.Next.DASHBOARD,
            UsbAutoConnect.nextStep(required = true, authenticated = true, usbTrusted = true, password = ""),
        )
        assertEquals(
            UsbAutoConnect.Next.PASSWORD,
            UsbAutoConnect.nextStep(required = true, authenticated = false, usbTrusted = false, password = ""),
        )
        assertEquals(
            UsbAutoConnect.Next.DASHBOARD,
            UsbAutoConnect.nextStep(required = false, authenticated = true, usbTrusted = false, password = ""),
        )
    }
}
