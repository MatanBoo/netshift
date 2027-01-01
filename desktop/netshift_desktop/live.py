"""Background live updates: SSE with reconnect, then polling fallback."""

from __future__ import annotations

import json
import threading
import urllib.error
import urllib.request
from typing import Any

from PySide6.QtCore import QObject, QThread, Signal

from .api_client import ApiClient
from .sse import SSEParser, parse_snapshot

BACKOFF_START = 1.0
BACKOFF_CAP = 30.0
POLL_INTERVAL = 2.0


def next_backoff(current: float, cap: float = BACKOFF_CAP) -> float:
    if current <= 0:
        return BACKOFF_START
    return min(current * 2.0, cap)


class LiveWorker(QThread):
    snapshot = Signal(dict)
    connection = Signal(str)
    failed = Signal(str)
    service_hint = Signal(str, bool)

    def __init__(self, client: ApiClient, parent: QObject | None = None) -> None:
        super().__init__(parent)
        self.client = client
        self._stop = threading.Event()
        self._poll_interval = POLL_INTERVAL
        self.attempts = 0
        self._resp = None

    def stop(self) -> None:
        self._stop.set()
        resp = self._resp
        if resp is not None:
            try:
                resp.close()
            except Exception:
                pass

    def run(self) -> None:
        backoff = BACKOFF_START
        while not self._stop.is_set():
            self.attempts += 1
            if self._try_sse():
                backoff = BACKOFF_START
                continue
            self.connection.emit("polling")
            if self._poll_once():
                backoff = BACKOFF_START
                self._stop.wait(self._poll_interval)
                continue
            self.connection.emit("down")
            self._stop.wait(backoff)
            backoff = next_backoff(backoff)

    def _try_sse(self) -> bool:
        req = urllib.request.Request(
            self.client.events_url(),
            headers=self.client.events_headers(),
            method="GET",
        )
        try:
            with urllib.request.urlopen(req, timeout=2.0) as resp:
                self._resp = resp
                try:
                    sock = getattr(getattr(resp, "fp", None), "raw", None)
                    sock = getattr(sock, "_sock", None)
                    if sock is not None:
                        sock.settimeout(20.0)
                except Exception:
                    pass
                if resp.status != 200:
                    return False
                self.connection.emit("live")
                parser = SSEParser()
                while not self._stop.is_set():
                    chunk = resp.read(8192)
                    if not chunk:
                        return False
                    for event, data in parser.feed(chunk):
                        if event not in {"snapshot", "message"}:
                            continue
                        try:
                            payload = parse_snapshot(data)
                        except (ValueError, json.JSONDecodeError):
                            continue
                        self.snapshot.emit(payload)
                return True
        except (urllib.error.URLError, TimeoutError, OSError, ValueError):
            return False
        finally:
            self._resp = None

    def _poll_once(self) -> bool:
        try:
            status = self.client.status()
            history: list[Any] = []
            try:
                history = self.client.history(20)
            except Exception:
                history = []
            self.snapshot.emit({"status": status, "history": history})
            return True
        except Exception as exc:  # noqa: BLE001
            from .service import daemon_missing, needed_action

            self.service_hint.emit(needed_action(), daemon_missing())
            self.failed.emit(str(exc))
            return False


class ConnectWorker(QThread):
    """Connect (or reconnect) to the daemon off the GUI thread."""

    succeeded = Signal(object)
    failed = Signal(str, str)
    attempt = Signal(int)
    service_hint = Signal(str, bool)

    def __init__(
        self,
        client: ApiClient,
        parent: QObject | None = None,
        loop: bool = True,
    ) -> None:
        super().__init__(parent)
        self.client = client
        self.loop = loop
        self._stop = threading.Event()
        self.attempts = 0
        self.backoffs: list[float] = []

    def stop(self) -> None:
        self._stop.set()

    def run(self) -> None:
        backoff = BACKOFF_START
        while not self._stop.is_set():
            self.attempts += 1
            self.attempt.emit(self.attempts)
            worker_client = self.client.clone()
            try:
                worker_client.connect()
                if self._stop.is_set():
                    return
                self.succeeded.emit(worker_client)
                return
            except Exception as exc:  # noqa: BLE001
                kind = type(exc).__name__
                from .service import daemon_missing, needed_action

                self.service_hint.emit(needed_action(), daemon_missing())
                self.failed.emit(kind, str(exc))
                if not self.loop:
                    return
            self.backoffs.append(backoff)
            self._stop.wait(backoff)
            backoff = next_backoff(backoff)


class ServiceWorker(QThread):
    """Run the privileged install/start helper off the GUI thread."""

    finished_with = Signal(int, str)

    def __init__(self, action: str = "", parent: QObject | None = None) -> None:
        super().__init__(parent)
        self.action = action

    def run(self) -> None:
        from .service import needed_action, run_privileged

        action = self.action or needed_action()
        try:
            result = run_privileged(action)
        except Exception as exc:  # noqa: BLE001
            self.finished_with.emit(1, str(exc))
            return
        detail = (result.stderr or result.stdout or "").strip()
        self.finished_with.emit(int(result.returncode), detail)


class RequestWorker(QThread):
    """Run one daemon request off the GUI thread."""

    succeeded = Signal(object)
    failed = Signal(str)

    def __init__(
        self,
        client: ApiClient,
        method: str,
        path: str = "",
        payload: dict[str, Any] | None = None,
        parent: QObject | None = None,
    ) -> None:
        super().__init__(parent)
        self.client = client
        self.method = method
        self.path = path
        self.payload = payload or {}

    def run(self) -> None:
        worker_client = self.client.clone()
        try:
            if self.method == "status":
                status = worker_client.status()
                history = []
                try:
                    history = worker_client.history(50)
                except Exception:
                    history = []
                self.succeeded.emit({"status": status, "history": history, "client": worker_client})
                return
            if self.method == "doctor":
                self.succeeded.emit({"doctor": worker_client.doctor(), "client": worker_client})
                return
            if self.method == "login":
                worker_client.transport = "http"
                worker_client.login(str(self.payload.get("password") or ""))
                status = worker_client.status()
                self.succeeded.emit({"status": status, "client": worker_client})
                return
            result = worker_client.post(self.path, self.payload)
            self.succeeded.emit({"result": result, "client": worker_client})
        except Exception as exc:  # noqa: BLE001
            self.failed.emit(str(exc))
