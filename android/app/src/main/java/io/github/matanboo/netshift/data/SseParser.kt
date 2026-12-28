package io.github.matanboo.netshift.data

data class SseEvent(
    val event: String,
    val data: String,
)

class SseParser {
    private var event = ""
    private val data = StringBuilder()

    fun push(line: String): SseEvent? {
        if (line.isEmpty()) {
            if (data.isEmpty() && event.isEmpty()) return null
            val out = SseEvent(event.ifBlank { "message" }, data.toString())
            event = ""
            data.setLength(0)
            return if (out.data.isNotBlank() || out.event.isNotBlank()) out else null
        }
        if (line.startsWith(":")) return null
        when {
            line.startsWith("event:") -> event = line.substringAfter("event:").trim()
            line.startsWith("data:") -> {
                if (data.isNotEmpty()) data.append('\n')
                data.append(line.substringAfter("data:").trimStart())
            }
        }
        return null
    }
}

object OptionalApi {
    fun isUnsupported(error: Throwable): Boolean {
        return error is ApiException && (error.code == 404 || error.code == 405 || error.code == 501)
    }
}
