"""Map daemon status to tray icon state, tooltip, and notification events."""

from __future__ import annotations

from typing import Any

HEALTHY = "healthy"
BACKUP = "backup"
DEGRADED = "degraded"
DOWN = "down"

TRAY_COLORS = {
    HEALTHY: "#16a34a",
    BACKUP: "#d97706",
    DEGRADED: "#dc2626",
    DOWN: "#6b7280",
}


def _iface(status: dict[str, Any], name: str) -> dict[str, Any] | None:
    for item in status.get("interfaces") or []:
        if item.get("name") == name:
            return item
    return None


def active_metrics(status: dict[str, Any] | None) -> tuple[str, str, str]:
    if not status:
        return "", "", ""
    active = str(status.get("active") or "")
    iface = _iface(status, active) if active else None
    ping = ""
    loss = ""
    if iface:
        ping = str(iface.get("current_latency") or iface.get("avg_latency") or "")
        if not ping and iface.get("current_latency_ms"):
            ping = f"{float(iface['current_latency_ms']):.0f} ms"
        loss_val = iface.get("loss_pct")
        if loss_val is not None:
            loss = f"{float(loss_val):.0f}%"
    return active, ping, loss


def tray_state(status: dict[str, Any] | None, connected: bool) -> str:
    if not connected or not status:
        return DOWN
    active = str(status.get("active") or "")
    iface = _iface(status, active) if active else None
    if iface:
        state = str(iface.get("state") or "").lower()
        if state in {"down", "degraded"} or not iface.get("link_up", True):
            return DEGRADED
        loss = float(iface.get("loss_pct") or 0)
        if loss >= 20:
            return DEGRADED
    role = str(status.get("active_role") or "").lower()
    mode = str(status.get("mode") or "").lower()
    if role == "backup" or (mode == "manual" and role and role != "primary"):
        return BACKUP
    if role and role != "primary":
        # Later links in a 3+ WAN chain are treated as backup/failover.
        if role not in {"primary", ""}:
            return BACKUP
    return HEALTHY


def detect_events(
    previous: dict[str, Any] | None, current: dict[str, Any] | None
) -> list[tuple[str, dict[str, str]]]:
    """Return (kind, payload) notifications from two consecutive snapshots."""
    events: list[tuple[str, dict[str, str]]] = []
    if not current:
        return events
    prev_ifaces = {
        i.get("name"): i for i in (previous or {}).get("interfaces") or [] if i.get("name")
    }
    curr_ifaces = {
        i.get("name"): i for i in current.get("interfaces") or [] if i.get("name")
    }
    if previous:
        prev_active = str(previous.get("active") or "")
        curr_active = str(current.get("active") or "")
        prev_role = str(previous.get("active_role") or "")
        curr_role = str(current.get("active_role") or "")
        if prev_active and curr_active and prev_active != curr_active:
            if curr_role == "primary" and prev_role != "primary":
                events.append(
                    ("failback", {"from": prev_active, "to": curr_active})
                )
            else:
                events.append(
                    ("failover", {"from": prev_active, "to": curr_active})
                )
        for name, now in curr_ifaces.items():
            before = prev_ifaces.get(name)
            if not before:
                continue
            was_up = bool(before.get("link_up")) and str(before.get("state")) != "down"
            is_up = bool(now.get("link_up")) and str(now.get("state")) != "down"
            if was_up and not is_up:
                events.append(("link_down", {"iface": name}))
            elif not was_up and is_up:
                events.append(("link_up", {"iface": name}))
        prev_vpn = previous.get("vpn") or {}
        curr_vpn = current.get("vpn") or {}
        prev_up = any(bool(v.get("up")) for v in prev_vpn.get("interfaces") or [])
        curr_up = any(bool(v.get("up")) for v in curr_vpn.get("interfaces") or [])
        prev_mode = str(prev_vpn.get("mode") or "")
        curr_mode = str(curr_vpn.get("mode") or "")
        if prev_up != curr_up or (prev_mode and curr_mode and prev_mode != curr_mode):
            events.append(
                (
                    "vpn",
                    {
                        "mode": curr_mode or "auto",
                        "state": "up" if curr_up else "down",
                    },
                )
            )
    return events
