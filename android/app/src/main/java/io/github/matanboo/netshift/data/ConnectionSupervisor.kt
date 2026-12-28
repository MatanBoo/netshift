package io.github.matanboo.netshift.data

import io.github.matanboo.netshift.logic.CommandBodies
import io.github.matanboo.netshift.logic.SubnetScan
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference

class ConnectionSupervisor(
    private val prefs: Prefs,
) {
    @Volatile
    var activeUrl: String = prefs.activeUrl()
        private set

    @Volatile
    var liveMode: String = "poll"
        private set

    private var lastDiscoverAt = 0L
    private var lastUsbFingerprint = ""
    private val shared = AtomicReference<NetshiftClient?>(null)

    fun client(): NetshiftClient {
        val existing = shared.get()
        if (existing != null) return existing
        val created = NetshiftClient({ ConnectionConfig(activeUrl.ifBlank { prefs.activeUrl() }, prefs.password) })
        shared.compareAndSet(null, created)
        return shared.get() ?: created
    }

    fun resetClient() {
        shared.set(null)
    }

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

    fun fetchHistory(limit: Int = 20): List<HistoryEvent> = withClient { it.fetchHistory(limit) }

    fun fetchMetrics(range: String): MetricsResponse = withClient { it.fetchMetrics(range) }

    fun fetchDoctor(): DoctorReport? = optional { it.fetchDoctor() }

    fun fetchInterfaces(): InterfacesResponse? = optional { it.fetchInterfaces() }

    fun fetchHooks(): HooksStatus? = optional { it.fetchHooks() }

    fun fetchNotifications(): NotificationsView? = optional { it.fetchNotifications() }

    fun fetchIntegrations(): IntegrationsStatus? = optional { it.fetchIntegrations() }

    fun fetchConfig(): ConfigDocument? = optional { it.fetchConfig() }

    fun fetchConfigApply(): ConfigApplyStatus? = optional { it.fetchConfigApply() }

    fun downloadSupportBundle(): Pair<String, ByteArray> = withClient { it.downloadSupportBundle() }

    fun switchTo(target: String): StatusSnapshot = withClient { it.switchTo(target) }

    fun returnToAuto(): StatusSnapshot = withClient { it.returnToAuto() }

    fun mutateStatus(path: String, json: String): StatusSnapshot = withClient { it.postStatus(path, json) }

    fun mutateRaw(path: String, json: String): String = withClient { it.postRaw(path, json) }

    fun setAutoDhcp(enabled: Boolean): StatusSnapshot =
        mutateStatus(ApiPaths.AUTO_DHCP, CommandBodies.enabled(enabled))

    fun test(url: String, password: String): StatusSnapshot {
        val client = NetshiftClient({ ConnectionConfig(url, password) })
        return client.testConnection()
    }

    fun streamOnce(stop: AtomicBoolean, onSnapshot: (LiveSnapshot) -> Unit) {
        try {
            client().streamEvents(stop, onSnapshot)
            liveMode = "sse"
        } catch (e: Exception) {
            liveMode = "poll"
            throw e
        }
    }

    fun abortStream() {
        shared.get()?.abortStream()
    }

    private fun <T> withClient(block: (NetshiftClient) -> T): T {
        return try {
            block(client())
        } catch (e: Exception) {
            fetchStatus()
            block(client())
        }
    }

    private fun <T> optional(block: (NetshiftClient) -> T): T? {
        return try {
            block(client())
        } catch (e: Exception) {
            if (OptionalApi.isUnsupported(e)) null else throw e
        }
    }

    private fun clientFor(url: String): NetshiftClient {
        return NetshiftClient({ ConnectionConfig(url, prefs.password) })
    }

    private fun markGood(url: String) {
        if (activeUrl != url) resetClient()
        activeUrl = url
        prefs.rememberGoodUrl(url)
    }

    fun discoverUsb(): UsbDiscovery? = UsbDiscover.discover(prefs.password)

    private fun discover(): String? {
        val usbPrint = UsbDiscover.fingerprint()
        val usbChanged = usbPrint.isNotBlank() && usbPrint != lastUsbFingerprint
        val now = System.currentTimeMillis()
        if (!usbChanged && now - lastDiscoverAt < 20_000) return null
        lastDiscoverAt = now
        lastUsbFingerprint = usbPrint
        UsbDiscover.discover(prefs.password)?.url?.let { return it }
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
