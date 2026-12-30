package io.github.matanboo.netshift.logic

import io.github.matanboo.netshift.i18n.Strings
import java.text.Normalizer
import java.util.Locale

data class SearchEntry(
    val id: String,
    val tab: AppTab,
    val sectionId: String?,
    val title: String,
    val path: String,
    val englishTitle: String,
    val englishPath: String,
)

data class SearchHit(
    val entry: SearchEntry,
    val score: Int,
)

object TextNorm {
    fun normalize(raw: String): String {
        if (raw.isEmpty()) return ""
        val decomposed = Normalizer.normalize(raw, Normalizer.Form.NFD)
        val out = StringBuilder(decomposed.length)
        var pendingSpace = false
        for (ch in decomposed) {
            val type = Character.getType(ch)
            if (type == Character.NON_SPACING_MARK.toInt() ||
                type == Character.COMBINING_SPACING_MARK.toInt() ||
                type == Character.ENCLOSING_MARK.toInt()
            ) {
                continue
            }
            if (isBidiOrFormat(ch)) continue
            if (ch.isWhitespace() || ch == '›' || ch == '>' || ch == '/' || ch == '·' || ch == '-' || ch == '–' || ch == '—') {
                pendingSpace = out.isNotEmpty()
                continue
            }
            if (pendingSpace) {
                out.append(' ')
                pendingSpace = false
            }
            out.append(ch)
        }
        return out.toString().lowercase(Locale.ROOT).trim()
    }

    fun words(normalized: String): List<String> =
        if (normalized.isBlank()) emptyList() else normalized.split(' ').filter { it.isNotBlank() }

    private fun isBidiOrFormat(ch: Char): Boolean {
        val c = ch.code
        return c == 0x200E || c == 0x200F ||
            c in 0x202A..0x202E ||
            c in 0x2066..0x2069 ||
            c == 0xFEFF
    }
}

object MenuSearch {
    fun index(lang: String): List<SearchEntry> {
        val local = Strings(lang)
        val english = Strings("en")
        val sep = " › "
        val entries = mutableListOf<SearchEntry>()
        for (tab in AppMenu.TABS) {
            val title = local.t(tab.titleKey)
            val enTitle = english.t(tab.titleKey)
            entries += SearchEntry(
                id = tab.id,
                tab = tab.tab,
                sectionId = null,
                title = title,
                path = title,
                englishTitle = enTitle,
                englishPath = enTitle,
            )
        }
        for (section in AppMenu.SECTIONS) {
            val parent = AppMenu.tabRoot(section.tab)
            val title = local.t(section.titleKey)
            val enTitle = english.t(section.titleKey)
            val parentTitle = local.t(parent.titleKey)
            val enParent = english.t(parent.titleKey)
            entries += SearchEntry(
                id = section.id,
                tab = section.tab,
                sectionId = if (section.tab == AppTab.EVENTS) null else section.id,
                title = title,
                path = parentTitle + sep + title,
                englishTitle = enTitle,
                englishPath = enParent + sep + enTitle,
            )
        }
        return entries
    }

    fun query(entries: List<SearchEntry>, rawQuery: String): List<SearchHit> {
        val q = TextNorm.normalize(rawQuery)
        if (q.isEmpty()) return emptyList()
        return entries.mapNotNull { entry ->
            val score = score(entry, q) ?: return@mapNotNull null
            SearchHit(entry, score)
        }.sortedWith(
            compareByDescending<SearchHit> { it.score }
                .thenBy { it.entry.path.length }
                .thenBy { it.entry.title },
        )
    }

    fun complete(entries: List<SearchEntry>, rawQuery: String): List<SearchHit> = query(entries, rawQuery)

    internal fun score(entry: SearchEntry, normalizedQuery: String): Int? {
        val localTitle = TextNorm.normalize(entry.title)
        val localPath = TextNorm.normalize(entry.path)
        val enTitle = TextNorm.normalize(entry.englishTitle)
        val enPath = TextNorm.normalize(entry.englishPath)

        val local = bestMatch(normalizedQuery, localTitle, localPath)
        val english = bestMatch(normalizedQuery, enTitle, enPath)
        val englishScore = english?.minus(40)
        val best = listOfNotNull(local, englishScore).maxOrNull() ?: return null
        return best
    }

    /**
     * Prefix match on the whole label or on any word ranks above a substring match.
     * Returns null when the query does not match.
     */
    internal fun bestMatch(query: String, title: String, path: String): Int? {
        val titleScore = fieldScore(query, title, titleBoost = 8)
        val pathScore = fieldScore(query, path, titleBoost = 0)
        return listOfNotNull(titleScore, pathScore).maxOrNull()
    }

    private fun fieldScore(query: String, field: String, titleBoost: Int): Int? {
        if (field.isEmpty()) return null
        if (field == query) return 120 + titleBoost
        if (field.startsWith(query)) return 100 + titleBoost
        val words = TextNorm.words(field)
        if (words.any { it.startsWith(query) }) return 80 + titleBoost
        if (field.contains(query)) return 50 + titleBoost
        val qWords = TextNorm.words(query)
        if (qWords.size > 1 && qWords.all { qw ->
                field.contains(qw) || words.any { it.startsWith(qw) }
            }
        ) {
            val prefixWords = qWords.count { qw -> words.any { it.startsWith(qw) } }
            return 40 + prefixWords + titleBoost
        }
        return null
    }
}
