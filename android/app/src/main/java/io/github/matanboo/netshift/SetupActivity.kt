package io.github.matanboo.netshift

import android.os.Bundle
import android.view.View
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.Switch
import android.widget.TextView
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat
import io.github.matanboo.netshift.data.ConnectionSupervisor
import io.github.matanboo.netshift.data.Prefs
import io.github.matanboo.netshift.data.UsbDiscover
import io.github.matanboo.netshift.i18n.Lang
import io.github.matanboo.netshift.i18n.Strings
import io.github.matanboo.netshift.logic.ConnectProblem
import io.github.matanboo.netshift.logic.ConnectionErrors
import io.github.matanboo.netshift.logic.UrlNormalizer
import io.github.matanboo.netshift.logic.UsbAutoConnect
import kotlin.concurrent.thread

class SetupActivity : AppCompatActivity() {
    private lateinit var prefs: Prefs
    private lateinit var strings: Strings
    private var usbBusy = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        prefs = Prefs(this)
        strings = Strings(prefs.language)
        setContentView(R.layout.activity_setup)
        bind()
        if (!prefs.hasServer() || prefs.autoDiscover) {
            startUsbSearch(autoFinish = !prefs.hasServer())
        }
    }

    private fun bind() {
        val root = findViewById<View>(R.id.setupRoot)
        root.layoutDirection = if (strings.rtl) View.LAYOUT_DIRECTION_RTL else View.LAYOUT_DIRECTION_LTR

        findViewById<TextView>(R.id.setupTitle).text = strings.t("setup")
        findViewById<TextView>(R.id.labelUrl).text = strings.t("serverUrl")
        findViewById<TextView>(R.id.labelFallback).text = strings.t("fallbackUrl")
        findViewById<TextView>(R.id.labelPassword).text = strings.t("password")
        findViewById<TextView>(R.id.labelLang).text = strings.t("language")

        val url = findViewById<EditText>(R.id.inputUrl)
        val fallback = findViewById<EditText>(R.id.inputFallback)
        val password = findViewById<EditText>(R.id.inputPassword)
        url.hint = strings.t("serverHint")
        fallback.hint = strings.t("fallbackHint")
        password.hint = strings.t("passwordHint")
        url.setText(prefs.baseUrl)
        fallback.setText(prefs.fallbackUrl)
        password.setText(prefs.password)

        val keep = findViewById<Switch>(R.id.switchKeepOn)
        val night = findViewById<Switch>(R.id.switchNight)
        val schedule = findViewById<Switch>(R.id.switchNightSchedule)
        val autoStart = findViewById<Switch>(R.id.switchAutoStart)
        val discover = findViewById<Switch>(R.id.switchDiscover)
        val startKiosk = findViewById<Switch>(R.id.switchStartKiosk)
        val kioskLock = findViewById<Switch>(R.id.switchKioskLock)
        keep.text = strings.t("keepOn")
        night.text = strings.t("night")
        schedule.text = strings.t("nightSchedule")
        autoStart.text = strings.t("autoStart")
        discover.text = strings.t("autoDiscover")
        startKiosk.text = strings.t("startKiosk")
        kioskLock.text = strings.t("kioskLock")
        keep.isChecked = prefs.keepScreenOn
        night.isChecked = prefs.nightMode
        schedule.isChecked = prefs.nightSchedule
        autoStart.isChecked = prefs.autoStart
        discover.isChecked = prefs.autoDiscover
        startKiosk.isChecked = prefs.startInKiosk
        kioskLock.isChecked = prefs.kioskLock
        keep.setOnCheckedChangeListener { _, checked -> prefs.keepScreenOn = checked }
        night.setOnCheckedChangeListener { _, checked -> prefs.nightMode = checked }
        schedule.setOnCheckedChangeListener { _, checked -> prefs.nightSchedule = checked }
        autoStart.setOnCheckedChangeListener { _, checked -> prefs.autoStart = checked }
        discover.setOnCheckedChangeListener { _, checked -> prefs.autoDiscover = checked }
        startKiosk.setOnCheckedChangeListener { _, checked -> prefs.startInKiosk = checked }
        kioskLock.setOnCheckedChangeListener { _, checked -> prefs.kioskLock = checked }

        val startHour = findViewById<EditText>(R.id.inputNightStart)
        val endHour = findViewById<EditText>(R.id.inputNightEnd)
        startHour.setText(prefs.nightStartHour.toString())
        endHour.setText(prefs.nightEndHour.toString())

        bindLanguageButtons()

        val usbBtn = findViewById<Button>(R.id.btnUsbAuto)
        val usbStatus = findViewById<TextView>(R.id.usbStatus)
        usbBtn.text = strings.t("usbAutoConnect")
        usbBtn.setOnClickListener { startUsbSearch(autoFinish = true) }

        val status = findViewById<TextView>(R.id.setupStatus)
        val test = findViewById<Button>(R.id.btnTest)
        val save = findViewById<Button>(R.id.btnSave)
        test.text = strings.t("test")
        save.text = strings.t("save")

        test.setOnClickListener {
            persistHours(startHour, endHour)
            val primary = UrlNormalizer.normalize(url.text.toString())
            if (!UrlNormalizer.isPlausible(primary)) {
                status.text = strings.t("needUrl")
                return@setOnClickListener
            }
            status.setTextColor(ContextCompat.getColor(this, R.color.muted))
            status.text = strings.t("reconnecting")
            test.isEnabled = false
            val pass = password.text.toString()
            thread {
                try {
                    val supervisor = ConnectionSupervisor(prefs)
                    val snap = supervisor.test(primary, pass)
                    runOnUiThread {
                        status.setTextColor(ContextCompat.getColor(this, R.color.ok))
                        status.text = strings.t("testOk") + " · " + snap.active
                        test.isEnabled = true
                    }
                } catch (e: Exception) {
                    runOnUiThread {
                        status.setTextColor(ContextCompat.getColor(this, R.color.bad))
                        status.text = friendlyError(e)
                        test.isEnabled = true
                    }
                }
            }
        }

        save.setOnClickListener {
            persistHours(startHour, endHour)
            val primary = UrlNormalizer.normalize(url.text.toString())
            if (!UrlNormalizer.isPlausible(primary)) {
                status.text = strings.t("needUrl")
                return@setOnClickListener
            }
            prefs.baseUrl = primary
            prefs.fallbackUrl = fallback.text.toString()
            prefs.password = password.text.toString()
            prefs.lastGoodUrl = primary
            finish()
        }

        usbStatus.text = ""
    }

    private fun bindLanguageButtons() {
        val host = findViewById<LinearLayout>(R.id.langButtons)
        host.removeAllViews()
        Lang.ALL.chunked(3).forEach { group ->
            val row = LinearLayout(this).apply {
                orientation = LinearLayout.HORIZONTAL
                layoutParams = LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.MATCH_PARENT,
                    LinearLayout.LayoutParams.WRAP_CONTENT,
                )
            }
            group.forEach { option ->
                val btn = Button(this).apply {
                    text = option.name
                    isAllCaps = false
                    setTextColor(ContextCompat.getColor(this@SetupActivity, R.color.ink))
                    setBackgroundResource(
                        if (option.code == prefs.language) R.drawable.bg_button_accent else R.drawable.bg_button,
                    )
                    setOnClickListener {
                        prefs.language = option.code
                        recreate()
                    }
                }
                row.addView(
                    btn,
                    LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f).apply {
                        marginEnd = 8
                    },
                )
            }
            host.addView(row)
        }
    }

    private fun startUsbSearch(autoFinish: Boolean) {
        if (usbBusy) return
        usbBusy = true
        val usbBtn = findViewById<Button>(R.id.btnUsbAuto)
        val usbStatus = findViewById<TextView>(R.id.usbStatus)
        val url = findViewById<EditText>(R.id.inputUrl)
        val password = findViewById<EditText>(R.id.inputPassword)
        usbBtn.isEnabled = false
        usbStatus.setTextColor(ContextCompat.getColor(this, R.color.muted))
        usbStatus.text = strings.t("usbSearching")
        val pass = password.text.toString().ifBlank { prefs.password }
        thread {
            val found = try {
                UsbDiscover.discover(pass)
            } catch (_: Exception) {
                null
            }
            runOnUiThread {
                if (isFinishing) return@runOnUiThread
                usbBusy = false
                usbBtn.isEnabled = true
                if (found == null) {
                    usbStatus.setTextColor(ContextCompat.getColor(this, R.color.muted))
                    usbStatus.text = strings.t("usbNotFound")
                    return@runOnUiThread
                }
                url.setText(found.url)
                usbStatus.setTextColor(ContextCompat.getColor(this, R.color.ok))
                usbStatus.text = strings.t("usbFound")
                when (
                    UsbAutoConnect.nextStep(
                        required = found.auth.required,
                        authenticated = found.auth.authenticated,
                        usbTrusted = found.auth.usbTrusted,
                        password = pass,
                    )
                ) {
                    UsbAutoConnect.Next.DASHBOARD -> {
                        if (autoFinish) {
                            prefs.baseUrl = found.url
                            prefs.lastGoodUrl = found.url
                            if (pass.isNotBlank()) prefs.password = pass
                            finish()
                        }
                    }
                    UsbAutoConnect.Next.PASSWORD, UsbAutoConnect.Next.SETUP -> {
                        usbStatus.setTextColor(ContextCompat.getColor(this, R.color.muted))
                        usbStatus.text = strings.t("usbPasswordHint")
                        password.requestFocus()
                    }
                }
            }
        }
    }

    private fun persistHours(startHour: EditText, endHour: EditText) {
        prefs.nightStartHour = startHour.text.toString().toIntOrNull() ?: 22
        prefs.nightEndHour = endHour.text.toString().toIntOrNull() ?: 7
    }

    private fun friendlyError(e: Exception): String {
        return when (ConnectionErrors.classify(e)) {
            ConnectProblem.AUTH -> strings.t("badPassword")
            ConnectProblem.TIMEOUT -> strings.t("errTimeout")
            ConnectProblem.REFUSED -> strings.t("errRefused")
            ConnectProblem.UNREACHABLE -> strings.t("errUnreachable")
            ConnectProblem.DNS -> strings.t("errDns")
            ConnectProblem.EMPTY_URL -> strings.t("needUrl")
            ConnectProblem.OTHER -> e.message?.ifBlank { strings.t("errOther") } ?: strings.t("errOther")
        }
    }
}
