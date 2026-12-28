package io.github.matanboo.netshift.data

import java.net.Inet4Address
import java.net.NetworkInterface

object LocalNet {
    fun ipv4Addresses(): List<String> {
        val out = mutableListOf<String>()
        val ifaces = NetworkInterface.getNetworkInterfaces() ?: return out
        for (iface in ifaces) {
            if (!iface.isUp || iface.isLoopback) continue
            for (addr in iface.inetAddresses) {
                if (addr is Inet4Address && !addr.isLoopbackAddress) {
                    val host = addr.hostAddress ?: continue
                    if (host.startsWith("169.254.")) continue
                    out += host
                }
            }
        }
        return out.distinct()
    }
}
