package io.github.matanboo.netshift.logic

/**
 * Named screens and sub-menus. Search indexes these titles only — never
 * individual toggles or action buttons inside a section.
 */
data class MenuNode(
    val id: String,
    val tab: AppTab,
    val titleKey: String,
    val section: Boolean,
)

object AppMenu {
    const val STATUS = "status"
    const val LINKS = "links"
    const val NETWORK = "network"
    const val EVENTS = "events"
    const val SETTINGS = "settings"

    const val LINKS_PRIORITY = "links.priority"
    const val LINKS_BALANCE = "links.balance"
    const val LINKS_FAILOVER = "links.failover"
    const val LINKS_SAVER = "links.saver"
    const val LINKS_USAGE = "links.usage"
    const val LINKS_CAP = "links.cap"

    const val NETWORK_DHCP = "network.dhcp"
    const val NETWORK_VPN = "network.vpn"
    const val NETWORK_DNS = "network.dns"
    const val NETWORK_NETMGR = "network.netmgr"
    const val NETWORK_CONNTRACK = "network.conntrack"
    const val NETWORK_IPV6 = "network.ipv6"
    const val NETWORK_RPFILTER = "network.rpfilter"
    const val NETWORK_RECOVERY = "network.recovery"
    const val NETWORK_SPEEDTEST = "network.speedtest"
    const val NETWORK_SIMTEST = "network.simtest"
    const val NETWORK_DOCTOR = "network.doctor"
    const val NETWORK_SUPPORT = "network.support"

    const val SETTINGS_SECURITY = "settings.security"
    const val SETTINGS_USB = "settings.usb"
    const val SETTINGS_NOTIFY = "settings.notify"
    const val SETTINGS_HOOKS = "settings.hooks"
    const val SETTINGS_INTEGRATIONS = "settings.integrations"
    const val SETTINGS_KIOSK = "settings.kiosk"
    const val SETTINGS_LANGUAGE = "settings.language"
    const val SETTINGS_CONFIG = "settings.config"

    const val EVENTS_HISTORY = "events.history"

    val TABS: List<MenuNode> = listOf(
        MenuNode(STATUS, AppTab.DASHBOARD, "tabDashboard", section = false),
        MenuNode(LINKS, AppTab.LINKS, "tabLinks", section = false),
        MenuNode(NETWORK, AppTab.NETWORK, "tabNetwork", section = false),
        MenuNode(EVENTS, AppTab.EVENTS, "tabEvents", section = false),
        MenuNode(SETTINGS, AppTab.SETTINGS, "tabSettings", section = false),
    )

    val SECTIONS: List<MenuNode> = listOf(
        MenuNode(LINKS_PRIORITY, AppTab.LINKS, "priorityChain", section = true),
        MenuNode(LINKS_BALANCE, AppTab.LINKS, "loadBalancing", section = true),
        MenuNode(LINKS_FAILOVER, AppTab.LINKS, "failoverProfile", section = true),
        MenuNode(LINKS_SAVER, AppTab.LINKS, "cellularSaver", section = true),
        MenuNode(LINKS_USAGE, AppTab.LINKS, "dataUsage", section = true),
        MenuNode(LINKS_CAP, AppTab.LINKS, "dataCap", section = true),

        MenuNode(NETWORK_DHCP, AppTab.NETWORK, "autoDhcp", section = true),
        MenuNode(NETWORK_VPN, AppTab.NETWORK, "vpnCompat", section = true),
        MenuNode(NETWORK_DNS, AppTab.NETWORK, "dnsCompat", section = true),
        MenuNode(NETWORK_NETMGR, AppTab.NETWORK, "netmgrCompat", section = true),
        MenuNode(NETWORK_CONNTRACK, AppTab.NETWORK, "conntrackCompat", section = true),
        MenuNode(NETWORK_IPV6, AppTab.NETWORK, "ipv6Failover", section = true),
        MenuNode(NETWORK_RPFILTER, AppTab.NETWORK, "rpfilterCompat", section = true),
        MenuNode(NETWORK_RECOVERY, AppTab.NETWORK, "autoRecovery", section = true),
        MenuNode(NETWORK_SPEEDTEST, AppTab.NETWORK, "speedtest", section = true),
        MenuNode(NETWORK_SIMTEST, AppTab.NETWORK, "simTest", section = true),
        MenuNode(NETWORK_DOCTOR, AppTab.NETWORK, "doctorTitle", section = true),
        MenuNode(NETWORK_SUPPORT, AppTab.NETWORK, "supportBundle", section = true),

        MenuNode(SETTINGS_SECURITY, AppTab.SETTINGS, "securityPassword", section = true),
        MenuNode(SETTINGS_USB, AppTab.SETTINGS, "usbAccess", section = true),
        MenuNode(SETTINGS_NOTIFY, AppTab.SETTINGS, "notifications", section = true),
        MenuNode(SETTINGS_HOOKS, AppTab.SETTINGS, "hooksScripts", section = true),
        MenuNode(SETTINGS_INTEGRATIONS, AppTab.SETTINGS, "integrations", section = true),
        MenuNode(SETTINGS_KIOSK, AppTab.SETTINGS, "kioskDisplay", section = true),
        MenuNode(SETTINGS_LANGUAGE, AppTab.SETTINGS, "language", section = true),
        MenuNode(SETTINGS_CONFIG, AppTab.SETTINGS, "rawConfig", section = true),

        MenuNode(EVENTS_HISTORY, AppTab.EVENTS, "history", section = true),
    )

    val ALL: List<MenuNode> = TABS + SECTIONS

    fun tabHasMenu(tab: AppTab): Boolean =
        tab == AppTab.LINKS || tab == AppTab.NETWORK || tab == AppTab.SETTINGS

    fun sectionsFor(tab: AppTab): List<MenuNode> = SECTIONS.filter { it.tab == tab && it.id != EVENTS_HISTORY }

    fun node(id: String?): MenuNode? = ALL.firstOrNull { it.id == id }

    fun tabRoot(tab: AppTab): MenuNode = TABS.first { it.tab == tab }

    /** Every control-bearing section that used to live on a long tab screen. */
    fun requiredSectionIds(): Set<String> = SECTIONS.map { it.id }.toSet()
}
