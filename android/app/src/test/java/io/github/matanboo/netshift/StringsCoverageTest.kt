package io.github.matanboo.netshift

import io.github.matanboo.netshift.i18n.Lang
import io.github.matanboo.netshift.i18n.Strings
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class StringsCoverageTest {
    private val allowedSameAsEnglish = setOf(
        "app", "serverHint", "configYaml", "rx", "tx", "priority", "ping",
        "passwordHint", "total", "manual", "testMode", "notifications",
    )

    @Test
    fun everyLanguageHasEveryEnglishKey() {
        val keys = Strings.keys()
        assertTrue(keys.contains("usbSearching"))
        assertTrue(keys.contains("trustUsbTether"))
        assertTrue(keys.contains("usbPasswordHint"))
        for (option in Lang.ALL) {
            val pack = Strings.PACKS[option.code] ?: error("missing pack ${option.code}")
            assertEquals("key count for ${option.code}", keys, pack.keys)
            for (key in keys) {
                val value = pack.getValue(key)
                assertTrue("${option.code}.$key is blank", value.isNotBlank())
            }
        }
    }

    @Test
    fun supportedLanguagesDoNotFallBackToEnglishCopy() {
        val english = Strings.PACKS.getValue("en")
        for (option in Lang.ALL) {
            if (option.code == "en") continue
            val pack = Strings.PACKS.getValue(option.code)
            for ((key, enVal) in english) {
                if (key in allowedSameAsEnglish) continue
                if (enVal.length <= 3) continue
                if (!enVal.contains(' ')) continue
                assertFalse(
                    "${option.code}.$key still matches English: $enVal",
                    pack.getValue(key) == enVal,
                )
            }
        }
    }

    @Test
    fun germanAndLanguageSyncHelpers() {
        assertEquals("de", Lang.normalize("de-DE"))
        assertEquals("Deutsch", Lang.option("de").name)
        assertEquals("de", Lang.fromDaemon("de"))
        assertEquals(null, Lang.fromDaemon("auto"))
        assertEquals(null, Lang.fromDaemon(""))
        val de = Strings("de")
        assertEquals("Suche netshift über USB...", de.t("usbSearching"))
        assertEquals("Automatisch über USB verbinden", de.t("usbAutoConnect"))
        assertFalse(de.rtl)
        assertTrue(Strings("he").rtl)
        assertTrue(Strings("ar").rtl)
    }
}
