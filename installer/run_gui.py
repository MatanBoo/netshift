#!/usr/bin/python3
"""User-session entry point for the graphical installer."""

from __future__ import annotations

import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent


def _sanitize_sys_path() -> None:
    cleaned: list[str] = []
    cwd = Path.cwd().resolve()
    for entry in sys.path:
        if entry in ("", "."):
            continue
        try:
            if Path(entry).resolve() == cwd:
                continue
        except OSError:
            pass
        if entry != str(ROOT):
            cleaned.append(entry)
    sys.path[:] = [str(ROOT), *cleaned]


_sanitize_sys_path()

from netshift_installer.app import main

raise SystemExit(main())
