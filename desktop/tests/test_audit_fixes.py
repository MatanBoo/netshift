from __future__ import annotations

import os
import stat
import tempfile
import time
import unittest
from pathlib import Path
from unittest.mock import patch

import envsetup  # noqa: F401

from PySide6.QtWidgets import QApplication

from netshift_desktop.live import RequestWorker
from netshift_desktop.settings_store import SettingsStore
from netshift_desktop.ui import icons
from netshift_desktop.ui.main_window import MainWindow
from netshift_desktop.ui.theme import apply_theme


class AuditFixTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
        cls.app = QApplication.instance() or QApplication(["test-audit-fixes"])
        apply_theme(cls.app)

    def test_settings_store_password_file_is_private(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            path = Path(td) / "cfg" / "settings.json"
            store = SettingsStore(path)
            store.set("password", "super-secret-password")
            store.save()
            mode = stat.S_IMODE(path.stat().st_mode)
            self.assertEqual(mode, 0o600)
            self.assertEqual(stat.S_IMODE(path.parent.stat().st_mode), 0o700)

            path.chmod(0o644)
            loaded = SettingsStore(path)
            self.assertEqual(loaded.get("password"), "super-secret-password")
            self.assertEqual(stat.S_IMODE(path.stat().st_mode), 0o600)

    def test_tray_icon_is_cached(self) -> None:
        icons._TRAY_ICON_CACHE.clear()
        calls = {"n": 0}
        orig = icons.tray_pixmap

        def counting_pixmap(state, size=64):
            calls["n"] += 1
            return orig(state, size)

        with patch.object(icons, "tray_pixmap", side_effect=counting_pixmap):
            first = icons.tray_icon("healthy")
            second = icons.tray_icon("healthy")
            third = icons.tray_icon("healthy")
        self.assertIs(first, second)
        self.assertIs(second, third)
        self.assertEqual(calls["n"], 6)

    def test_request_workers_are_deleted_after_finish(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            store = SettingsStore(Path(td) / "settings.json")
            win = MainWindow(store, demo=True)
            self.app.processEvents()
            win._stop_connector()
            for _ in range(5):
                win._run_request("status")
            deadline = time.monotonic() + 3.0
            while win.requests and time.monotonic() < deadline:
                self.app.processEvents()
                time.sleep(0.01)
            self.app.processEvents()
            leftover = [w for w in win.findChildren(RequestWorker) if w.isRunning()]
            win.shutdown()
            win.close()
            self.app.processEvents()
            self.assertEqual(leftover, [])

    def test_hidden_window_skips_page_refresh(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            store = SettingsStore(Path(td) / "settings.json")
            win = MainWindow(store, demo=True)
            win._stop_connector()
            win.hide()
            win.status = {"active": "eth0", "interfaces": []}
            win._refresh_pages()
            self.assertFalse(win.isVisible())
            win.shutdown()
            win.close()
            self.app.processEvents()

    def test_search_focuses_named_section(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            store = SettingsStore(Path(td) / "settings.json")
            store.set("language", "en")
            win = MainWindow(store, demo=True)
            win.show()
            self.app.processEvents()
            win._stop_connector()
            win._stop_worker()
            win.connected = True
            win._goto_entry(
                type("E", (), {"page": "links", "section_id": "links.priority", "path": "Links"})()
            )
            self.app.processEvents()
            self.assertIsNotNone(win.links)
            self.assertEqual(win.stack.currentWidget(), win.links)
            win.shutdown()
            win.close()
            self.app.processEvents()

    def test_tray_only_start_defers_pages(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            store = SettingsStore(Path(td) / "settings.json")
            win = MainWindow(store, demo=True, defer_ui=True)
            win._stop_connector()
            self.assertFalse(win._ui_ready)
            self.assertIsNone(win.overview)
            win.show_from_tray()
            self.app.processEvents()
            self.assertTrue(win._ui_ready)
            self.assertIsNotNone(win.overview)
            win.shutdown()
            win.close()
            self.app.processEvents()


if __name__ == "__main__":
    unittest.main()
