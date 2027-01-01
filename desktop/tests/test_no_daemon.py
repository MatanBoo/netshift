from __future__ import annotations

import os
import tempfile
import time
import unittest
from pathlib import Path

import envsetup  # noqa: F401

from PySide6.QtCore import QTimer
from PySide6.QtWidgets import QApplication

from netshift_desktop.api_client import ApiClient
from netshift_desktop.live import BACKOFF_CAP, ConnectWorker, next_backoff
from netshift_desktop.settings_store import SettingsStore
from netshift_desktop.ui.main_window import MainWindow
from netshift_desktop.ui.theme import apply_theme


def _pump(app: QApplication, seconds: float) -> None:
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        app.processEvents()
        time.sleep(0.01)


class NoDaemonUiTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
        cls.app = QApplication.instance() or QApplication(["test-no-daemon"])
        apply_theme(cls.app)

    def test_backoff_caps_at_thirty_seconds(self) -> None:
        value = 1.0
        seen = [value]
        for _ in range(8):
            value = next_backoff(value)
            seen.append(value)
        self.assertEqual(seen[:6], [1.0, 2.0, 4.0, 8.0, 16.0, 30.0])
        self.assertEqual(seen[-1], BACKOFF_CAP)
        self.assertLessEqual(max(seen), 30.0)

    def test_event_loop_stays_responsive_without_daemon(self) -> None:
        tmp = tempfile.TemporaryDirectory()
        try:
            store = SettingsStore(Path(tmp.name) / "settings.json")
            store.set("socket_path", str(Path(tmp.name) / "missing.sock"))
            store.set("base_url", "http://127.0.0.1:1")
            store.set("language", "en")
            window = MainWindow(store, demo=False)
            window.show()
            self.app.processEvents()

            fired = {"ok": False}

            def mark() -> None:
                fired["ok"] = True

            QTimer.singleShot(80, mark)
            started = time.monotonic()
            while not fired["ok"] and time.monotonic() - started < 0.6:
                self.app.processEvents()
                time.sleep(0.01)
            elapsed = time.monotonic() - started
            self.assertTrue(fired["ok"], "Qt event loop stalled while the daemon was missing")
            self.assertLess(elapsed, 0.5, f"timer fired too late: {elapsed:.3f}s")

            _pump(self.app, 2.4)
            attempts = window._connect_attempts
            self.assertGreaterEqual(attempts, 1)
            # Immediate try, then ~1s backoff, then ~2s. A busy loop would
            # produce dozens of attempts in the same window.
            self.assertLessEqual(attempts, 4, f"reconnect busy loop: {attempts} attempts")
            self.assertFalse(window.connected)
            self.assertTrue(window.empty.action.isVisible() or window.stack.currentWidget() is window.empty)

            window.shutdown()
            window.close()
            self.app.processEvents()
        finally:
            tmp.cleanup()

    def test_connect_worker_does_not_spin(self) -> None:
        tmp = tempfile.TemporaryDirectory()
        try:
            client = ApiClient(
                socket_path=str(Path(tmp.name) / "no.sock"),
                base_url="http://127.0.0.1:1",
            )
            worker = ConnectWorker(client, loop=True)
            worker.start()
            time.sleep(2.2)
            worker.stop()
            self.assertTrue(worker.wait(3000))
            self.assertGreaterEqual(worker.attempts, 1)
            self.assertLessEqual(worker.attempts, 4, f"busy reconnect: {worker.attempts}")
            self.assertTrue(worker.backoffs)
            self.assertGreaterEqual(worker.backoffs[0], 1.0)
        finally:
            tmp.cleanup()


if __name__ == "__main__":
    unittest.main()
