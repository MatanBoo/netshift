package io.github.matanboo.netshift.data

import io.github.matanboo.netshift.logic.UsbLink
import io.github.matanboo.netshift.logic.UsbScan
import java.io.File
import java.net.Inet4Address
import java.net.NetworkInterface
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference

data class UsbDiscovery(
    val url: String,
    val auth: AuthStatus,
)

object UsbDiscover {
    fun usbLinks(): List<UsbLink> {
        val out = mutableListOf<UsbLink>()
        val ifaces = NetworkInterface.getNetworkInterfaces() ?: return out
        for (iface in ifaces) {
            if (!iface.isUp || iface.isLoopback) continue
            if (!UsbScan.isUsbInterface(iface.name ?: continue)) continue
            val addrs = iface.interfaceAddresses ?: continue
            for (ia in addrs) {
                val addr = ia.address
                if (addr is Inet4Address && !addr.isLoopbackAddress) {
                    val host = addr.hostAddress ?: continue
                    if (host.startsWith("169.254.")) continue
                    out += UsbLink(iface.name, host, ia.networkPrefixLength.toInt().coerceIn(1, 32))
                }
            }
        }
        return out
    }

    fun fingerprint(): String = usbLinks().joinToString(",") { "${it.name}:${it.ipv4}/${it.prefixLength}" }

    fun neighbors(links: List<UsbLink> = usbLinks()): List<String> {
        val names = links.map { it.name }.toSet()
        val out = linkedSetOf<String>()
        readFile("/proc/net/arp")?.let { table ->
            if (names.isEmpty()) out += UsbScan.parseArp(table) else names.forEach { out += UsbScan.parseArp(table, it) }
        }
        readIpNeigh()?.let { text ->
            if (names.isEmpty()) out += UsbScan.parseIpNeigh(text) else names.forEach { out += UsbScan.parseIpNeigh(text, it) }
        }
        return out.toList()
    }

    fun discover(password: String = "", timeoutMs: Int = 300): UsbDiscovery? {
        val links = usbLinks()
        if (links.isEmpty()) return null
        val candidates = UsbScan.candidateUrls(links, neighbors(links))
        if (candidates.isEmpty()) return null
        val found = AtomicReference<UsbDiscovery?>(null)
        val pool = Executors.newFixedThreadPool(28)
        try {
            val tasks = candidates.map { url ->
                pool.submit {
                    if (found.get() != null) return@submit
                    val probe = NetshiftClient(
                        { ConnectionConfig(url, password) },
                        connectTimeoutMs = timeoutMs,
                        readTimeoutMs = timeoutMs,
                    )
                    val auth = probe.probeAuth() ?: return@submit
                    found.compareAndSet(null, UsbDiscovery(url, auth))
                }
            }
            val deadline = System.currentTimeMillis() + 2_000
            for (task in tasks) {
                if (found.get() != null) break
                val remain = deadline - System.currentTimeMillis()
                if (remain <= 0) break
                try {
                    task.get(remain, TimeUnit.MILLISECONDS)
                } catch (_: Exception) {
                }
            }
        } finally {
            pool.shutdownNow()
        }
        return found.get()
    }

    private fun readFile(path: String): String? {
        return try {
            val file = File(path)
            if (!file.canRead()) null else file.readText()
        } catch (_: Exception) {
            null
        }
    }

    private fun readIpNeigh(): String? {
        return try {
            val proc = ProcessBuilder("ip", "neigh").redirectErrorStream(true).start()
            val text = proc.inputStream.bufferedReader().readText()
            proc.waitFor()
            text.ifBlank { null }
        } catch (_: Exception) {
            null
        }
    }
}
