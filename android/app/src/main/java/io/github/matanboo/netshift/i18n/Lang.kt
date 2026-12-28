package io.github.matanboo.netshift.i18n

data class LangOption(
    val code: String,
    val name: String,
    val rtl: Boolean,
)

object Lang {
    val ALL = listOf(
        LangOption("en", "English", false),
        LangOption("he", "עברית", true),
        LangOption("ar", "العربية", true),
        LangOption("ru", "Русский", false),
        LangOption("es", "Español", false),
        LangOption("pt", "Português", false),
        LangOption("fr", "Français", false),
        LangOption("de", "Deutsch", false),
        LangOption("zh", "中文", false),
    )

    fun normalize(code: String?): String {
        val raw = code.orEmpty().trim().lowercase().replace('_', '-')
        if (raw.isEmpty() || raw == "auto") return "en"
        val base = raw.substringBefore('-')
        return if (ALL.any { it.code == base }) base else "en"
    }

    fun option(code: String?): LangOption {
        val normalized = normalize(code)
        return ALL.first { it.code == normalized }
    }

    fun next(code: String?): String {
        val current = normalize(code)
        val idx = ALL.indexOfFirst { it.code == current }.coerceAtLeast(0)
        return ALL[(idx + 1) % ALL.size].code
    }

    /** Daemon `web_language` is empty/auto when the dashboard should follow the browser. */
    fun fromDaemon(code: String?): String? {
        val raw = code.orEmpty().trim().lowercase().replace('_', '-')
        if (raw.isEmpty() || raw == "auto") return null
        val base = raw.substringBefore('-')
        return if (ALL.any { it.code == base }) base else null
    }
}
