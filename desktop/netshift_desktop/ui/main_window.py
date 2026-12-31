"""Main window with sidebar navigation, search, tray, and empty states."""

from __future__ import annotations

import locale
from typing import Any

from PySide6.QtCore import QStringListModel, Qt, QTimer
from PySide6.QtGui import QAction, QCloseEvent, QGuiApplication
from PySide6.QtWidgets import (
    QApplication,
    QCompleter,
    QHBoxLayout,
    QInputDialog,
    QLabel,
    QLineEdit,
    QListWidget,
    QMainWindow,
    QMenu,
    QStackedWidget,
    QSystemTrayIcon,
    QVBoxLayout,
    QWidget,
)

from ..api_client import ApiClient
from ..errors import (
    AuthRequired,
    DaemonNotInstalled,
    DaemonNotRunning,
    SocketPermissionDenied,
    WrongPassword,
)
from ..formatutil import ltr
from ..i18n import Translator, is_rtl
from ..live import LiveWorker
from ..menu import PAGES
from ..paths import LANGS
from ..search import SearchEntry, build_index, query
from ..settings_store import SettingsStore
from ..tray_state import active_metrics, detect_events, tray_state
from .icons import app_icon, tray_icon
from .pages import HistoryPage, LinksPage, NetworkPage, OverviewPage, SettingsPage
from .theme import apply_theme
from .widgets import EmptyState


def detect_language(store: SettingsStore) -> str:
    chosen = str(store.get("language") or "auto")
    if chosen in LANGS:
        return chosen
    env = (locale.getlocale()[0] or locale.getdefaultlocale()[0] or "en").lower()
    code = env.split("_")[0].split(".")[0]
    if code in LANGS:
        return code
    return "en"


class MainWindow(QMainWindow):
    def __init__(
        self,
        store: SettingsStore,
        demo: bool = False,
        parent: QWidget | None = None,
    ) -> None:
        super().__init__(parent)
        self.store = store
        self.demo = demo
        self.tr = Translator(detect_language(store))
        self.client = ApiClient(
            socket_path=str(store.get("socket_path")),
            base_url=str(store.get("base_url")),
            password=str(store.get("password") or ""),
        )
        self.status: dict[str, Any] | None = None
        self.history: list[dict[str, Any]] = []
        self.connected = False
        self.live_mode = "down"
        self._prev_status: dict[str, Any] | None = None
        self.worker: LiveWorker | None = None
        self.setObjectName("central")
        self.resize(1040, 700)
        self.setWindowIcon(app_icon())

        central = QWidget()
        self.setCentralWidget(central)
        outer = QVBoxLayout(central)
        search_row = QHBoxLayout()
        self.search = QLineEdit()
        self.search_hits: list[SearchEntry] = []
        self._complete_model = QStringListModel([])
        self.completer = QCompleter(self._complete_model)
        self.completer.setCaseSensitivity(Qt.CaseSensitivity.CaseInsensitive)
        self.completer.setFilterMode(Qt.MatchFlag.MatchContains)
        self.search.setCompleter(self.completer)
        self.conn_label = QLabel()
        search_row.addWidget(self.search, 1)
        search_row.addWidget(self.conn_label)
        body = QHBoxLayout()
        self.sidebar = QListWidget()
        self.sidebar.setObjectName("sidebar")
        self.sidebar.setFixedWidth(200)
        self.stack = QStackedWidget()
        self.empty = EmptyState()
        self.overview = OverviewPage(self.tr)
        self.links = LinksPage(self.tr, self.client, self.refresh_now)
        self.network = NetworkPage(self.tr, self.client, self.refresh_now)
        self.history_page = HistoryPage(self.tr)
        self.settings_page = SettingsPage(self.tr, self.store, self.apply_settings)
        self.stack.addWidget(self.empty)
        self.stack.addWidget(self.overview)
        self.stack.addWidget(self.links)
        self.stack.addWidget(self.network)
        self.stack.addWidget(self.history_page)
        self.stack.addWidget(self.settings_page)
        body.addWidget(self.sidebar)
        body.addWidget(self.stack, 1)
        outer.addLayout(search_row)
        outer.addLayout(body, 1)

        self.sidebar.currentRowChanged.connect(self._sidebar_changed)
        self.search.textEdited.connect(self._update_search)
        self.search.returnPressed.connect(self._activate_search)
        self.completer.activated.connect(self._activate_completion)

        self.tray = QSystemTrayIcon(tray_icon("down"), self)
        self.tray_menu = QMenu()
        self.act_auto = QAction(self)
        self.act_primary = QAction(self)
        self.act_backup = QAction(self)
        self.act_open = QAction(self)
        self.act_quit = QAction(self)
        self.tray_menu.addAction(self.act_auto)
        self.tray_menu.addAction(self.act_primary)
        self.tray_menu.addAction(self.act_backup)
        self.tray_menu.addSeparator()
        self.tray_menu.addAction(self.act_open)
        self.tray_menu.addAction(self.act_quit)
        self.tray.setContextMenu(self.tray_menu)
        self.tray.activated.connect(self._tray_activated)
        self.act_auto.triggered.connect(lambda: self._quick("/auto"))
        self.act_primary.triggered.connect(lambda: self._quick_role("primary"))
        self.act_backup.triggered.connect(lambda: self._quick_role("backup"))
        self.act_open.triggered.connect(self.show_from_tray)
        self.act_quit.triggered.connect(QApplication.instance().quit)
        if QSystemTrayIcon.isSystemTrayAvailable() or demo:
            self.tray.show()

        self._page_index = {
            "overview": 1,
            "links": 2,
            "network": 3,
            "history": 4,
            "settings": 5,
        }
        self.retranslate()
        self.apply_direction()
        QTimer.singleShot(0, self.reconnect)

        hints = QGuiApplication.styleHints()
        if hasattr(hints, "colorSchemeChanged"):
            hints.colorSchemeChanged.connect(lambda *_: apply_theme(QApplication.instance()))

    def apply_direction(self) -> None:
        direction = Qt.LayoutDirection.RightToLeft if self.tr.rtl else Qt.LayoutDirection.LeftToRight
        QApplication.instance().setLayoutDirection(direction)
        self.setLayoutDirection(direction)

    def retranslate(self) -> None:
        self.setWindowTitle("netshift")
        self.search.setPlaceholderText(self.tr.t("searchPlaceholder"))
        self.sidebar.clear()
        for node in PAGES:
            self.sidebar.addItem(self.tr.t(node.title_key))
        self.act_auto.setText(self.tr.t("auto"))
        self.act_primary.setText(self.tr.t("switchPrimary"))
        self.act_backup.setText(self.tr.t("switchBackup"))
        self.act_open.setText(self.tr.t("openApp"))
        self.act_quit.setText(self.tr.t("quitApp"))
        self.overview.tr = self.tr
        self.links.tr = self.tr
        self.network.tr = self.tr
        self.history_page.tr = self.tr
        self.settings_page.tr = self.tr
        self.settings_page.retranslate()
        self._rebuild_search_index()
        if self.sidebar.currentRow() < 0:
            self.sidebar.setCurrentRow(0)
        self._refresh_pages()

    def apply_settings(self) -> None:
        lang = detect_language(self.store)
        self.tr.set_language(lang)
        self.apply_direction()
        self.retranslate()
        self.client.socket_path = str(self.store.get("socket_path"))
        self.client.base_url = str(self.store.get("base_url")).rstrip("/")
        self.client.password = str(self.store.get("password") or "")
        self.reconnect()

    def reconnect(self) -> None:
        self._stop_worker()
        try:
            self.client.connect()
            self.connected = True
            self._show_pages()
            self.refresh_now()
            self._start_worker()
        except AuthRequired:
            self._ask_password()
        except WrongPassword:
            self.connected = False
            self._show_empty("wrongPassword", "wrongPasswordHelp")
        except SocketPermissionDenied:
            # Fall back already attempted inside connect(); if we land here HTTP also failed.
            try:
                self.client.transport = "http"
                self.client._ensure_http_auth()
                self.client.status()
                self.connected = True
                self._show_pages()
                self.refresh_now()
                self._start_worker()
            except AuthRequired:
                self._ask_password()
            except Exception:
                self.connected = False
                self._show_empty("socketPermission", "socketPermissionHelp")
        except DaemonNotInstalled:
            self.connected = False
            self._show_empty("daemonNotInstalled", "daemonNotInstalledHelp")
        except DaemonNotRunning:
            self.connected = False
            self._show_empty("daemonNotRunning", "daemonNotRunningHelp")
        except Exception as exc:  # noqa: BLE001
            self.connected = False
            self._show_empty("daemonNotRunning", "daemonNotRunningHelp")
            self.conn_label.setText(str(exc))
        self._update_tray()

    def refresh_now(self) -> None:
        if not self.connected:
            return
        try:
            status = self.client.status()
            history = self.client.history(50)
            self._apply_snapshot({"status": status, "history": history})
        except Exception:
            self.connected = False
            self._update_tray()

    def _apply_snapshot(self, payload: dict[str, Any]) -> None:
        status = payload.get("status") if isinstance(payload.get("status"), dict) else payload
        history = payload.get("history")
        if isinstance(history, dict):
            history = history.get("events") or []
        if not isinstance(history, list):
            history = self.history
        events = detect_events(self._prev_status, status if isinstance(status, dict) else None)
        self._prev_status = self.status
        self.status = status if isinstance(status, dict) else None
        self.history = history
        self.connected = True
        self._show_pages()
        self._refresh_pages()
        self._update_tray()
        if self.store.get("notifications"):
            for kind, data in events:
                self._notify(kind, data)

    def _refresh_pages(self) -> None:
        self.overview.update_status(self.status)
        self.links.update_status(self.status)
        self.network.update_status(self.status)
        self.history_page.update_history(self.history)
        mode = self.tr.t("live") if self.live_mode == "live" else self.tr.t("polling")
        if not self.connected:
            mode = self.tr.t("down")
        transport = self.client.transport
        self.conn_label.setText(f"{mode} · {ltr(transport)}")

    def _show_pages(self) -> None:
        row = max(self.sidebar.currentRow(), 0)
        self.stack.setCurrentIndex(self._page_index[PAGES[row].page])

    def _show_empty(self, title_key: str, detail_key: str) -> None:
        self.empty.set_text(self.tr.t(title_key), self.tr.t(detail_key))
        self.stack.setCurrentWidget(self.empty)
        self.status = None
        self._refresh_pages()

    def _sidebar_changed(self, row: int) -> None:
        if row < 0:
            return
        if not self.connected and PAGES[row].page != "settings":
            if self.stack.currentWidget() is self.empty:
                return
        if self.connected or PAGES[row].page == "settings":
            self.stack.setCurrentIndex(self._page_index[PAGES[row].page])
            if PAGES[row].page == "settings":
                self.settings_page.retranslate()

    def _rebuild_search_index(self) -> None:
        self._index = build_index(self.tr.lang)

    def _update_search(self, text: str) -> None:
        hits = query(self._index, text)
        self.search_hits = [hit.entry for hit in hits]
        self._complete_model.setStringList([entry.path for entry in self.search_hits])

    def _activate_search(self) -> None:
        if self.search_hits:
            self._goto_entry(self.search_hits[0])

    def _activate_completion(self, text: str) -> None:
        for entry in self.search_hits:
            if entry.path == text or entry.title == text:
                self._goto_entry(entry)
                return
        hits = query(self._index, text)
        if hits:
            self._goto_entry(hits[0].entry)

    def _goto_entry(self, entry: SearchEntry) -> None:
        for idx, node in enumerate(PAGES):
            if node.page == entry.page:
                self.sidebar.setCurrentRow(idx)
                break
        self.search.clear()

    def _start_worker(self) -> None:
        self.worker = LiveWorker(self.client)
        self.worker.snapshot.connect(self._apply_snapshot)
        self.worker.connection.connect(self._set_live_mode)
        self.worker.failed.connect(lambda _msg: None)
        self.worker.start()

    def _stop_worker(self) -> None:
        if self.worker:
            self.worker.stop()
            if not self.worker.wait(3000):
                self.worker.terminate()
                self.worker.wait(1000)
            self.worker = None

    def _set_live_mode(self, mode: str) -> None:
        self.live_mode = mode
        if mode == "down":
            self.connected = False
        self._refresh_pages()
        self._update_tray()

    def _update_tray(self) -> None:
        state = tray_state(self.status, self.connected)
        self.tray.setIcon(tray_icon(state))
        active, ping, loss = active_metrics(self.status)
        if not self.connected:
            tip = f"netshift — {self.tr.t('daemonNotRunning')}"
        else:
            tip = f"netshift — {active or '—'}  {ping}  {self.tr.t('loss')} {loss}"
        self.tray.setToolTip(tip)

    def _notify(self, kind: str, data: dict[str, str]) -> None:
        titles = {
            "failover": self.tr.t("notifyFailover"),
            "failback": self.tr.t("notifyFailback"),
            "link_down": self.tr.t("notifyLinkDown"),
            "link_up": self.tr.t("notifyLinkUp"),
            "vpn": self.tr.t("notifyVpn"),
        }
        title = titles.get(kind, "netshift")
        body = " ".join(f"{k}={v}" for k, v in data.items())
        self.tray.showMessage(title, body, app_icon(), 6000)

    def _ask_password(self) -> None:
        text, ok = QInputDialog.getText(
            self,
            self.tr.t("unlock"),
            self.tr.t("password"),
            QLineEdit.EchoMode.Password,
            str(self.store.get("password") or ""),
        )
        if not ok:
            self.connected = False
            self._show_empty("passwordRequired", "passwordRequiredHelp")
            return
        self.store.set("password", text)
        self.store.save()
        self.client.password = text
        try:
            self.client.transport = "http"
            self.client.login(text)
            self.client.status()
            self.connected = True
            self._show_pages()
            self.refresh_now()
            self._start_worker()
        except WrongPassword:
            self.connected = False
            self._show_empty("wrongPassword", "wrongPasswordHelp")
        except Exception:
            self.connected = False
            self._show_empty("wrongPassword", "wrongPasswordHelp")

    def _quick(self, path: str) -> None:
        try:
            self.client.post(path, {})
            self.refresh_now()
        except Exception:
            pass

    def _quick_role(self, role: str) -> None:
        if not self.status:
            return
        for iface in self.status.get("interfaces") or []:
            if iface.get("role") == role or (role == "primary" and iface.get("priority") == 1):
                try:
                    self.client.post("/switch", {"target": iface.get("name")})
                    self.refresh_now()
                except Exception:
                    pass
                return

    def _tray_activated(self, reason: QSystemTrayIcon.ActivationReason) -> None:
        if reason in {
            QSystemTrayIcon.ActivationReason.Trigger,
            QSystemTrayIcon.ActivationReason.DoubleClick,
        }:
            self.show_from_tray()

    def show_from_tray(self) -> None:
        self.showNormal()
        self.raise_()
        self.activateWindow()

    def closeEvent(self, event: QCloseEvent) -> None:  # noqa: N802
        if self.tray.isVisible():
            event.ignore()
            self.hide()
            return
        self._stop_worker()
        event.accept()

    def shutdown(self) -> None:
        self._stop_worker()
        self.tray.hide()
