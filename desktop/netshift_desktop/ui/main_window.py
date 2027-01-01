"""Main window with sidebar navigation, search, tray, and empty states."""

from __future__ import annotations

import locale
from typing import Any

from PySide6.QtCore import QStringListModel, Qt, QTimer
from PySide6.QtGui import QAction, QCloseEvent, QGuiApplication, QShowEvent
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
from ..formatutil import ltr
from ..i18n import Translator
from ..live import ConnectWorker, LiveWorker, RequestWorker, ServiceWorker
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
        defer_ui: bool = False,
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
        self.connector: ConnectWorker | None = None
        self.requests: list[RequestWorker] = []
        self.service_worker: ServiceWorker | None = None
        self._connect_attempts = 0
        self._service_busy = False
        self._ui_ready = False
        self._last_tray_state = ""
        self._last_tray_tip = ""
        self._service_action = "start"
        self._daemon_missing = False
        self.setObjectName("central")
        self.resize(1040, 700)
        self.setWindowIcon(app_icon())

        self.overview: OverviewPage | None = None
        self.links: LinksPage | None = None
        self.network: NetworkPage | None = None
        self.history_page: HistoryPage | None = None
        self.settings_page: SettingsPage | None = None
        self.search: QLineEdit | None = None
        self.sidebar: QListWidget | None = None
        self.stack: QStackedWidget | None = None
        self.empty: EmptyState | None = None
        self.conn_label: QLabel | None = None
        self._complete_model: QStringListModel | None = None
        self.completer: QCompleter | None = None
        self.search_hits: list[SearchEntry] = []
        self._page_index = {
            "overview": 1,
            "links": 2,
            "network": 3,
            "history": 4,
            "settings": 5,
        }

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

        self._retranslate_tray()
        if not defer_ui:
            self._build_ui()
        self._reconnect_timer = QTimer(self)
        self._reconnect_timer.setSingleShot(True)
        self._reconnect_timer.timeout.connect(self.reconnect)
        self._reconnect_timer.start(0)

        hints = QGuiApplication.styleHints()
        if hasattr(hints, "colorSchemeChanged"):
            hints.colorSchemeChanged.connect(lambda *_: apply_theme(QApplication.instance()))

    def _build_ui(self) -> None:
        if self._ui_ready:
            return
        central = QWidget()
        self.setCentralWidget(central)
        outer = QVBoxLayout(central)
        search_row = QHBoxLayout()
        self.search = QLineEdit()
        self.search_hits = []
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
        self.stack.addWidget(self.empty)
        self.stack.addWidget(self.overview)
        for _ in range(4):
            self.stack.addWidget(QWidget())
        body.addWidget(self.sidebar)
        body.addWidget(self.stack, 1)
        outer.addLayout(search_row)
        outer.addLayout(body, 1)

        self.sidebar.currentRowChanged.connect(self._sidebar_changed)
        self.search.textEdited.connect(self._update_search)
        self.search.returnPressed.connect(self._activate_search)
        self.completer.activated.connect(self._activate_completion)
        self.empty.action.clicked.connect(self._install_or_start_service)
        self._ui_ready = True
        self.retranslate()
        self.apply_direction()

    def _ensure_page(self, name: str) -> QWidget | None:
        self._build_ui()
        assert self.stack is not None
        if name == "overview":
            return self.overview
        if name == "links" and self.links is None:
            self.links = LinksPage(self.tr, self.client, self.refresh_now, self._run_request)
            self._replace_stack(2, self.links)
        elif name == "network" and self.network is None:
            self.network = NetworkPage(self.tr, self.client, self.refresh_now, self._run_request)
            self._replace_stack(3, self.network)
        elif name == "history" and self.history_page is None:
            self.history_page = HistoryPage(self.tr)
            self._replace_stack(4, self.history_page)
        elif name == "settings" and self.settings_page is None:
            self.settings_page = SettingsPage(self.tr, self.store, self.apply_settings)
            self._replace_stack(5, self.settings_page)
        return {
            "links": self.links,
            "network": self.network,
            "history": self.history_page,
            "settings": self.settings_page,
        }.get(name)

    def _replace_stack(self, index: int, widget: QWidget) -> None:
        assert self.stack is not None
        old = self.stack.widget(index)
        current = self.stack.currentIndex()
        self.stack.removeWidget(old)
        self.stack.insertWidget(index, widget)
        if old is not None:
            old.deleteLater()
        self.stack.setCurrentIndex(current)

    def apply_direction(self) -> None:
        direction = Qt.LayoutDirection.RightToLeft if self.tr.rtl else Qt.LayoutDirection.LeftToRight
        QApplication.instance().setLayoutDirection(direction)
        self.setLayoutDirection(direction)

    def _retranslate_tray(self) -> None:
        self.setWindowTitle("netshift")
        self.act_auto.setText(self.tr.t("auto"))
        self.act_primary.setText(self.tr.t("switchPrimary"))
        self.act_backup.setText(self.tr.t("switchBackup"))
        self.act_open.setText(self.tr.t("openApp"))
        self.act_quit.setText(self.tr.t("quitApp"))

    def retranslate(self) -> None:
        self._retranslate_tray()
        if not self._ui_ready:
            return
        assert self.search is not None and self.sidebar is not None
        self.search.setPlaceholderText(self.tr.t("searchPlaceholder"))
        self.sidebar.clear()
        for node in PAGES:
            self.sidebar.addItem(self.tr.t(node.title_key))
        if self.overview is not None:
            self.overview.tr = self.tr
        if self.links is not None:
            self.links.tr = self.tr
        if self.network is not None:
            self.network.tr = self.tr
        if self.history_page is not None:
            self.history_page.tr = self.tr
        if self.settings_page is not None:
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
        self._stop_connector()
        self.connected = False
        self._show_connecting()
        self.connector = ConnectWorker(self.client, parent=self, loop=True)
        self.connector.succeeded.connect(self._on_connected)
        self.connector.failed.connect(self._on_connect_failed)
        self.connector.attempt.connect(self._on_connect_attempt)
        self.connector.service_hint.connect(self._on_service_hint)
        self.connector.finished.connect(self.connector.deleteLater)
        self.connector.start()
        self._update_tray()

    def refresh_now(self) -> None:
        if not self.connected:
            return
        self._run_request("status")

    def _on_connect_attempt(self, count: int) -> None:
        self._connect_attempts = count

    def _on_service_hint(self, action: str, missing: bool) -> None:
        if action:
            self._service_action = action
        self._daemon_missing = missing

    def _on_connected(self, client: ApiClient) -> None:
        if self.sender() is not self.connector:
            return
        self.client.adopt(client)
        self.connected = True
        self._show_pages()
        self.refresh_now()
        self._start_worker()
        self._update_tray()

    def _on_connect_failed(self, kind: str, message: str) -> None:
        if self.sender() is not self.connector:
            return
        self.connected = False
        if kind == "AuthRequired":
            self._stop_connector()
            self._ask_password()
            return
        if kind == "WrongPassword":
            self._stop_connector()
            self._show_empty("wrongPassword", "wrongPasswordHelp")
            self._update_tray()
            return
        if kind == "SocketPermissionDenied":
            self._show_empty("socketPermission", "socketPermissionHelp", action=False)
            self._update_tray()
            return
        if kind == "DaemonNotInstalled" or self._daemon_missing:
            self._show_service_screen("daemonNotInstalled", "daemonNotInstalledHelp")
        else:
            self._show_service_screen("daemonNotRunning", "daemonNotRunningHelp")
        if message and self.empty is not None:
            self.empty.set_status(message)
        self._update_tray()

    def _show_connecting(self) -> None:
        if not self._ui_ready or self.empty is None or self.stack is None:
            return
        self.empty.set_text(self.tr.t("connectingDaemon"), self.tr.t("connectingDaemonHelp"))
        self.empty.set_action("", False)
        self.empty.set_status("")
        self.stack.setCurrentWidget(self.empty)

    def _show_service_screen(self, title_key: str, detail_key: str) -> None:
        if not self._ui_ready or self.empty is None or self.stack is None:
            return
        action = self._service_action or "start"
        label = self.tr.t("installService") if action == "install" else self.tr.t("startService")
        self.empty.set_text(self.tr.t(title_key), self.tr.t(detail_key))
        self.empty.set_action(label, True)
        self.stack.setCurrentWidget(self.empty)
        self.status = None
        self._refresh_pages()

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
        if not self._ui_ready or not self.isVisible():
            return
        assert self.sidebar is not None
        row = max(self.sidebar.currentRow(), 0)
        page = PAGES[row].page if row < len(PAGES) else "overview"
        if page == "overview" and self.overview is not None:
            self.overview.update_status(self.status)
        elif page == "links":
            widget = self._ensure_page("links")
            if isinstance(widget, LinksPage):
                widget.update_status(self.status)
        elif page == "network":
            widget = self._ensure_page("network")
            if isinstance(widget, NetworkPage):
                widget.update_status(self.status)
        elif page == "history":
            widget = self._ensure_page("history")
            if isinstance(widget, HistoryPage):
                widget.update_history(self.history)
        mode = self.tr.t("live") if self.live_mode == "live" else self.tr.t("polling")
        if not self.connected:
            mode = self.tr.t("down")
        transport = self.client.transport
        if self.conn_label is not None:
            self.conn_label.setText(f"{mode} · {ltr(transport)}")

    def _show_pages(self) -> None:
        if not self._ui_ready or self.sidebar is None or self.stack is None:
            return
        row = max(self.sidebar.currentRow(), 0)
        page = PAGES[row].page
        self._ensure_page(page)
        self.stack.setCurrentIndex(self._page_index[page])

    def _show_empty(self, title_key: str, detail_key: str, action: bool = False) -> None:
        if not self._ui_ready or self.empty is None or self.stack is None:
            return
        self.empty.set_text(self.tr.t(title_key), self.tr.t(detail_key))
        self.empty.set_action("", action)
        self.empty.set_status("")
        self.stack.setCurrentWidget(self.empty)
        self.status = None
        self._refresh_pages()

    def _sidebar_changed(self, row: int) -> None:
        if row < 0 or self.stack is None:
            return
        if not self.connected and PAGES[row].page != "settings":
            if self.stack.currentWidget() is self.empty:
                return
        if self.connected or PAGES[row].page == "settings":
            page = PAGES[row].page
            self._ensure_page(page)
            self.stack.setCurrentIndex(self._page_index[page])
            if page == "settings" and self.settings_page is not None:
                self.settings_page.retranslate()
            self._refresh_pages()

    def _rebuild_search_index(self) -> None:
        self._index = build_index(self.tr.lang)

    def _update_search(self, text: str) -> None:
        hits = query(self._index, text)
        self.search_hits = [hit.entry for hit in hits]
        if self._complete_model is not None:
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
        self._build_ui()
        assert self.sidebar is not None and self.search is not None
        for idx, node in enumerate(PAGES):
            if node.page == entry.page:
                self.sidebar.setCurrentRow(idx)
                break
        widget = self._ensure_page(entry.page)
        if entry.section_id and widget is not None and hasattr(widget, "focus_section"):
            widget.focus_section(entry.section_id)
        self.search.clear()

    def _start_worker(self) -> None:
        self._stop_worker()
        self._stop_connector()
        self.worker = LiveWorker(self.client, parent=self)
        self.worker.snapshot.connect(self._apply_snapshot)
        self.worker.connection.connect(self._set_live_mode)
        self.worker.failed.connect(self._on_live_failed)
        self.worker.service_hint.connect(self._on_service_hint)
        self.worker.finished.connect(self.worker.deleteLater)
        self.worker.start()

    def _stop_worker(self) -> None:
        if self.worker:
            worker = self.worker
            worker.stop()
            finished = worker.wait(5000)
            if not finished:
                worker.terminate()
                worker.wait(1000)
            self.worker = None

    def _stop_connector(self) -> None:
        if self.connector:
            self.connector.stop()
            self.connector.wait(2500)
            self.connector = None

    def _on_live_failed(self, _msg: str) -> None:
        # LiveWorker already backs off. Keep the window responsive and show
        # the service screen if the daemon disappeared.
        self.connected = False
        if self._daemon_missing:
            self._show_service_screen("daemonNotInstalled", "daemonNotInstalledHelp")
        else:
            self._show_service_screen("daemonNotRunning", "daemonNotRunningHelp")
        self._update_tray()

    def _run_request(
        self,
        method: str,
        path: str = "",
        payload: dict | None = None,
        on_ok=None,
        on_fail=None,
    ) -> None:
        worker = RequestWorker(self.client, method, path, payload or {}, parent=self)
        self.requests.append(worker)

        def _ok(payload_out: object) -> None:
            data = payload_out if isinstance(payload_out, dict) else {}
            client = data.get("client")
            if isinstance(client, ApiClient):
                self.client.adopt(client)
            if on_ok:
                on_ok(data)
            elif method == "status":
                self._apply_snapshot(data)
            if worker in self.requests:
                self.requests.remove(worker)

        def _fail(message: str) -> None:
            if on_fail:
                on_fail(message)
            if worker in self.requests:
                self.requests.remove(worker)

        worker.succeeded.connect(_ok)
        worker.failed.connect(_fail)
        worker.finished.connect(worker.deleteLater)
        worker.start()

    def _set_live_mode(self, mode: str) -> None:
        self.live_mode = mode
        if mode == "down":
            self.connected = False
        self._refresh_pages()
        self._update_tray()

    def _update_tray(self) -> None:
        state = tray_state(self.status, self.connected)
        if state != self._last_tray_state:
            self.tray.setIcon(tray_icon(state))
            self._last_tray_state = state
        active, ping, loss = active_metrics(self.status)
        if not self.connected:
            tip = f"netshift — {self.tr.t('daemonNotRunning')}"
        else:
            tip = f"netshift — {active or '—'}  {ping}  {self.tr.t('loss')} {loss}"
        if tip != self._last_tray_tip:
            self.tray.setToolTip(tip)
            self._last_tray_tip = tip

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
        self._build_ui()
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
        self.client.transport = "http"

        def _ok(data: dict) -> None:
            self.connected = True
            self._show_pages()
            self.refresh_now()
            self._start_worker()

        def _fail(_message: str) -> None:
            self.connected = False
            self._show_empty("wrongPassword", "wrongPasswordHelp")

        self._run_request("login", payload={"password": text}, on_ok=_ok, on_fail=_fail)

    def _quick(self, path: str) -> None:
        self._run_request("post", path, {}, on_ok=lambda _data: self.refresh_now())

    def _quick_role(self, role: str) -> None:
        if not self.status:
            return
        for iface in self.status.get("interfaces") or []:
            if iface.get("role") == role or (role == "primary" and iface.get("priority") == 1):
                self._run_request(
                    "post",
                    "/switch",
                    {"target": iface.get("name")},
                    on_ok=lambda _data: self.refresh_now(),
                )
                return

    def _tray_activated(self, reason: QSystemTrayIcon.ActivationReason) -> None:
        if reason in {
            QSystemTrayIcon.ActivationReason.Trigger,
            QSystemTrayIcon.ActivationReason.DoubleClick,
        }:
            self.show_from_tray()

    def show_from_tray(self) -> None:
        self._build_ui()
        self.showNormal()
        self.raise_()
        self.activateWindow()
        self._refresh_pages()

    def showEvent(self, event: QShowEvent) -> None:  # noqa: N802
        self._build_ui()
        super().showEvent(event)
        self._refresh_pages()

    def closeEvent(self, event: QCloseEvent) -> None:  # noqa: N802
        if self.tray.isVisible():
            event.ignore()
            self.hide()
            return
        self._stop_worker()
        event.accept()

    def _install_or_start_service(self) -> None:
        if self._service_busy:
            return
        self._service_busy = True
        if self.empty is not None:
            self.empty.set_status(self.tr.t("serviceActionBusy"))
        self.service_worker = ServiceWorker(self._service_action, parent=self)
        self.service_worker.finished_with.connect(self._on_service_finished)
        self.service_worker.finished.connect(self.service_worker.deleteLater)
        self.service_worker.start()

    def _on_service_finished(self, code: int, detail: str) -> None:
        self._service_busy = False
        self.service_worker = None
        if self.empty is None:
            return
        if code != 0:
            self.empty.set_status(self.tr.t("serviceActionFailed", error=detail or str(code)))
            return
        self.empty.set_status(self.tr.t("serviceActionDone"))
        self.reconnect()

    def shutdown(self) -> None:
        if hasattr(self, "_reconnect_timer"):
            self._reconnect_timer.stop()
        self._stop_connector()
        self._stop_worker()
        if self.service_worker:
            self.service_worker.wait(2500)
            self.service_worker = None
        for worker in list(self.requests):
            worker.wait(2500)
        self.requests.clear()
        from PySide6.QtCore import QThread

        for thread in self.findChildren(QThread):
            if thread.isRunning():
                if hasattr(thread, "stop"):
                    thread.stop()
                thread.wait(2500)
        self.tray.hide()
