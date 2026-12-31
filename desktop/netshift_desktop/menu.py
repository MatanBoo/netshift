"""Sidebar pages and named sections indexed by search."""

from __future__ import annotations

from dataclasses import dataclass


@dataclass(frozen=True)
class MenuNode:
    id: str
    page: str
    title_key: str
    section: bool


PAGES: tuple[MenuNode, ...] = (
    MenuNode("overview", "overview", "navOverview", False),
    MenuNode("links", "links", "navLinks", False),
    MenuNode("network", "network", "navNetwork", False),
    MenuNode("history", "history", "navHistory", False),
    MenuNode("settings", "settings", "navSettings", False),
)

SECTIONS: tuple[MenuNode, ...] = (
    MenuNode("links.priority", "links", "priorityChain", True),
    MenuNode("links.balance", "links", "loadBalancing", True),
    MenuNode("links.failover", "links", "failoverProfile", True),
    MenuNode("links.saver", "links", "cellularSaver", True),
    MenuNode("links.usage", "links", "dataUsage", True),
    MenuNode("links.cap", "links", "dataCap", True),
    MenuNode("network.dhcp", "network", "autoDhcp", True),
    MenuNode("network.vpn", "network", "vpnCompat", True),
    MenuNode("network.dns", "network", "dnsCompat", True),
    MenuNode("network.netmgr", "network", "netmgrCompat", True),
    MenuNode("network.conntrack", "network", "conntrackCompat", True),
    MenuNode("network.ipv6", "network", "ipv6Failover", True),
    MenuNode("network.rpfilter", "network", "rpfilterCompat", True),
    MenuNode("network.recovery", "network", "autoRecovery", True),
    MenuNode("network.speedtest", "network", "speedtest", True),
    MenuNode("network.doctor", "network", "doctorTitle", True),
    MenuNode("history.events", "history", "failoverHistory", True),
    MenuNode("settings.connection", "settings", "desktopConnection", True),
    MenuNode("settings.password", "settings", "password", True),
    MenuNode("settings.language", "settings", "language", True),
    MenuNode("settings.notify", "settings", "desktopNotifications", True),
    MenuNode("settings.autostart", "settings", "startOnLogin", True),
    MenuNode("settings.theme", "settings", "themeFollowSystem", True),
)

ALL: tuple[MenuNode, ...] = PAGES + SECTIONS


def page_node(page: str) -> MenuNode:
    for node in PAGES:
        if node.page == page:
            return node
    return PAGES[0]
