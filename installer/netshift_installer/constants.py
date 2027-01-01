"""Shared installer constants."""

from __future__ import annotations

APT_REPO_URL = "https://matanboo.github.io/netshift/apt/"
APT_KEY_URL = "https://matanboo.github.io/netshift/apt/netshift-archive-keyring.gpg"
APT_KEY_ASCII_URL = "https://matanboo.github.io/netshift/apt/gpg.key"
APT_KEY_FINGERPRINT = "DF08E341EF0B1C0B1A1A008A708B73FF9C79F453"
APT_SUITE = "stable"
APT_COMPONENT = "main"
APT_ARCHES = "amd64,arm64"

KEYRING_PATH = "/usr/share/keyrings/netshift-archive-keyring.gpg"
SOURCES_LIST_PATH = "/etc/apt/sources.list.d/netshift.list"
SOURCES_DEB822_PATH = "/etc/apt/sources.list.d/netshift.sources"

PACKAGE_SERVER = "netshift"
PACKAGE_DESKTOP = "netshift-desktop"
SERVICE_NAME = "netshift.service"

LANGS = ("en", "he", "ar", "ru", "es", "pt", "fr", "de", "zh")
RTL_LANGS = frozenset({"he", "ar"})

LANG_NAMES = {
    "en": "English",
    "he": "עברית",
    "ar": "العربية",
    "ru": "Русский",
    "es": "Español",
    "pt": "Português",
    "fr": "Français",
    "de": "Deutsch",
    "zh": "中文",
}

WEB_UI_URL = "http://127.0.0.1:8085"
DESKTOP_LAUNCH = "netshift-desktop"
