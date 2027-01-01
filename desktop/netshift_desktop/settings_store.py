"""Persist desktop-only preferences. Daemon state stays on the API."""

from __future__ import annotations

import json
import os
from pathlib import Path
from typing import Any

from .paths import DEFAULT_HTTP, DEFAULT_SOCKET, user_config_dir

DEFAULTS: dict[str, Any] = {
    "socket_path": DEFAULT_SOCKET,
    "base_url": DEFAULT_HTTP,
    "password": "",
    "language": "auto",
    "notifications": True,
    "autostart": False,
    "start_minimized": True,
}


class SettingsStore:
    def __init__(self, path: Path | None = None) -> None:
        self.path = path or (user_config_dir() / "settings.json")
        self.data = dict(DEFAULTS)
        self.load()

    def load(self) -> None:
        if not self.path.is_file():
            return
        self._tighten_permissions()
        try:
            raw = json.loads(self.path.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            return
        if isinstance(raw, dict):
            for key, default in DEFAULTS.items():
                if key in raw:
                    self.data[key] = raw[key]
                else:
                    self.data[key] = default

    def save(self) -> None:
        self.path.parent.mkdir(parents=True, exist_ok=True)
        try:
            os.chmod(self.path.parent, 0o700)
        except OSError:
            pass
        tmp = self.path.with_suffix(".tmp")
        payload = json.dumps(self.data, indent=2, ensure_ascii=False) + "\n"
        fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
        try:
            with os.fdopen(fd, "w", encoding="utf-8") as fh:
                fh.write(payload)
        except Exception:
            try:
                os.close(fd)
            except OSError:
                pass
            raise
        os.chmod(tmp, 0o600)
        tmp.replace(self.path)
        os.chmod(self.path, 0o600)

    def _tighten_permissions(self) -> None:
        try:
            if self.path.parent.is_dir() and (self.path.parent.stat().st_mode & 0o077):
                os.chmod(self.path.parent, 0o700)
        except OSError:
            pass
        try:
            if self.path.is_file() and (self.path.stat().st_mode & 0o077):
                os.chmod(self.path, 0o600)
        except OSError:
            pass

    def get(self, key: str) -> Any:
        return self.data.get(key, DEFAULTS.get(key))

    def set(self, key: str, value: Any) -> None:
        self.data[key] = value
