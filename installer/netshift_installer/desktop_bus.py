"""Talk to a kdialog progress dialog without assuming a qdbus binary name."""

from __future__ import annotations

import shutil
import subprocess

QDBUS_CANDIDATES = ("qdbus6", "qdbus-qt6", "qdbus")


def which(name: str) -> str | None:
    return shutil.which(name)


def find_qdbus() -> str | None:
    for name in QDBUS_CANDIDATES:
        path = which(name)
        if path:
            return path
    return None


def parse_kdialog_ref(dbus_ref: str) -> tuple[str, str] | None:
    parts = (dbus_ref or "").split()
    if len(parts) < 2:
        return None
    return parts[0], parts[1]


def call_progress(dbus_ref: str, method: str, *args: str) -> bool:
    """Invoke a kdialog progress method. Never raises if no bus tool exists."""
    parsed = parse_kdialog_ref(dbus_ref)
    if parsed is None:
        return False
    service, path = parsed
    try:
        qdbus = find_qdbus()
        if qdbus:
            subprocess.run([qdbus, service, path, method, *args], check=False, capture_output=True)
            return True
        gdbus = which("gdbus")
        if gdbus:
            argv = [
                gdbus,
                "call",
                "--session",
                "--dest",
                service,
                "--object-path",
                path,
                "--method",
                f"org.kde.kdialog.ProgressDialog.{method}",
                *args,
            ]
            subprocess.run(argv, check=False, capture_output=True)
            return True
    except (FileNotFoundError, OSError):
        return False
    return False
