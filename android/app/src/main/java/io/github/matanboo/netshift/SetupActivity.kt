package io.github.matanboo.netshift

import android.os.Bundle
import android.view.View
import android.widget.Button
import android.widget.EditText
import android.widget.Switch
import android.widget.TextView
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat
import io.github.matanboo.netshift.data.ConnectionSupervisor
import io.github.matanboo.netshift.data.Prefs
import io.github.matanboo.netshift.i18n.Strings
import io.github.matanboo.netshift.logic.ConnectProblem
import io.github.matanboo.netshift.logic.ConnectionErrors
import io.github.matanboo.netshift.logic.UrlNormalizer
import kotlin.concurrent.thread

class SetupActivity : AppCompatActivity() {
    private lateinit var prefs: Prefs
    private lateinit var strings: Strings

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        prefs = Prefs(this)
        strings = Strings(prefs.language)
        setContentView(R.layout.activity_setup)
        bind()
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

        findViewById<Button>(R.id.btnLangEn).setOnClickListener {
            prefs.language = "en"
            recreate()
        }
        findViewById<Button>(R.id.btnLangHe).setOnClickListener {
            prefs.language = "he"
            recreate()
        }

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
