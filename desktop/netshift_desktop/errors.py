"""Connection and API errors shown as friendly empty states."""

from __future__ import annotations


class NetshiftError(Exception):
    """Base error for daemon communication."""


class DaemonNotInstalled(NetshiftError):
    """The netshift binary and systemd unit are both missing."""


class DaemonNotRunning(NetshiftError):
    """The daemon socket and HTTP listener are both unreachable."""


class SocketPermissionDenied(NetshiftError):
    """The Unix socket exists but this user cannot open it."""


class AuthRequired(NetshiftError):
    """HTTP API requires a password and none was accepted yet."""


class WrongPassword(NetshiftError):
    """The supplied Web UI password was rejected."""


class ApiError(NetshiftError):
    """The daemon returned an error payload."""

    def __init__(self, message: str, status: int = 0) -> None:
        super().__init__(message)
        self.status = status
