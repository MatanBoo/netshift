#!/usr/bin/python3
"""Root-safe entry point for the privileged installer helper.

This file is invoked by absolute path. It inserts only its own directory
onto sys.path and drops the current working directory, so a
netshift_installer package in the caller's CWD cannot be imported.
"""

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

from netshift_installer.helper import main

raise SystemExit(main())
