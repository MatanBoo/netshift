package io.github.matanboo.netshift

import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.res.Configuration
import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.os.BatteryManager
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.Gravity
import android.view.MotionEvent
import android.view.View
import android.view.WindowManager
import android.widget.Button
import android.widget.ImageButton
import android.widget.LinearLayout
import android.widget.TextView
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import io.github.matanboo.netshift.data.ApiPaths
import io.github.matanboo.netshift.data.ConnectionSupervisor
import io.github.matanboo.netshift.data.HeroTone
import io.github.matanboo.netshift.data.HistoryEvent
import io.github.matanboo.netshift.data.InterfaceStatus
import io.github.matanboo.netshift.data.LiveSession
import io.github.matanboo.netshift.data.Prefs
import io.github.matanboo.netshift.data.StatusSnapshot
import io.github.matanboo.netshift.i18n.Lang
import io.github.matanboo.netshift.i18n.Strings
import io.github.matanboo.netshift.logic.CommandBodies
import io.github.matanboo.netshift.logic.ConnectProblem
import io.github.matanboo.netshift.logic.ConnectionErrors
import io.github.matanboo.netshift.logic.Formatters
import io.github.matanboo.netshift.logic.HeroHealth
import io.github.matanboo.netshift.logic.NightSchedule
import io.github.matanboo.netshift.logic.SetupLaunch
import java.util.Calendar
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean

class KioskActivity : AppCompatActivity() {
    private lateinit var prefs: Prefs
    private lateinit var strings: Strings
    private lateinit var supervisor: ConnectionSupervisor
    private lateinit var session: LiveSession

    private val main = Handler(Looper.getMainLooper())
    private val io = Executors.newSingleThreadExecutor()
    private val busy = AtomicBoolean(false)

    private var status: StatusSnapshot? = null
    private var history: List<HistoryEvent> = emptyList()
    private var online = false
    private var lastError = ""
    private var controlsUnlocked = false
    private var lastHistoryAt = 0L
    private var burnInStep = 0
    private var awakeUntilMs = 0L
    private var lastTone: HeroTone? = null
    private var dimmed = false
    private var setupLaunchInFlight = false

    private val displayTick = object : Runnable {
        override fun run() {
            applyDisplayPolicy()
            main.postDelayed(this, 2000)
        }
    }

    private val burnIn = object : Runnable {
        override fun run() {
            if (dimmed) {
                burnInStep = (burnInStep + 1) % 8
                val host = findViewById<View>(R.id.shiftHost)
                val dx = ((burnInStep % 4) - 1.5f) * 2f
                val dy = (((burnInStep / 2) % 4) - 1.5f) * 2f
                host.translationX = dx
                host.translationY = dy
            }
            main.postDelayed(this, 60_000)
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        prefs = Prefs(this)
        strings = Strings(prefs.language)
        supervisor = ConnectionSupervisor(prefs)
        session = LiveSession(supervisor) { snap, isOnline, error, _ ->
            if (snap != null) {
                status = snap.status
                history = snap.history
                val next = Lang.fromDaemon(snap.status.webLanguage)
                if (next != null && next != prefs.language) {
                    prefs.language = next
                    strings = Strings(prefs.language)
                    applyLanguageChrome()
                }
            }
            val wasOnline = online
            online = isOnline
            lastError = if (isOnline) "" else friendlyError(Exception(error))
            val tone = HeroHealth.tone(online, status)
            if (lastTone == HeroTone.GREEN && tone != HeroTone.GREEN) wakeScreen()
            if (wasOnline && !online) wakeScreen()
            lastTone = tone
            render()
        }
        setContentView(R.layout.activity_main)
        applyLegacyLockScreenFlags()
        applyDisplayCutout()
        bindChrome()
        applyDisplayPolicy()
        hideSystemBars()
    }

    override fun onResume() {
        super.onResume()
        strings = Strings(prefs.language)
        applyDisplayPolicy()
        hideSystemBars()
        applyLanguageChrome()
        if (!prefs.hasServer()) {
            openSetupIfNeeded()
        } else {
            setupLaunchInFlight = false
            session.start()
            main.removeCallbacks(displayTick)
            main.post(displayTick)
            main.removeCallbacks(burnIn)
            main.post(burnIn)
        }
    }

    override fun onPause() {
        super.onPause()
        setupLaunchInFlight = false
        session.stop()
        main.removeCallbacks(displayTick)
        main.removeCallbacks(burnIn)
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

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (hasFocus) hideSystemBars()
    }

    override fun dispatchTouchEvent(ev: MotionEvent): Boolean {
        if (ev.action == MotionEvent.ACTION_DOWN) wakeScreen()
        return super.dispatchTouchEvent(ev)
    }

    private fun bindChrome() {
        findViewById<Button>(R.id.btnLang).setOnClickListener {
            prefs.language = Lang.next(prefs.language)
            strings = Strings(prefs.language)
            applyLanguageChrome()
            render()
            io.execute {
                try {
                    supervisor.mutateRaw(
                        ApiPaths.WEB_LANG,
                        CommandBodies.language(prefs.language),
                    )
                } catch (_: Exception) {
                }
            }
        }
        findViewById<ImageButton>(R.id.btnSettings).setOnClickListener {
            startActivity(Intent(this, SetupActivity::class.java))
        }
        findViewById<Button>(R.id.btnControls).setOnClickListener {
            if (prefs.kioskLock && !controlsUnlocked) return@setOnClickListener
            startActivity(Intent(this, MainActivity::class.java))
            finish()
        }
        findViewById<ImageButton>(R.id.btnLock).setOnClickListener {
            controlsUnlocked = !controlsUnlocked
            applyLock()
        }
        findViewById<Button>(R.id.btnPrimary).setOnClickListener { runControl { supervisor.switchTo("primary") } }
        findViewById<Button>(R.id.btnBackup).setOnClickListener { runControl { supervisor.switchTo("backup") } }
        findViewById<Button>(R.id.btnAuto).setOnClickListener { runControl { supervisor.returnToAuto() } }
        applyLock()
        applyLanguageChrome()
    }

    private fun applyLanguageChrome() {
        val root = findViewById<View>(R.id.root)
        root.layoutDirection = if (strings.rtl) View.LAYOUT_DIRECTION_RTL else View.LAYOUT_DIRECTION_LTR
        findViewById<TextView>(R.id.brand).text = strings.t("app")
        findViewById<Button>(R.id.btnLang).text = Lang.option(prefs.language).name
        findViewById<TextView>(R.id.historyTitle).text = strings.t("history")
        findViewById<Button>(R.id.btnPrimary).text = strings.t("switchPrimary")
        findViewById<Button>(R.id.btnBackup).text = strings.t("switchBackup")
        findViewById<Button>(R.id.btnAuto).text = strings.t("switchAuto")
        findViewById<Button>(R.id.btnControls).text = strings.t("openControls")
        applyLock()
    }

    private fun applyLock() {
        val lock = findViewById<ImageButton>(R.id.btnLock)
        lock.setImageResource(if (controlsUnlocked) R.drawable.ic_unlock else R.drawable.ic_lock)
        lock.contentDescription = strings.t(if (controlsUnlocked) "unlocked" else "locked")
        val enabled = controlsUnlocked && online
        findViewById<Button>(R.id.btnPrimary).isEnabled = enabled
        findViewById<Button>(R.id.btnBackup).isEnabled = enabled
        findViewById<Button>(R.id.btnAuto).isEnabled = enabled
        findViewById<View>(R.id.controls).alpha = if (controlsUnlocked) 1f else 0.45f
        val controls = findViewById<Button>(R.id.btnControls)
        controls.isEnabled = !prefs.kioskLock || controlsUnlocked
        controls.alpha = if (controls.isEnabled) 1f else 0.45f
    }

    private fun applyLegacyLockScreenFlags() {
        if (Build.VERSION.SDK_INT >= 27) {
            setShowWhenLocked(true)
            setTurnScreenOn(true)
        } else {
            @Suppress("DEPRECATION")
            window.addFlags(
                WindowManager.LayoutParams.FLAG_SHOW_WHEN_LOCKED or
                    WindowManager.LayoutParams.FLAG_TURN_SCREEN_ON,
            )
        }
    }

    private fun wakeScreen() {
        awakeUntilMs = System.currentTimeMillis() + 25_000
        applyDisplayPolicy()
    }

    private fun alertActive(): Boolean {
        if (!online) return status != null || lastError.isNotBlank()
        val tone = HeroHealth.tone(true, status)
        return tone != HeroTone.GREEN
    }

    private fun applyDisplayPolicy() {
        val charging = isCharging()
        val keepOn = prefs.keepScreenOn || charging
        if (keepOn) {
            window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        } else {
            window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        }
        val hour = Calendar.getInstance().get(Calendar.HOUR_OF_DAY)
        dimmed = NightSchedule.shouldDim(
            alwaysDim = prefs.nightMode,
            scheduleEnabled = prefs.nightSchedule,
            hour = hour,
            startHour = prefs.nightStartHour,
            endHour = prefs.nightEndHour,
            awakeUntilMs = awakeUntilMs,
            nowMs = System.currentTimeMillis(),
            alertActive = alertActive(),
        )
        val bg = if (dimmed) Color.BLACK else Color.parseColor("#070B12")
        findViewById<View>(R.id.root).setBackgroundColor(bg)
        val lp = window.attributes
        lp.screenBrightness = if (dimmed) 0.08f else WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_NONE
        window.attributes = lp
        if (!dimmed) {
            findViewById<View>(R.id.shiftHost).translationX = 0f
            findViewById<View>(R.id.shiftHost).translationY = 0f
        }
    }

    private fun applyDisplayCutout() {
        if (Build.VERSION.SDK_INT >= 28) {
            val lp = window.attributes
            lp.layoutInDisplayCutoutMode =
                WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES
            window.attributes = lp
        }
    }

    private fun hideSystemBars() {
        if (Build.VERSION.SDK_INT >= 30) {
            WindowCompat.setDecorFitsSystemWindows(window, false)
            val controller = WindowInsetsControllerCompat(window, window.decorView)
            controller.hide(WindowInsetsCompat.Type.systemBars())
            controller.systemBarsBehavior =
                WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        } else {
            @Suppress("DEPRECATION")
            window.decorView.systemUiVisibility = (
                View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY
                    or View.SYSTEM_UI_FLAG_FULLSCREEN
                    or View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
                    or View.SYSTEM_UI_FLAG_LAYOUT_STABLE
                    or View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN
                    or View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION
                )
        }
    }

    private fun isCharging(): Boolean {
        val filter = IntentFilter(Intent.ACTION_BATTERY_CHANGED)
        val battery = if (Build.VERSION.SDK_INT >= 33) {
            registerReceiver(null, filter, Context.RECEIVER_NOT_EXPORTED)
        } else {
            @Suppress("DEPRECATION")
            registerReceiver(null, filter)
        } ?: return false
        val status = battery.getIntExtra(BatteryManager.EXTRA_STATUS, -1)
        return status == BatteryManager.BATTERY_STATUS_CHARGING ||
            status == BatteryManager.BATTERY_STATUS_FULL
    }

    private fun refresh(forceHistory: Boolean) {
        if (!prefs.hasServer()) return
        if (!busy.compareAndSet(false, true)) return
        io.execute {
            try {
                val snap = supervisor.fetchStatus()
                val now = System.currentTimeMillis()
                val events = if (forceHistory || now - lastHistoryAt >= 10_000) {
                    lastHistoryAt = now
                    try {
                        supervisor.fetchHistory(8)
                    } catch (_: Exception) {
                        history
                    }
                } else {
                    history
                }
                main.post {
                    status = snap
                    history = events
                    online = true
                    lastError = ""
                    val tone = HeroHealth.tone(true, snap)
                    if (lastTone == HeroTone.GREEN && tone != HeroTone.GREEN) wakeScreen()
                    lastTone = tone
                    render()
                    busy.set(false)
                }
            } catch (e: Exception) {
                main.post {
                    val wasOnline = online
                    online = false
                    lastError = friendlyError(e)
                    if (wasOnline) wakeScreen()
                    render()
                    busy.set(false)
                }
            }
        }
    }

    private fun runControl(block: () -> StatusSnapshot) {
        if (!controlsUnlocked) return
        io.execute {
            try {
                val snap = block()
                main.post {
                    status = snap
                    online = true
                    session.refreshNow()
                    render()
                }
            } catch (e: Exception) {
                main.post {
                    lastError = friendlyError(e)
                    render()
                }
            }
        }
    }

    private fun friendlyError(e: Exception): String {
        return when (ConnectionErrors.classify(e)) {
            ConnectProblem.AUTH -> strings.t("badPassword")
            ConnectProblem.TIMEOUT -> strings.t("errTimeout")
            ConnectProblem.REFUSED -> strings.t("errRefused")
            ConnectProblem.UNREACHABLE -> strings.t("errUnreachable")
            ConnectProblem.DNS -> strings.t("errDns")
            else -> e.message ?: strings.t("offline")
        }
    }

    private fun render() {
        applyLock()
        applyDisplayPolicy()
        val live = findViewById<TextView>(R.id.livePill)
        live.text = when {
            online -> strings.t("live")
            status != null -> strings.t("reconnecting")
            else -> strings.t("offline")
        }
        live.setTextColor(
            ContextCompat.getColor(
                this,
                when {
                    online -> R.color.ok
                    status != null -> R.color.warn
                    else -> R.color.bad
                },
            ),
        )

        val tone = HeroHealth.tone(online, status)
        val hero = findViewById<LinearLayout>(R.id.hero)
        val heroColor = when (tone) {
            HeroTone.GREEN -> Color.parseColor("#065F46")
            HeroTone.AMBER -> Color.parseColor("#92400E")
            HeroTone.RED -> Color.parseColor("#9F1239")
        }
        hero.background = GradientDrawable().apply {
            cornerRadius = 18f * resources.displayMetrics.density
            setColor(if (dimmed) darken(heroColor) else heroColor)
        }

        val snap = status
        val active = snap?.let { HeroHealth.activeInterface(it) }
        val kicker = when {
            !online -> strings.t("heroBad")
            tone == HeroTone.GREEN -> strings.t("heroOk")
            tone == HeroTone.AMBER -> strings.t("heroFail")
            else -> strings.t("heroBad")
        }
        findViewById<TextView>(R.id.heroKicker).text = kicker
        findViewById<TextView>(R.id.heroIface).text = snap?.active?.ifBlank { "—" } ?: "—"
        val role = roleLabel(snap?.activeRole ?: active?.role ?: "")
        val mode = modeLabel(snap?.mode ?: "")
        findViewById<TextView>(R.id.heroMeta).text = listOf(role, mode, snap?.uptime ?: "")
            .filter { it.isNotBlank() }
            .joinToString("  ·  ")
        findViewById<TextView>(R.id.heroLatency).text =
            strings.t("latency") + "\u00A0" + Formatters.ltr(Formatters.latencyLabel(active))
        findViewById<TextView>(R.id.heroLoss).text =
            strings.t("loss") + "\u00A0" + Formatters.ltr(Formatters.loss(active?.lossPct ?: 0.0))

        renderCards(snap)
        renderHistory()
        if (!online && lastError.isNotBlank()) {
            findViewById<TextView>(R.id.heroMeta).text = lastError
        }
    }

    private fun renderCards(snap: StatusSnapshot?) {
        val landscape = resources.configuration.orientation == Configuration.ORIENTATION_LANDSCAPE
        val portraitScroll = findViewById<View>(R.id.cardsScroll)
        val landScroll = findViewById<View>(R.id.cardsScrollLand)
        portraitScroll.visibility = if (landscape) View.GONE else View.VISIBLE
        landScroll.visibility = if (landscape) View.VISIBLE else View.GONE
        val host = findViewById<LinearLayout>(if (landscape) R.id.cardsLand else R.id.cards)
        host.removeAllViews()
        host.orientation = if (landscape) LinearLayout.HORIZONTAL else LinearLayout.VERTICAL
        val ifaces = snap?.interfaces.orEmpty()
        if (ifaces.isEmpty()) {
            host.addView(emptyCard(strings.t(if (online) "unknown" else "offline")))
            return
        }
        val density = resources.displayMetrics.density
        ifaces.forEach { iface ->
            val card = ifaceCard(iface, snap!!)
            val lp = if (landscape) {
                LinearLayout.LayoutParams((280 * density).toInt(), LinearLayout.LayoutParams.MATCH_PARENT).apply {
                    marginEnd = (8 * density).toInt()
                }
            } else {
                LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.MATCH_PARENT,
                    LinearLayout.LayoutParams.WRAP_CONTENT,
                ).apply { bottomMargin = (8 * density).toInt() }
            }
            host.addView(card, lp)
        }
    }

    private fun ifaceCard(iface: InterfaceStatus, snap: StatusSnapshot): View {
        val density = resources.displayMetrics.density
        val pad = (12 * density).toInt()
        val card = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(pad, pad, pad, pad)
            background = GradientDrawable().apply {
                cornerRadius = 16f * density
                setColor(if (dimmed) Color.parseColor("#050505") else Color.parseColor("#101826"))
                setStroke((1 * density).toInt(), Color.parseColor("#22FFFFFF"))
            }
        }
        val title = TextView(this).apply {
            text = "${roleLabel(iface.role)}  ·  ${strings.t("priority")}${iface.priority}  ·  ${iface.name}"
            setTextColor(Color.parseColor("#E8EEF4"))
            textSize = 16f
            paint.isFakeBoldText = true
        }
        val badges = TextView(this).apply {
            val bits = mutableListOf(healthLabel(iface.state))
            bits += if (iface.name == snap.active) strings.t("active") else strings.t("standby")
            if (iface.cellular) bits += strings.t("cellular")
            if (snap.cellularSaver.enabled && snap.cellularSaver.interfaces.contains(iface.name)) {
                bits += strings.t("saver")
            }
            if (snap.dataCap.enabled && (snap.dataCap.interfaces.isEmpty() || snap.dataCap.interfaces.contains(iface.name))) {
                bits += if (snap.dataCap.reached) strings.t("capReached") else strings.t("cap")
            }
            text = bits.joinToString("  ·  ")
            setTextColor(stateColor(iface.state))
            textSize = 13f
        }
        val metrics = TextView(this).apply {
            text = strings.t("latency") + "\u00A0" + Formatters.ltr(Formatters.latencyLabel(iface)) +
                "\u00A0\u00A0" + strings.t("loss") + "\u00A0" + Formatters.ltr(Formatters.loss(iface.lossPct))
            setTextColor(Color.parseColor("#E8EEF4"))
            textSize = 18f
            maxLines = 1
            textDirection = View.TEXT_DIRECTION_LTR
        }
        val usage = TextView(this).apply {
            text = strings.t("rx") + " " + Formatters.ltr(Formatters.bytes(iface.rxBytes)) +
                "   " + strings.t("tx") + " " + Formatters.ltr(Formatters.bytes(iface.txBytes)) +
                "   " + strings.t("total") + " " + Formatters.ltr(Formatters.bytes(iface.totalBytes))
            setTextColor(Color.parseColor("#93A4B5"))
            textSize = 13f
            textDirection = View.TEXT_DIRECTION_LTR
        }
        card.addView(title)
        card.addView(badges)
        card.addView(metrics)
        card.addView(usage)
        return card
    }

    private fun emptyCard(message: String): View {
        return TextView(this).apply {
            text = message
            setTextColor(Color.parseColor("#93A4B5"))
            gravity = Gravity.CENTER
            setPadding(24, 24, 24, 24)
        }
    }

    private fun renderHistory() {
        val strip = findViewById<LinearLayout>(R.id.historyStrip)
        strip.removeAllViews()
        val density = resources.displayMetrics.density
        if (history.isEmpty()) {
            strip.addView(chip(strings.t("noHistory")))
            return
        }
        history.take(8).forEach { ev ->
            val label = Formatters.ltr(Formatters.whenShort(ev.time)) + "  " + ev.from + " → " + ev.to
            strip.addView(
                chip(label),
                LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.WRAP_CONTENT,
                    LinearLayout.LayoutParams.WRAP_CONTENT,
                ).apply { marginEnd = (6 * density).toInt() },
            )
        }
    }

    private fun chip(text: String): TextView {
        val density = resources.displayMetrics.density
        return TextView(this).apply {
            this.text = text
            setTextColor(Color.parseColor("#E8EEF4"))
            textSize = 12f
            textDirection = View.TEXT_DIRECTION_LTR
            setPadding((10 * density).toInt(), (6 * density).toInt(), (10 * density).toInt(), (6 * density).toInt())
            background = GradientDrawable().apply {
                cornerRadius = 12f * density
                setColor(if (dimmed) Color.parseColor("#050505") else Color.parseColor("#101826"))
            }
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

    private fun darken(color: Int): Int {
        val r = (Color.red(color) * 0.55f).toInt()
        val g = (Color.green(color) * 0.55f).toInt()
        val b = (Color.blue(color) * 0.55f).toInt()
        return Color.rgb(r, g, b)
    }
}
