from __future__ import annotations

import tempfile
import unittest
from pathlib import Path

import envsetup  # noqa: F401

from netshift_desktop.api_client import (
    ACTION_TIMEOUT,
    LONG_TIMEOUT,
    STATUS_TIMEOUT,
    ApiClient,
    inspect_socket,
    timeout_for,
)
from netshift_desktop.errors import (
    AuthRequired,
    DaemonNotInstalled,
    DaemonNotRunning,
    WrongPassword,
)
from netshift_desktop.paths import daemon_installed
from netshift_desktop.mock_daemon import MockDaemon


class TimeoutSelectionTests(unittest.TestCase):
    def test_status_probes_stay_short(self) -> None:
        for path in ("/status", "/history", "/api/v1/status", "/v1/metrics"):
            self.assertEqual(timeout_for(path), STATUS_TIMEOUT)
            self.assertEqual(STATUS_TIMEOUT, 2.0)

    def test_long_operations_are_not_capped_at_two_seconds(self) -> None:
        for path in (
            "/speedtest",
            "/support-bundle",
            "/doctor",
            "/config/apply",
            "/config/rollback",
            "/api/v1/config/confirm",
        ):
            self.assertEqual(timeout_for(path), LONG_TIMEOUT)
            self.assertGreater(LONG_TIMEOUT, STATUS_TIMEOUT)

    def test_ordinary_actions_are_longer_than_status(self) -> None:
        self.assertEqual(timeout_for("/auto"), ACTION_TIMEOUT)
        self.assertGreater(ACTION_TIMEOUT, STATUS_TIMEOUT)


class ApiClientTests(unittest.TestCase):
    def setUp(self) -> None:
        self.tmp = tempfile.TemporaryDirectory()
        self.sock = str(Path(self.tmp.name) / "netshift.sock")

    def tearDown(self) -> None:
        self.tmp.cleanup()

    def test_unix_socket_preferred(self) -> None:
        daemon = MockDaemon(socket_path=self.sock, password="secret")
        daemon.start()
        try:
            client = ApiClient(socket_path=self.sock, base_url=daemon.base_url, password="")
            transport = client.connect()
            self.assertEqual(transport, "socket")
            status = client.status()
            self.assertEqual(status["active"], "eth0")
            client.post("/auto")
        finally:
            daemon.stop()

    def test_http_fallback_and_login(self) -> None:
        daemon = MockDaemon(password="secret")
        daemon.start()
        try:
            missing = str(Path(self.tmp.name) / "missing.sock")
            client = ApiClient(socket_path=missing, base_url=daemon.base_url, password="")
            with self.assertRaises(AuthRequired):
                client.connect()
            client.password = "wrong"
            with self.assertRaises(WrongPassword):
                client.login("wrong")
            client.login("secret")
            status = client.status()
            self.assertEqual(status["mode"], "auto")
            self.assertEqual(client.transport, "http")
        finally:
            daemon.stop()

    def test_http_without_password(self) -> None:
        daemon = MockDaemon()
        daemon.start()
        try:
            missing = str(Path(self.tmp.name) / "missing.sock")
            client = ApiClient(socket_path=missing, base_url=daemon.base_url)
            self.assertEqual(client.connect(), "http")
            self.assertEqual(client.history(5)[0]["from"], "eth0")
        finally:
            daemon.stop()

    def test_daemon_not_running(self) -> None:
        client = ApiClient(
            socket_path=str(Path(self.tmp.name) / "no.sock"),
            base_url="http://127.0.0.1:1",
        )
        expected = DaemonNotRunning if daemon_installed() else DaemonNotInstalled
        with self.assertRaises(expected):
            client.connect()

    def test_inspect_missing_socket(self) -> None:
        self.assertEqual(inspect_socket(str(Path(self.tmp.name) / "absent.sock")), "missing")


if __name__ == "__main__":
    unittest.main()
