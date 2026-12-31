"""XDG autostart entry so the tray app can start with the desktop session."""

from __future__ import annotations

from pathlib import Path

from .paths import autostart_dir

DESKTOP_NAME = "netshift-desktop.desktop"


def autostart_path() -> Path:
    return autostart_dir() / DESKTOP_NAME


def is_enabled() -> bool:
    path = autostart_path()
    if not path.is_file():
        return False
    text = path.read_text(encoding="utf-8")
    if "Hidden=true" in text:
        return False
    return "X-GNOME-Autostart-enabled=false" not in text


def set_enabled(enabled: bool, exec_cmd: str = "netshift-desktop --minimized") -> None:
    path = autostart_path()
    if not enabled:
        if path.exists():
            path.unlink()
        return
    contents = "\n".join(
        [
            "[Desktop Entry]",
            "Type=Application",
            "Name=netshift",
            "Comment=Keep your internet links online",
            f"Exec={exec_cmd}",
            "Icon=netshift-desktop",
            "Terminal=false",
            "Categories=Network;",
            "X-GNOME-Autostart-enabled=true",
            "StartupNotify=false",
            "",
        ]
    )
    path.write_text(contents, encoding="utf-8")
