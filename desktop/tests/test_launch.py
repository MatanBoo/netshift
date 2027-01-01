from __future__ import annotations

import os
import tempfile
import unittest
from pathlib import Path

import envsetup  # noqa: F401

from PySide6.QtWidgets import QApplication

from netshift_desktop.mock_daemon import MockDaemon
from netshift_desktop.settings_store import SettingsStore
from netshift_desktop.ui.main_window import MainWindow
from netshift_desktop.ui.theme import apply_theme


class LaunchTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
        cls.app = QApplication.instance() or QApplication(["test-launch"])
        apply_theme(cls.app)

    def test_main_window_offscreen(self) -> None:
        tmp = tempfile.TemporaryDirectory()
        sock = str(Path(tmp.name) / "demo.sock")
        daemon = MockDaemon(socket_path=sock)
        daemon.start()
        try:
            store = SettingsStore(Path(tmp.name) / "settings.json")
            store.set("socket_path", sock)
            store.set("base_url", daemon.base_url)
            store.set("language", "en")
            window = MainWindow(store, demo=True)
            window.show()
            self.app.processEvents()
            window.reconnect()
            deadline = __import__("time").monotonic() + 3.0
            while not window.connected and __import__("time").monotonic() < deadline:
                self.app.processEvents()
                __import__("time").sleep(0.02)
            self.assertTrue(window.connected)
            deadline = __import__("time").monotonic() + 2.0
            while (not window.status or window.status.get("active") != "eth0") and __import__("time").monotonic() < deadline:
                self.app.processEvents()
                __import__("time").sleep(0.02)
            self.assertEqual(window.status.get("active"), "eth0")
            pixmap = window.grab()
            self.assertFalse(pixmap.isNull())
            window.shutdown()
            window.close()
            self.app.processEvents()
        finally:
            daemon.stop()
            tmp.cleanup()


if __name__ == "__main__":
    unittest.main()
