package io.github.matanboo.netshift.data

import org.json.JSONArray
import org.json.JSONObject

object JsonParsers {
    fun parseStatus(raw: String): StatusSnapshot {
        val obj = JSONObject(raw)
        val ifaces = mutableListOf<InterfaceStatus>()
        val arr = obj.optJSONArray("interfaces") ?: JSONArray()
        for (i in 0 until arr.length()) {
            ifaces += parseInterface(arr.getJSONObject(i), i)
        }
        val ordered = ifaces.sortedWith(
            compareBy<InterfaceStatus> { if (it.priority > 0) it.priority else Int.MAX_VALUE }
                .thenBy { ifaces.indexOf(it) },
        )
        val capObj = obj.optJSONObject("data_cap")
        val saverObj = obj.optJSONObject("cellular_saver")
        val lastObj = obj.optJSONObject("last_switch")
        val authObj = obj.optJSONObject("auth")
        return StatusSnapshot(
            mode = obj.optString("mode", "auto"),
            active = obj.optString("active", ""),
            activeRole = obj.optString("active_role", ""),
            uptime = obj.optString("uptime", ""),
            lastSwitch = lastObj?.let {
                LastSwitch(
                    time = it.optString("time"),
                    from = it.optString("from"),
                    to = it.optString("to"),
                    reason = it.optString("reason"),
                    mode = it.optString("mode"),
                )
            },
            interfaces = ordered,
            cellularSaver = CellularSaverStatus(
                enabled = saverObj?.optBoolean("enabled") ?: obj.optBoolean("eco_standby"),
                interfaces = stringList(saverObj?.optJSONArray("interfaces")),
                intervalSeconds = saverObj?.optInt("interval_seconds", 30) ?: 30,
            ),
            dataCap = DataCapStatus(
                enabled = capObj?.optBoolean("enabled") ?: false,
                reached = capObj?.optBoolean("reached") ?: false,
                usedPercent = capObj?.optDouble("used_percent") ?: 0.0,
                usedBytes = capObj?.optLong("used_bytes") ?: 0L,
                limitBytes = capObj?.optLong("limit_bytes") ?: 0L,
                interfaces = stringList(capObj?.optJSONArray("interfaces")),
                limitValue = capObj?.optDouble("limit_value") ?: 0.0,
                limitUnit = capObj?.optString("limit_unit", "GB") ?: "GB",
                action = capObj?.optString("action", "alert_only") ?: "alert_only",
                override = capObj?.optBoolean("override") ?: false,
            ),
            authEnabled = authObj?.optBoolean("enabled") ?: obj.optBoolean("web_auth"),
            autoDhcp = obj.optBoolean("auto_dhcp", true),
            ecoStandby = obj.optBoolean("eco_standby", saverObj?.optBoolean("enabled") ?: true),
            backupInterface = obj.optString("backup_interface"),
            backupProbeInterval = obj.optString("backup_probe_interval"),
            webLanguage = obj.optString("web_language"),
            trustUsbTether = obj.optBoolean("trust_usb_tether"),
            usage = UsageStatus(resetAt = obj.optJSONObject("usage")?.optString("reset_at").orEmpty()),
            thresholds = parseThresholds(obj.optJSONObject("thresholds")),
            profile = parseProfile(obj.optJSONObject("profile"), obj.optJSONObject("thresholds")),
            loadBalance = parseLoadBalance(obj.optJSONObject("load_balance")),
            vpn = parseVpn(obj.optJSONObject("vpn")),
            dns = parseDns(obj.optJSONObject("dns")),
            conntrack = parseConntrack(obj.optJSONObject("conntrack")),
            ipv6 = parseIpv6(obj.optJSONObject("ipv6")),
            rpFilter = parseRpFilter(obj.optJSONObject("rp_filter")),
            recovery = parseRecovery(obj.optJSONObject("recovery")),
            networkManager = parseNetworkManager(obj.optJSONObject("network_manager")),
            failoverTest = parseFailoverTest(obj.optJSONObject("failover_test")),
            hooks = parseHooks(obj.optJSONObject("hooks")),
            speedtest = parseSpeedtest(obj.optJSONObject("speedtest")),
            integrations = parseIntegrations(obj.optJSONObject("integrations")),
            configApply = parseConfigApply(obj.optJSONObject("config_apply")),
            uptimeSeconds = obj.optDouble("uptime_seconds"),
        )
    }

    fun parseLiveSnapshot(raw: String): LiveSnapshot {
        val obj = JSONObject(raw)
        val statusObj = obj.optJSONObject("status") ?: obj
        val history = when {
            obj.has("history") && obj.opt("history") is JSONArray -> parseHistoryArray(obj.optJSONArray("history"))
            obj.optJSONObject("history") != null -> parseHistory(obj.getJSONObject("history").toString())
            else -> emptyList()
        }
        return LiveSnapshot(parseStatus(statusObj.toString()), history.asReversed())
    }

    fun parseHistory(raw: String): List<HistoryEvent> {
        val obj = JSONObject(raw)
        return parseHistoryArray(obj.optJSONArray("events") ?: JSONArray()).asReversed()
    }

    fun parseAuthStatus(raw: String): AuthStatus {
        val obj = JSONObject(raw)
        return AuthStatus(
            required = obj.optBoolean("required"),
            authenticated = obj.optBoolean("authenticated"),
            usbTrusted = obj.optBoolean("usb_trusted"),
            trustUsbTether = obj.optBoolean("trust_usb_tether"),
        )
    }

    fun parseError(raw: String): String {
        return try {
            JSONObject(raw).optString("error").ifBlank { raw.trim() }
        } catch (_: Exception) {
            raw.trim()
        }
    }

    fun parseDoctor(raw: String): DoctorReport {
        val obj = JSONObject(raw)
        val checks = mutableListOf<DoctorCheck>()
        val arr = obj.optJSONArray("checks") ?: JSONArray()
        for (i in 0 until arr.length()) {
            val c = arr.optJSONObject(i) ?: continue
            checks += DoctorCheck(
                id = c.optString("id"),
                name = c.optString("name"),
                status = c.optString("status"),
                detail = c.optString("detail"),
                hint = c.optString("hint"),
            )
        }
        return DoctorReport(
            ok = obj.optBoolean("ok"),
            passed = obj.optInt("passed"),
            warned = obj.optInt("warned"),
            failed = obj.optInt("failed"),
            checks = checks,
        )
    }

    fun parseInterfaces(raw: String): InterfacesResponse {
        val obj = JSONObject(raw)
        val list = mutableListOf<InterfacePriority>()
        val arr = obj.optJSONArray("interfaces") ?: JSONArray()
        for (i in 0 until arr.length()) {
            val it = arr.optJSONObject(i) ?: continue
            list += InterfacePriority(
                name = it.optString("name"),
                priority = it.optInt("priority"),
                role = it.optString("role"),
                state = it.optString("state"),
                metric = it.optInt("metric"),
                latency = it.optString("latency"),
                lossPct = it.optDouble("loss_pct"),
                active = it.optBoolean("active"),
            )
        }
        return InterfacesResponse(
            active = obj.optString("active"),
            mode = obj.optString("mode"),
            chain = stringList(obj.optJSONArray("chain")),
            interfaces = list,
        )
    }

    fun parseMetrics(raw: String): MetricsResponse {
        val obj = JSONObject(raw)
        val series = mutableListOf<MetricsSeries>()
        val arr = obj.optJSONArray("interfaces") ?: JSONArray()
        for (i in 0 until arr.length()) {
            val s = arr.optJSONObject(i) ?: continue
            val points = mutableListOf<MetricsPoint>()
            val pts = s.optJSONArray("points") ?: JSONArray()
            for (j in 0 until pts.length()) {
                val p = pts.optJSONObject(j) ?: continue
                points += MetricsPoint(
                    time = p.optString("time"),
                    avgLatencyMs = p.optDouble("avg_latency_ms"),
                    lossPct = p.optDouble("loss_pct"),
                    samples = p.optInt("samples"),
                )
            }
            series += MetricsSeries(s.optString("name"), s.optString("role"), points)
        }
        return MetricsResponse(
            range = obj.optString("range", "24h"),
            interval = obj.optString("interval"),
            interfaces = series,
        )
    }

    fun parseHooks(raw: String): HooksStatus = parseHooks(JSONObject(raw))

    fun parseNotifications(raw: String): NotificationsView {
        val obj = JSONObject(raw)
        val eventsObj = obj.optJSONObject("events")
        val channels = listOf(
            channel("discord", obj.optJSONObject("discord"), secretKey = "webhook_url_set", fields = listOf("webhook_url")),
            channel("telegram", obj.optJSONObject("telegram"), secretKey = "bot_token_set", fields = listOf("bot_token", "chat_id")),
            channel("ntfy", obj.optJSONObject("ntfy"), secretKey = "token_set", fields = listOf("server_url", "topic", "token", "priority")),
            channel("slack", obj.optJSONObject("slack"), secretKey = "webhook_url_set", fields = listOf("webhook_url")),
            channel("email", obj.optJSONObject("email"), secretKey = "password_set", fields = listOf("host", "port", "username", "password", "from", "to")),
            channel("pushover", obj.optJSONObject("pushover"), secretKey = "api_token_set", fields = listOf("api_token", "user_key", "priority")),
            channel("gotify", obj.optJSONObject("gotify"), secretKey = "app_token_set", fields = listOf("server_url", "app_token", "priority")),
            channel("teams", obj.optJSONObject("teams"), secretKey = "webhook_url_set", fields = listOf("webhook_url")),
            channel("webhook", obj.optJSONObject("webhook"), secretKey = "url_set", fields = listOf("url", "headers")),
        )
        return NotificationsView(
            enabled = obj.optBoolean("enabled"),
            events = NotifyEvents(
                failover = eventsObj?.optBoolean("failover", true) ?: true,
                failback = eventsObj?.optBoolean("failback", true) ?: true,
                manual = eventsObj?.optBoolean("manual", true) ?: true,
                linkDown = eventsObj?.optBoolean("link_down", true) ?: true,
                linkUp = eventsObj?.optBoolean("link_up", true) ?: true,
            ),
            channels = channels,
        )
    }

    fun parseSpeedtest(raw: String): SpeedtestStatus = parseSpeedtest(JSONObject(raw))

    fun parseIntegrations(raw: String): IntegrationsStatus = parseIntegrations(JSONObject(raw))

    fun parseConfigDocument(raw: String): ConfigDocument {
        val obj = JSONObject(raw)
        return ConfigDocument(path = obj.optString("path"), yaml = obj.optString("yaml"))
    }

    fun parseConfigApply(raw: String): ConfigApplyStatus = parseConfigApply(JSONObject(raw))

    fun parseVpn(raw: String): VpnStatus = parseVpn(JSONObject(raw))

    fun parseDns(raw: String): DnsStatus = parseDns(JSONObject(raw))

    fun parseRecovery(raw: String): RecoveryStatus = parseRecovery(JSONObject(raw))

    private fun parseHistoryArray(arr: JSONArray?): List<HistoryEvent> {
        if (arr == null) return emptyList()
        val out = mutableListOf<HistoryEvent>()
        for (i in 0 until arr.length()) {
            val ev = arr.optJSONObject(i) ?: continue
            out += HistoryEvent(
                time = ev.optString("time"),
                from = ev.optString("from"),
                to = ev.optString("to"),
                reason = ev.optString("reason"),
                mode = ev.optString("mode"),
            )
        }
        return out
    }

    private fun parseInterface(obj: JSONObject, index: Int): InterfaceStatus {
        val rx = obj.optLong("rx_bytes")
        val tx = obj.optLong("tx_bytes")
        val total = obj.optLong("total_bytes").let { if (it > 0) it else rx + tx }
        return InterfaceStatus(
            name = obj.optString("name"),
            role = obj.optString("role"),
            state = obj.optString("state", "unknown"),
            lossPct = obj.optDouble("loss_pct"),
            avgLatency = obj.optString("avg_latency"),
            currentLatency = obj.optString("current_latency"),
            currentLatencyMs = obj.optDouble("current_latency_ms"),
            linkUp = obj.optBoolean("link_up"),
            address = obj.optString("address"),
            gateway = obj.optString("gateway"),
            rxBytes = rx,
            txBytes = tx,
            totalBytes = total,
            cellular = obj.optBoolean("cellular"),
            priority = obj.optInt("priority").let { if (it > 0) it else index + 1 },
            p95Latency = obj.optString("p95_latency"),
            hasIp = obj.optBoolean("has_ip"),
            hasGateway = obj.optBoolean("has_gateway"),
            metric = obj.optInt("metric"),
            dns = stringList(obj.optJSONArray("dns")),
            manager = obj.optString("manager"),
            ipv6Address = obj.optString("ipv6_address"),
            ipv6Gateway = obj.optString("ipv6_gateway"),
            ipv6Default = obj.optBoolean("ipv6_default"),
            ipv6Suppressed = obj.optBoolean("ipv6_suppressed"),
        )
    }

    private fun parseThresholds(obj: JSONObject?): ThresholdsStatus {
        if (obj == null) return ThresholdsStatus()
        return ThresholdsStatus(
            latencyThresholdMs = obj.optDouble("latency_threshold_ms", 150.0),
            packetLossThreshold = obj.optDouble("packet_loss_threshold", 20.0),
            probeInterval = obj.optString("probe_interval", "2s"),
            cooldown = obj.optString("cooldown", "30s"),
            recoveryWindow = obj.optString("recovery_window", "60s"),
            profile = obj.optString("profile"),
            presets = parsePresets(obj.optJSONArray("presets")),
        )
    }

    private fun parseProfile(obj: JSONObject?, thresholds: JSONObject?): ProfileStatus {
        val presets = parsePresets(obj?.optJSONArray("presets") ?: thresholds?.optJSONArray("presets"))
        val current = obj?.optString("current").orEmpty().ifBlank {
            thresholds?.optString("profile").orEmpty().ifBlank { "balanced" }
        }
        return ProfileStatus(current = current, presets = presets)
    }

    private fun parsePresets(arr: JSONArray?): List<ProfilePreset> {
        if (arr == null) return emptyList()
        val out = mutableListOf<ProfilePreset>()
        for (i in 0 until arr.length()) {
            val p = arr.optJSONObject(i) ?: continue
            out += ProfilePreset(
                name = p.optString("name"),
                latencyThresholdMs = p.optDouble("latency_threshold_ms"),
                packetLossThreshold = p.optDouble("packet_loss_threshold"),
                probeInterval = p.optString("probe_interval"),
                cooldown = p.optString("cooldown"),
                recoveryWindow = p.optString("recovery_window"),
            )
        }
        return out
    }

    private fun parseLoadBalance(obj: JSONObject?): LoadBalanceStatus {
        if (obj == null) return LoadBalanceStatus()
        val weights = mutableMapOf<String, Int>()
        obj.optJSONObject("weights")?.let { w ->
            val keys = w.keys()
            while (keys.hasNext()) {
                val key = keys.next()
                weights[key] = w.optInt(key, 1)
            }
        }
        val eligible = mutableListOf<LoadBalanceLink>()
        val eligArr = obj.optJSONArray("eligible") ?: JSONArray()
        for (i in 0 until eligArr.length()) {
            val e = eligArr.optJSONObject(i) ?: continue
            eligible += LoadBalanceLink(e.optString("name"), e.optInt("weight", 1))
        }
        val excluded = mutableListOf<LoadBalanceExclusion>()
        val exArr = obj.optJSONArray("excluded") ?: JSONArray()
        for (i in 0 until exArr.length()) {
            val e = exArr.optJSONObject(i) ?: continue
            excluded += LoadBalanceExclusion(e.optString("name"), e.optString("reason"))
        }
        val hops = mutableListOf<LoadBalanceHop>()
        val hopArr = obj.optJSONArray("hops") ?: JSONArray()
        for (i in 0 until hopArr.length()) {
            val h = hopArr.optJSONObject(i) ?: continue
            hops += LoadBalanceHop(h.optString("iface"), h.optString("gateway"), h.optInt("weight", 1))
        }
        return LoadBalanceStatus(
            mode = obj.optString("mode", "off"),
            allowMetered = obj.optBoolean("allow_metered"),
            overflowMbps = obj.optDouble("overflow_mbps", 40.0),
            overflowLatencyMs = obj.optDouble("overflow_latency_ms", 80.0),
            cooldownSec = obj.optInt("cooldown_sec", 30),
            weights = weights,
            splitting = obj.optBoolean("splitting"),
            overflowActive = obj.optBoolean("overflow_active"),
            overflowReason = obj.optString("overflow_reason"),
            eligible = eligible,
            excluded = excluded,
            hops = hops,
            primaryMbps = obj.optDouble("primary_mbps"),
            primaryLatencyMs = obj.optDouble("primary_latency_ms"),
        )
    }

    private fun parseVpn(obj: JSONObject?): VpnStatus {
        if (obj == null) return VpnStatus()
        val ifaces = mutableListOf<VpnInterface>()
        val arr = obj.optJSONArray("interfaces") ?: JSONArray()
        for (i in 0 until arr.length()) {
            val v = arr.optJSONObject(i) ?: continue
            ifaces += VpnInterface(v.optString("name"), v.optString("kind"), v.optString("path"), v.optBoolean("up"))
        }
        return VpnStatus(
            mode = obj.optString("mode", "auto"),
            protection = obj.optString("protection"),
            fullTunnel = obj.optBoolean("full_tunnel"),
            overlayOnly = obj.optBoolean("overlay_only"),
            splitDefault = obj.optBoolean("split_default"),
            pauseEcmp = obj.optBoolean("pause_ecmp"),
            reason = obj.optString("reason"),
            interfaces = ifaces,
        )
    }

    private fun parseDns(obj: JSONObject?): DnsStatus {
        if (obj == null) return DnsStatus()
        return DnsStatus(
            mode = obj.optString("mode", "auto"),
            backend = obj.optString("backend"),
            activeInterface = obj.optString("active_interface"),
            servers = stringList(obj.optJSONArray("servers")),
            healthy = obj.optBoolean("healthy", true),
            fallbackActive = obj.optBoolean("fallback_active"),
            lastError = obj.optString("last_error"),
        )
    }

    private fun parseConntrack(obj: JSONObject?): ConntrackStatus {
        if (obj == null) return ConntrackStatus()
        return ConntrackStatus(
            mode = obj.optString("mode", "auto"),
            available = obj.optBoolean("available"),
            detectedBridges = stringList(obj.optJSONArray("detected_bridges")),
            lastFlushIp = obj.optString("last_flush_ip"),
            lastFlushedCount = obj.optInt("last_flushed_count"),
            lastError = obj.optString("last_error"),
        )
    }

    private fun parseIpv6(obj: JSONObject?): Ipv6Status {
        if (obj == null) return Ipv6Status()
        val ifaces = mutableListOf<Ipv6InterfaceStatus>()
        val arr = obj.optJSONArray("interfaces") ?: JSONArray()
        for (i in 0 until arr.length()) {
            val v = arr.optJSONObject(i) ?: continue
            ifaces += Ipv6InterfaceStatus(
                name = v.optString("name"),
                address = v.optString("address"),
                gateway = v.optString("gateway"),
                defaultActive = v.optBoolean("default_active"),
                suppressed = v.optBoolean("suppressed"),
            )
        }
        return Ipv6Status(
            mode = obj.optString("mode", "auto"),
            available = obj.optBoolean("available"),
            interfaces = ifaces,
        )
    }

    private fun parseRpFilter(obj: JSONObject?): RpFilterStatus {
        if (obj == null) return RpFilterStatus()
        val ifaces = mutableListOf<RpFilterInterface>()
        val arr = obj.optJSONArray("interfaces") ?: JSONArray()
        for (i in 0 until arr.length()) {
            val v = arr.optJSONObject(i) ?: continue
            ifaces += RpFilterInterface(
                name = v.optString("name"),
                value = v.optInt("value"),
                effective = v.optInt("effective"),
                adjusted = v.optBoolean("adjusted"),
            )
        }
        return RpFilterStatus(
            mode = obj.optString("mode", "auto"),
            all = obj.optInt("all"),
            interfaces = ifaces,
            healthy = obj.optBoolean("healthy", true),
            lastError = obj.optString("last_error"),
        )
    }

    private fun parseRecovery(obj: JSONObject?): RecoveryStatus {
        if (obj == null) return RecoveryStatus()
        val links = mutableListOf<RecoveryLinkStatus>()
        val linkArr = obj.optJSONArray("links") ?: JSONArray()
        for (i in 0 until linkArr.length()) {
            val v = linkArr.optJSONObject(i) ?: continue
            links += RecoveryLinkStatus(
                name = v.optString("name"),
                state = v.optString("state"),
                reason = v.optString("reason"),
                usb = v.optBoolean("usb"),
                consecutiveAttempts = v.optInt("consecutive_attempts"),
                lastStep = v.optString("last_step"),
                lastResult = v.optString("last_result"),
                paused = v.optBoolean("paused"),
            )
        }
        val events = mutableListOf<RecoveryEvent>()
        val evArr = obj.optJSONArray("events") ?: JSONArray()
        for (i in 0 until evArr.length()) {
            val v = evArr.optJSONObject(i) ?: continue
            events += RecoveryEvent(
                time = v.optString("time"),
                iface = v.optString("iface"),
                step = v.optString("step"),
                attempt = v.optInt("attempt"),
                result = v.optString("result"),
                reason = v.optString("reason"),
                manual = v.optBoolean("manual"),
            )
        }
        return RecoveryStatus(
            enabled = obj.optBoolean("enabled", true),
            after = obj.optString("after", "30s"),
            cooldown = obj.optString("cooldown", "120s"),
            maxAttempts = obj.optInt("max_attempts", 5),
            scope = obj.optString("scope", "usb"),
            hookCommand = obj.optString("hook_command"),
            links = links,
            events = events,
        )
    }

    private fun parseNetworkManager(obj: JSONObject?): NetworkManagerStatus {
        if (obj == null) return NetworkManagerStatus()
        val ifaces = mutableListOf<NetworkManagerInterface>()
        val arr = obj.optJSONArray("interfaces") ?: JSONArray()
        for (i in 0 until arr.length()) {
            val v = arr.optJSONObject(i) ?: continue
            ifaces += NetworkManagerInterface(v.optString("name"), v.optString("manager"))
        }
        return NetworkManagerStatus(
            detected = obj.optBoolean("detected"),
            mode = obj.optString("mode", "auto"),
            active = obj.optBoolean("active"),
            reconciliations = obj.optLong("reconciliations"),
            detectedManagers = stringList(obj.optJSONArray("detected_managers")),
            netplanRenderer = obj.optString("netplan_renderer"),
            interfaces = ifaces,
        )
    }

    private fun parseFailoverTest(obj: JSONObject?): FailoverTestStatus {
        if (obj == null) return FailoverTestStatus()
        return FailoverTestStatus(
            running = obj.optBoolean("running"),
            remainingSeconds = obj.optDouble("remaining_seconds"),
        )
    }

    private fun parseHooks(obj: JSONObject?): HooksStatus {
        if (obj == null) return HooksStatus()
        val last = obj.optJSONObject("last")
        return HooksStatus(
            enabled = obj.optBoolean("enabled"),
            onFailover = obj.optString("on_failover"),
            onFailback = obj.optString("on_failback"),
            onDegraded = obj.optString("on_degraded"),
            timeout = obj.optString("timeout", "15s"),
            lastEvent = last?.optString("event").orEmpty(),
            lastOutput = last?.optString("output").orEmpty(),
            lastError = last?.optString("error").orEmpty(),
        )
    }

    private fun parseSpeedtest(obj: JSONObject?): SpeedtestStatus {
        if (obj == null) return SpeedtestStatus()
        val results = mutableMapOf<String, SpeedtestResult>()
        val map = obj.optJSONObject("results")
        if (map != null) {
            val keys = map.keys()
            while (keys.hasNext()) {
                val key = keys.next()
                val r = map.optJSONObject(key) ?: continue
                results[key] = SpeedtestResult(
                    iface = r.optString("interface", key),
                    downloadMbps = r.optDouble("download_mbps"),
                    uploadMbps = r.optDouble("upload_mbps"),
                    pingMs = r.optDouble("ping_ms"),
                    running = r.optBoolean("running"),
                    error = r.optString("error"),
                    warning = r.optString("warning"),
                )
            }
        }
        return SpeedtestStatus(running = obj.optBoolean("running"), results = results)
    }

    private fun parseIntegrations(obj: JSONObject?): IntegrationsStatus {
        if (obj == null) return IntegrationsStatus()
        return IntegrationsStatus(
            prometheusEnabled = obj.optBoolean("prometheus_enabled"),
            prometheusUrl = obj.optString("prometheus_url"),
            homeAssistantUrl = obj.optString("homeassistant_url"),
            homeAssistantYaml = obj.optString("homeassistant_yaml"),
        )
    }

    private fun parseConfigApply(obj: JSONObject?): ConfigApplyStatus {
        if (obj == null) return ConfigApplyStatus()
        return ConfigApplyStatus(
            pending = obj.optBoolean("pending"),
            remainingSeconds = obj.optDouble("remaining_seconds"),
            timeoutSeconds = obj.optInt("timeout_seconds"),
            deadline = obj.optString("deadline"),
            configPath = obj.optString("config_path"),
        )
    }

    private fun channel(
        name: String,
        obj: JSONObject?,
        secretKey: String,
        fields: List<String>,
    ): ChannelView {
        val values = mutableMapOf<String, String>()
        fields.forEach { key ->
            val value = obj?.opt(key)
            if (value != null && value != JSONObject.NULL) values[key] = value.toString()
        }
        return ChannelView(
            name = name,
            enabled = obj?.optBoolean("enabled") ?: false,
            secretSet = obj?.optBoolean(secretKey) ?: false,
            fields = values,
        )
    }

    private fun stringList(arr: JSONArray?): List<String> {
        if (arr == null) return emptyList()
        val out = mutableListOf<String>()
        for (i in 0 until arr.length()) {
            val value = arr.optString(i)
            if (value.isNotBlank()) out += value
        }
        return out
    }
}
