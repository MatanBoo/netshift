package io.github.matanboo.netshift

import io.github.matanboo.netshift.i18n.Lang
import io.github.matanboo.netshift.i18n.Strings
import io.github.matanboo.netshift.logic.AppMenu
import io.github.matanboo.netshift.logic.AppTab
import io.github.matanboo.netshift.logic.MenuSearch
import io.github.matanboo.netshift.logic.SearchEntry
import io.github.matanboo.netshift.logic.TextNorm
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class MenuSearchTest {
    @Test
    fun hebrewPrefixAutocompleteRanksMenuNames() {
        val index = MenuSearch.index("he")
        val hits = MenuSearch.query(index, "שרשרת")
        assertTrue(hits.isNotEmpty())
        assertEquals(AppMenu.LINKS_PRIORITY, hits.first().entry.id)
        assertTrue(hits.first().entry.title.contains("שרשרת"))

        val compat = MenuSearch.query(index, "תאימות")
        assertTrue(compat.size >= 3)
        assertTrue(compat.all { it.entry.title.contains("תאימות") || it.entry.path.contains("תאימות") })

        val synthetic = listOf(
            SearchEntry("demo.choice", AppTab.SETTINGS, "demo.choice", "בחירת ממשק", "הגדרות › בחירת ממשק", "Interface choice", "Settings › Interface choice"),
            SearchEntry("demo.other", AppTab.LINKS, "demo.other", "שרשרת עדיפות", "קווים › שרשרת עדיפות", "Priority chain", "Links › Priority chain"),
            SearchEntry("demo.mid", AppTab.NETWORK, "demo.mid", "גיבוי בבחירת קו", "רשת › גיבוי בבחירת קו", "Mid choice", "Network › Mid choice"),
        )
        val choice = MenuSearch.query(synthetic, "בחירת")
        assertEquals(listOf("demo.choice", "demo.mid"), choice.map { it.entry.id })
        assertTrue(choice[0].score > choice[1].score)
    }

    @Test
    fun hebrewNiqqudAndBidiMarksAreIgnored() {
        val index = MenuSearch.index("he")
        val plain = MenuSearch.query(index, "שרשרת").map { it.entry.id }
        val pointed = MenuSearch.query(index, "שַׁרְשֶׁרֶת").map { it.entry.id }
        val marked = MenuSearch.query(index, "\u200Fשרשרת\u200E").map { it.entry.id }
        assertEquals(plain, pointed)
        assertEquals(plain, marked)
        assertEquals("שרשרת", TextNorm.normalize("שַׁרְשֶׁרֶת"))
    }

    @Test
    fun englishPrefixRanksAboveSubstring() {
        val index = MenuSearch.index("en")
        val hits = MenuSearch.query(index, "load")
        assertTrue(hits.isNotEmpty())
        assertEquals(AppMenu.LINKS_BALANCE, hits.first().entry.id)
        val download = hits.indexOfFirst { it.entry.id == AppMenu.NETWORK_SUPPORT }
        if (download >= 0) {
            assertTrue(hits.first().score > hits[download].score)
        }

        val usb = MenuSearch.query(index, "USB")
        assertTrue(usb.any { it.entry.id == AppMenu.SETTINGS_USB })
        assertEquals(AppMenu.SETTINGS_USB, usb.first { it.entry.title.contains("USB", ignoreCase = true) }.entry.id)
    }

    @Test
    fun germanPrefixAndEnglishFallback() {
        val index = MenuSearch.index("de")
        val hits = MenuSearch.query(index, "Last")
        assertTrue(hits.isNotEmpty())
        assertEquals(AppMenu.LINKS_BALANCE, hits.first().entry.id)
        assertTrue(hits.first().entry.title.startsWith("Last"))

        val fallback = MenuSearch.query(index, "Priority")
        assertTrue(fallback.any { it.entry.id == AppMenu.LINKS_PRIORITY })
    }

    @Test
    fun noResultsAndEmptyQuery() {
        val index = MenuSearch.index("en")
        assertTrue(MenuSearch.query(index, "zzzz-no-such-menu").isEmpty())
        assertTrue(MenuSearch.query(index, "").isEmpty())
        assertTrue(MenuSearch.query(index, "   ").isEmpty())
        assertTrue(MenuSearch.complete(index, "xyzzy").isEmpty())
    }

    @Test
    fun searchIndexContainsOnlyMenusAndWorksInEveryLanguage() {
        val forbidden = listOf("allowMetered", "enablePassword", "moveUp", "dnsFlush", "apply", "save")
        for (option in Lang.ALL) {
            val strings = Strings(option.code)
            val index = MenuSearch.index(option.code)
            assertEquals(AppMenu.ALL.size, index.size)
            val titles = index.map { it.title }.toSet()
            for (key in forbidden) {
                assertFalse("${option.code} indexed control $key", titles.contains(strings.t(key)))
            }
            for (node in AppMenu.ALL) {
                assertTrue(index.any { it.id == node.id && it.title == strings.t(node.titleKey) })
            }
            val sample = strings.t("priorityChain")
            val prefix = sample.take(2.coerceAtMost(sample.length))
            if (prefix.isNotBlank()) {
                assertTrue("${option.code} prefix $prefix", MenuSearch.query(index, prefix).isNotEmpty())
            }
        }
    }

    @Test
    fun everySectionIsReachableFromMenusAndRenderer() {
        val links = AppMenu.sectionsFor(AppTab.LINKS).map { it.id }.toSet()
        val network = AppMenu.sectionsFor(AppTab.NETWORK).map { it.id }.toSet()
        val settings = AppMenu.sectionsFor(AppTab.SETTINGS).map { it.id }.toSet()
        assertEquals(
            setOf(
                AppMenu.LINKS_PRIORITY, AppMenu.LINKS_BALANCE, AppMenu.LINKS_FAILOVER,
                AppMenu.LINKS_SAVER, AppMenu.LINKS_USAGE, AppMenu.LINKS_CAP,
            ),
            links,
        )
        assertEquals(12, network.size)
        assertEquals(8, settings.size)
        assertTrue(AppMenu.tabHasMenu(AppTab.LINKS))
        assertTrue(AppMenu.tabHasMenu(AppTab.NETWORK))
        assertTrue(AppMenu.tabHasMenu(AppTab.SETTINGS))
        assertFalse(AppMenu.tabHasMenu(AppTab.DASHBOARD))
        assertFalse(AppMenu.tabHasMenu(AppTab.EVENTS))

        val source = mainActivitySource()
        val tokens = mapOf(
            AppMenu.LINKS_PRIORITY to "LINKS_PRIORITY",
            AppMenu.LINKS_BALANCE to "LINKS_BALANCE",
            AppMenu.LINKS_FAILOVER to "LINKS_FAILOVER",
            AppMenu.LINKS_SAVER to "LINKS_SAVER",
            AppMenu.LINKS_USAGE to "LINKS_USAGE",
            AppMenu.LINKS_CAP to "LINKS_CAP",
            AppMenu.NETWORK_DHCP to "NETWORK_DHCP",
            AppMenu.NETWORK_VPN to "NETWORK_VPN",
            AppMenu.NETWORK_DNS to "NETWORK_DNS",
            AppMenu.NETWORK_NETMGR to "NETWORK_NETMGR",
            AppMenu.NETWORK_CONNTRACK to "NETWORK_CONNTRACK",
            AppMenu.NETWORK_IPV6 to "NETWORK_IPV6",
            AppMenu.NETWORK_RPFILTER to "NETWORK_RPFILTER",
            AppMenu.NETWORK_RECOVERY to "NETWORK_RECOVERY",
            AppMenu.NETWORK_SPEEDTEST to "NETWORK_SPEEDTEST",
            AppMenu.NETWORK_SIMTEST to "NETWORK_SIMTEST",
            AppMenu.NETWORK_DOCTOR to "NETWORK_DOCTOR",
            AppMenu.NETWORK_SUPPORT to "NETWORK_SUPPORT",
            AppMenu.SETTINGS_SECURITY to "SETTINGS_SECURITY",
            AppMenu.SETTINGS_USB to "SETTINGS_USB",
            AppMenu.SETTINGS_NOTIFY to "SETTINGS_NOTIFY",
            AppMenu.SETTINGS_HOOKS to "SETTINGS_HOOKS",
            AppMenu.SETTINGS_INTEGRATIONS to "SETTINGS_INTEGRATIONS",
            AppMenu.SETTINGS_KIOSK to "SETTINGS_KIOSK",
            AppMenu.SETTINGS_LANGUAGE to "SETTINGS_LANGUAGE",
            AppMenu.SETTINGS_CONFIG to "SETTINGS_CONFIG",
        )
        assertEquals(AppMenu.requiredSectionIds() - AppMenu.EVENTS_HISTORY, tokens.keys)
        for ((id, token) in tokens) {
            assertTrue("renderer missing $id", source.contains("AppMenu.$token"))
        }
        assertTrue(source.contains("renderEvents"))
        assertTrue(source.contains("renderDashboard"))
    }

    private fun mainActivitySource(): String {
        val candidates = listOf(
            File("src/main/java/io/github/matanboo/netshift/MainActivity.kt"),
            File("app/src/main/java/io/github/matanboo/netshift/MainActivity.kt"),
            File("android/app/src/main/java/io/github/matanboo/netshift/MainActivity.kt"),
        )
        return candidates.first { it.isFile }.readText()
    }
}
