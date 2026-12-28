package io.github.matanboo.netshift.data

import io.github.matanboo.netshift.logic.UrlNormalizer
import org.json.JSONObject
import java.io.BufferedReader
import java.io.InputStreamReader
import java.net.HttpURLConnection
import java.net.URL
import java.nio.charset.StandardCharsets

class ApiException(val code: Int, message: String) : Exception(message)

class NetshiftClient(
    private val configProvider: () -> ConnectionConfig,
    private val connectTimeoutMs: Int = 4000,
    private val readTimeoutMs: Int = 4000,
) {
    @Volatile
    private var sessionCookie: String = ""

    fun testConnection(): StatusSnapshot {
        val cfg = current()
        val auth = getJson(cfg, "/api/v1/auth-status", authed = false)
        val status = JsonParsers.parseAuthStatus(auth)
        if (status.required && cfg.password.isBlank()) {
            throw ApiException(401, "password required")
        }
        if (status.required) {
            login(cfg)
        }
        return fetchStatus()
    }

    fun probe(): Boolean {
        return try {
            val cfg = current()
            getJson(cfg, "/healthz", authed = false)
            true
        } catch (_: Exception) {
            try {
                getJson(current(), "/api/v1/auth-status", authed = false)
                true
            } catch (_: Exception) {
                false
            }
        }
    }

    fun fetchStatus(): StatusSnapshot {
        val body = authorizedGet("/api/v1/status")
        return JsonParsers.parseStatus(body)
    }

    fun fetchHistory(limit: Int = 8): List<HistoryEvent> {
        val body = authorizedGet("/api/v1/history?limit=$limit")
        return JsonParsers.parseHistory(body)
    }

    fun switchTo(target: String): StatusSnapshot {
        val body = authorizedPost("/api/v1/switch", JSONObject().put("target", target).toString())
        return JsonParsers.parseStatus(body)
    }

    fun returnToAuto(): StatusSnapshot {
        val body = authorizedPost("/api/v1/auto", "{}")
        return JsonParsers.parseStatus(body)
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
        postJson(cfg, "/api/v1/login", payload, authed = true)
    }

    private fun getJson(cfg: ConnectionConfig, path: String, authed: Boolean): String {
        return request(cfg, "GET", path, null, authed)
    }

    private fun postJson(cfg: ConnectionConfig, path: String, json: String, authed: Boolean): String {
        return request(cfg, "POST", path, json, authed)
    }

    private fun request(
        cfg: ConnectionConfig,
        method: String,
        path: String,
        json: String?,
        authed: Boolean,
    ): String {
        val url = URL(cfg.baseUrl + path)
        val conn = (url.openConnection() as HttpURLConnection).apply {
            requestMethod = method
            connectTimeout = connectTimeoutMs
            readTimeout = readTimeoutMs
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
