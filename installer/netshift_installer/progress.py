"""Root-safe progress files for the graphical installer."""

from __future__ import annotations

import os
import re
import stat
from pathlib import Path

TOKEN_RE = re.compile(r"^[A-Za-z0-9_-]{8,64}$")
ROOT_PROGRESS_DIR = Path("/run/netshift-installer")


class ProgressError(RuntimeError):
    pass


def valid_token(token: str) -> bool:
    return bool(TOKEN_RE.fullmatch(token or ""))


def progress_dir() -> Path:
    override = os.environ.get("NETSHIFT_INSTALL_PROGRESS_DIR")
    if override:
        return Path(override)
    return ROOT_PROGRESS_DIR


def progress_path(token: str) -> Path:
    if not valid_token(token):
        raise ProgressError("invalid progress token")
    return progress_dir() / f"{token}.jsonl"


def _ensure_dir(path: Path) -> None:
    if path.exists() and path.is_symlink():
        raise ProgressError("progress directory must not be a symlink")
    path.mkdir(parents=True, exist_ok=True)
    if path.is_symlink():
        raise ProgressError("progress directory must not be a symlink")
    st = path.stat()
    if os.geteuid() == 0 and st.st_uid != 0:
        raise ProgressError("progress directory must be owned by root")
    os.chmod(path, 0o755)


def create_progress_file(token: str) -> Path:
    """Create the progress file with O_NOFOLLOW under a controlled directory."""
    directory = progress_dir()
    _ensure_dir(directory)
    path = progress_path(token)
    flags = os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW
    try:
        fd = os.open(path, flags, 0o644)
    except FileExistsError:
        st = path.lstat()
        if stat.S_ISLNK(st.st_mode) or not stat.S_ISREG(st.st_mode):
            raise ProgressError("progress path is not a regular file")
        if st.st_uid not in (0, os.geteuid()):
            raise ProgressError("progress file has an unexpected owner")
        path.unlink()
        fd = os.open(path, flags, 0o644)
    try:
        os.fchmod(fd, 0o644)
        if os.geteuid() == 0:
            os.fchown(fd, 0, 0)
    finally:
        os.close(fd)
    return path


def append_progress(path: Path, line: str) -> None:
    if path.is_symlink():
        raise ProgressError("refusing to write a progress symlink")
    flags = os.O_WRONLY | os.O_APPEND | os.O_NOFOLLOW
    fd = os.open(path, flags)
    try:
        st = os.fstat(fd)
        if not stat.S_ISREG(st.st_mode):
            raise ProgressError("progress path is not a regular file")
        if os.geteuid() == 0 and st.st_uid != 0:
            raise ProgressError("progress file must be owned by root")
        os.write(fd, (line + "\n").encode("utf-8"))
    finally:
        os.close(fd)


def read_progress_lines(path: Path) -> list[str]:
    if not path.exists() or path.is_symlink() or not path.is_file():
        return []
    flags = os.O_RDONLY | os.O_NOFOLLOW
    try:
        fd = os.open(path, flags)
    except OSError:
        return []
    try:
        st = os.fstat(fd)
        if not stat.S_ISREG(st.st_mode):
            return []
        with os.fdopen(fd, "r", encoding="utf-8", errors="replace") as fh:
            fd = -1
            return fh.read().splitlines()
    finally:
        if fd >= 0:
            os.close(fd)
