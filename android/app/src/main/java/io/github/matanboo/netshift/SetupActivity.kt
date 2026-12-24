package io.github.matanboo.netshift

import android.os.Bundle
import android.view.View
import android.widget.Button
import android.widget.EditText
import android.widget.Switch
import android.widget.TextView
import androidx.appcompat.app.AppCompatActivity
import io.github.matanboo.netshift.data.ApiException
import io.github.matanboo.netshift.data.ConnectionConfig
import io.github.matanboo.netshift.data.NetshiftClient
import io.github.matanboo.netshift.data.Prefs
import io.github.matanboo.netshift.i18n.Strings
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
        findViewById<TextView>(R.id.labelPassword).text = strings.t("password")
        findViewById<TextView>(R.id.labelLang).text = strings.t("language")

        val url = findViewById<EditText>(R.id.inputUrl)
        val password = findViewById<EditText>(R.id.inputPassword)
        url.hint = strings.t("serverHint")
        password.hint = strings.t("passwordHint")
        url.setText(prefs.baseUrl)
        password.setText(prefs.password)

        val keep = findViewById<Switch>(R.id.switchKeepOn)
        val night = findViewById<Switch>(R.id.switchNight)
        keep.text = strings.t("keepOn")
        night.text = strings.t("night")
        keep.isChecked = prefs.keepScreenOn
        night.isChecked = prefs.nightMode
        keep.setOnCheckedChangeListener { _, checked -> prefs.keepScreenOn = checked }
        night.setOnCheckedChangeListener { _, checked -> prefs.nightMode = checked }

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
            val cfg = readConfig(url, password) ?: run {
                status.text = strings.t("needUrl")
                return@setOnClickListener
            }
            status.text = strings.t("reconnecting")
            test.isEnabled = false
            thread {
                try {
                    val client = NetshiftClient { cfg }
                    val snap = client.testConnection()
                    runOnUiThread {
                        status.setTextColor(getColor(R.color.ok))
                        status.text = strings.t("testOk") + " · " + snap.active
                        test.isEnabled = true
                    }
                } catch (e: Exception) {
                    runOnUiThread {
                        status.setTextColor(getColor(R.color.bad))
                        status.text = friendlyError(e)
                        test.isEnabled = true
                    }
                }
            }
        }

        save.setOnClickListener {
            val cfg = readConfig(url, password) ?: run {
                status.text = strings.t("needUrl")
                return@setOnClickListener
            }
            prefs.baseUrl = cfg.baseUrl
            prefs.password = cfg.password
            finish()
        }
    }

    private fun readConfig(url: EditText, password: EditText): ConnectionConfig? {
        val normalized = UrlNormalizer.normalize(url.text.toString())
        if (!UrlNormalizer.isPlausible(normalized)) return null
        return ConnectionConfig(normalized, password.text.toString())
    }

    private fun friendlyError(e: Exception): String {
        if (e is ApiException && e.code == 401) return strings.t("badPassword")
        return e.message ?: strings.t("offline")
    }
}
