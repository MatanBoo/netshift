package io.github.matanboo.netshift.logic

import java.io.File

object SupportFilenames {
    const val DEFAULT = "netshift-support.tar.gz"

    fun sanitize(raw: String?): String {
        val extracted = raw.orEmpty()
            .substringAfterLast('/')
            .substringAfterLast('\\')
        val base = File(extracted).name
            .filter { ch -> ch.code >= 32 && ch != '/' && ch != '\\' && ch != '\u007f' }
            .trim()
        if (base.isBlank() || base == "." || base == "..") return DEFAULT
        return base
    }
}
