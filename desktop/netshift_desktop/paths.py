"""Filesystem locations for sockets, i18n packs, icons, and user settings."""

from __future__ import annotations

import os
from pathlib import Path

DEFAULT_SOCKET = "/run/netshift/netshift.sock"
DEFAULT_HTTP = "http://127.0.0.1:8085"
LANGS = ("en", "he", "ar", "de", "es", "fr", "pt", "ru", "zh")
RTL_LANGS = frozenset({"he", "ar"})


def package_dir() -> Path:
    return Path(__file__).resolve().parent


def repo_root() -> Path:
    return package_dir().parent.parent


def desktop_i18n_dir() -> Path:
    env = os.environ.get("NETSHIFT_DESKTOP_I18N")
    if env:
        return Path(env)
    installed = Path("/usr/share/netshift-desktop/i18n")
    if installed.is_dir():
        return installed
    return package_dir() / "i18n"


def web_i18n_dir() -> Path:
    env = os.environ.get("NETSHIFT_WEB_I18N")
    if env:
        return Path(env)
    installed = Path("/usr/share/netshift-desktop/web-i18n")
    if installed.is_dir():
        return installed
    repo = repo_root() / "internal" / "web" / "static" / "i18n"
    if repo.is_dir():
        return repo
    return desktop_i18n_dir()


def tray_icon_png(state: str, size: int) -> Path | None:
    name = f"tray-{state}-{int(size)}.png"
    installed = Path("/usr/share/netshift-desktop/icons") / name
    if installed.is_file():
        return installed
    local = package_dir() / "icons" / name
    if local.is_file():
        return local
    return None


def icon_path() -> Path:
    env = os.environ.get("NETSHIFT_DESKTOP_ICON")
    if env:
        return Path(env)
    installed = Path("/usr/share/icons/hicolor/scalable/apps/netshift-desktop.svg")
    if installed.is_file():
        return installed
    local = package_dir().parent / "data" / "icons" / "netshift-desktop.svg"
    if local.is_file():
        return local
    return repo_root() / "internal" / "web" / "static" / "icons" / "icon.svg"


def user_config_dir() -> Path:
    base = os.environ.get("XDG_CONFIG_HOME") or str(Path.home() / ".config")
    path = Path(base) / "netshift-desktop"
    path.mkdir(parents=True, exist_ok=True)
    return path


def autostart_dir() -> Path:
    base = os.environ.get("XDG_CONFIG_HOME") or str(Path.home() / ".config")
    path = Path(base) / "autostart"
    path.mkdir(parents=True, exist_ok=True)
    return path


def daemon_installed() -> bool:
    candidates = (
        Path("/usr/bin/netshift"),
        Path("/usr/local/bin/netshift"),
        Path("/lib/systemd/system/netshift.service"),
        Path("/etc/systemd/system/netshift.service"),
    )
    if any(p.exists() for p in candidates):
        return True
    from shutil import which

    return which("netshift") is not None
