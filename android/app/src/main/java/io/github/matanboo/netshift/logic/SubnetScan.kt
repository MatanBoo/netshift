package io.github.matanboo.netshift.logic

object SubnetScan {
    fun candidateUrls(
        localIpv4: List<String>,
        port: Int = 8085,
        extraUrls: List<String> = emptyList(),
    ): List<String> {
        val out = linkedSetOf<String>()
        extraUrls.map { UrlNormalizer.normalize(it) }.filter { it.isNotBlank() }.forEach { out += it }
        for (ip in localIpv4) {
            val parts = ip.split('.')
            if (parts.size != 4) continue
            val prefix = parts.take(3).joinToString(".")
            val self = parts[3].toIntOrNull() ?: continue
            // Probe likely USB-tether / LAN neighbors first, then the rest of the /24.
            val ordered = linkedSetOf<Int>()
            listOf(1, 2, 10, 100, 106, 129, 254).forEach { ordered += it }
            for (host in 1..254) ordered += host
            for (host in ordered) {
                if (host == self) continue
                out += "http://$prefix.$host:$port"
            }
        }
        return out.toList()
    }
}
