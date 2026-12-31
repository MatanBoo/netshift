"""Incremental Server-Sent Events parser for /api/v1/events."""

from __future__ import annotations

import json
from typing import Any, Iterator


class SSEParser:
    """Parse SSE frames from a text or byte stream without busy looping."""

    def __init__(self) -> None:
        self._buf = ""
        self._event = "message"
        self._data: list[str] = []

    def feed(self, chunk: str | bytes) -> list[tuple[str, str]]:
        if isinstance(chunk, bytes):
            chunk = chunk.decode("utf-8", errors="replace")
        self._buf += chunk
        frames: list[tuple[str, str]] = []
        while True:
            nl = self._buf.find("\n")
            if nl < 0:
                break
            line = self._buf[:nl]
            self._buf = self._buf[nl + 1 :]
            if line.endswith("\r"):
                line = line[:-1]
            frame = self._handle_line(line)
            if frame is not None:
                frames.append(frame)
        return frames

    def _handle_line(self, line: str) -> tuple[str, str] | None:
        if line == "":
            if not self._data:
                self._event = "message"
                return None
            data = "\n".join(self._data)
            event = self._event or "message"
            self._event = "message"
            self._data = []
            return event, data
        if line.startswith(":"):
            return None
        if ":" in line:
            field, value = line.split(":", 1)
            if value.startswith(" "):
                value = value[1:]
        else:
            field, value = line, ""
        if field == "event":
            self._event = value
        elif field == "data":
            self._data.append(value)
        return None


def parse_snapshot(data: str) -> dict[str, Any]:
    payload = json.loads(data)
    if not isinstance(payload, dict):
        raise ValueError("SSE snapshot is not an object")
    return payload


def iter_sse_frames(chunks: Iterator[str | bytes]) -> Iterator[tuple[str, str]]:
    parser = SSEParser()
    for chunk in chunks:
        yield from parser.feed(chunk)
