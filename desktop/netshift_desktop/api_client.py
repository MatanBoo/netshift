"""HTTP client for the local netshift daemon.

Prefers the Unix socket (`/v1/...`, no password). Falls back to
`http://127.0.0.1:8085` (`/api/v1/...`) with the Web UI login flow.
"""

from __future__ import annotations

import http.client
import json
import os
import socket
import ssl
import threading
from typing import Any
from urllib.parse import urlparse

from .errors import (
    ApiError,
    AuthRequired,
    DaemonNotInstalled,
    DaemonNotRunning,
    SocketPermissionDenied,
    WrongPassword,
)
from .paths import DEFAULT_HTTP, DEFAULT_SOCKET, daemon_installed

SOCKET_PREFIX = "/v1"
HTTP_PREFIX = "/api/v1"
CONNECT_TIMEOUT = 0.6
# Health and status probes stay short so a missing daemon cannot stall the UI.
STATUS_TIMEOUT = 2.0
# Ordinary mutations (switch, settings) get more room than a status probe.
ACTION_TIMEOUT = 15.0
# Speed tests, support bundles, and config apply/rollback can run for minutes.
LONG_TIMEOUT = 120.0
REQUEST_TIMEOUT = STATUS_TIMEOUT
PROBE_TIMEOUT = 0.4

_STATUS_PATHS = frozenset({"/status", "/history", "/metrics", "/interfaces", "/auth-status"})
_LONG_PREFIXES = (
    "/speedtest",
    "/support-bundle",
    "/support",
    "/doctor",
    "/config",
)


def timeout_for(path: str) -> float:
    """Pick a request timeout. Status probes stay at 2s; long jobs do not."""
    bare = path.split("?", 1)[0]
    for prefix in (HTTP_PREFIX, SOCKET_PREFIX):
        if bare.startswith(prefix):
            bare = bare[len(prefix) :]
            break
    if not bare.startswith("/"):
        bare = "/" + bare
    if bare in _STATUS_PATHS:
        return STATUS_TIMEOUT
    for marker in _LONG_PREFIXES:
        if bare == marker or bare.startswith(marker + "/"):
            return LONG_TIMEOUT
    return ACTION_TIMEOUT


class UnixHTTPConnection(http.client.HTTPConnection):
    def __init__(self, path: str, timeout: float = REQUEST_TIMEOUT) -> None:
        super().__init__("localhost", timeout=timeout)
        self.unix_path = path

    def connect(self) -> None:
        sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        sock.settimeout(self.timeout)
        sock.connect(self.unix_path)
        self.sock = sock


def inspect_socket(path: str) -> str:
    """Return missing, permission, unreadable, or ok."""
    if not path:
        return "missing"
    try:
        st = os.stat(path)
    except FileNotFoundError:
        return "missing"
    except PermissionError:
        return "permission"
    if not stat_is_sock(st.st_mode):
        return "missing"
    if os.access(path, os.R_OK | os.W_OK):
        probe = None
        try:
            probe = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
            probe.settimeout(PROBE_TIMEOUT)
            probe.connect(path)
            return "ok"
        except PermissionError:
            return "permission"
        except OSError:
            return "unreadable"
        finally:
            if probe is not None:
                try:
                    probe.close()
                except Exception:
                    pass
    return "permission"


def stat_is_sock(mode: int) -> bool:
    import stat as statmod

    return statmod.S_ISSOCK(mode)


class ApiClient:
    def __init__(
        self,
        socket_path: str = DEFAULT_SOCKET,
        base_url: str = DEFAULT_HTTP,
        password: str = "",
        timeout: float = REQUEST_TIMEOUT,
        connect_timeout: float = CONNECT_TIMEOUT,
    ) -> None:
        self.socket_path = socket_path
        self.base_url = base_url.rstrip("/")
        self.password = password
        self.timeout = timeout
        self.connect_timeout = connect_timeout
        self.transport = "none"  # socket | http | none
        self.session_cookie = ""
        self.last_error: Exception | None = None
        self._lock = threading.RLock()

    def clone(self) -> "ApiClient":
        with self._lock:
            copied = ApiClient(
                socket_path=self.socket_path,
                base_url=self.base_url,
                password=self.password,
                timeout=self.timeout,
                connect_timeout=self.connect_timeout,
            )
            copied.transport = self.transport
            copied.session_cookie = self.session_cookie
            return copied

    def adopt(self, other: "ApiClient") -> None:
        with self._lock:
            self.socket_path = other.socket_path
            self.base_url = other.base_url
            self.password = other.password
            self.timeout = other.timeout
            self.connect_timeout = other.connect_timeout
            self.transport = other.transport
            self.session_cookie = other.session_cookie
            self.last_error = other.last_error

    def prefix(self) -> str:
        with self._lock:
            return SOCKET_PREFIX if self.transport == "socket" else HTTP_PREFIX

    def connect(self) -> str:
        """Choose a transport. Raises a typed error when nothing works."""
        with self._lock:
            return self._connect_locked()

    def _connect_locked(self) -> str:
        sock_state = inspect_socket(self.socket_path)
        if sock_state == "ok":
            self.transport = "socket"
            try:
                self.get("/status")
                self.last_error = None
                return self.transport
            except Exception as exc:  # noqa: BLE001 — fall through to HTTP
                self.last_error = exc
                self.transport = "none"

        http_error: Exception | None = None
        try:
            self.transport = "http"
            self._ensure_http_auth()
            self.get("/status")
            self.last_error = None
            return self.transport
        except (AuthRequired, WrongPassword):
            raise
        except Exception as exc:  # noqa: BLE001
            http_error = exc
            self.transport = "none"

        if sock_state == "permission":
            raise SocketPermissionDenied(self.socket_path)
        if not daemon_installed() and sock_state == "missing":
            # Still try to distinguish "not installed" from "not running".
            if isinstance(http_error, (ConnectionError, OSError, DaemonNotRunning)):
                raise DaemonNotInstalled("netshift is not installed")
        raise DaemonNotRunning(str(http_error or self.last_error or "daemon unreachable"))

    def login(self, password: str) -> None:
        with self._lock:
            self._login_locked(password)

    def _login_locked(self, password: str) -> None:
        self.password = password
        self.transport = "http"
        status, headers, body = self._http_request(
            "POST",
            "/api/v1/login",
            payload={"password": password},
            prefix_already=True,
            allow_unauth=True,
        )
        if status == 401:
            raise WrongPassword("invalid password")
        if status >= 400:
            raise ApiError(_error_message(body, "login failed"), status)
        cookie = headers.get("set-cookie") or headers.get("Set-Cookie") or ""
        self.session_cookie = _cookie_value(cookie, "netshift_session")
        if not self.session_cookie and password:
            # Some responses authenticate subsequent calls with Bearer only.
            self.session_cookie = ""

    def logout(self) -> None:
        with self._lock:
            if self.transport != "http":
                return
            try:
                self._http_request("POST", "/api/v1/logout", prefix_already=True)
            except Exception:
                pass
            self.session_cookie = ""

    def get(self, path: str, query: str = "", timeout: float | None = None) -> Any:
        with self._lock:
            return self._json("GET", path, query=query, timeout=timeout)

    def post(self, path: str, payload: dict[str, Any] | None = None, timeout: float | None = None) -> Any:
        with self._lock:
            return self._json("POST", path, payload=payload or {}, timeout=timeout)

    def status(self) -> dict[str, Any]:
        data = self.get("/status")
        return data if isinstance(data, dict) else {}

    def history(self, limit: int = 50) -> list[dict[str, Any]]:
        data = self.get("/history", query=f"limit={int(limit)}")
        if isinstance(data, dict):
            events = data.get("events") or []
            return list(events)
        if isinstance(data, list):
            return data
        return []

    def interfaces(self) -> dict[str, Any]:
        data = self.get("/interfaces")
        return data if isinstance(data, dict) else {}

    def metrics(self, range_name: str = "1h") -> dict[str, Any]:
        data = self.get("/metrics", query=f"range={range_name}")
        return data if isinstance(data, dict) else {}

    def doctor(self) -> dict[str, Any]:
        data = self.get("/doctor")
        return data if isinstance(data, dict) else {}

    def auth_status(self) -> dict[str, Any]:
        with self._lock:
            transport = self.transport
        if transport == "socket":
            st = self.status()
            auth = st.get("auth") or {}
            return {"required": bool(auth.get("enabled") or st.get("web_auth"))}
        with self._lock:
            status, _headers, body = self._http_request(
                "GET", "/api/v1/auth-status", prefix_already=True, allow_unauth=True
            )
        if status >= 400:
            return {"required": status == 401}
        try:
            parsed = json.loads(body.decode("utf-8") or "{}")
        except json.JSONDecodeError:
            parsed = {}
        return parsed if isinstance(parsed, dict) else {}

    def events_url(self) -> str:
        with self._lock:
            return self.base_url + "/api/v1/events"

    def events_headers(self) -> dict[str, str]:
        with self._lock:
            headers = {"Accept": "text/event-stream", "Cache-Control": "no-cache"}
            if self.session_cookie:
                headers["Cookie"] = f"netshift_session={self.session_cookie}"
            if self.password:
                headers["Authorization"] = f"Bearer {self.password}"
            return headers

    def _ensure_http_auth(self) -> None:
        # One short probe is enough to learn whether the HTTP API is up and
        # whether a password is required. A second call doubled the freeze
        # when nothing was listening.
        probe_status, _h, body = self._http_request(
            "GET",
            "/api/v1/status",
            prefix_already=True,
            allow_unauth=True,
            timeout=self.connect_timeout,
        )
        required = probe_status == 401
        if probe_status == 200:
            try:
                parsed = json.loads(body.decode("utf-8") or "{}")
            except json.JSONDecodeError:
                parsed = {}
            auth = parsed.get("auth") if isinstance(parsed, dict) else {}
            required = bool(
                (isinstance(auth, dict) and (auth.get("enabled") or auth.get("required")))
                or (isinstance(parsed, dict) and parsed.get("web_auth"))
            )
        if required:
            if not self.password:
                raise AuthRequired("password required")
            self._login_locked(self.password)

    def _json(
        self,
        method: str,
        path: str,
        payload: dict[str, Any] | None = None,
        query: str = "",
        timeout: float | None = None,
    ) -> Any:
        if self.transport == "none":
            self._connect_locked()
        full = (SOCKET_PREFIX if self.transport == "socket" else HTTP_PREFIX) + path
        if query:
            full = f"{full}?{query}"
        wait = timeout_for(path) if timeout is None else timeout
        if self.transport == "socket":
            status, _headers, body = self._unix_request(method, full, payload, timeout=wait)
        else:
            status, _headers, body = self._http_request(
                method, full, payload, prefix_already=True, timeout=wait
            )
        if status == 401:
            raise AuthRequired("password required")
        if status >= 400:
            raise ApiError(_error_message(body, f"HTTP {status}"), status)
        if not body:
            return {}
        try:
            return json.loads(body.decode("utf-8"))
        except json.JSONDecodeError as exc:
            raise ApiError("invalid JSON from daemon") from exc

    def _unix_request(
        self,
        method: str,
        path: str,
        payload: dict[str, Any] | None,
        timeout: float | None = None,
    ) -> tuple[int, dict[str, str], bytes]:
        wait = self.timeout if timeout is None else timeout
        conn = UnixHTTPConnection(self.socket_path, timeout=wait)
        try:
            return _do_request(conn, method, path, payload, headers={})
        except PermissionError as exc:
            raise SocketPermissionDenied(self.socket_path) from exc
        except (FileNotFoundError, ConnectionRefusedError, socket.timeout, OSError) as exc:
            raise DaemonNotRunning(str(exc)) from exc
        finally:
            conn.close()

    def _http_request(
        self,
        method: str,
        path: str,
        payload: dict[str, Any] | None = None,
        prefix_already: bool = False,
        allow_unauth: bool = False,
        timeout: float | None = None,
    ) -> tuple[int, dict[str, str], bytes]:
        parsed = urlparse(self.base_url)
        host = parsed.hostname or "127.0.0.1"
        port = parsed.port or (443 if parsed.scheme == "https" else 80)
        wait = self.timeout if timeout is None else timeout
        if parsed.scheme == "https":
            conn: http.client.HTTPConnection = http.client.HTTPSConnection(
                host, port, timeout=wait, context=ssl.create_default_context()
            )
        else:
            conn = http.client.HTTPConnection(host, port, timeout=wait)
        headers: dict[str, str] = {}
        if self.session_cookie:
            headers["Cookie"] = f"netshift_session={self.session_cookie}"
        if self.password:
            headers["Authorization"] = f"Bearer {self.password}"
        target = path if prefix_already else (HTTP_PREFIX + path)
        try:
            status, resp_headers, body = _do_request(conn, method, target, payload, headers)
        except (ConnectionRefusedError, socket.timeout, OSError) as exc:
            raise DaemonNotRunning(str(exc)) from exc
        finally:
            conn.close()
        if status == 401 and not allow_unauth:
            raise AuthRequired("password required")
        return status, resp_headers, body


def _do_request(
    conn: http.client.HTTPConnection,
    method: str,
    path: str,
    payload: dict[str, Any] | None,
    headers: dict[str, str],
) -> tuple[int, dict[str, str], bytes]:
    body = None
    req_headers = dict(headers)
    if payload is not None and method != "GET":
        body = json.dumps(payload).encode("utf-8")
        req_headers["Content-Type"] = "application/json"
    conn.request(method, path, body=body, headers=req_headers)
    resp = conn.getresponse()
    data = resp.read()
    hdrs = {k.lower(): v for k, v in resp.getheaders()}
    return resp.status, hdrs, data


def _error_message(body: bytes, fallback: str) -> str:
    try:
        parsed = json.loads(body.decode("utf-8") or "{}")
        if isinstance(parsed, dict) and parsed.get("error"):
            return str(parsed["error"])
    except Exception:
        pass
    return fallback


def _cookie_value(header: str, name: str) -> str:
    if not header:
        return ""
    parts = header.split(";")
    first = parts[0]
    if "=" not in first:
        return ""
    key, value = first.split("=", 1)
    if key.strip() == name:
        return value.strip()
    return ""
