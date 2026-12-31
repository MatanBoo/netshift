"""Tiny mock daemon for tests, screenshots, and --demo mode."""

from __future__ import annotations

import json
import os
import socket
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from typing import Any
from urllib.parse import parse_qs, urlparse


def demo_status() -> dict[str, Any]:
    now = time.time()
    samples = []
    for i in range(24):
        samples.append(
            {
                "time": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(now - (23 - i) * 2)),
                "success": True,
                "latency_ms": 16 + (i % 5),
            }
        )
    return {
        "mode": "auto",
        "active": "eth0",
        "active_role": "primary",
        "uptime": "3h12m0s",
        "uptime_seconds": 11520,
        "auto_dhcp": True,
        "interfaces": [
            {
                "name": "eth0",
                "role": "primary",
                "state": "healthy",
                "loss_pct": 0,
                "avg_latency": "18 ms",
                "current_latency": "17 ms",
                "current_latency_ms": 17,
                "link_up": True,
                "has_ip": True,
                "has_gateway": True,
                "address": "192.0.2.10",
                "gateway": "192.0.2.1",
                "rx_bytes": 18874368000,
                "tx_bytes": 4294967296,
                "priority": 1,
                "samples": samples,
            },
            {
                "name": "wlan0",
                "role": "backup",
                "state": "healthy",
                "loss_pct": 0,
                "avg_latency": "29 ms",
                "current_latency": "28 ms",
                "current_latency_ms": 28,
                "link_up": True,
                "has_ip": True,
                "has_gateway": True,
                "address": "198.51.100.20",
                "gateway": "198.51.100.1",
                "rx_bytes": 2147483648,
                "tx_bytes": 536870912,
                "priority": 2,
                "samples": samples,
            },
            {
                "name": "usb0",
                "role": "backup",
                "state": "healthy",
                "loss_pct": 1,
                "avg_latency": "44 ms",
                "current_latency": "42 ms",
                "current_latency_ms": 42,
                "link_up": True,
                "has_ip": True,
                "has_gateway": True,
                "cellular": True,
                "address": "203.0.113.8",
                "gateway": "203.0.113.1",
                "rx_bytes": 1610612736,
                "tx_bytes": 402653184,
                "priority": 3,
                "samples": samples,
            },
        ],
        "cellular_saver": {"enabled": True, "interfaces": ["usb0"], "interval_seconds": 30},
        "data_cap": {
            "enabled": False,
            "limit_value": 20,
            "limit_unit": "GB",
            "action": "alert_only",
            "used_percent": 12,
        },
        "thresholds": {
            "latency_threshold_ms": 150,
            "packet_loss_threshold": 20,
            "probe_interval": "2s",
            "cooldown": "30s",
            "recovery_window": "60s",
            "profile": "gaming",
        },
        "profile": {
            "current": "gaming",
            "presets": [
                {
                    "name": "balanced",
                    "latency_threshold_ms": 150,
                    "packet_loss_threshold": 20,
                    "probe_interval": "2s",
                    "cooldown": "30s",
                    "recovery_window": "60s",
                },
                {
                    "name": "gaming",
                    "latency_threshold_ms": 80,
                    "packet_loss_threshold": 8,
                    "probe_interval": "1s",
                    "cooldown": "15s",
                    "recovery_window": "30s",
                },
                {
                    "name": "server",
                    "latency_threshold_ms": 200,
                    "packet_loss_threshold": 25,
                    "probe_interval": "3s",
                    "cooldown": "45s",
                    "recovery_window": "90s",
                },
            ],
        },
        "load_balance": {
            "mode": "off",
            "allow_metered": False,
            "overflow_mbps": 40,
            "overflow_latency_ms": 80,
            "cooldown_sec": 30,
            "splitting": False,
        },
        "vpn": {
            "mode": "auto",
            "protection": "idle",
            "full_tunnel": False,
            "interfaces": [],
        },
        "dns": {"mode": "auto", "backend": "resolvectl", "healthy": True, "servers": ["1.1.1.1"]},
        "ipv6": {"mode": "auto", "available": True, "interfaces": []},
        "recovery": {"enabled": True, "after": "30s", "cooldown": "120s", "max_attempts": 5, "scope": "usb"},
        "auth": {"enabled": False},
        "web_auth": False,
        "usage": {"reset_at": "2026-12-30T00:00:00Z"},
    }


def demo_history() -> list[dict[str, Any]]:
    return [
        {
            "time": "2026-12-31T18:04:00Z",
            "from": "eth0",
            "to": "wlan0",
            "reason": "packet loss",
            "mode": "auto",
        },
        {
            "time": "2026-12-31T18:22:00Z",
            "from": "wlan0",
            "to": "eth0",
            "reason": "primary recovered",
            "mode": "auto",
        },
    ]


class MockState:
    def __init__(self, password: str = "") -> None:
        self.password = password
        self.status = demo_status()
        self.history = demo_history()
        self.sessions: set[str] = set()

    def authorized(self, handler: BaseHTTPRequestHandler) -> bool:
        if not self.password:
            return True
        auth = handler.headers.get("Authorization") or ""
        if auth == f"Bearer {self.password}":
            return True
        cookie = handler.headers.get("Cookie") or ""
        for part in cookie.split(";"):
            part = part.strip()
            if part.startswith("netshift_session="):
                return part.split("=", 1)[1] in self.sessions
        return False


def _handler_factory(state: MockState, unix: bool):
    class Handler(BaseHTTPRequestHandler):
        def log_message(self, fmt: str, *args: Any) -> None:  # noqa: A003
            return

        def _send(self, code: int, payload: Any, headers: dict[str, str] | None = None) -> None:
            body = json.dumps(payload).encode("utf-8")
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            if headers:
                for key, value in headers.items():
                    self.send_header(key, value)
            self.end_headers()
            self.wfile.write(body)

        def _read_json(self) -> dict[str, Any]:
            length = int(self.headers.get("Content-Length") or 0)
            if length <= 0:
                return {}
            raw = self.rfile.read(length)
            try:
                data = json.loads(raw.decode("utf-8") or "{}")
            except json.JSONDecodeError:
                return {}
            return data if isinstance(data, dict) else {}

        def do_GET(self) -> None:  # noqa: N802
            parsed = urlparse(self.path)
            path = parsed.path
            if path in {"/api/v1/auth-status"}:
                required = bool(state.password) and not unix
                self._send(
                    200,
                    {
                        "required": required,
                        "authenticated": (not required) or state.authorized(self),
                    },
                )
                return
            if path in {"/api/v1/health", "/healthz"}:
                self._send(200, {"status": "ok", "service": "netshift"})
                return
            if path == "/api/v1/events":
                if not unix and not state.authorized(self):
                    self._send(401, {"error": "unauthorized"})
                    return
                self.send_response(200)
                self.send_header("Content-Type", "text/event-stream")
                self.send_header("Cache-Control", "no-store")
                self.end_headers()
                snap = {"status": state.status, "history": state.history}
                frame = f"event: snapshot\ndata: {json.dumps(snap)}\n\n"
                try:
                    self.wfile.write(frame.encode("utf-8"))
                    self.wfile.flush()
                    deadline = time.time() + 8
                    while time.time() < deadline:
                        time.sleep(0.4)
                        try:
                            self.wfile.write(b": ping\n\n")
                            self.wfile.flush()
                        except BrokenPipeError:
                            return
                except BrokenPipeError:
                    return
                return
            if not unix and path.startswith("/api/") and not state.authorized(self):
                self._send(401, {"error": "unauthorized"})
                return
            if path in {"/v1/status", "/api/v1/status"}:
                self._send(200, state.status)
                return
            if path in {"/v1/history", "/api/v1/history"}:
                self._send(200, {"events": state.history})
                return
            if path in {"/v1/interfaces", "/api/v1/interfaces"}:
                chain = [i["name"] for i in state.status["interfaces"]]
                self._send(
                    200,
                    {
                        "active": state.status["active"],
                        "mode": state.status["mode"],
                        "chain": chain,
                        "interfaces": [
                            {
                                "name": i["name"],
                                "priority": i.get("priority", 0),
                                "role": i.get("role"),
                                "state": i.get("state"),
                                "active": i["name"] == state.status["active"],
                                "loss_pct": i.get("loss_pct", 0),
                            }
                            for i in state.status["interfaces"]
                        ],
                    },
                )
                return
            if path in {"/v1/metrics", "/api/v1/metrics"}:
                self._send(200, {"range": "1h", "interval": "1m", "interfaces": []})
                return
            if path in {"/v1/doctor", "/api/v1/doctor"}:
                self._send(
                    200,
                    {
                        "ok": True,
                        "passed": 3,
                        "warned": 0,
                        "failed": 0,
                        "checks": [
                            {"id": "daemon", "name": "Daemon", "status": "pass", "detail": "ok"},
                            {"id": "wan", "name": "WAN", "status": "pass", "detail": "eth0 healthy"},
                            {"id": "dns", "name": "DNS", "status": "pass", "detail": "resolvectl"},
                        ],
                    },
                )
                return
            self._send(404, {"error": "not found"})

        def do_POST(self) -> None:  # noqa: N802
            parsed = urlparse(self.path)
            path = parsed.path
            body = self._read_json()
            if path == "/api/v1/login":
                if state.password and body.get("password") != state.password:
                    self._send(401, {"error": "invalid password"})
                    return
                sid = "demo-session"
                state.sessions.add(sid)
                self._send(200, {"status": "ok"}, {"Set-Cookie": f"netshift_session={sid}; Path=/"})
                return
            if path == "/api/v1/logout":
                self._send(200, {"status": "ok"})
                return
            if not unix and path.startswith("/api/") and not state.authorized(self):
                self._send(401, {"error": "unauthorized"})
                return
            if path in {"/v1/auto", "/api/v1/auto"}:
                state.status["mode"] = "auto"
                self._send(200, state.status)
                return
            if path in {"/v1/switch", "/api/v1/switch"}:
                target = str(body.get("target") or "")
                names = {i["name"]: i for i in state.status["interfaces"]}
                if target in names:
                    state.status["active"] = target
                    state.status["active_role"] = names[target].get("role") or "backup"
                    state.status["mode"] = "manual"
                elif target in {"primary", "backup"}:
                    for iface in state.status["interfaces"]:
                        if iface.get("role") == target or (
                            target == "primary" and iface.get("priority") == 1
                        ):
                            state.status["active"] = iface["name"]
                            state.status["active_role"] = iface.get("role")
                            state.status["mode"] = "manual"
                            break
                self._send(200, state.status)
                return
            if path in {"/v1/auto-dhcp", "/api/v1/auto-dhcp"}:
                state.status["auto_dhcp"] = bool(body.get("enabled"))
                self._send(200, state.status)
                return
            if path in {"/v1/profile", "/api/v1/profile"}:
                name = str(body.get("profile") or "balanced")
                state.status["profile"]["current"] = name
                self._send(200, state.status)
                return
            if path in {"/v1/balance", "/api/v1/balance"}:
                if "mode" in body:
                    state.status["load_balance"]["mode"] = body["mode"]
                self._send(200, state.status)
                return
            if path in {"/v1/vpn", "/api/v1/vpn"}:
                if "mode" in body:
                    state.status["vpn"]["mode"] = body["mode"]
                self._send(200, state.status)
                return
            if path in {"/v1/dns", "/api/v1/dns"}:
                if "mode" in body:
                    state.status.setdefault("dns", {})["mode"] = body["mode"]
                self._send(200, state.status)
                return
            if path in {"/v1/ipv6", "/api/v1/ipv6"}:
                if "mode" in body:
                    state.status["ipv6"]["mode"] = body["mode"]
                self._send(200, state.status)
                return
            if path in {"/v1/thresholds", "/api/v1/thresholds"}:
                state.status["thresholds"].update({k: v for k, v in body.items() if v is not None})
                self._send(200, state.status)
                return
            if path in {"/v1/interfaces/reorder", "/api/v1/interfaces/reorder"}:
                order = body.get("interfaces") or []
                by_name = {i["name"]: i for i in state.status["interfaces"]}
                reordered = [by_name[n] for n in order if n in by_name]
                for idx, iface in enumerate(reordered, start=1):
                    iface["priority"] = idx
                    iface["role"] = "primary" if idx == 1 else "backup"
                if reordered:
                    state.status["interfaces"] = reordered
                self._send(200, state.status)
                return
            if path in {"/v1/speedtest", "/api/v1/speedtest"}:
                self._send(
                    200,
                    {
                        "interface": body.get("interface") or state.status["active"],
                        "download_mbps": 92.4,
                        "upload_mbps": 18.1,
                        "ping_ms": 17,
                    },
                )
                return
            if path in {"/v1/recovery", "/api/v1/recovery"}:
                self._send(200, state.status)
                return
            self._send(404, {"error": "not found"})

    return Handler


class UnixThreadingHTTPServer(ThreadingHTTPServer):
    address_family = socket.AF_UNIX

    def server_bind(self) -> None:
        if os.path.exists(self.server_address):
            os.unlink(self.server_address)
        self.socket.bind(self.server_address)


class MockDaemon:
    def __init__(
        self,
        host: str = "127.0.0.1",
        port: int = 0,
        socket_path: str | None = None,
        password: str = "",
    ) -> None:
        self.state = MockState(password=password)
        self.http = ThreadingHTTPServer((host, port), _handler_factory(self.state, unix=False))
        self.http_thread = threading.Thread(target=self.http.serve_forever, daemon=True)
        self.unix = None
        self.unix_thread = None
        self.socket_path = socket_path
        if socket_path:
            self.unix = UnixThreadingHTTPServer(socket_path, _handler_factory(self.state, unix=True))
            self.unix_thread = threading.Thread(target=self.unix.serve_forever, daemon=True)

    @property
    def port(self) -> int:
        return int(self.http.server_address[1])

    @property
    def base_url(self) -> str:
        return f"http://127.0.0.1:{self.port}"

    def start(self) -> None:
        self.http_thread.start()
        if self.unix_thread:
            self.unix_thread.start()
            # Wait until the socket exists.
            for _ in range(50):
                if self.socket_path and os.path.exists(self.socket_path):
                    break
                time.sleep(0.02)

    def stop(self) -> None:
        self.http.shutdown()
        self.http.server_close()
        if self.unix:
            self.unix.shutdown()
            self.unix.server_close()
            if self.socket_path and os.path.exists(self.socket_path):
                os.unlink(self.socket_path)
