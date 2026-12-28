package io.github.matanboo.netshift.data

import android.content.Context
import io.github.matanboo.netshift.logic.UrlNormalizer

class Prefs(context: Context) {
    private val sp = context.applicationContext.getSharedPreferences("netshift", Context.MODE_PRIVATE)

    var baseUrl: String
        get() = sp.getString(KEY_URL, "") ?: ""
        set(value) { sp.edit().putString(KEY_URL, UrlNormalizer.normalize(value)).apply() }

    var fallbackUrl: String
        get() = sp.getString(KEY_FALLBACK, "") ?: ""
        set(value) { sp.edit().putString(KEY_FALLBACK, UrlNormalizer.normalize(value)).apply() }

    var lastGoodUrl: String
        get() = sp.getString(KEY_LAST_GOOD, "") ?: ""
        set(value) { sp.edit().putString(KEY_LAST_GOOD, UrlNormalizer.normalize(value)).apply() }

    var password: String
        get() = sp.getString(KEY_PASSWORD, "") ?: ""
        set(value) { sp.edit().putString(KEY_PASSWORD, value).apply() }

    var keepScreenOn: Boolean
        get() = sp.getBoolean(KEY_KEEP_ON, true)
        set(value) { sp.edit().putBoolean(KEY_KEEP_ON, value).apply() }

    var nightMode: Boolean
        get() = sp.getBoolean(KEY_NIGHT, false)
        set(value) { sp.edit().putBoolean(KEY_NIGHT, value).apply() }

    var nightSchedule: Boolean
        get() = sp.getBoolean(KEY_NIGHT_SCHEDULE, true)
        set(value) { sp.edit().putBoolean(KEY_NIGHT_SCHEDULE, value).apply() }

    var nightStartHour: Int
        get() = sp.getInt(KEY_NIGHT_START, 22).coerceIn(0, 23)
        set(value) { sp.edit().putInt(KEY_NIGHT_START, value.coerceIn(0, 23)).apply() }

    var nightEndHour: Int
        get() = sp.getInt(KEY_NIGHT_END, 7).coerceIn(0, 23)
        set(value) { sp.edit().putInt(KEY_NIGHT_END, value.coerceIn(0, 23)).apply() }

    var autoStart: Boolean
        get() = sp.getBoolean(KEY_AUTO_START, true)
        set(value) { sp.edit().putBoolean(KEY_AUTO_START, value).apply() }

    var autoDiscover: Boolean
        get() = sp.getBoolean(KEY_DISCOVER, true)
        set(value) { sp.edit().putBoolean(KEY_DISCOVER, value).apply() }

    var language: String
        get() = io.github.matanboo.netshift.i18n.Lang.normalize(sp.getString(KEY_LANG, "en"))
        set(value) { sp.edit().putString(KEY_LANG, io.github.matanboo.netshift.i18n.Lang.normalize(value)).apply() }

    var startInKiosk: Boolean
        get() = sp.getBoolean(KEY_START_KIOSK, false)
        set(value) { sp.edit().putBoolean(KEY_START_KIOSK, value).apply() }

    var kioskLock: Boolean
        get() = sp.getBoolean(KEY_KIOSK_LOCK, false)
        set(value) { sp.edit().putBoolean(KEY_KIOSK_LOCK, value).apply() }

    fun hasServer(): Boolean = baseUrl.isNotBlank() || fallbackUrl.isNotBlank() || lastGoodUrl.isNotBlank()

    fun config(): ConnectionConfig = ConnectionConfig(activeUrl(), password)

    fun activeUrl(): String = lastGoodUrl.ifBlank { baseUrl.ifBlank { fallbackUrl } }

    fun rememberGoodUrl(url: String) {
        val normalized = UrlNormalizer.normalize(url)
        if (normalized.isNotBlank()) lastGoodUrl = normalized
    }

    fun candidateUrls(): List<String> {
        val out = linkedSetOf<String>()
        listOf(lastGoodUrl, baseUrl, fallbackUrl).forEach {
            val n = UrlNormalizer.normalize(it)
            if (n.isNotBlank()) out += n
        }
        return out.toList()
    }

    companion object {
        private const val KEY_URL = "server_url"
        private const val KEY_FALLBACK = "fallback_url"
        private const val KEY_LAST_GOOD = "last_good_url"
        private const val KEY_PASSWORD = "password"
        private const val KEY_KEEP_ON = "keep_screen_on"
        private const val KEY_NIGHT = "night_mode"
        private const val KEY_NIGHT_SCHEDULE = "night_schedule"
        private const val KEY_NIGHT_START = "night_start_hour"
        private const val KEY_NIGHT_END = "night_end_hour"
        private const val KEY_AUTO_START = "auto_start"
        private const val KEY_DISCOVER = "auto_discover"
        private const val KEY_LANG = "language"
        private const val KEY_START_KIOSK = "start_in_kiosk"
        private const val KEY_KIOSK_LOCK = "kiosk_lock"
    }
}
