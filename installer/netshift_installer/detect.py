"""Detect the host, desktop environment, and any existing netshift install."""

from __future__ import annotations

import os
import shutil
import subprocess
from dataclasses import dataclass
from pathlib import Path

from .constants import PACKAGE_DESKTOP, PACKAGE_SERVER


def _run(argv: list[str]) -> subprocess.CompletedProcess[str]:
    return subprocess.run(argv, check=False, capture_output=True, text=True)


def which(name: str) -> str | None:
    return shutil.which(name)


def is_debian_family(os_release: Path | None = None) -> bool:
    path = os_release or Path("/etc/os-release")
    if not path.is_file():
        return Path("/usr/bin/apt-get").exists() or Path("/usr/bin/dpkg").exists()
    text = path.read_text(encoding="utf-8", errors="replace").lower()
    markers = ("debian", "ubuntu", "linuxmint", "raspbian", "pop", "elementary", "zorin")
    return any(marker in text for marker in markers) or "id_like=debian" in text.replace(" ", "")


def desktop_environment() -> str:
    raw = " ".join(
        filter(
            None,
            [
                os.environ.get("XDG_CURRENT_DESKTOP", ""),
                os.environ.get("XDG_SESSION_DESKTOP", ""),
                os.environ.get("DESKTOP_SESSION", ""),
            ],
        )
    ).lower()
    if any(token in raw for token in ("kde", "plasma")):
        return "kde"
    if any(token in raw for token in ("gnome", "ubuntu", "unity", "cinnamon", "xfce", "mate")):
        return "gnome"
    if which("kdialog") and not which("zenity"):
        return "kde"
    if which("zenity"):
        return "gnome"
    return "unknown"


def dpkg_installed(package: str) -> bool:
    if not which("dpkg-query"):
        return False
    proc = _run(["dpkg-query", "-W", "-f=${Status}", package])
    return proc.returncode == 0 and "install ok installed" in (proc.stdout or "")


def dpkg_version(package: str) -> str:
    if not which("dpkg-query"):
        return ""
    proc = _run(["dpkg-query", "-W", "-f=${Version}", package])
    if proc.returncode != 0:
        return ""
    return (proc.stdout or "").strip()


def binary_present() -> bool:
    return bool(which("netshift") or Path("/usr/bin/netshift").exists() or Path("/usr/local/bin/netshift").exists())


def service_active() -> bool:
    if not which("systemctl"):
        return False
    proc = _run(["systemctl", "is-active", "--quiet", "netshift.service"])
    return proc.returncode == 0


@dataclass(frozen=True)
class ExistingInstall:
    present: bool
    server_package: bool
    desktop_package: bool
    binary: bool
    service_running: bool
    server_version: str
    desktop_version: str

    @property
    def edition(self) -> str:
        if self.desktop_package:
            return "desktop"
        return "server"


def detect_existing() -> ExistingInstall:
    server = dpkg_installed(PACKAGE_SERVER)
    desktop = dpkg_installed(PACKAGE_DESKTOP)
    binary = binary_present()
    return ExistingInstall(
        present=server or desktop or binary,
        server_package=server,
        desktop_package=desktop,
        binary=binary,
        service_running=service_active(),
        server_version=dpkg_version(PACKAGE_SERVER) if server else "",
        desktop_version=dpkg_version(PACKAGE_DESKTOP) if desktop else "",
    )


def default_route_snapshot() -> str:
    """Return a stable snapshot of IPv4 default routes without changing them."""
    proc_route = Path("/proc/net/route")
    if proc_route.is_file():
        lines = []
        for line in proc_route.read_text(encoding="utf-8", errors="replace").splitlines()[1:]:
            parts = line.split()
            if len(parts) >= 3 and parts[1] == "00000000":
                lines.append(f"{parts[0]}:{parts[2]}")
        return ",".join(sorted(lines))
    if which("ip"):
        proc = _run(["ip", "-4", "route", "show", "default"])
        return (proc.stdout or "").strip()
    return ""


def connectivity_ok() -> bool:
    return bool(default_route_snapshot())
