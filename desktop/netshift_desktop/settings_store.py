"""Persist desktop-only preferences. Daemon state stays on the API."""

from __future__ import annotations

import json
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
        tmp = self.path.with_suffix(".tmp")
        tmp.write_text(json.dumps(self.data, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
        tmp.replace(self.path)

    def get(self, key: str) -> Any:
        return self.data.get(key, DEFAULTS.get(key))

    def set(self, key: str, value: Any) -> None:
        self.data[key] = value
