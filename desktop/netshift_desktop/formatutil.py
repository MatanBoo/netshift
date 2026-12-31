"""Display helpers. Metrics stay LTR-isolated in RTL layouts."""

from __future__ import annotations

LRI = "\u2066"
PDI = "\u2069"


def ltr(text: object) -> str:
    value = "" if text is None else str(text)
    if not value:
        return value
    return f"{LRI}{value}{PDI}"


def format_bytes(n: object) -> str:
    try:
        value = float(n or 0)
    except (TypeError, ValueError):
        value = 0.0
    units = ("B", "KB", "MB", "GB", "TB")
    idx = 0
    while value >= 1024 and idx < len(units) - 1:
        value /= 1024
        idx += 1
    if idx == 0:
        return f"{int(value)} {units[idx]}"
    return f"{value:.1f} {units[idx]}"


def format_latency(iface: dict | None) -> str:
    if not iface:
        return "—"
    current = iface.get("current_latency") or iface.get("avg_latency")
    if current:
        return str(current)
    ms = iface.get("current_latency_ms")
    if ms:
        return f"{float(ms):.0f} ms"
    return "—"


def format_loss(iface: dict | None) -> str:
    if not iface:
        return "—"
    try:
        return f"{float(iface.get('loss_pct') or 0):.0f}%"
    except (TypeError, ValueError):
        return "—"
