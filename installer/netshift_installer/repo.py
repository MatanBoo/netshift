"""Idempotent signed APT repository helpers."""

from __future__ import annotations

import os
import re
import subprocess
from pathlib import Path

from .constants import (
    APT_ARCHES,
    APT_COMPONENT,
    APT_KEY_FINGERPRINT,
    APT_REPO_URL,
    APT_SUITE,
    KEYRING_PATH,
    SOURCES_DEB822_PATH,
    SOURCES_LIST_PATH,
)


def rooted(path: str, root: str | None = None) -> Path:
    prefix = root if root is not None else os.environ.get("NETSHIFT_INSTALL_ROOT", "")
    if not prefix:
        return Path(path)
    return Path(prefix) / path.lstrip("/")


def sources_list_body() -> str:
    return (
        f"deb [arch={APT_ARCHES} signed-by={KEYRING_PATH}] "
        f"{APT_REPO_URL} {APT_SUITE} {APT_COMPONENT}\n"
    )


def sources_deb822_body() -> str:
    return (
        "Types: deb\n"
        f"URIs: {APT_REPO_URL}\n"
        f"Suites: {APT_SUITE}\n"
        f"Components: {APT_COMPONENT}\n"
        f"Architectures: {APT_ARCHES.replace(',', ' ')}\n"
        f"Signed-By: {KEYRING_PATH}\n"
    )


def normalize_fingerprint(value: str) -> str:
    return re.sub(r"[^0-9A-Fa-f]", "", value or "").upper()


def fingerprints_match(actual: str, expected: str = APT_KEY_FINGERPRINT) -> bool:
    return normalize_fingerprint(actual) == normalize_fingerprint(expected)


def parse_gpg_fingerprints(colon_output: str) -> list[str]:
    found: list[str] = []
    for line in colon_output.splitlines():
        if line.startswith("fpr:"):
            parts = line.split(":")
            if len(parts) > 9 and parts[9]:
                found.append(normalize_fingerprint(parts[9]))
    return found


def key_file_fingerprints(key_path: Path, gpg_bin: str = "gpg") -> list[str]:
    proc = subprocess.run(
        [gpg_bin, "--batch", "--with-colons", "--import-options", "show-only", "--import", str(key_path)],
        check=False,
        capture_output=True,
        text=True,
    )
    output = (proc.stdout or "") + "\n" + (proc.stderr or "")
    fps = parse_gpg_fingerprints(output)
    if fps:
        return fps
    proc = subprocess.run(
        [gpg_bin, "--batch", "--show-keys", "--with-colons", "--with-fingerprint", str(key_path)],
        check=False,
        capture_output=True,
        text=True,
    )
    return parse_gpg_fingerprints((proc.stdout or "") + "\n" + (proc.stderr or ""))


def repo_already_configured(root: str | None = None) -> bool:
    needle = "matanboo.github.io/netshift/apt"
    for rel in (SOURCES_LIST_PATH, SOURCES_DEB822_PATH):
        path = rooted(rel, root)
        if path.is_file() and needle in path.read_text(encoding="utf-8", errors="replace"):
            return True
    sources_dir = rooted("/etc/apt/sources.list.d", root)
    if sources_dir.is_dir():
        for path in sources_dir.iterdir():
            if path.is_file() and needle in path.read_text(encoding="utf-8", errors="replace"):
                return True
    main_list = rooted("/etc/apt/sources.list", root)
    if main_list.is_file() and needle in main_list.read_text(encoding="utf-8", errors="replace"):
        return True
    return False


def write_repo_files(key_bytes: bytes, root: str | None = None) -> dict[str, str]:
    """Install the keyring and a single sources file. Safe to call repeatedly."""
    keyring = rooted(KEYRING_PATH, root)
    keyring.parent.mkdir(parents=True, exist_ok=True)
    keyring.write_bytes(key_bytes)
    keyring.chmod(0o644)

    list_path = rooted(SOURCES_LIST_PATH, root)
    deb822_path = rooted(SOURCES_DEB822_PATH, root)
    list_path.parent.mkdir(parents=True, exist_ok=True)

    # Prefer the classic .list file used by the README. If a deb822 file from a
    # previous installer already exists, keep that one and do not add a duplicate.
    if deb822_path.is_file() and "matanboo.github.io/netshift/apt" in deb822_path.read_text(
        encoding="utf-8", errors="replace"
    ):
        if list_path.is_file() and list_path.read_text(encoding="utf-8") != sources_list_body():
            # Leave a user-managed list alone if it already points at the repo.
            if "matanboo.github.io/netshift/apt" not in list_path.read_text(encoding="utf-8", errors="replace"):
                list_path.write_text(sources_list_body(), encoding="utf-8")
                list_path.chmod(0o644)
        return {"keyring": str(keyring), "sources": str(deb822_path), "created": "kept"}

    body = sources_list_body()
    created = "updated"
    if list_path.is_file() and list_path.read_text(encoding="utf-8") == body:
        created = "unchanged"
    else:
        list_path.write_text(body, encoding="utf-8")
        list_path.chmod(0o644)
        created = "written"
    return {"keyring": str(keyring), "sources": str(list_path), "created": created}


def remove_repo_files(root: str | None = None) -> list[str]:
    removed: list[str] = []
    for rel in (SOURCES_LIST_PATH, SOURCES_DEB822_PATH, KEYRING_PATH):
        path = rooted(rel, root)
        if path.is_file():
            path.unlink()
            removed.append(str(path))
    return removed
