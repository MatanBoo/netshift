package io.github.matanboo.netshift

import io.github.matanboo.netshift.data.CellularSaverStatus
import io.github.matanboo.netshift.data.DataCapStatus
import io.github.matanboo.netshift.data.HeroTone
import io.github.matanboo.netshift.data.InterfaceStatus
import io.github.matanboo.netshift.data.StatusSnapshot
import io.github.matanboo.netshift.logic.HeroHealth
import org.junit.Assert.assertEquals
import org.junit.Test

class HeroHealthTest {
    @Test
    fun unreachableIsRed() {
        assertEquals(HeroTone.RED, HeroHealth.tone(false, sample(active = "eth0", role = "primary", state = "up")))
    }

    @Test
    fun healthyPrimaryIsGreen() {
        assertEquals(HeroTone.GREEN, HeroHealth.tone(true, sample(active = "eth0", role = "primary", state = "up")))
    }

    @Test
    fun backupFailoverIsAmber() {
        assertEquals(HeroTone.AMBER, HeroHealth.tone(true, sample(active = "usb0", role = "backup", state = "up")))
    }

    @Test
    fun degradedActiveIsRed() {
        assertEquals(HeroTone.RED, HeroHealth.tone(true, sample(active = "eth0", role = "primary", state = "degraded")))
    }

    @Test
    fun allDownIsRed() {
        val status = sample(active = "eth0", role = "primary", state = "down").copy(
            interfaces = listOf(
                iface("eth0", "primary", "down", 1),
                iface("usb0", "backup", "down", 2, cellular = true),
            ),
        )
        assertEquals(HeroTone.RED, HeroHealth.tone(true, status))
    }

    private fun sample(
        active: String,
        role: String,
        state: String,
    ): StatusSnapshot {
        val ifaces = listOf(
            iface("eth0", "primary", if (active == "eth0") state else "up", 1),
            iface("usb0", "backup", if (active == "usb0") state else "up", 2, cellular = true),
        )
        return StatusSnapshot(
            mode = "auto",
            active = active,
            activeRole = role,
            uptime = "1h",
            lastSwitch = null,
            interfaces = ifaces,
            cellularSaver = CellularSaverStatus(true, listOf("usb0")),
            dataCap = DataCapStatus(false, false, 0.0, 0, 0, emptyList()),
            authEnabled = false,
        )
    }

    private fun iface(
        name: String,
        role: String,
        state: String,
        priority: Int,
        cellular: Boolean = false,
    ) = InterfaceStatus(
        name = name,
        role = role,
        state = state,
        lossPct = 0.0,
        avgLatency = "10ms",
        currentLatency = "10ms",
        currentLatencyMs = 10.0,
        linkUp = state != "down",
        address = "",
        gateway = "",
        rxBytes = 0,
        txBytes = 0,
        totalBytes = 0,
        cellular = cellular,
        priority = priority,
    )
}
