"""Application entry: parse flags, optional demo daemon, start Qt."""

from __future__ import annotations

import argparse
import os
import sys
import tempfile
from pathlib import Path

from PySide6.QtCore import QTimer
from PySide6.QtWidgets import QApplication

from .mock_daemon import MockDaemon
from .settings_store import SettingsStore
from .ui.main_window import MainWindow
from .ui.theme import apply_theme


def parse_args(argv: list[str] | None = None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(prog="netshift-desktop")
    parser.add_argument("--minimized", action="store_true", help="start hidden in the tray")
    parser.add_argument("--demo", action="store_true", help="talk to a built-in mock daemon")
    parser.add_argument("--screenshot-dir", default="", help="save offscreen screenshots and exit")
    parser.add_argument("--lang", default="", help="override UI language")
    parser.add_argument("--socket", default="", help="Unix socket path")
    parser.add_argument("--url", default="", help="HTTP API base URL")
    return parser.parse_args(argv)


def _save_screenshots(window: MainWindow, dest: Path, app: QApplication) -> None:
    dest.mkdir(parents=True, exist_ok=True)
    window.show()
    window.raise_()
    app.processEvents()
    window.sidebar.setCurrentRow(0)
    app.processEvents()
    window.grab().save(str(dest / "overview-en.png"))
    window.tr.set_language("he")
    window.apply_direction()
    window.retranslate()
    app.processEvents()
    window.grab().save(str(dest / "overview-he-rtl.png"))
    window.tray_menu.popup(window.mapToGlobal(window.rect().topRight()))
    app.processEvents()
    grabbed = window.tray_menu.grab()
    if not grabbed.isNull():
        grabbed.save(str(dest / "tray-menu.png"))
    window.tray_menu.hide()


def main(argv: list[str] | None = None) -> int:
    args = parse_args(argv)
    if args.screenshot_dir:
        os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
    app = QApplication(sys.argv if argv is None else ["netshift-desktop", *argv])
    app.setApplicationName("netshift-desktop")
    app.setDesktopFileName("netshift-desktop")
    app.setQuitOnLastWindowClosed(False)
    apply_theme(app)

    demo = None
    store = SettingsStore()
    if args.lang:
        store.set("language", args.lang)
    if args.demo or args.screenshot_dir:
        sock = str(Path(tempfile.gettempdir()) / f"netshift-desktop-demo-{os.getpid()}.sock")
        demo = MockDaemon(socket_path=sock)
        demo.start()
        store.set("socket_path", sock)
        store.set("base_url", demo.base_url)
        store.set("language", args.lang or store.get("language") or "en")
    if args.socket:
        store.set("socket_path", args.socket)
    if args.url:
        store.set("base_url", args.url)

    window = MainWindow(store, demo=bool(demo), defer_ui=bool(args.minimized) and not args.screenshot_dir)
    if args.screenshot_dir:
        def finish() -> None:
            _save_screenshots(window, Path(args.screenshot_dir), app)
            window.shutdown()
            if demo:
                demo.stop()
            app.quit()

        QTimer.singleShot(1500, finish)
        return app.exec()

    if args.minimized:
        window.hide()
    else:
        window.show()
    code = app.exec()
    window.shutdown()
    if demo:
        demo.stop()
    return code
