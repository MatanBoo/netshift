"""Show installer errors when a double-click has a display but no wizard toolkit."""

from __future__ import annotations

import os
import shutil
import subprocess
import sys


def has_display() -> bool:
    return bool(os.environ.get("DISPLAY") or os.environ.get("WAYLAND_DISPLAY"))


def has_terminal() -> bool:
    return bool(sys.stdin.isatty() or sys.stdout.isatty() or sys.stderr.isatty())


def _which(name: str) -> str | None:
    return shutil.which(name)


def announce(title: str, text: str) -> bool:
    """Show a blocking or desktop error. Returns True if something was shown."""
    message = f"{title}\n\n{text}"
    shown = False
    notify = _which("notify-send")
    if notify:
        subprocess.run([notify, title, text], check=False, capture_output=True)
        shown = True
    xmessage = _which("xmessage")
    if xmessage and os.environ.get("DISPLAY"):
        subprocess.run([xmessage, "-center", message], check=False)
        return True
    hold = (
        "printf '%s\\n' \"$NETSHIFT_INSTALL_ERROR\"; "
        "printf 'Press Enter to close...'; "
        "read _ || true"
    )
    env = os.environ.copy()
    env["NETSHIFT_INSTALL_ERROR"] = message
    terminals: list[list[str]] = []
    emulator = _which("x-terminal-emulator")
    if emulator:
        terminals.append([emulator, "-e", "sh", "-c", hold])
    konsole = _which("konsole")
    if konsole:
        terminals.append([konsole, "-e", "sh", "-c", hold])
    gnome = _which("gnome-terminal")
    if gnome:
        terminals.append([gnome, "--", "sh", "-c", hold])
    xterm = _which("xterm")
    if xterm:
        terminals.append([xterm, "-e", "sh", "-c", hold])
    for argv in terminals:
        try:
            subprocess.Popen(argv, env=env, start_new_session=True)
            return True
        except OSError:
            continue
    if not shown:
        print(message, file=sys.stderr)
    return shown
