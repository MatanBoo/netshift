"""Detect, install, and start the local netshift systemd service."""

from __future__ import annotations

import os
import shutil
import subprocess
from pathlib import Path

from .paths import daemon_installed

HELPER_CANDIDATES = (
    Path("/usr/libexec/netshift/netshift-service-helper"),
    Path("/usr/lib/netshift/netshift-service-helper"),
)
UNIT_CANDIDATES = (
    Path("/lib/systemd/system/netshift.service"),
    Path("/usr/lib/systemd/system/netshift.service"),
    Path("/etc/systemd/system/netshift.service"),
)


def helper_path() -> Path | None:
    env = os.environ.get("NETSHIFT_SERVICE_HELPER")
    if env:
        path = Path(env)
        return path if path.is_file() else None
    for path in HELPER_CANDIDATES:
        if path.is_file():
            return path
    local = Path(__file__).resolve().parent.parent / "libexec" / "netshift-service-helper"
    if local.is_file():
        return local
    return None


def systemd_available() -> bool:
    return shutil.which("systemctl") is not None and Path("/run/systemd/system").is_dir()


def unit_installed() -> bool:
    if any(path.is_file() for path in UNIT_CANDIDATES):
        return True
    if not systemd_available():
        return False
    try:
        cat = subprocess.run(
            ["systemctl", "cat", "netshift.service"],
            check=False,
            timeout=2,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
        )
        if cat.returncode == 0:
            return True
        listed = subprocess.run(
            ["systemctl", "list-unit-files", "--no-legend", "netshift.service"],
            check=False,
            timeout=2,
            text=True,
            stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL,
        )
    except (OSError, subprocess.TimeoutExpired):
        return False
    return "netshift.service" in (listed.stdout or "")


def service_active() -> bool:
    if not systemd_available():
        return False
    try:
        proc = subprocess.run(
            ["systemctl", "is-active", "--quiet", "netshift.service"],
            check=False,
            timeout=2,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
        )
    except (OSError, subprocess.TimeoutExpired):
        return False
    return proc.returncode == 0


def daemon_missing() -> bool:
    return not daemon_installed() and not unit_installed()


def needed_action() -> str:
    """Return install, start, or empty when the daemon looks reachable enough."""
    if daemon_missing():
        return "install"
    if systemd_available() and not service_active():
        return "start"
    return "start"


def pkexec_command(action: str) -> list[str]:
    helper = helper_path()
    if helper is None:
        raise FileNotFoundError("netshift-service-helper is not installed")
    pkexec = shutil.which("pkexec") or "pkexec"
    return [pkexec, str(helper), action]


def run_privileged(action: str, timeout: float = 120.0) -> subprocess.CompletedProcess[str]:
    command = pkexec_command(action)
    return subprocess.run(
        command,
        check=False,
        timeout=timeout,
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )
