package io.github.matanboo.netshift.logic

object UrlNormalizer {
    fun normalize(raw: String): String {
        var value = raw.trim()
        if (value.isEmpty()) return ""
        if (!value.contains("://")) {
            value = "http://$value"
        }
        while (value.endsWith("/")) {
            value = value.dropLast(1)
        }
        return value
    }

    fun isPlausible(raw: String): Boolean {
        val value = normalize(raw)
        if (value.isEmpty()) return false
        return value.startsWith("http://") || value.startsWith("https://")
    }
}
