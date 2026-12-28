package io.github.matanboo.netshift.data

import io.github.matanboo.netshift.logic.SubnetScan
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference

class ConnectionSupervisor(
    private val prefs: Prefs,
) {
    @Volatile
    var activeUrl: String = prefs.activeUrl()
        private set

    private var lastDiscoverAt = 0L

    fun client(): NetshiftClient = NetshiftClient({ ConnectionConfig(activeUrl.ifBlank { prefs.activeUrl() }, prefs.password) })

    fun fetchStatus(): StatusSnapshot {
        val errors = mutableListOf<Exception>()
        for (url in prefs.candidateUrls()) {
            try {
                val snap = clientFor(url).fetchStatus()
                markGood(url)
                return snap
            } catch (e: Exception) {
                errors += e
                if (e is ApiException && e.code == 401) throw e
            }
        }
        if (prefs.autoDiscover) {
            val found = discover()
            if (found != null) {
                val snap = clientFor(found).fetchStatus()
                markGood(found)
                return snap
            }
        }
        throw errors.lastOrNull() ?: ApiException(0, "server URL is empty")
    }

    fun fetchHistory(limit: Int = 8): List<HistoryEvent> = client().fetchHistory(limit)

    fun switchTo(target: String): StatusSnapshot = client().switchTo(target)

    fun returnToAuto(): StatusSnapshot = client().returnToAuto()

    fun test(url: String, password: String): StatusSnapshot {
        val client = NetshiftClient({ ConnectionConfig(url, password) })
        return client.testConnection()
    }

    private fun clientFor(url: String): NetshiftClient {
        return NetshiftClient({ ConnectionConfig(url, prefs.password) })
    }

    private fun markGood(url: String) {
        activeUrl = url
        prefs.rememberGoodUrl(url)
    }

    private fun discover(): String? {
        val now = System.currentTimeMillis()
        if (now - lastDiscoverAt < 20_000) return null
        lastDiscoverAt = now
        val candidates = SubnetScan.candidateUrls(
            localIpv4 = LocalNet.ipv4Addresses(),
            extraUrls = prefs.candidateUrls(),
        ).filter { it !in prefs.candidateUrls() }
        if (candidates.isEmpty()) return null
        val found = AtomicReference<String?>(null)
        val pool = Executors.newFixedThreadPool(12)
        try {
            val tasks = candidates.map { url ->
                pool.submit {
                    if (found.get() != null) return@submit
                    val probe = NetshiftClient(
                        { ConnectionConfig(url, prefs.password) },
                        connectTimeoutMs = 350,
                        readTimeoutMs = 350,
                    )
                    if (probe.probe()) found.compareAndSet(null, url)
                }
            }
            val deadline = System.currentTimeMillis() + 8_000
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
}
