package io.github.matanboo.netshift.logic

data class UsbLink(
    val name: String,
    val ipv4: String,
    val prefixLength: Int,
)

object UsbScan {
    fun isUsbInterface(name: String): Boolean {
        val n = name.trim().lowercase()
        if (n.isEmpty() || n == "lo") return false
        return n.startsWith("rndis") ||
            n.startsWith("usb") ||
            n.startsWith("ncm") ||
            n.startsWith("eth")
    }

    fun parseArp(table: String, iface: String? = null): List<String> {
        val out = linkedSetOf<String>()
        table.lineSequence().drop(1).forEach { line ->
            val parts = line.trim().split(Regex("\\s+"))
            if (parts.size < 6) return@forEach
            val ip = parts[0]
            val device = parts[5]
            val flags = parts[2]
            if (iface != null && device != iface) return@forEach
            if (flags == "0x0") return@forEach
            if (ip.count { it == '.' } == 3) out += ip
        }
        return out.toList()
    }

    fun parseIpNeigh(text: String, iface: String? = null): List<String> {
        val out = linkedSetOf<String>()
        text.lineSequence().forEach { line ->
            val parts = line.trim().split(Regex("\\s+"))
            if (parts.isEmpty()) return@forEach
            val ip = parts[0]
            if (ip.count { it == '.' } != 3) return@forEach
            if (iface != null && !line.contains(" $iface ") && !line.endsWith(" $iface") && !line.contains("dev $iface")) {
                return@forEach
            }
            out += ip
        }
        return out.toList()
    }

    fun candidateUrls(
        links: List<UsbLink>,
        neighbors: List<String> = emptyList(),
        port: Int = 8085,
    ): List<String> {
        val out = linkedSetOf<String>()
        for (link in links) {
            val self = ipv4ToInt(link.ipv4) ?: continue
            val prefix = link.prefixLength.coerceIn(1, 32)
            val mask = if (prefix == 32) -1 else (-1 shl (32 - prefix))
            val network = self and mask
            val broadcast = network or mask.inv()
            val ordered = linkedSetOf<Int>()
            neighbors.mapNotNull { ipv4ToInt(it) }.forEach { ordered += it }
            val last = link.ipv4.substringAfterLast('.').toIntOrNull() ?: 0
            listOf(1, 2, last - 1, last + 1, 129, 173, 175, 254).forEach { host ->
                if (host in 1..254) {
                    val parts = link.ipv4.split('.')
                    if (parts.size == 4) {
                        ordered += ipv4ToInt("${parts[0]}.${parts[1]}.${parts[2]}.$host") ?: return@forEach
                    }
                }
            }
            if (prefix >= 24) {
                val base = link.ipv4.split('.').take(3).joinToString(".")
                for (host in 1..254) {
                    ipv4ToInt("$base.$host")?.let { ordered += it }
                }
            } else {
                var addr = network + 1
                while (addr < broadcast && ordered.size < 512) {
                    ordered += addr
                    addr++
                }
            }
            for (addr in ordered) {
                if (addr == self) continue
                if (addr <= network || addr >= broadcast) continue
                out += "http://${intToIpv4(addr)}:$port"
            }
        }
        return out.toList()
    }

    fun ipv4ToInt(ip: String): Int? {
        val parts = ip.split('.')
        if (parts.size != 4) return null
        var out = 0
        for (part in parts) {
            val n = part.toIntOrNull() ?: return null
            if (n !in 0..255) return null
            out = (out shl 8) or n
        }
        return out
    }

    fun intToIpv4(value: Int): String {
        return listOf(
            (value ushr 24) and 0xff,
            (value ushr 16) and 0xff,
            (value ushr 8) and 0xff,
            value and 0xff,
        ).joinToString(".")
    }
}

object UsbAutoConnect {
    enum class Next { DASHBOARD, PASSWORD, SETUP }

    fun nextStep(required: Boolean, authenticated: Boolean, usbTrusted: Boolean, password: String): Next {
        if (!required || authenticated || usbTrusted) return Next.DASHBOARD
        if (password.isNotBlank()) return Next.DASHBOARD
        return Next.PASSWORD
    }
}
