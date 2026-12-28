package io.github.matanboo.netshift.data

import io.github.matanboo.netshift.logic.SupportFilenames
import io.github.matanboo.netshift.logic.UrlNormalizer
import org.json.JSONObject
import java.io.BufferedReader
import java.io.InputStreamReader
import java.net.HttpURLConnection
import java.net.URL
import java.nio.charset.StandardCharsets
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference

class ApiException(val code: Int, message: String) : Exception(message)

class NetshiftClient(
    private val configProvider: () -> ConnectionConfig,
    private val connectTimeoutMs: Int = 4000,
    private val readTimeoutMs: Int = 4000,
) {
    @Volatile
    private var sessionCookie: String = ""
    private val activeStream = AtomicReference<HttpURLConnection?>(null)

    fun abortStream() {
        activeStream.getAndSet(null)?.disconnect()
    }

    fun testConnection(): StatusSnapshot {
        val cfg = current()
        val auth = getJson(cfg, ApiPaths.AUTH_STATUS, authed = false)
        val status = JsonParsers.parseAuthStatus(auth)
        if (status.required && !status.authenticated && !status.usbTrusted && cfg.password.isBlank()) {
            throw ApiException(401, "password required")
        }
        if (status.required && !status.authenticated && !status.usbTrusted) {
            login(cfg)
        }
        return fetchStatus()
    }

    fun probe(): Boolean = probeAuth() != null

    fun probeAuth(): AuthStatus? {
        return try {
            val cfg = current()
            val health = try {
                getJson(cfg, ApiPaths.HEALTH_API, authed = false)
            } catch (_: Exception) {
                getJson(cfg, ApiPaths.HEALTH, authed = false)
            }
            if (!health.contains("netshift") && !health.contains("\"ok\"")) {
                // Older servers only returned {"status":"ok"} on /healthz.
                if (!health.contains("ok")) return null
            }
            JsonParsers.parseAuthStatus(getJson(cfg, ApiPaths.AUTH_STATUS, authed = false))
        } catch (_: Exception) {
            try {
                JsonParsers.parseAuthStatus(getJson(current(), ApiPaths.AUTH_STATUS, authed = false))
            } catch (_: Exception) {
                null
            }
        }
    }

    fun fetchStatus(): StatusSnapshot = JsonParsers.parseStatus(authorizedGet(ApiPaths.STATUS))

    fun fetchHistory(limit: Int = 8): List<HistoryEvent> =
        JsonParsers.parseHistory(authorizedGet(ApiPaths.history(limit)))

    fun fetchMetrics(range: String): MetricsResponse =
        JsonParsers.parseMetrics(authorizedGet(ApiPaths.metrics(range)))

    fun fetchDoctor(): DoctorReport = JsonParsers.parseDoctor(authorizedGet(ApiPaths.DOCTOR))

    fun fetchInterfaces(): InterfacesResponse = JsonParsers.parseInterfaces(authorizedGet(ApiPaths.INTERFACES))

    fun fetchHooks(): HooksStatus = JsonParsers.parseHooks(authorizedGet(ApiPaths.HOOKS))

    fun fetchNotifications(): NotificationsView = JsonParsers.parseNotifications(authorizedGet(ApiPaths.NOTIFICATIONS))

    fun fetchIntegrations(): IntegrationsStatus = JsonParsers.parseIntegrations(authorizedGet(ApiPaths.INTEGRATIONS))

    fun fetchSpeedtest(): SpeedtestStatus = JsonParsers.parseSpeedtest(authorizedGet(ApiPaths.SPEEDTEST))

    fun fetchConfig(): ConfigDocument = JsonParsers.parseConfigDocument(authorizedGet(ApiPaths.CONFIG))

    fun fetchConfigApply(): ConfigApplyStatus = JsonParsers.parseConfigApply(authorizedGet(ApiPaths.CONFIG_STATUS))

    fun downloadSupportBundle(): Pair<String, ByteArray> = authorizedDownload(ApiPaths.SUPPORT_BUNDLE)

    fun switchTo(target: String): StatusSnapshot =
        JsonParsers.parseStatus(authorizedPost(ApiPaths.SWITCH, JSONObject().put("target", target).toString()))

    fun returnToAuto(): StatusSnapshot = JsonParsers.parseStatus(authorizedPost(ApiPaths.AUTO, "{}"))

    fun postStatus(path: String, json: String): StatusSnapshot =
        JsonParsers.parseStatus(authorizedPost(path, json))

    fun postRaw(path: String, json: String): String = authorizedPost(path, json)

    fun getRaw(path: String): String = authorizedGet(path)

    fun optionalGet(path: String): String? {
        return try {
            authorizedGet(path)
        } catch (e: ApiException) {
            if (OptionalApi.isUnsupported(e)) null else throw e
        }
    }

    fun streamEvents(
        stop: AtomicBoolean,
        onSnapshot: (LiveSnapshot) -> Unit,
    ) {
        val cfg = current()
        val url = URL(cfg.baseUrl + ApiPaths.EVENTS)
        val conn = (url.openConnection() as HttpURLConnection).apply {
            requestMethod = "GET"
            connectTimeout = connectTimeoutMs
            readTimeout = 45_000
            instanceFollowRedirects = true
            setRequestProperty("Accept", "text/event-stream")
            setRequestProperty("Cache-Control", "no-cache")
            applyAuth(cfg)
        }
        activeStream.set(conn)
        try {
            captureCookie(conn)
            val code = conn.responseCode
            if (code == 401 && cfg.password.isNotBlank()) {
                login(cfg)
                throw ApiException(401, "retry")
            }
            if (code !in 200..299) {
                val body = conn.errorStream?.let { readAll(it) } ?: ""
                throw ApiException(code, JsonParsers.parseError(body).ifBlank { "HTTP $code" })
            }
            val parser = SseParser()
            BufferedReader(InputStreamReader(conn.inputStream, StandardCharsets.UTF_8)).use { reader ->
                while (!stop.get()) {
                    val line = reader.readLine() ?: break
                    val event = parser.push(line) ?: continue
                    if (event.event == "snapshot" && event.data.isNotBlank() && !stop.get()) {
                        onSnapshot(JsonParsers.parseLiveSnapshot(event.data))
                    }
                }
            }
        } finally {
            activeStream.compareAndSet(conn, null)
            conn.disconnect()
        }
    }

    private fun authorizedGet(path: String): String {
        val cfg = current()
        return try {
            getJson(cfg, path, authed = true)
        } catch (e: ApiException) {
            if (e.code == 401 && cfg.password.isNotBlank()) {
                login(cfg)
                getJson(cfg, path, authed = true)
            } else {
                throw e
            }
        }
    }

    private fun authorizedDownload(path: String): Pair<String, ByteArray> {
        val cfg = current()
        return try {
            download(cfg, path)
        } catch (e: ApiException) {
            if (e.code == 401 && cfg.password.isNotBlank()) {
                login(cfg)
                download(cfg, path)
            } else {
                throw e
            }
        }
    }

    private fun authorizedPost(path: String, json: String): String {
        val cfg = current()
        return try {
            postJson(cfg, path, json, authed = true)
        } catch (e: ApiException) {
            if (e.code == 401 && cfg.password.isNotBlank()) {
                login(cfg)
                postJson(cfg, path, json, authed = true)
            } else {
                throw e
            }
        }
    }

    private fun login(cfg: ConnectionConfig) {
        val payload = JSONObject().put("password", cfg.password).toString()
        postJson(cfg, ApiPaths.LOGIN, payload, authed = true)
    }

    private fun getJson(cfg: ConnectionConfig, path: String, authed: Boolean): String {
        return request(cfg, "GET", path, null, authed, readTimeoutMs)
    }

    private fun postJson(cfg: ConnectionConfig, path: String, json: String, authed: Boolean): String {
        return request(cfg, "POST", path, json, authed, readTimeoutMs)
    }

    private fun download(cfg: ConnectionConfig, path: String): Pair<String, ByteArray> {
        val url = URL(cfg.baseUrl + path)
        val conn = (url.openConnection() as HttpURLConnection).apply {
            requestMethod = "GET"
            connectTimeout = connectTimeoutMs
            readTimeout = 20_000
            instanceFollowRedirects = true
            setRequestProperty("Accept", "application/gzip, application/octet-stream, */*")
            applyAuth(cfg)
        }
        try {
            captureCookie(conn)
            val code = conn.responseCode
            if (code !in 200..299) {
                val body = conn.errorStream?.let { readAll(it) } ?: ""
                throw ApiException(code, JsonParsers.parseError(body).ifBlank { "HTTP $code" })
            }
            val disp = conn.getHeaderField("Content-Disposition").orEmpty()
            val name = SupportFilenames.sanitize(
                Regex("filename=\"([^\"]+)\"").find(disp)?.groupValues?.getOrNull(1),
            )
            val bytes = conn.inputStream.use { it.readBytes() }
            return name to bytes
        } finally {
            conn.disconnect()
        }
    }

    private fun request(
        cfg: ConnectionConfig,
        method: String,
        path: String,
        json: String?,
        authed: Boolean,
        readTimeout: Int,
    ): String {
        val url = URL(cfg.baseUrl + path)
        val conn = (url.openConnection() as HttpURLConnection).apply {
            requestMethod = method
            connectTimeout = connectTimeoutMs
            this.readTimeout = readTimeout
            instanceFollowRedirects = true
            setRequestProperty("Accept", "application/json")
            if (authed) applyAuth(cfg)
            if (json != null) {
                doOutput = true
                setRequestProperty("Content-Type", "application/json")
            }
        }
        try {
            if (json != null) {
                conn.outputStream.use { it.write(json.toByteArray(StandardCharsets.UTF_8)) }
            }
            captureCookie(conn)
            val code = conn.responseCode
            val stream = if (code in 200..299) conn.inputStream else conn.errorStream
            val body = stream?.let { readAll(it) } ?: ""
            if (code !in 200..299) {
                val msg = JsonParsers.parseError(body).ifBlank { "HTTP $code" }
                throw ApiException(code, msg)
            }
            return body
        } finally {
            conn.disconnect()
        }
    }

    private fun HttpURLConnection.applyAuth(cfg: ConnectionConfig) {
        if (sessionCookie.isNotBlank()) {
            setRequestProperty("Cookie", "netshift_session=$sessionCookie")
        }
        if (cfg.password.isNotBlank()) {
            setRequestProperty("Authorization", "Bearer ${cfg.password}")
        }
    }

    private fun captureCookie(conn: HttpURLConnection) {
        val headers = conn.headerFields ?: return
        val cookies = headers["Set-Cookie"] ?: headers["set-cookie"] ?: return
        for (raw in cookies) {
            val first = raw.substringBefore(';')
            val name = first.substringBefore('=')
            val value = first.substringAfter('=', "")
            if (name.equals("netshift_session", ignoreCase = true) && value.isNotBlank()) {
                sessionCookie = value
            }
        }
    }

    private fun current(): ConnectionConfig {
        val cfg = configProvider()
        val base = UrlNormalizer.normalize(cfg.baseUrl)
        if (base.isBlank()) throw ApiException(0, "server URL is empty")
        return cfg.copy(baseUrl = base)
    }

    private fun readAll(stream: java.io.InputStream): String {
        return BufferedReader(InputStreamReader(stream, StandardCharsets.UTF_8)).use { it.readText() }
    }
}
