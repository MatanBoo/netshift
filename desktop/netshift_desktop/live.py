"""Background live updates: SSE with reconnect, then polling fallback."""

from __future__ import annotations

import json
import time
import urllib.error
import urllib.request
from typing import Any

from PySide6.QtCore import QObject, QThread, Signal

from .api_client import ApiClient
from .sse import SSEParser, parse_snapshot


class LiveWorker(QThread):
    snapshot = Signal(dict)
    connection = Signal(str)
    failed = Signal(str)

    def __init__(self, client: ApiClient, parent: QObject | None = None) -> None:
        super().__init__(parent)
        self.client = client
        self._stop = False
        self._poll_interval = 2.0

    def stop(self) -> None:
        self._stop = True

    def run(self) -> None:
        backoff = 1.0
        while not self._stop:
            if self._try_sse():
                backoff = 1.0
                continue
            self.connection.emit("polling")
            self._poll_once()
            slept = 0.0
            while slept < self._poll_interval and not self._stop:
                time.sleep(0.2)
                slept += 0.2
            backoff = min(backoff * 1.5, 8.0)
            # After a failed SSE attempt, wait a little before reconnecting.
            extra = 0.0
            while extra < min(backoff, 2.0) and not self._stop:
                time.sleep(0.2)
                extra += 0.2

    def _try_sse(self) -> bool:
        req = urllib.request.Request(
            self.client.events_url(),
            headers=self.client.events_headers(),
            method="GET",
        )
        try:
            with urllib.request.urlopen(req, timeout=3) as resp:
                if resp.status != 200:
                    return False
                self.connection.emit("live")
                parser = SSEParser()
                while not self._stop:
                    chunk = resp.read(1024)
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

    def _poll_once(self) -> None:
        try:
            status = self.client.status()
            history = []
            try:
                history = self.client.history(20)
            except Exception:
                history = []
            self.snapshot.emit({"status": status, "history": history})
        except Exception as exc:  # noqa: BLE001
            self.failed.emit(str(exc))
            self.connection.emit("down")
