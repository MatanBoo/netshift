package io.github.matanboo.netshift

import android.content.Intent
import android.graphics.Color
import android.os.Bundle
import android.text.Editable
import android.text.TextWatcher
import android.view.View
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputMethodManager
import android.widget.Button
import android.widget.EditText
import android.widget.ImageButton
import android.widget.LinearLayout
import android.widget.TextView
import android.widget.Toast
import androidx.activity.OnBackPressedCallback
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat
import io.github.matanboo.netshift.data.ApiException
import io.github.matanboo.netshift.data.ApiPaths
import io.github.matanboo.netshift.data.ConfigDocument
import io.github.matanboo.netshift.data.ConnectionSupervisor
import io.github.matanboo.netshift.data.DoctorReport
import io.github.matanboo.netshift.data.FeatureSupport
import io.github.matanboo.netshift.data.HistoryEvent
import io.github.matanboo.netshift.data.IntegrationsStatus
import io.github.matanboo.netshift.data.InterfacesResponse
import io.github.matanboo.netshift.data.LiveSession
import io.github.matanboo.netshift.data.LiveSnapshot
import io.github.matanboo.netshift.data.MetricsResponse
import io.github.matanboo.netshift.data.NotificationsView
import io.github.matanboo.netshift.data.Prefs
import io.github.matanboo.netshift.data.StatusSnapshot
import java.io.File
import io.github.matanboo.netshift.i18n.Lang
import io.github.matanboo.netshift.i18n.Strings
import io.github.matanboo.netshift.logic.AppMenu
import io.github.matanboo.netshift.logic.AppTab
import io.github.matanboo.netshift.logic.CommandBodies
import io.github.matanboo.netshift.logic.ConnectProblem
import io.github.matanboo.netshift.logic.ConnectionErrors
import io.github.matanboo.netshift.logic.Formatters
import io.github.matanboo.netshift.logic.HeroHealth
import io.github.matanboo.netshift.logic.HistoryFilter
import io.github.matanboo.netshift.logic.MenuSearch
import io.github.matanboo.netshift.logic.ModeLabels
import io.github.matanboo.netshift.logic.ScreenLogic
import io.github.matanboo.netshift.logic.SetupLaunch
import io.github.matanboo.netshift.logic.SupportFilenames
import io.github.matanboo.netshift.ui.Ui
import java.util.Locale
import java.util.concurrent.Executors

class MainActivity : AppCompatActivity() {
    private lateinit var prefs: Prefs
    private lateinit var strings: Strings
    private lateinit var supervisor: ConnectionSupervisor
    private lateinit var session: LiveSession
    private val io = Executors.newSingleThreadExecutor()

    private var tab = AppTab.DASHBOARD
    private var sectionId: String? = null
    private var searchOpen = false
    private var snapshot: LiveSnapshot? = null
    private var online = false
    private var lastError = ""
    private var liveMode = "connecting"
    private var support = FeatureSupport()
    private var notifications: NotificationsView? = null
    private var doctor: DoctorReport? = null
    private var metrics: MetricsResponse? = null
    private var metricsRange = "24h"
    private var interfaces: InterfacesResponse? = null
    private var integrations: IntegrationsStatus? = null
    private var configDoc: ConfigDocument? = null
    private var configDraft = ""
    private var configNote = ""
    private var safeApply = true
    private var historyQuery = ""
    private var historyMode = "all"
    private var historyLimit = 20
    private var extrasLoaded = false
    private var setupLaunchInFlight = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        prefs = Prefs(this)
        strings = Strings(prefs.language)
        if (prefs.startInKiosk && prefs.hasServer() && savedInstanceState == null) {
            startActivity(Intent(this, KioskActivity::class.java))
        }
        supervisor = ConnectionSupervisor(prefs)
        session = LiveSession(supervisor) { snap, isOnline, error, live ->
            if (snap != null) {
                snapshot = snap
                syncLanguageFromServer(snap.status.webLanguage)
            }
            online = isOnline
            lastError = if (isOnline) "" else friendly(error)
            liveMode = live
            renderChrome()
            if (searchOpen) return@LiveSession
            if (currentFocus == null || tab == AppTab.DASHBOARD || tab == AppTab.EVENTS) {
                renderTab()
            }
        }
        setContentView(R.layout.activity_dashboard)
        bindChrome()
        onBackPressedDispatcher.addCallback(
            this,
            object : OnBackPressedCallback(true) {
                override fun handleOnBackPressed() {
                    if (searchOpen) {
                        closeSearch()
                        return
                    }
                    if (sectionId != null) {
                        sectionId = null
                        renderTab()
                        findViewById<View>(R.id.dashScroll).scrollTo(0, 0)
                        return
                    }
                    isEnabled = false
                    onBackPressedDispatcher.onBackPressed()
                    isEnabled = true
                }
            },
        )
    }

    override fun onResume() {
        super.onResume()
        strings = Strings(prefs.language)
        applyLanguage()
        if (!prefs.hasServer()) {
            openSetupIfNeeded()
        } else {
            setupLaunchInFlight = false
            session.start()
            loadExtras()
        }
    }

    override fun onPause() {
        super.onPause()
        setupLaunchInFlight = false
        session.stop()
    }

    private fun openSetupIfNeeded() {
        if (!SetupLaunch.shouldOpen(prefs.hasServer(), setupLaunchInFlight)) return
        setupLaunchInFlight = true
        startActivity(Intent(this, SetupActivity::class.java))
    }

    override fun onDestroy() {
        super.onDestroy()
        session.shutdown()
        io.shutdownNow()
    }

    private fun bindChrome() {
        findViewById<Button>(R.id.dashLang).setOnClickListener {
            applyLocalLanguage(Lang.next(prefs.language), syncServer = true)
        }
        findViewById<Button>(R.id.dashKiosk).setOnClickListener {
            startActivity(Intent(this, KioskActivity::class.java))
        }
        findViewById<ImageButton>(R.id.dashSearch).setOnClickListener { openSearch() }
        val searchField = findViewById<EditText>(R.id.dashSearchField)
        searchField.addTextChangedListener(object : TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) {}
            override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) {}
            override fun afterTextChanged(s: Editable?) {
                if (searchOpen) renderSearchResults(s?.toString().orEmpty())
            }
        })
        searchField.setOnEditorActionListener { _, actionId, _ ->
            if (actionId == EditorInfo.IME_ACTION_SEARCH) {
                val first = MenuSearch.query(MenuSearch.index(prefs.language), searchField.text.toString()).firstOrNull()
                if (first != null) navigateTo(first.entry.tab, first.entry.sectionId)
                true
            } else {
                false
            }
        }
        findViewById<Button>(R.id.navStatus).setOnClickListener { select(AppTab.DASHBOARD) }
        findViewById<Button>(R.id.navLinks).setOnClickListener { select(AppTab.LINKS) }
        findViewById<Button>(R.id.navNetwork).setOnClickListener { select(AppTab.NETWORK) }
        findViewById<Button>(R.id.navEvents).setOnClickListener { select(AppTab.EVENTS) }
        findViewById<Button>(R.id.navSettings).setOnClickListener { select(AppTab.SETTINGS) }
        applyLanguage()
    }

    private fun select(next: AppTab) {
        closeSearch(render = false)
        tab = next
        sectionId = null
        renderChrome()
        renderTab()
        findViewById<View>(R.id.dashScroll).scrollTo(0, 0)
    }

    private fun navigateTo(next: AppTab, nextSection: String?) {
        closeSearch(render = false)
        tab = next
        sectionId = nextSection
        renderChrome()
        renderTab()
        findViewById<View>(R.id.dashScroll).scrollTo(0, 0)
    }

    private fun applyLanguage() {
        val root = findViewById<View>(R.id.dashRoot)
        root.layoutDirection = if (strings.rtl) View.LAYOUT_DIRECTION_RTL else View.LAYOUT_DIRECTION_LTR
        findViewById<TextView>(R.id.dashBrand).text = strings.t("app")
        findViewById<Button>(R.id.dashLang).text = Lang.option(prefs.language).name
        findViewById<Button>(R.id.dashKiosk).text = strings.t("kiosk")
        findViewById<ImageButton>(R.id.dashSearch).contentDescription = strings.t("search")
        findViewById<EditText>(R.id.dashSearchField).hint = strings.t("searchHint")
        findViewById<EditText>(R.id.dashSearchField).textDirection =
            if (strings.rtl) View.TEXT_DIRECTION_RTL else View.TEXT_DIRECTION_LTR
        findViewById<Button>(R.id.navStatus).text = strings.t("tabDashboard")
        findViewById<Button>(R.id.navLinks).text = strings.t("tabLinks")
        findViewById<Button>(R.id.navNetwork).text = strings.t("tabNetwork")
        findViewById<Button>(R.id.navEvents).text = strings.t("tabEvents")
        findViewById<Button>(R.id.navSettings).text = strings.t("tabSettings")
        renderChrome()
        if (searchOpen) renderSearchResults(findViewById<EditText>(R.id.dashSearchField).text.toString())
    }

    private fun renderChrome() {
        val live = findViewById<TextView>(R.id.dashLive)
        live.text = when {
            !online && snapshot != null -> strings.t("reconnecting")
            !online -> strings.t("offline")
            liveMode == "sse" -> strings.t("live")
            else -> strings.t("polling")
        }
        live.setTextColor(
            ContextCompat.getColor(
                this,
                when {
                    online && liveMode == "sse" -> R.color.ok
                    online -> R.color.warn
                    else -> R.color.bad
                },
            ),
        )
        val banner = findViewById<TextView>(R.id.dashBanner)
        if (!online && lastError.isNotBlank()) {
            banner.visibility = View.VISIBLE
            banner.text = lastError
        } else {
            banner.visibility = View.GONE
        }
        val selected = Color.parseColor("#2DD4BF")
        val idle = Color.parseColor("#93A4B5")
        mapOf(
            AppTab.DASHBOARD to R.id.navStatus,
            AppTab.LINKS to R.id.navLinks,
            AppTab.NETWORK to R.id.navNetwork,
            AppTab.EVENTS to R.id.navEvents,
            AppTab.SETTINGS to R.id.navSettings,
        ).forEach { (item, id) ->
            findViewById<Button>(id).setTextColor(if (tab == item) selected else idle)
        }
    }

    private fun renderTab() {
        val host = findViewById<LinearLayout>(R.id.dashContent)
        host.removeAllViews()
        val status = snapshot?.status
        when (tab) {
            AppTab.DASHBOARD -> renderDashboard(host, status)
            AppTab.LINKS -> renderLinks(host, status)
            AppTab.NETWORK -> renderNetwork(host, status)
            AppTab.EVENTS -> renderEvents(host)
            AppTab.SETTINGS -> renderSettings(host, status)
        }
        if (searchOpen) renderSearchResults(findViewById<EditText>(R.id.dashSearchField).text.toString())
    }

    private fun renderSectionMenu(host: LinearLayout, menuTab: AppTab) {
        host.addView(menuSearchField())
        AppMenu.sectionsFor(menuTab).forEach { node ->
            host.addView(
                Ui.menuRow(
                    this,
                    strings.t(node.titleKey),
                    strings.t(AppMenu.tabRoot(menuTab).titleKey),
                    strings.rtl,
                ) { navigateTo(menuTab, node.id) },
            )
        }
    }

    private fun menuSearchField(): EditText {
        val field = Ui.field(this, "", strings.t("searchHint"))
        field.isFocusable = false
        field.isClickable = true
        field.setOnClickListener { openSearch() }
        return field
    }

    private fun addSectionHeader(host: LinearLayout, title: String) {
        host.addView(
            Ui.button(this, strings.t("back")) {
                sectionId = null
                renderTab()
                findViewById<View>(R.id.dashScroll).scrollTo(0, 0)
            },
        )
        host.addView(Ui.title(this, title, 20f))
        host.addView(Ui.spacer(this, 8))
    }

    private fun openSearch() {
        searchOpen = true
        val panel = findViewById<View>(R.id.dashSearchPanel)
        val field = findViewById<EditText>(R.id.dashSearchField)
        panel.visibility = View.VISIBLE
        field.hint = strings.t("searchHint")
        field.requestFocus()
        renderSearchResults(field.text.toString())
        field.post {
            val imm = getSystemService(INPUT_METHOD_SERVICE) as InputMethodManager
            imm.showSoftInput(field, InputMethodManager.SHOW_IMPLICIT)
        }
    }

    private fun closeSearch(render: Boolean = true) {
        if (!searchOpen && findViewById<View>(R.id.dashSearchPanel).visibility != View.VISIBLE) return
        searchOpen = false
        val field = findViewById<EditText>(R.id.dashSearchField)
        val imm = getSystemService(INPUT_METHOD_SERVICE) as InputMethodManager
        imm.hideSoftInputFromWindow(field.windowToken, 0)
        field.clearFocus()
        findViewById<View>(R.id.dashSearchPanel).visibility = View.GONE
        if (render) renderTab()
    }

    private fun renderSearchResults(raw: String) {
        val host = findViewById<LinearLayout>(R.id.dashSearchResults)
        host.removeAllViews()
        val query = raw.trim()
        if (query.isEmpty()) {
            host.addView(Ui.muted(this, strings.t("searchHint")))
            return
        }
        val hits = MenuSearch.query(MenuSearch.index(prefs.language), query)
        if (hits.isEmpty()) {
            host.addView(Ui.muted(this, strings.t("searchNoResults")))
            return
        }
        hits.forEach { hit ->
            host.addView(
                Ui.searchHit(this, hit.entry.title, hit.entry.path, strings.rtl) {
                    navigateTo(hit.entry.tab, hit.entry.sectionId)
                },
            )
        }
    }

    private fun renderDashboard(host: LinearLayout, status: StatusSnapshot?) {
        if (status?.configApply?.pending == true) {
            host.addView(safeApplyCard(status))
        }
        val tone = HeroHealth.tone(online, status)
        val hero = Ui.card(this)
        val kicker = when {
            !online -> strings.t("heroBad")
            tone.name == "GREEN" -> strings.t("heroOk")
            tone.name == "AMBER" -> strings.t("heroFail")
            else -> strings.t("heroBad")
        }
        hero.addView(Ui.muted(this, strings.t("routingThrough")))
        hero.addView(Ui.title(this, status?.active?.ifBlank { "—" } ?: "—", 28f))
        val active = status?.let { HeroHealth.activeInterface(it) }
        hero.addView(
            Ui.body(
                this,
                listOf(
                    roleLabel(status?.activeRole ?: ""),
                    modeLabel(status?.mode ?: ""),
                    strings.t("uptime") + " " + Formatters.ltr(status?.uptime ?: "—"),
                    strings.t("ping") + " " + Formatters.ltr(Formatters.latencyLabel(active)),
                    strings.t("loss") + " " + Formatters.ltr(Formatters.loss(active?.lossPct ?: 0.0)),
                ).joinToString("  ·  "),
            ),
        )
        hero.addView(Ui.muted(this, kicker))
        host.addView(hero)

        val actions = Ui.card(this)
        actions.addView(Ui.title(this, strings.t("tabLinks")))
        actions.addView(
            Ui.rowButtons(
                this,
                listOf(
                    strings.t("switchAuto") to { mutate { supervisor.returnToAuto() } },
                    strings.t("primary") to { mutate { supervisor.switchTo("primary") } },
                    strings.t("backup") to { mutate { supervisor.switchTo("backup") } },
                ),
                selected = when (status?.mode?.lowercase()) {
                    "auto" -> strings.t("switchAuto")
                    else -> null
                },
            ),
        )
        host.addView(actions)

        status?.interfaces.orEmpty().forEach { iface ->
            val card = Ui.card(this)
            card.addView(Ui.title(this, "${roleLabel(iface.role)} · ${iface.name}"))
            card.addView(
                Ui.pill(
                    this,
                    healthLabel(iface.state) + " · " + if (iface.name == status?.active) strings.t("active") else strings.t("standby"),
                    stateColor(iface.state),
                ),
            )
            card.addView(
                Ui.body(
                    this,
                    strings.t("latency") + " " + Formatters.ltr(Formatters.latencyLabel(iface)) +
                        "   " + strings.t("loss") + " " + Formatters.ltr(Formatters.loss(iface.lossPct)),
                ),
            )
            card.addView(
                Ui.muted(
                    this,
                    strings.t("rx") + " " + Formatters.ltr(Formatters.bytes(iface.rxBytes)) +
                        "   " + strings.t("tx") + " " + Formatters.ltr(Formatters.bytes(iface.txBytes)) +
                        "   " + strings.t("total") + " " + Formatters.ltr(Formatters.bytes(iface.totalBytes)),
                ),
            )
            if (iface.address.isNotBlank()) card.addView(Ui.muted(this, iface.address + "  gw " + iface.gateway))
            host.addView(card)
        }

        val chart = Ui.card(this)
        chart.addView(Ui.title(this, strings.t("historyChart")))
        chart.addView(
            Ui.rowButtons(
                this,
                listOf(
                    strings.t("metrics24h") to { metricsRange = "24h"; loadMetrics() },
                    strings.t("metrics7d") to { metricsRange = "7d"; loadMetrics() },
                ),
            ),
        )
        val series = metrics?.interfaces.orEmpty()
        if (series.isEmpty()) {
            chart.addView(Ui.muted(this, strings.t("unknown")))
        } else {
            series.forEach { s ->
                val last = s.points.lastOrNull()
                chart.addView(
                    Ui.body(
                        this,
                        s.name + "  " + Formatters.ltr(last?.avgLatencyMs?.let { String.format(Locale.US, "%.0f ms", it) } ?: "—") +
                            "  " + Formatters.ltr(last?.lossPct?.let { Formatters.loss(it) } ?: "—") +
                            "  n=" + Formatters.ltr(s.points.size.toString()),
                    ),
                )
            }
        }
        host.addView(chart)
    }

    private fun renderLinks(host: LinearLayout, status: StatusSnapshot?) {
        if (sectionId == null) {
            renderSectionMenu(host, AppTab.LINKS)
            return
        }
        addSectionHeader(host, strings.t(AppMenu.node(sectionId)?.titleKey ?: "tabLinks"))
        if (status == null) {
            host.addView(Ui.muted(this, strings.t("offline")))
            return
        }
        if (sectionId == AppMenu.LINKS_PRIORITY) {
        val chain = Ui.card(this)
        chain.addView(Ui.title(this, strings.t("priorityChain")))
        val names = (interfaces?.interfaces?.map { it.name } ?: status.interfaces.map { it.name }).toMutableList()
        names.forEachIndexed { index, name ->
            val row = Ui.body(this, "${index + 1}. $name")
            chain.addView(row)
            chain.addView(
                Ui.rowButtons(
                    this,
                    listOf(
                        strings.t("moveUp") to { reorder(ScreenLogic.movePriority(names, index, -1)) },
                        strings.t("moveDown") to { reorder(ScreenLogic.movePriority(names, index, 1)) },
                        strings.t("active") to { mutate { supervisor.switchTo(name) } },
                    ),
                ),
            )
        }
        if (!support.interfaces) chain.addView(Ui.muted(this, strings.t("unsupported")))
        host.addView(chain)
        }

        if (sectionId == AppMenu.LINKS_BALANCE) {
        val balance = Ui.card(this)
        balance.addView(Ui.title(this, strings.t("loadBalancing")))
        if (!ScreenLogic.showLoadBalance(status, support)) {
            balance.addView(Ui.muted(this, strings.t("unsupported")))
        } else {
            val lb = status.loadBalance
            balance.addView(Ui.muted(this, ModeLabels.balance(strings, lb.mode, lb.splitting)))
            balance.addView(
                Ui.rowButtons(
                    this,
                    listOf(
                        strings.t("balanceOff") to { mutateRaw(ApiPaths.BALANCE, CommandBodies.mode("off")) },
                        strings.t("balanceAuto") to { mutateRaw(ApiPaths.BALANCE, CommandBodies.mode("auto")) },
                        strings.t("balanceOn") to { mutateRaw(ApiPaths.BALANCE, CommandBodies.mode("on")) },
                    ),
                    selected = when (lb.mode) {
                        "auto" -> strings.t("balanceAuto")
                        "on" -> strings.t("balanceOn")
                        else -> strings.t("balanceOff")
                    },
                ),
            )
            val mbps = Ui.field(this, lb.overflowMbps.toInt().toString(), numeric = true)
            val lat = Ui.field(this, lb.overflowLatencyMs.toInt().toString(), numeric = true)
            val cool = Ui.field(this, lb.cooldownSec.toString(), numeric = true)
            balance.addView(Ui.muted(this, strings.t("overflowMbps")))
            balance.addView(mbps)
            balance.addView(Ui.muted(this, strings.t("overflowLatency")))
            balance.addView(lat)
            balance.addView(Ui.muted(this, strings.t("balanceCooldown")))
            balance.addView(cool)
            balance.addView(
                Ui.switch(this, strings.t("allowMetered"), lb.allowMetered) { checked ->
                    mutateRaw(ApiPaths.BALANCE, CommandBodies.loadBalance(null, checked, null, null, null, null))
                },
            )
            status.interfaces.forEach { iface ->
                val weight = Ui.field(this, (lb.weights[iface.name] ?: 1).toString(), numeric = true)
                balance.addView(Ui.muted(this, strings.t("balanceWeights") + " · " + iface.name))
                balance.addView(weight)
                weight.tag = iface.name
            }
            balance.addView(
                Ui.button(this, strings.t("apply"), accent = true) {
                    val weights = mutableMapOf<String, Int>()
                    for (i in 0 until balance.childCount) {
                        val child = balance.getChildAt(i)
                        val tag = child.tag as? String ?: continue
                        weights[tag] = (child as? android.widget.EditText)?.text?.toString()?.toIntOrNull() ?: 1
                    }
                    mutateRaw(
                        ApiPaths.BALANCE,
                        CommandBodies.loadBalance(
                            null,
                            null,
                            mbps.text.toString().toDoubleOrNull(),
                            lat.text.toString().toDoubleOrNull(),
                            cool.text.toString().toIntOrNull(),
                            weights,
                        ),
                    )
                },
            )
            lb.excluded.forEach { balance.addView(Ui.muted(this, it.name + " · " + it.reason)) }
        }
        host.addView(balance)
        }

        if (sectionId == AppMenu.LINKS_FAILOVER) {
        val profile = Ui.card(this)
        profile.addView(Ui.title(this, strings.t("failoverProfile")))
        val presets = status.profile.presets.ifEmpty { status.thresholds.presets }
        if (presets.isEmpty()) {
            profile.addView(Ui.muted(this, status.profile.current))
        } else {
            profile.addView(
                Ui.rowButtons(
                    this,
                    presets.map { preset ->
                        preset.name to { mutateRaw(ApiPaths.PROFILE, CommandBodies.profile(preset.name)) }
                    },
                    selected = status.profile.current,
                ),
            )
        }
        val th = status.thresholds
        val latTh = Ui.field(this, th.latencyThresholdMs.toInt().toString(), numeric = true)
        val lossTh = Ui.field(this, th.packetLossThreshold.toString(), numeric = true)
        val interval = Ui.field(this, th.probeInterval)
        val cooldown = Ui.field(this, th.cooldown)
        val recovery = Ui.field(this, th.recoveryWindow)
        profile.addView(Ui.muted(this, strings.t("latencyThreshold"))); profile.addView(latTh)
        profile.addView(Ui.muted(this, strings.t("lossThreshold"))); profile.addView(lossTh)
        profile.addView(Ui.muted(this, strings.t("probeInterval"))); profile.addView(interval)
        profile.addView(Ui.muted(this, strings.t("cooldown"))); profile.addView(cooldown)
        profile.addView(Ui.muted(this, strings.t("recoveryWindow"))); profile.addView(recovery)
        profile.addView(
            Ui.button(this, strings.t("apply"), accent = true) {
                mutateStatus(
                    ApiPaths.THRESHOLDS,
                    CommandBodies.thresholds(
                        latTh.text.toString().toDoubleOrNull(),
                        lossTh.text.toString().toDoubleOrNull(),
                        interval.text.toString(),
                        cooldown.text.toString(),
                        recovery.text.toString(),
                    ),
                )
            },
        )
        host.addView(profile)
        }

        if (sectionId == AppMenu.LINKS_SAVER) {
        val saver = Ui.card(this)
        saver.addView(Ui.title(this, strings.t("cellularSaver")))
        saver.addView(Ui.switch(this, strings.t("cellularSaver"), status.cellularSaver.enabled) {
            mutateStatus(ApiPaths.ECO_STANDBY, CommandBodies.ecoStandby(it, null, null))
        })
        val interval = Ui.field(this, status.cellularSaver.intervalSeconds.toString(), numeric = true)
        saver.addView(interval)
        saver.addView(
            Ui.rowButtons(
                this,
                listOf("10s", "30s", "60s", "120s").map { label ->
                    label to {
                        mutateStatus(ApiPaths.ECO_STANDBY, CommandBodies.ecoStandby(null, null, label.removeSuffix("s").toInt()))
                    }
                },
            ),
        )
        val selected = status.cellularSaver.interfaces.toMutableSet()
        status.interfaces.forEach { iface ->
            saver.addView(Ui.switch(this, iface.name, selected.contains(iface.name) || (selected.isEmpty() && iface.cellular)) {
                if (it) selected += iface.name else selected -= iface.name
            })
        }
        saver.addView(Ui.button(this, strings.t("apply"), accent = true) {
            mutateStatus(
                ApiPaths.ECO_STANDBY,
                CommandBodies.ecoStandby(null, selected.toList(), interval.text.toString().toIntOrNull()),
            )
        })
        host.addView(saver)
        }

        if (sectionId == AppMenu.LINKS_USAGE) {
        val usage = Ui.card(this)
        usage.addView(Ui.title(this, strings.t("dataUsage")))
        usage.addView(Ui.muted(this, status.usage.resetAt.ifBlank { "—" }))
        status.interfaces.forEach {
            usage.addView(Ui.body(this, it.name + "  " + Formatters.ltr(Formatters.bytes(it.totalBytes))))
        }
        usage.addView(Ui.button(this, strings.t("resetUsage")) { mutateStatus(ApiPaths.USAGE_RESET, "{}") })
        host.addView(usage)
        }

        if (sectionId == AppMenu.LINKS_CAP) {
        val cap = Ui.card(this)
        cap.addView(Ui.title(this, strings.t("dataCap")))
        cap.addView(Ui.switch(this, strings.t("dataCap"), status.dataCap.enabled) {
            mutateStatus(ApiPaths.DATA_CAP, CommandBodies.dataCap(it, null, null, null, null, null))
        })
        val capValue = Ui.field(this, status.dataCap.limitValue.toString(), numeric = true)
        cap.addView(capValue)
        cap.addView(
            Ui.rowButtons(
                this,
                listOf(
                    "MB" to { mutateStatus(ApiPaths.DATA_CAP, CommandBodies.dataCap(null, null, "MB", null, null, null)) },
                    "GB" to { mutateStatus(ApiPaths.DATA_CAP, CommandBodies.dataCap(null, null, "GB", null, null, null)) },
                ),
                selected = status.dataCap.limitUnit,
            ),
        )
        cap.addView(
            Ui.rowButtons(
                this,
                listOf(
                    strings.t("alertOnly") to { mutateStatus(ApiPaths.DATA_CAP, CommandBodies.dataCap(null, null, null, null, "alert_only", null)) },
                    strings.t("pauseFailover") to { mutateStatus(ApiPaths.DATA_CAP, CommandBodies.dataCap(null, null, null, null, "pause_failover", null)) },
                ),
            ),
        )
        val capIfaces = status.dataCap.interfaces.toMutableSet()
        status.interfaces.forEach { iface ->
            cap.addView(Ui.switch(this, iface.name, capIfaces.contains(iface.name) || (capIfaces.isEmpty() && iface.cellular)) {
                if (it) capIfaces += iface.name else capIfaces -= iface.name
            })
        }
        cap.addView(Ui.muted(this, Formatters.ltr(Formatters.bytes(status.dataCap.usedBytes)) + " · " + Formatters.ltr(String.format(Locale.US, "%.1f%%", status.dataCap.usedPercent))))
        cap.addView(Ui.button(this, strings.t("apply"), accent = true) {
            mutateStatus(
                ApiPaths.DATA_CAP,
                CommandBodies.dataCap(null, capValue.text.toString().toDoubleOrNull(), null, capIfaces.toList(), null, null),
            )
        })
        if (status.dataCap.reached) {
            cap.addView(Ui.button(this, strings.t("manualOverrideCap")) {
                mutateStatus(ApiPaths.DATA_CAP, CommandBodies.dataCap(null, null, null, null, null, true))
            })
        }
        host.addView(cap)
        }
    }

    private fun renderNetwork(host: LinearLayout, status: StatusSnapshot?) {
        if (sectionId == null) {
            renderSectionMenu(host, AppTab.NETWORK)
            return
        }
        addSectionHeader(host, strings.t(AppMenu.node(sectionId)?.titleKey ?: "tabNetwork"))
        if (status == null) {
            host.addView(Ui.muted(this, strings.t("offline")))
            return
        }
        if (sectionId == AppMenu.NETWORK_DHCP) {
        host.addView(toggleCard(strings.t("autoDhcp"), status.autoDhcp) { mutate { supervisor.setAutoDhcp(it) } })
        }
        if (sectionId == AppMenu.NETWORK_VPN) {
        host.addView(modeCard(strings.t("vpnCompat"), status.vpn.mode, listOf("auto", "protect", "off"), support.vpn) {
            mutateStatus(ApiPaths.VPN, CommandBodies.mode(it))
        }.also { card ->
            status.vpn.interfaces.forEach { card.addView(Ui.muted(this, it.kind + " " + it.name + if (it.up) " up" else " down")) }
            if (status.vpn.reason.isNotBlank()) card.addView(Ui.muted(this, status.vpn.reason))
        })
        }
        if (sectionId == AppMenu.NETWORK_DNS) {
        host.addView(modeCard(strings.t("dnsCompat"), status.dns.mode, listOf("auto", "off"), support.dns) {
            mutateRaw(ApiPaths.DNS, CommandBodies.mode(it))
        }.also { card ->
            card.addView(Ui.muted(this, status.dns.backend + " " + status.dns.servers.joinToString()))
            card.addView(Ui.button(this, strings.t("dnsFlush")) { mutateRaw(ApiPaths.DNS, CommandBodies.modeAndAction(null, "flush")) })
        })
        }
        if (sectionId == AppMenu.NETWORK_NETMGR) {
        host.addView(modeCard(strings.t("netmgrCompat"), status.networkManager.mode, listOf("auto", "enabled", "disabled"), true) {
            mutateStatus(ApiPaths.NETWORK_MANAGER, CommandBodies.mode(it))
        }.also { card ->
            card.addView(Ui.muted(this, status.networkManager.detectedManagers.joinToString().ifBlank { "—" }))
        })
        }
        if (sectionId == AppMenu.NETWORK_CONNTRACK) {
        host.addView(modeCard(strings.t("conntrackCompat"), status.conntrack.mode, listOf("auto", "off"), support.conntrack) {
            mutateRaw(ApiPaths.CONNTRACK, CommandBodies.mode(it))
        }.also { card ->
            card.addView(Ui.muted(this, status.conntrack.detectedBridges.joinToString().ifBlank { "—" }))
            card.addView(Ui.button(this, strings.t("conntrackFlush")) { mutateRaw(ApiPaths.CONNTRACK, CommandBodies.modeAndAction(null, "flush")) })
        })
        }
        if (sectionId == AppMenu.NETWORK_IPV6) {
        host.addView(modeCard(strings.t("ipv6Failover"), status.ipv6.mode, listOf("auto", "off"), support.ipv6) {
            mutateRaw(ApiPaths.IPV6, CommandBodies.mode(it))
        })
        }
        if (sectionId == AppMenu.NETWORK_RPFILTER) {
        host.addView(modeCard(strings.t("rpfilterCompat"), status.rpFilter.mode, listOf("auto", "off"), support.rpfilter) {
            mutateRaw(ApiPaths.RPFILTER, CommandBodies.mode(it))
        })
        }

        if (sectionId == AppMenu.NETWORK_RECOVERY) {
        val recovery = Ui.card(this)
        recovery.addView(Ui.title(this, strings.t("autoRecovery")))
        if (!support.recovery) {
            recovery.addView(Ui.muted(this, strings.t("unsupported")))
        } else {
            recovery.addView(Ui.switch(this, strings.t("autoRecovery"), status.recovery.enabled) {
                mutateRaw(ApiPaths.RECOVERY, CommandBodies.recovery(it, null, null, null, null, null, null))
            })
            val after = Ui.field(this, status.recovery.after)
            val cool = Ui.field(this, status.recovery.cooldown)
            val max = Ui.field(this, status.recovery.maxAttempts.toString(), numeric = true)
            val hook = Ui.field(this, status.recovery.hookCommand)
            recovery.addView(Ui.muted(this, strings.t("recoveryAfter"))); recovery.addView(after)
            recovery.addView(Ui.muted(this, strings.t("recoveryCooldown"))); recovery.addView(cool)
            recovery.addView(Ui.muted(this, strings.t("recoveryMaxAttempts"))); recovery.addView(max)
            recovery.addView(Ui.muted(this, strings.t("recoveryHook"))); recovery.addView(hook)
            recovery.addView(
                Ui.rowButtons(
                    this,
                    listOf(
                        "USB" to { mutateRaw(ApiPaths.RECOVERY, CommandBodies.recovery(null, null, null, "usb", null, null, null)) },
                        strings.t("all") to { mutateRaw(ApiPaths.RECOVERY, CommandBodies.recovery(null, null, null, "all", null, null, null)) },
                    ),
                    selected = if (status.recovery.scope == "all") strings.t("all") else "USB",
                ),
            )
            recovery.addView(
                Ui.button(this, strings.t("apply"), accent = true) {
                    mutateRaw(
                        ApiPaths.RECOVERY,
                        CommandBodies.recovery(
                            null,
                            after.text.toString(),
                            cool.text.toString(),
                            null,
                            max.text.toString().toIntOrNull(),
                            hook.text.toString(),
                            null,
                        ),
                    )
                },
            )
            status.recovery.links.forEach {
                recovery.addView(Ui.muted(this, it.name + " · " + it.state + " · " + it.lastResult))
                recovery.addView(Ui.button(this, strings.t("test") + " " + it.name) {
                    mutateRaw(ApiPaths.RECOVERY, CommandBodies.recovery(null, null, null, null, null, null, it.name))
                })
            }
        }
        host.addView(recovery)
        }

        if (sectionId == AppMenu.NETWORK_SPEEDTEST) {
        val speed = Ui.card(this)
        speed.addView(Ui.title(this, strings.t("speedtest")))
        if (!support.speedtest) {
            speed.addView(Ui.muted(this, strings.t("unsupported")))
        } else {
            status.interfaces.forEach { iface ->
                val result = status.speedtest.results[iface.name]
                speed.addView(
                    Ui.body(
                        this,
                        iface.name + "  " + (result?.let {
                            Formatters.ltr(String.format(Locale.US, "↓ %.1f  ↑ %.1f  ping %.0f", it.downloadMbps, it.uploadMbps, it.pingMs))
                        } ?: "—"),
                    ),
                )
                speed.addView(Ui.button(this, strings.t("runSpeedtest") + " " + iface.name) {
                    mutateRaw(ApiPaths.SPEEDTEST, CommandBodies.speedtest(iface.name))
                })
            }
        }
        host.addView(speed)
        }

        if (sectionId == AppMenu.NETWORK_SIMTEST) {
        val sim = Ui.card(this)
        sim.addView(Ui.title(this, strings.t("simTest")))
        if (status.failoverTest.running) {
            sim.addView(Ui.muted(this, strings.t("testMode") + " " + Formatters.ltr(status.failoverTest.remainingSeconds.toInt().toString() + "s")))
        }
        sim.addView(Ui.button(this, strings.t("testFailover"), accent = true) {
            mutateStatus(ApiPaths.FAILOVER_TEST, CommandBodies.failoverTest(15))
        })
        host.addView(sim)
        }

        if (sectionId == AppMenu.NETWORK_DOCTOR) {
        val doc = Ui.card(this)
        doc.addView(Ui.title(this, strings.t("doctorTitle")))
        if (!support.doctor) {
            doc.addView(Ui.muted(this, strings.t("unsupported")))
        } else {
            doctor?.let { report ->
                doc.addView(Ui.body(this, "ok=${report.ok}  pass=${report.passed}  warn=${report.warned}  fail=${report.failed}"))
                report.checks.forEach { doc.addView(Ui.muted(this, it.status + " · " + it.name + " · " + it.detail)) }
            }
            doc.addView(Ui.button(this, strings.t("doctorRun")) { loadDoctor() })
        }
        host.addView(doc)
        }

        if (sectionId == AppMenu.NETWORK_SUPPORT) {
        val bundle = Ui.card(this)
        bundle.addView(Ui.title(this, strings.t("supportBundle")))
        if (!support.supportBundle) {
            bundle.addView(Ui.muted(this, strings.t("unsupported")))
        } else {
            bundle.addView(Ui.button(this, strings.t("supportBundle"), accent = true) { saveSupportBundle() })
        }
        host.addView(bundle)
        }
    }

    private fun safeApplyCard(status: StatusSnapshot): LinearLayout {
        val card = Ui.card(this)
        card.addView(Ui.title(this, strings.t("safeApplyBannerTitle")))
        val secs = kotlin.math.max(0.0, kotlin.math.ceil(status.configApply.remainingSeconds)).toInt()
        card.addView(Ui.body(this, strings.t("safeApplyCountdown").replace("{seconds}", secs.toString())))
        card.addView(Ui.button(this, strings.t("safeApplyConfirm"), accent = true) {
            mutateRaw(ApiPaths.CONFIG_CONFIRM, "{}")
            loadConfig()
        })
        card.addView(Ui.button(this, strings.t("safeApplyRollback")) {
            mutateRaw(ApiPaths.CONFIG_ROLLBACK, "{}")
            loadConfig()
        })
        return card
    }

    private fun renderEvents(host: LinearLayout) {
        val filter = Ui.card(this)
        filter.addView(Ui.title(this, strings.t("history")))
        val query = Ui.field(this, historyQuery, strings.t("filter"))
        filter.addView(query)
        filter.addView(
            Ui.rowButtons(
                this,
                listOf(
                    strings.t("all") to { historyMode = "all"; historyQuery = query.text.toString(); renderTab() },
                    strings.t("auto") to { historyMode = "auto"; historyQuery = query.text.toString(); renderTab() },
                    strings.t("manual") to { historyMode = "manual"; historyQuery = query.text.toString(); renderTab() },
                    strings.t("testMode") to { historyMode = "test"; historyQuery = query.text.toString(); renderTab() },
                ),
            ),
        )
        filter.addView(Ui.button(this, strings.t("filter")) {
            historyQuery = query.text.toString()
            renderTab()
        })
        host.addView(filter)
        val events = HistoryFilter.apply(snapshot?.history.orEmpty(), historyQuery, historyMode)
        if (events.isEmpty()) {
            host.addView(Ui.muted(this, strings.t("noHistory")))
            return
        }
        events.take(historyLimit).forEach { ev -> host.addView(eventCard(ev)) }
        if (events.size > historyLimit) {
            host.addView(Ui.button(this, strings.t("showMore")) {
                historyLimit += 20
                renderTab()
            })
        }
    }

    private fun renderSettings(host: LinearLayout, status: StatusSnapshot?) {
        if (sectionId == null) {
            renderSectionMenu(host, AppTab.SETTINGS)
            return
        }
        addSectionHeader(host, strings.t(AppMenu.node(sectionId)?.titleKey ?: "tabSettings"))

        if (sectionId == AppMenu.SETTINGS_KIOSK) {
        val kiosk = Ui.card(this)
        kiosk.addView(Ui.title(this, strings.t("kioskDisplay")))
        kiosk.addView(Ui.button(this, strings.t("serverSettings")) {
            startActivity(Intent(this, SetupActivity::class.java))
        })
        kiosk.addView(Ui.button(this, strings.t("kiosk"), accent = true) {
            startActivity(Intent(this, KioskActivity::class.java))
        })
        host.addView(kiosk)
        return
        }

        if (sectionId == AppMenu.SETTINGS_LANGUAGE) {
        val lang = Ui.card(this)
        lang.addView(Ui.title(this, strings.t("language")))
        Lang.ALL.chunked(3).forEach { group ->
            lang.addView(
                Ui.rowButtons(
                    this,
                    group.map { option ->
                        option.name to { applyLocalLanguage(option.code, syncServer = true) }
                    },
                    selected = Lang.option(prefs.language).name,
                ),
            )
        }
        host.addView(lang)
        return
        }

        if (status == null) {
            host.addView(Ui.muted(this, strings.t("offline")))
            return
        }

        if (sectionId == AppMenu.SETTINGS_NOTIFY) {
        val notify = Ui.card(this)
        notify.addView(Ui.title(this, strings.t("notifications")))
        val view = notifications
        if (!support.notifications || view == null) {
            notify.addView(Ui.muted(this, strings.t("unsupported")))
        } else {
            notify.addView(Ui.switch(this, strings.t("notifications"), view.enabled) {
                mutateRaw(ApiPaths.NOTIFICATIONS, CommandBodies.notifyMaster(it))
                loadNotifications()
            })
            notify.addView(Ui.switch(this, strings.t("eventFailover"), view.events.failover) {
                mutateRaw(ApiPaths.NOTIFICATIONS, CommandBodies.notifyEvents(failover = it))
                loadNotifications()
            })
            notify.addView(Ui.switch(this, strings.t("eventFailback"), view.events.failback) {
                mutateRaw(ApiPaths.NOTIFICATIONS, CommandBodies.notifyEvents(failback = it))
                loadNotifications()
            })
            notify.addView(Ui.switch(this, strings.t("eventManual"), view.events.manual) {
                mutateRaw(ApiPaths.NOTIFICATIONS, CommandBodies.notifyEvents(manual = it))
                loadNotifications()
            })
            notify.addView(Ui.switch(this, strings.t("eventLinkDown"), view.events.linkDown) {
                mutateRaw(ApiPaths.NOTIFICATIONS, CommandBodies.notifyEvents(linkDown = it))
                loadNotifications()
            })
            notify.addView(Ui.switch(this, strings.t("eventLinkUp"), view.events.linkUp) {
                mutateRaw(ApiPaths.NOTIFICATIONS, CommandBodies.notifyEvents(linkUp = it))
                loadNotifications()
            })
            view.channels.forEach { ch ->
                notify.addView(
                    Ui.switch(this, ch.name, ch.enabled) {
                        mutateRaw(ApiPaths.NOTIFICATIONS, CommandBodies.notifyChannelEnabled(ch.name, it))
                        loadNotifications()
                    },
                )
                val editors = linkedMapOf<String, android.widget.EditText>()
                ch.fields.forEach { (key, value) ->
                    val secret = key.contains("token") || key.contains("password") || key.contains("url") || key == "user_key" || key == "headers"
                    val shown = if (secret) "" else value
                    val hint = if (secret && ch.secretSet) strings.t("savedSecret") else key
                    val field = if (key == "headers") Ui.area(this, shown, hint) else Ui.field(this, shown, hint)
                    if (secret) field.inputType = android.text.InputType.TYPE_CLASS_TEXT or android.text.InputType.TYPE_TEXT_VARIATION_PASSWORD
                    if (key == "headers") {
                        field.inputType = android.text.InputType.TYPE_CLASS_TEXT or android.text.InputType.TYPE_TEXT_FLAG_MULTI_LINE
                    }
                    notify.addView(Ui.muted(this, ch.name + " · " + key))
                    notify.addView(field)
                    editors[key] = field
                }
                notify.addView(Ui.button(this, strings.t("save") + " " + ch.name, accent = true) {
                    val fields = editors.mapValues { it.value.text.toString() }
                    mutateRaw(ApiPaths.NOTIFICATIONS, CommandBodies.notifyChannel(ch.name, ch.enabled, fields))
                    loadNotifications()
                })
                notify.addView(Ui.button(this, strings.t("test") + " " + ch.name) {
                    mutateRaw(ApiPaths.NOTIFICATIONS_TEST, CommandBodies.notifyTest(ch.name))
                })
            }
        }
        host.addView(notify)
        }

        if (sectionId == AppMenu.SETTINGS_HOOKS) {
        val hooks = Ui.card(this)
        hooks.addView(Ui.title(this, strings.t("hooksScripts")))
        if (!support.hooks) {
            hooks.addView(Ui.muted(this, strings.t("unsupported")))
        } else {
            hooks.addView(Ui.switch(this, strings.t("hooksScripts"), status.hooks.enabled) {
                mutateRaw(ApiPaths.HOOKS, CommandBodies.hooks(it, null, null, null, null, null))
            })
            val onFo = Ui.field(this, status.hooks.onFailover)
            val onFb = Ui.field(this, status.hooks.onFailback)
            val onDg = Ui.field(this, status.hooks.onDegraded)
            val timeout = Ui.field(this, status.hooks.timeout)
            hooks.addView(Ui.muted(this, strings.t("onFailover"))); hooks.addView(onFo)
            hooks.addView(Ui.muted(this, strings.t("onFailback"))); hooks.addView(onFb)
            hooks.addView(Ui.muted(this, strings.t("onDegraded"))); hooks.addView(onDg)
            hooks.addView(Ui.muted(this, strings.t("hookTimeout"))); hooks.addView(timeout)
            hooks.addView(Ui.button(this, strings.t("apply"), accent = true) {
                mutateRaw(
                    ApiPaths.HOOKS,
                    CommandBodies.hooks(null, onFo.text.toString(), onFb.text.toString(), onDg.text.toString(), timeout.text.toString(), null),
                )
            })
            hooks.addView(Ui.button(this, strings.t("testHook")) {
                mutateRaw(ApiPaths.HOOKS, CommandBodies.hooks(null, null, null, null, null, "failover"))
            })
        }
        host.addView(hooks)
        }

        if (sectionId == AppMenu.SETTINGS_SECURITY) {
        val auth = Ui.card(this)
        auth.addView(Ui.title(this, strings.t("passwordProtection")))
        auth.addView(Ui.muted(this, if (status.authEnabled) strings.t("on") else strings.t("off")))
        val current = Ui.field(this, "", strings.t("currentPassword"))
        current.inputType = android.text.InputType.TYPE_CLASS_TEXT or android.text.InputType.TYPE_TEXT_VARIATION_PASSWORD
        val next = Ui.field(this, "", strings.t("newPassword"))
        next.inputType = android.text.InputType.TYPE_CLASS_TEXT or android.text.InputType.TYPE_TEXT_VARIATION_PASSWORD
        auth.addView(current)
        auth.addView(next)
        auth.addView(Ui.button(this, strings.t("enablePassword"), accent = true) {
            mutateRaw(ApiPaths.AUTH, CommandBodies.auth("enable", next.text.toString(), current.text.toString()))
            prefs.password = next.text.toString()
        })
        auth.addView(Ui.button(this, strings.t("changePassword")) {
            mutateRaw(ApiPaths.AUTH, CommandBodies.auth("change", next.text.toString(), current.text.toString()))
            prefs.password = next.text.toString()
        })
        auth.addView(Ui.button(this, strings.t("disablePassword")) {
            mutateRaw(ApiPaths.AUTH, CommandBodies.auth("disable", "", current.text.toString()))
        })
        if (status.authEnabled) {
            auth.addView(Ui.button(this, strings.t("logout")) {
                mutateRaw(ApiPaths.LOGOUT, "{}")
            })
        }
        host.addView(auth)
        }

        if (sectionId == AppMenu.SETTINGS_USB) {
        host.addView(
            toggleCard(strings.t("trustUsbTether"), status.trustUsbTether) { enabled ->
                mutateRaw(ApiPaths.TRUST_USB, CommandBodies.enabled(enabled))
            }.also { card ->
                card.addView(Ui.muted(this, strings.t("trustUsbTetherHelp")))
                if (!support.trustUsb) card.addView(Ui.muted(this, strings.t("unsupported")))
            },
        )
        }

        if (sectionId == AppMenu.SETTINGS_CONFIG) {
        val cfg = Ui.card(this)
        cfg.addView(Ui.title(this, strings.t("configEditor")))
        cfg.addView(Ui.muted(this, strings.t("configEditorHelp")))
        if (status.configApply.pending) {
            host.addView(safeApplyCard(status))
        }
        if (!support.config) {
            cfg.addView(Ui.muted(this, strings.t("unsupported")))
        } else if (!status.authEnabled && prefs.password.isBlank()) {
            cfg.addView(Ui.muted(this, strings.t("configPasswordRequired")))
        } else {
            val yaml = Ui.area(this, configDraft.ifBlank { configDoc?.yaml.orEmpty() }, strings.t("configYaml"))
            yaml.setOnFocusChangeListener { _, hasFocus ->
                if (!hasFocus) configDraft = yaml.text.toString()
            }
            cfg.addView(yaml)
            cfg.addView(Ui.switch(this, strings.t("safeApplyToggle"), safeApply) { safeApply = it })
            cfg.addView(Ui.button(this, strings.t("configValidate")) {
                configDraft = yaml.text.toString()
                mutateRaw(ApiPaths.CONFIG_VALIDATE, CommandBodies.yaml(configDraft))
            })
            cfg.addView(Ui.button(this, strings.t("save"), accent = true) {
                configDraft = yaml.text.toString()
                mutateRaw(ApiPaths.CONFIG_APPLY, CommandBodies.configApply(configDraft, safeApply))
                loadConfig()
            })
            if (configNote.isNotBlank()) cfg.addView(Ui.muted(this, configNote))
            if (configDoc == null) loadConfig()
        }
        host.addView(cfg)
        }

        if (sectionId == AppMenu.SETTINGS_INTEGRATIONS) {
        val integ = Ui.card(this)
        integ.addView(Ui.title(this, strings.t("integrations")))
        val info = integrations ?: status.integrations
        if (!support.integrations && info.prometheusUrl.isBlank()) {
            integ.addView(Ui.muted(this, strings.t("unsupported")))
        } else {
            integ.addView(Ui.body(this, info.prometheusUrl.ifBlank { "/metrics" }))
            integ.addView(Ui.body(this, info.homeAssistantUrl.ifBlank { "/api/v1/integrations/homeassistant" }))
            if (info.homeAssistantYaml.isNotBlank()) integ.addView(Ui.muted(this, info.homeAssistantYaml.take(400)))
        }
        host.addView(integ)
        }
    }

    private fun applyLocalLanguage(code: String, syncServer: Boolean) {
        prefs.language = code
        strings = Strings(prefs.language)
        applyLanguage()
        renderTab()
        if (syncServer && support.webLang) {
            mutateRaw(ApiPaths.WEB_LANG, CommandBodies.language(prefs.language))
        }
    }

    private fun syncLanguageFromServer(code: String) {
        val next = Lang.fromDaemon(code) ?: return
        if (next == prefs.language) return
        prefs.language = next
        strings = Strings(prefs.language)
        applyLanguage()
        renderTab()
    }

    private fun toggleCard(title: String, checked: Boolean, onChange: (Boolean) -> Unit): LinearLayout {
        val card = Ui.card(this)
        card.addView(Ui.title(this, title))
        card.addView(Ui.switch(this, title, checked, onChange))
        return card
    }

    private fun modeCard(
        title: String,
        current: String,
        modes: List<String>,
        supported: Boolean,
        onMode: (String) -> Unit,
    ): LinearLayout {
        val card = Ui.card(this)
        card.addView(Ui.title(this, title))
        if (!supported) {
            card.addView(Ui.muted(this, strings.t("unsupported")))
        } else {
            card.addView(Ui.muted(this, ModeLabels.control(strings, current)))
            card.addView(
                Ui.rowButtons(
                    this,
                    modes.map { mode -> ModeLabels.control(strings, mode) to { onMode(mode) } },
                    selected = ModeLabels.control(strings, current),
                ),
            )
        }
        return card
    }

    private fun eventCard(ev: HistoryEvent): LinearLayout {
        val card = Ui.card(this)
        card.addView(Ui.title(this, ev.from + " → " + ev.to))
        card.addView(Ui.body(this, ev.reason.ifBlank { ModeLabels.event(strings, ev.mode) }))
        card.addView(Ui.muted(this, Formatters.ltr(Formatters.whenShort(ev.time)) + " · " + ModeLabels.event(strings, ev.mode)))
        return card
    }

    private fun reorder(names: List<String>) {
        if (!support.interfaces) {
            toast(strings.t("unsupported"))
            return
        }
        mutateRaw(ApiPaths.INTERFACES_REORDER, CommandBodies.reorder(names))
        loadInterfaces()
    }

    private fun mutate(block: () -> StatusSnapshot) {
        io.execute {
            try {
                val status = block()
                runOnUiThread {
                    snapshot = LiveSnapshot(status, snapshot?.history.orEmpty())
                    session.refreshNow()
                    renderTab()
                    toast(strings.t("saved"))
                }
            } catch (e: Exception) {
                runOnUiThread { toast(friendly(e.message ?: strings.t("failed"))) }
            }
        }
    }

    private fun mutateStatus(path: String, json: String) {
        mutate { supervisor.mutateStatus(path, json) }
    }

    private fun mutateRaw(path: String, json: String) {
        io.execute {
            try {
                supervisor.mutateRaw(path, json)
                runOnUiThread {
                    session.refreshNow()
                    loadExtras()
                    toast(strings.t("saved"))
                }
            } catch (e: Exception) {
                runOnUiThread {
                    if (e is ApiException && e.code == 404) {
                        markUnsupported(path)
                        renderTab()
                    }
                    if (e is ApiException && e.code == 403 && path.contains("config")) {
                        configNote = strings.t("configPasswordRequired")
                        renderTab()
                    }
                    toast(e.message ?: strings.t("failed"))
                }
            }
        }
    }

    private fun loadExtras() {
        io.execute {
            try {
                val nextNotifications = supervisor.fetchNotifications()
                val nextInterfaces = supervisor.fetchInterfaces()
                val nextIntegrations = supervisor.fetchIntegrations()
                val nextMetrics = try {
                    supervisor.fetchMetrics(metricsRange)
                } catch (_: Exception) {
                    metrics
                }
                val nextHooks = supervisor.fetchHooks()
                runOnUiThread {
                    notifications = nextNotifications
                    interfaces = nextInterfaces
                    integrations = nextIntegrations
                    metrics = nextMetrics
                    support = support.copy(
                        notifications = nextNotifications != null,
                        hooks = nextHooks != null || snapshot?.status?.hooks != null,
                        interfaces = nextInterfaces != null,
                        integrations = nextIntegrations != null,
                    )
                    extrasLoaded = true
                    if (tab != AppTab.DASHBOARD) renderTab()
                }
            } catch (_: Exception) {
                runOnUiThread { extrasLoaded = true }
            }
        }
    }

    private fun loadNotifications() {
        io.execute {
            try {
                val next = supervisor.fetchNotifications()
                runOnUiThread {
                    notifications = next
                    renderTab()
                }
            } catch (_: Exception) {
            }
        }
    }

    private fun loadDoctor() {
        io.execute {
            try {
                val next = supervisor.fetchDoctor()
                runOnUiThread {
                    doctor = next
                    support = support.copy(doctor = next != null)
                    renderTab()
                }
            } catch (_: Exception) {
            }
        }
    }

    private fun loadMetrics() {
        io.execute {
            val next = try {
                supervisor.fetchMetrics(metricsRange)
            } catch (_: Exception) {
                metrics
            }
            runOnUiThread {
                metrics = next
                renderTab()
            }
        }
    }

    private fun loadInterfaces() {
        io.execute {
            try {
                val next = supervisor.fetchInterfaces()
                runOnUiThread {
                    interfaces = next
                    renderTab()
                }
            } catch (_: Exception) {
            }
        }
    }

    private fun markUnsupported(path: String) {
        support = when {
            path.contains("balance") -> support.copy(balance = false)
            path.contains("vpn") -> support.copy(vpn = false)
            path.contains("dns") -> support.copy(dns = false)
            path.contains("conntrack") -> support.copy(conntrack = false)
            path.contains("ipv6") -> support.copy(ipv6 = false)
            path.contains("rpfilter") -> support.copy(rpfilter = false)
            path.contains("recovery") -> support.copy(recovery = false)
            path.contains("hooks") -> support.copy(hooks = false)
            path.contains("speedtest") -> support.copy(speedtest = false)
            path.contains("notifications") -> support.copy(notifications = false)
            path.contains("interfaces") -> support.copy(interfaces = false)
            path.contains("web-lang") -> support.copy(webLang = false)
            path.contains("trust-usb") -> support.copy(trustUsb = false)
            path.contains("support-bundle") -> support.copy(supportBundle = false)
            path.contains("config") -> support.copy(config = false)
            else -> support
        }
    }

    private fun loadConfig() {
        io.execute {
            try {
                val doc = supervisor.fetchConfig()
                runOnUiThread {
                    if (doc == null) {
                        support = support.copy(config = false)
                    } else {
                        configDoc = doc
                        if (configDraft.isBlank()) configDraft = doc.yaml
                        configNote = ""
                    }
                    if (tab == AppTab.SETTINGS && sectionId == AppMenu.SETTINGS_CONFIG) renderTab()
                }
            } catch (e: Exception) {
                runOnUiThread {
                    configNote = when {
                        e is ApiException && e.code == 403 -> strings.t("configPasswordRequired")
                        else -> e.message ?: strings.t("failed")
                    }
                    if (tab == AppTab.SETTINGS && sectionId == AppMenu.SETTINGS_CONFIG) renderTab()
                }
            }
        }
    }

    private fun saveSupportBundle() {
        io.execute {
            try {
                val (name, bytes) = supervisor.downloadSupportBundle()
                val dir = getExternalFilesDir(null) ?: cacheDir
                val file = File(dir, SupportFilenames.sanitize(name))
                file.writeBytes(bytes)
                runOnUiThread { toast(strings.t("supportBundleReady") + ": " + file.absolutePath) }
            } catch (e: Exception) {
                runOnUiThread {
                    if (e is ApiException && e.code == 404) {
                        markUnsupported(ApiPaths.SUPPORT_BUNDLE)
                        renderTab()
                    }
                    toast(e.message ?: strings.t("failed"))
                }
            }
        }
    }

    private fun toast(msg: String) {
        Toast.makeText(this, msg, Toast.LENGTH_SHORT).show()
    }

    private fun friendly(error: String): String {
        val classified = ConnectionErrors.classify(Exception(error))
        return when (classified) {
            ConnectProblem.AUTH -> strings.t("badPassword")
            ConnectProblem.TIMEOUT -> strings.t("errTimeout")
            ConnectProblem.REFUSED -> strings.t("errRefused")
            ConnectProblem.UNREACHABLE -> strings.t("errUnreachable")
            ConnectProblem.DNS -> strings.t("errDns")
            else -> error.ifBlank { strings.t("offline") }
        }
    }

    private fun roleLabel(role: String): String = when (role.lowercase()) {
        "backup" -> strings.t("backup")
        "standby" -> strings.t("standby")
        else -> strings.t("primary")
    }

    private fun modeLabel(mode: String): String = when (mode.lowercase()) {
        "manual" -> strings.t("manual")
        "test" -> strings.t("testMode")
        else -> strings.t("auto")
    }

    private fun healthLabel(state: String): String = when (state.lowercase()) {
        "up" -> strings.t("healthy")
        "degraded" -> strings.t("degraded")
        "down" -> strings.t("down")
        else -> strings.t("unknown")
    }

    private fun stateColor(state: String): Int = when (state.lowercase()) {
        "up" -> Color.parseColor("#34D399")
        "degraded" -> Color.parseColor("#FBBF24")
        "down" -> Color.parseColor("#FB7185")
        else -> Color.parseColor("#93A4B5")
    }
}
