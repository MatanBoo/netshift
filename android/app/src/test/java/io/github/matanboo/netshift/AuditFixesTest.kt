package io.github.matanboo.netshift

import io.github.matanboo.netshift.i18n.Lang
import io.github.matanboo.netshift.i18n.Strings
import io.github.matanboo.netshift.logic.ModeLabels
import io.github.matanboo.netshift.logic.SetupLaunch
import io.github.matanboo.netshift.logic.SupportFilenames
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AuditFixesTest {
    @Test
    fun setupLaunchDoesNotStackWhileInFlight() {
        assertTrue(SetupLaunch.shouldOpen(hasServer = false, setupInFlight = false))
        assertFalse(SetupLaunch.shouldOpen(hasServer = false, setupInFlight = true))
        assertFalse(SetupLaunch.shouldOpen(hasServer = true, setupInFlight = false))
    }

    @Test
    fun supportBundleFilenameIsBasenameOnly() {
        assertEquals("bundle.tar.gz", SupportFilenames.sanitize("../../etc/passwd/bundle.tar.gz"))
        assertEquals("bundle.tar.gz", SupportFilenames.sanitize("..\\..\\windows\\bundle.tar.gz"))
        assertEquals(SupportFilenames.DEFAULT, SupportFilenames.sanitize(""))
        assertEquals(SupportFilenames.DEFAULT, SupportFilenames.sanitize("."))
        assertEquals(SupportFilenames.DEFAULT, SupportFilenames.sanitize(".."))
        assertEquals(SupportFilenames.DEFAULT, SupportFilenames.sanitize("/"))
        assertEquals("netshift-support.tar.gz", SupportFilenames.sanitize("netshift-support.tar.gz"))
        assertEquals("safe.tar.gz", SupportFilenames.sanitize("safe.tar.gz\u0000"))
    }

    @Test
    fun modeLabelsAreLocalizedInEveryPack() {
        for (option in Lang.ALL) {
            val strings = Strings(option.code)
            assertEquals(strings.t("auto"), ModeLabels.control(strings, "auto"))
            assertEquals(strings.t("off"), ModeLabels.control(strings, "off"))
            assertEquals(strings.t("vpnProtect"), ModeLabels.control(strings, "protect"))
            assertEquals(strings.t("manual"), ModeLabels.event(strings, "manual"))
            val splitting = ModeLabels.balance(strings, "auto", splitting = true)
            assertTrue(option.code, splitting.startsWith(strings.t("balanceAuto")))
            assertTrue(option.code, splitting.endsWith(strings.t("balanceSplitting")))
            if (option.code != "en") {
                assertFalse(option.code, splitting.contains("splitting"))
            }
        }
        val he = Strings("he")
        assertEquals("אוטומטי · מפצל", ModeLabels.balance(he, "auto", splitting = true))
        assertEquals("הגנה", ModeLabels.control(he, "protect"))
        val de = Strings("de")
        assertEquals("Automatisch · Aufteilung", ModeLabels.balance(de, "auto", splitting = true))
    }
}
