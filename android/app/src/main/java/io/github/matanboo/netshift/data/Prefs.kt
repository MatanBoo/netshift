package io.github.matanboo.netshift.data

import android.content.Context
import io.github.matanboo.netshift.logic.UrlNormalizer

class Prefs(context: Context) {
    private val sp = context.applicationContext.getSharedPreferences("netshift", Context.MODE_PRIVATE)

    var baseUrl: String
        get() = sp.getString(KEY_URL, "") ?: ""
        set(value) { sp.edit().putString(KEY_URL, UrlNormalizer.normalize(value)).apply() }

    var password: String
        get() = sp.getString(KEY_PASSWORD, "") ?: ""
        set(value) { sp.edit().putString(KEY_PASSWORD, value).apply() }

    var keepScreenOn: Boolean
        get() = sp.getBoolean(KEY_KEEP_ON, true)
        set(value) { sp.edit().putBoolean(KEY_KEEP_ON, value).apply() }

    var nightMode: Boolean
        get() = sp.getBoolean(KEY_NIGHT, false)
        set(value) { sp.edit().putBoolean(KEY_NIGHT, value).apply() }

    var language: String
        get() = sp.getString(KEY_LANG, "en") ?: "en"
        set(value) { sp.edit().putString(KEY_LANG, if (value == "he") "he" else "en").apply() }

    fun hasServer(): Boolean = baseUrl.isNotBlank()

    fun config(): ConnectionConfig = ConnectionConfig(baseUrl, password)

    companion object {
        private const val KEY_URL = "server_url"
        private const val KEY_PASSWORD = "password"
        private const val KEY_KEEP_ON = "keep_screen_on"
        private const val KEY_NIGHT = "night_mode"
        private const val KEY_LANG = "language"
    }
}
