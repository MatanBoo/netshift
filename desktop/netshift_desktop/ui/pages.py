"""Main window pages: Overview, Links, Network, History, Settings."""

from __future__ import annotations

from typing import Any, Callable

from PySide6.QtCore import Qt
from PySide6.QtWidgets import (
    QCheckBox,
    QComboBox,
    QDoubleSpinBox,
    QFormLayout,
    QGroupBox,
    QHBoxLayout,
    QLabel,
    QLineEdit,
    QListWidget,
    QListWidgetItem,
    QMessageBox,
    QPushButton,
    QScrollArea,
    QSpinBox,
    QVBoxLayout,
    QWidget,
)

from ..api_client import ApiClient
from ..autostart import is_enabled as autostart_enabled
from ..autostart import set_enabled as set_autostart
from ..formatutil import format_latency, format_loss, ltr
from ..i18n import LANGUAGE_NAMES, Translator
from ..paths import LANGS
from ..settings_store import SettingsStore
from .widgets import Card, LatencyGraph, LinkCard

Mutate = Callable[[], None]
RequestFn = Callable[..., None]


def focus_named_section(page: QWidget, section_id: str) -> None:
    widget = page.findChild(QGroupBox, section_id)
    if not widget:
        return
    widget.setFocus()
    parent = widget.parentWidget()
    while parent is not None and not isinstance(parent, QScrollArea):
        parent = parent.parentWidget()
    if isinstance(parent, QScrollArea):
        parent.ensureWidgetVisible(widget)


def _scroll(inner: QWidget) -> QScrollArea:
    area = QScrollArea()
    area.setWidgetResizable(True)
    area.setFrameShape(QScrollArea.Shape.NoFrame)
    area.setWidget(inner)
    return area


class OverviewPage(QWidget):
    def __init__(self, tr: Translator, parent: QWidget | None = None) -> None:
        super().__init__(parent)
        self.tr = tr
        root = QVBoxLayout(self)
        self.hero = Card()
        self.hero_title = QLabel()
        self.hero_title.setObjectName("heroTitle")
        self.hero_meta = QLabel()
        self.hero_meta.setObjectName("heroMeta")
        self.hero_meta.setWordWrap(True)
        metrics = QHBoxLayout()
        self.mode = QLabel()
        self.ping = QLabel()
        self.loss = QLabel()
        self.uptime = QLabel()
        for widget in (self.mode, self.ping, self.loss, self.uptime):
            widget.setObjectName("metric")
            metrics.addWidget(widget)
        self.hero.body.addWidget(self.hero_title)
        self.hero.body.addWidget(self.hero_meta)
        self.hero.body.addLayout(metrics)
        self.graph = LatencyGraph()
        graph_card = Card()
        self.graph_label = QLabel()
        graph_card.body.addWidget(self.graph_label)
        graph_card.body.addWidget(self.graph)
        self.links_box = QVBoxLayout()
        links_host = QWidget()
        links_host.setLayout(self.links_box)
        inner = QWidget()
        layout = QVBoxLayout(inner)
        layout.addWidget(self.hero)
        layout.addWidget(graph_card)
        layout.addWidget(links_host)
        self.backup_hint = QLabel()
        self.backup_hint.setObjectName("backupHint")
        self.backup_hint.setWordWrap(True)
        self.backup_hint.hide()
        layout.addWidget(self.backup_hint)
        layout.addStretch()
        root.addWidget(_scroll(inner))
        self._cards: list[LinkCard] = []

    def retranslate(self) -> None:
        self.graph_label.setText(self.tr.t("recentLatency"))

    def update_status(self, status: dict[str, Any] | None) -> None:
        self.retranslate()
        if not status:
            self.hero_title.setText(self.tr.t("daemonNotRunning"))
            self.hero_meta.setText(self.tr.t("daemonNotRunningHelp"))
            self.backup_hint.hide()
            return
        active = status.get("active") or "—"
        role = status.get("active_role") or ""
        self.hero_title.setText(f"{self.tr.t('routingThrough')} {ltr(active)}")
        self.hero_meta.setText(self.tr.t(role) if role in {"primary", "backup"} else role)
        mode = status.get("mode") or "auto"
        mode_key = {"auto": "auto", "manual": "manual", "test": "testMode"}.get(mode, mode)
        self.mode.setText(f"{self.tr.t('live')}: {self.tr.t(mode_key) if mode_key in {'auto', 'manual', 'testMode'} else mode}")
        iface = next((i for i in status.get("interfaces") or [] if i.get("name") == active), None)
        self.ping.setText(f"{self.tr.t('ping')} {ltr(format_latency(iface))}")
        self.loss.setText(f"{self.tr.t('loss')} {ltr(format_loss(iface))}")
        self.uptime.setText(f"{self.tr.t('uptime')} {ltr(status.get('uptime') or '—')}")
        samples = (iface or {}).get("samples") or []
        self.graph.set_samples(samples)
        raw = list(status.get("interfaces") or [])
        usable = [
            iface
            for iface in raw
            if iface.get("link_up") and iface.get("has_ip") and iface.get("has_gateway")
        ]
        # Keep a configured backup visible while it is temporarily down.
        # Hide only ports that are not usable and have no configured role.
        ifaces = [
            iface
            for iface in raw
            if (iface.get("link_up") and iface.get("has_ip") and iface.get("has_gateway"))
            or iface.get("role") in {"primary", "backup"}
        ]
        monitor = bool(status.get("monitor_only")) or int(status.get("usable_connections") or len(usable)) < 2
        route_note = str(status.get("route_note") or "")
        if route_note:
            self.backup_hint.setText(route_note)
            self.backup_hint.show()
        elif monitor or len(usable) < 2:
            self.backup_hint.setText(self.tr.t("oneConnectionNoBackup"))
            self.backup_hint.show()
        else:
            self.backup_hint.hide()
        while len(self._cards) < len(ifaces):
            card = LinkCard(self.tr)
            self._cards.append(card)
            self.links_box.addWidget(card)
        for idx, card in enumerate(self._cards):
            if idx < len(ifaces):
                card.tr = self.tr
                card.show()
                card.update_iface(ifaces[idx], ifaces[idx].get("name") == active)
            else:
                card.hide()


class LinksPage(QWidget):
    def __init__(
        self,
        tr: Translator,
        client: ApiClient,
        on_changed: Mutate,
        request: RequestFn | None = None,
        parent: QWidget | None = None,
    ) -> None:
        super().__init__(parent)
        self.tr = tr
        self.client = client
        self.on_changed = on_changed
        self.request = request
        inner = QWidget()
        self.layout_inner = QVBoxLayout(inner)
        self.priority = QGroupBox()
        self.priority.setObjectName("links.priority")
        pform = QVBoxLayout(self.priority)
        self.chain = QListWidget()
        btns = QHBoxLayout()
        self.up_btn = QPushButton()
        self.down_btn = QPushButton()
        self.apply_chain = QPushButton()
        btns.addWidget(self.up_btn)
        btns.addWidget(self.down_btn)
        btns.addWidget(self.apply_chain)
        pform.addWidget(self.chain)
        pform.addLayout(btns)
        self.balance = QGroupBox()
        self.balance.setObjectName("links.balance")
        bform = QFormLayout(self.balance)
        self.balance_mode = QComboBox()
        self.allow_metered = QCheckBox()
        self.balance_apply = QPushButton()
        bform.addRow(self.balance_mode)
        bform.addRow(self.allow_metered)
        bform.addRow(self.balance_apply)
        self.failover = QGroupBox()
        self.failover.setObjectName("links.failover")
        fform = QFormLayout(self.failover)
        self.profile = QComboBox()
        self.lat = QDoubleSpinBox()
        self.lat.setRange(1, 5000)
        self.loss = QDoubleSpinBox()
        self.loss.setRange(0, 100)
        self.profile_apply = QPushButton()
        fform.addRow(self.profile)
        fform.addRow(self.lat)
        fform.addRow(self.loss)
        fform.addRow(self.profile_apply)
        self.saver = QGroupBox()
        self.saver.setObjectName("links.saver")
        sform = QFormLayout(self.saver)
        self.saver_on = QCheckBox()
        self.saver_interval = QSpinBox()
        self.saver_interval.setRange(5, 300)
        self.saver_apply = QPushButton()
        sform.addRow(self.saver_on)
        sform.addRow(self.saver_interval)
        sform.addRow(self.saver_apply)
        self.usage = QGroupBox()
        self.usage.setObjectName("links.usage")
        uform = QVBoxLayout(self.usage)
        self.usage_label = QLabel()
        self.reset_usage = QPushButton()
        uform.addWidget(self.usage_label)
        uform.addWidget(self.reset_usage)
        self.cap = QGroupBox()
        self.cap.setObjectName("links.cap")
        cform = QFormLayout(self.cap)
        self.cap_on = QCheckBox()
        self.cap_value = QDoubleSpinBox()
        self.cap_value.setRange(0.1, 10000)
        self.cap_apply = QPushButton()
        cform.addRow(self.cap_on)
        cform.addRow(self.cap_value)
        cform.addRow(self.cap_apply)
        switch_row = QHBoxLayout()
        self.auto_btn = QPushButton()
        self.primary_btn = QPushButton()
        self.backup_btn = QPushButton()
        switch_row.addWidget(self.auto_btn)
        switch_row.addWidget(self.primary_btn)
        switch_row.addWidget(self.backup_btn)
        for box in (self.priority, self.balance, self.failover, self.saver, self.usage, self.cap):
            self.layout_inner.addWidget(box)
        self.layout_inner.addLayout(switch_row)
        self.layout_inner.addStretch()
        root = QVBoxLayout(self)
        root.addWidget(_scroll(inner))
        self.up_btn.clicked.connect(lambda: self._move(-1))
        self.down_btn.clicked.connect(lambda: self._move(1))
        self.apply_chain.clicked.connect(self._apply_chain)
        self.balance_apply.clicked.connect(self._apply_balance)
        self.profile_apply.clicked.connect(self._apply_profile)
        self.saver_apply.clicked.connect(self._apply_saver)
        self.reset_usage.clicked.connect(self._reset_usage)
        self.cap_apply.clicked.connect(self._apply_cap)
        self.auto_btn.clicked.connect(lambda: self._post("/auto"))
        self.primary_btn.clicked.connect(lambda: self._switch_role("primary"))
        self.backup_btn.clicked.connect(lambda: self._switch_role("backup"))
        self._status: dict[str, Any] = {}

    def retranslate(self) -> None:
        self.priority.setTitle(self.tr.t("priorityChain"))
        self.balance.setTitle(self.tr.t("loadBalancing"))
        self.failover.setTitle(self.tr.t("failoverProfile"))
        self.saver.setTitle(self.tr.t("cellularSaver"))
        self.usage.setTitle(self.tr.t("dataUsage"))
        self.cap.setTitle(self.tr.t("dataCap"))
        self.up_btn.setText(self.tr.t("moveUp"))
        self.down_btn.setText(self.tr.t("moveDown"))
        self.apply_chain.setText(self.tr.t("apply"))
        self.balance_apply.setText(self.tr.t("apply"))
        self.profile_apply.setText(self.tr.t("apply"))
        self.saver_apply.setText(self.tr.t("apply"))
        self.reset_usage.setText(self.tr.t("resetUsage"))
        self.cap_apply.setText(self.tr.t("apply"))
        self.auto_btn.setText(self.tr.t("auto"))
        self.primary_btn.setText(self.tr.t("switchPrimary"))
        self.backup_btn.setText(self.tr.t("switchBackup"))
        self.allow_metered.setText(self.tr.t("allowMetered"))
        self.saver_on.setText(self.tr.t("cellularSaver"))
        self.cap_on.setText(self.tr.t("dataCap"))
        current_mode = self.balance_mode.currentData()
        self.balance_mode.clear()
        for value, key in (("off", "balanceOff"), ("auto", "balanceAuto"), ("on", "balanceOn")):
            self.balance_mode.addItem(self.tr.t(key), value)
        if current_mode:
            idx = self.balance_mode.findData(current_mode)
            if idx >= 0:
                self.balance_mode.setCurrentIndex(idx)

    def update_status(self, status: dict[str, Any] | None) -> None:
        self.retranslate()
        self._status = status or {}
        self.chain.clear()
        for iface in self._status.get("interfaces") or []:
            item = QListWidgetItem(
                f"{iface.get('priority', '')}  {iface.get('name')}  ({iface.get('role')})"
            )
            item.setData(Qt.ItemDataRole.UserRole, iface.get("name"))
            self.chain.addItem(item)
        lb = self._status.get("load_balance") or {}
        idx = self.balance_mode.findData(lb.get("mode") or "off")
        if idx >= 0:
            self.balance_mode.setCurrentIndex(idx)
        self.allow_metered.setChecked(bool(lb.get("allow_metered")))
        profile = (self._status.get("profile") or {}).get("current") or "balanced"
        presets = (self._status.get("profile") or {}).get("presets") or []
        self.profile.clear()
        for preset in presets:
            name = preset.get("name")
            key = {"balanced": "profileBalanced", "gaming": "profileGaming", "server": "profileServer"}.get(
                name, name
            )
            self.profile.addItem(self.tr.t(key) if key != name else str(name), name)
        self.profile.addItem(self.tr.t("profileCustom"), "custom")
        pidx = self.profile.findData(profile)
        if pidx >= 0:
            self.profile.setCurrentIndex(pidx)
        th = self._status.get("thresholds") or {}
        self.lat.setValue(float(th.get("latency_threshold_ms") or 150))
        self.loss.setValue(float(th.get("packet_loss_threshold") or 20))
        saver = self._status.get("cellular_saver") or {}
        self.saver_on.setChecked(bool(saver.get("enabled")))
        self.saver_interval.setValue(int(saver.get("interval_seconds") or 30))
        cap = self._status.get("data_cap") or {}
        self.cap_on.setChecked(bool(cap.get("enabled")))
        self.cap_value.setValue(float(cap.get("limit_value") or 20))
        used = cap.get("used_percent")
        self.usage_label.setText(
            f"{self.tr.t('sinceReset')}: {ltr(self._status.get('usage', {}).get('reset_at') or '—')}"
            + (f"  ·  {self.tr.t('capUsed')} {ltr(str(used) + '%')}" if used is not None else "")
        )

    def focus_section(self, section_id: str) -> None:
        focus_named_section(self, section_id)

    def _move(self, delta: int) -> None:
        row = self.chain.currentRow()
        target = row + delta
        if row < 0 or target < 0 or target >= self.chain.count():
            return
        item = self.chain.takeItem(row)
        self.chain.insertItem(target, item)
        self.chain.setCurrentRow(target)

    def _apply_chain(self) -> None:
        names = [self.chain.item(i).data(Qt.ItemDataRole.UserRole) for i in range(self.chain.count())]
        self._post("/interfaces/reorder", {"interfaces": names})

    def _apply_balance(self) -> None:
        self._post(
            "/balance",
            {"mode": self.balance_mode.currentData(), "allow_metered": self.allow_metered.isChecked()},
        )

    def _apply_profile(self) -> None:
        name = self.profile.currentData()
        if name and name != "custom":
            self._post("/profile", {"profile": name})
        self._post(
            "/thresholds",
            {
                "latency_threshold_ms": self.lat.value(),
                "packet_loss_threshold": self.loss.value(),
            },
        )

    def _apply_saver(self) -> None:
        self._post(
            "/eco-standby",
            {"enabled": self.saver_on.isChecked(), "interval_seconds": self.saver_interval.value()},
        )

    def _reset_usage(self) -> None:
        self._post("/usage/reset")

    def _apply_cap(self) -> None:
        self._post(
            "/data-cap",
            {"enabled": self.cap_on.isChecked(), "limit_value": self.cap_value.value()},
        )

    def _switch_role(self, role: str) -> None:
        for iface in self._status.get("interfaces") or []:
            if iface.get("role") == role or (role == "primary" and iface.get("priority") == 1):
                self._post("/switch", {"target": iface.get("name")})
                return
        self._post("/switch", {"target": role})

    def _post(self, path: str, payload: dict | None = None) -> None:
        if self.request:
            self.request(
                "post",
                path,
                payload or {},
                on_ok=lambda _data: self.on_changed(),
                on_fail=lambda message: QMessageBox.warning(self, self.tr.t("requestFailed"), message),
            )
            return
        try:
            self.client.post(path, payload or {})
            self.on_changed()
        except Exception as exc:  # noqa: BLE001
            QMessageBox.warning(self, self.tr.t("requestFailed"), str(exc))


class NetworkPage(QWidget):
    def __init__(
        self,
        tr: Translator,
        client: ApiClient,
        on_changed: Mutate,
        request: RequestFn | None = None,
        parent: QWidget | None = None,
    ) -> None:
        super().__init__(parent)
        self.tr = tr
        self.client = client
        self.on_changed = on_changed
        self.request = request
        inner = QWidget()
        layout = QVBoxLayout(inner)
        self.dhcp = QGroupBox()
        self.dhcp.setObjectName("network.dhcp")
        dform = QVBoxLayout(self.dhcp)
        self.dhcp_on = QCheckBox()
        dform.addWidget(self.dhcp_on)
        self.vpn = QGroupBox()
        self.vpn.setObjectName("network.vpn")
        vform = QFormLayout(self.vpn)
        self.vpn_mode = QComboBox()
        self.vpn_apply = QPushButton()
        vform.addRow(self.vpn_mode)
        vform.addRow(self.vpn_apply)
        self.dns = QGroupBox()
        self.dns.setObjectName("network.dns")
        nform = QFormLayout(self.dns)
        self.dns_mode = QComboBox()
        self.dns_apply = QPushButton()
        nform.addRow(self.dns_mode)
        nform.addRow(self.dns_apply)
        self.netmgr = QGroupBox()
        self.netmgr.setObjectName("network.netmgr")
        self.netmgr_label = QLabel()
        QVBoxLayout(self.netmgr).addWidget(self.netmgr_label)
        self.conntrack = QGroupBox()
        self.conntrack.setObjectName("network.conntrack")
        self.ct_label = QLabel()
        QVBoxLayout(self.conntrack).addWidget(self.ct_label)
        self.ipv6 = QGroupBox()
        self.ipv6.setObjectName("network.ipv6")
        i6 = QFormLayout(self.ipv6)
        self.ipv6_mode = QComboBox()
        self.ipv6_apply = QPushButton()
        i6.addRow(self.ipv6_mode)
        i6.addRow(self.ipv6_apply)
        self.rp = QGroupBox()
        self.rp.setObjectName("network.rpfilter")
        self.rp_label = QLabel()
        QVBoxLayout(self.rp).addWidget(self.rp_label)
        self.recovery = QGroupBox()
        self.recovery.setObjectName("network.recovery")
        rform = QFormLayout(self.recovery)
        self.recovery_on = QCheckBox()
        self.recovery_apply = QPushButton()
        rform.addRow(self.recovery_on)
        rform.addRow(self.recovery_apply)
        self.speed = QGroupBox()
        self.speed.setObjectName("network.speedtest")
        sform = QFormLayout(self.speed)
        self.speed_iface = QComboBox()
        self.speed_run = QPushButton()
        self.speed_result = QLabel()
        sform.addRow(self.speed_iface)
        sform.addRow(self.speed_run)
        sform.addRow(self.speed_result)
        self.doctor = QGroupBox()
        self.doctor.setObjectName("network.doctor")
        doc = QVBoxLayout(self.doctor)
        self.doctor_run = QPushButton()
        self.doctor_out = QLabel()
        self.doctor_out.setWordWrap(True)
        doc.addWidget(self.doctor_run)
        doc.addWidget(self.doctor_out)
        for box in (
            self.dhcp,
            self.vpn,
            self.dns,
            self.netmgr,
            self.conntrack,
            self.ipv6,
            self.rp,
            self.recovery,
            self.speed,
            self.doctor,
        ):
            layout.addWidget(box)
        layout.addStretch()
        root = QVBoxLayout(self)
        root.addWidget(_scroll(inner))
        self.dhcp_on.toggled.connect(self._dhcp)
        self.vpn_apply.clicked.connect(lambda: self._post("/vpn", {"mode": self.vpn_mode.currentData()}))
        self.dns_apply.clicked.connect(lambda: self._post("/dns", {"mode": self.dns_mode.currentData()}))
        self.ipv6_apply.clicked.connect(lambda: self._post("/ipv6", {"mode": self.ipv6_mode.currentData()}))
        self.recovery_apply.clicked.connect(
            lambda: self._post("/recovery", {"enabled": self.recovery_on.isChecked()})
        )
        self.speed_run.clicked.connect(self._speedtest)
        self.doctor_run.clicked.connect(self._doctor)
        self._status: dict[str, Any] = {}
        self._updating = False

    def retranslate(self) -> None:
        self.dhcp.setTitle(self.tr.t("autoDhcp"))
        self.dhcp_on.setText(self.tr.t("autoDhcp"))
        self.vpn.setTitle(self.tr.t("vpnCompat"))
        self.dns.setTitle(self.tr.t("dnsCompat"))
        self.netmgr.setTitle(self.tr.t("netmgrCompat"))
        self.conntrack.setTitle(self.tr.t("conntrackCompat"))
        self.ipv6.setTitle(self.tr.t("ipv6Failover"))
        self.rp.setTitle(self.tr.t("rpfilterCompat"))
        self.recovery.setTitle(self.tr.t("autoRecovery"))
        self.recovery_on.setText(self.tr.t("autoRecovery"))
        self.speed.setTitle(self.tr.t("speedtest"))
        self.doctor.setTitle(self.tr.t("doctorTitle"))
        self.vpn_apply.setText(self.tr.t("apply"))
        self.dns_apply.setText(self.tr.t("apply"))
        self.ipv6_apply.setText(self.tr.t("apply"))
        self.recovery_apply.setText(self.tr.t("apply"))
        self.speed_run.setText(self.tr.t("speedtest"))
        self.doctor_run.setText(self.tr.t("doctorRun"))
        self._fill_modes(self.vpn_mode, (("auto", "vpnAuto"), ("protect", "vpnProtect"), ("off", "vpnOff")))
        self._fill_modes(self.dns_mode, (("auto", "dnsAuto"), ("off", "dnsOff")))
        self._fill_modes(self.ipv6_mode, (("auto", "ipv6Auto"), ("off", "ipv6Off")))

    def _fill_modes(self, combo: QComboBox, items: tuple[tuple[str, str], ...]) -> None:
        current = combo.currentData()
        combo.clear()
        for value, key in items:
            combo.addItem(self.tr.t(key), value)
        if current:
            idx = combo.findData(current)
            if idx >= 0:
                combo.setCurrentIndex(idx)

    def update_status(self, status: dict[str, Any] | None) -> None:
        self._updating = True
        self.retranslate()
        self._status = status or {}
        self.dhcp_on.setChecked(bool(self._status.get("auto_dhcp")))
        vpn = self._status.get("vpn") or {}
        idx = self.vpn_mode.findData(vpn.get("mode") or "auto")
        if idx >= 0:
            self.vpn_mode.setCurrentIndex(idx)
        dns = self._status.get("dns") or {}
        idx = self.dns_mode.findData(dns.get("mode") or "auto")
        if idx >= 0:
            self.dns_mode.setCurrentIndex(idx)
        ipv6 = self._status.get("ipv6") or {}
        idx = self.ipv6_mode.findData(ipv6.get("mode") or "auto")
        if idx >= 0:
            self.ipv6_mode.setCurrentIndex(idx)
        rec = self._status.get("recovery") or {}
        self.recovery_on.setChecked(bool(rec.get("enabled")))
        nm = self._status.get("network_manager") or {}
        self.netmgr_label.setText(
            f"{self.tr.t('nmMode')}: {ltr(nm.get('mode') or 'auto')}  ·  {self.tr.t('nmDetected') if nm.get('detected') else self.tr.t('netmgrNone')}"
        )
        ct = self._status.get("conntrack") or {}
        self.ct_label.setText(f"{self.tr.t('conntrackCompat')}: {ltr(ct.get('mode') or 'auto')}")
        rp = self._status.get("rp_filter") or {}
        self.rp_label.setText(
            self.tr.t("rpfilterHealthy") if rp.get("healthy", True) else self.tr.t("rpfilterStrict")
        )
        current_iface = self.speed_iface.currentData()
        self.speed_iface.clear()
        for iface in self._status.get("interfaces") or []:
            self.speed_iface.addItem(str(iface.get("name")), iface.get("name"))
        if current_iface:
            i = self.speed_iface.findData(current_iface)
            if i >= 0:
                self.speed_iface.setCurrentIndex(i)
        self._updating = False

    def _dhcp(self, enabled: bool) -> None:
        if self._updating:
            return
        self._post("/auto-dhcp", {"enabled": enabled})

    def _speedtest(self) -> None:
        def _show(data: dict) -> None:
            result = data.get("result") if isinstance(data, dict) else data
            if not isinstance(result, dict):
                result = {}
            self.speed_result.setText(
                f"{self.tr.t('download')} {ltr(str(result.get('download_mbps')) + ' Mbps')}  "
                f"{self.tr.t('upload')} {ltr(str(result.get('upload_mbps')) + ' Mbps')}  "
                f"{self.tr.t('ping')} {ltr(str(result.get('ping_ms')) + ' ms')}"
            )

        if self.request:
            self.request(
                "post",
                "/speedtest",
                {"interface": self.speed_iface.currentData()},
                on_ok=_show,
                on_fail=lambda message: QMessageBox.warning(self, self.tr.t("requestFailed"), message),
            )
            return
        try:
            _show({"result": self.client.post("/speedtest", {"interface": self.speed_iface.currentData()})})
        except Exception as exc:  # noqa: BLE001
            QMessageBox.warning(self, self.tr.t("requestFailed"), str(exc))

    def _doctor(self) -> None:
        def _show(data: dict) -> None:
            report = data.get("doctor") if isinstance(data, dict) and "doctor" in data else data
            if not isinstance(report, dict):
                report = {}
            lines = [
                self.tr.t(
                    "doctorSummary",
                    passed=report.get("passed", 0),
                    warned=report.get("warned", 0),
                    failed=report.get("failed", 0),
                )
            ]
            for check in report.get("checks") or []:
                lines.append(f"{check.get('status', '').upper()}  {check.get('name')}: {check.get('detail')}")
            self.doctor_out.setText("\n".join(lines))

        if self.request:
            self.request(
                "doctor",
                on_ok=_show,
                on_fail=lambda message: QMessageBox.warning(self, self.tr.t("requestFailed"), message),
            )
            return
        try:
            _show(self.client.doctor())
        except Exception as exc:  # noqa: BLE001
            QMessageBox.warning(self, self.tr.t("requestFailed"), str(exc))

    def _post(self, path: str, payload: dict | None = None) -> None:
        if self.request:
            self.request(
                "post",
                path,
                payload or {},
                on_ok=lambda _data: self.on_changed(),
                on_fail=lambda message: QMessageBox.warning(self, self.tr.t("requestFailed"), message),
            )
            return
        try:
            self.client.post(path, payload or {})
            self.on_changed()
        except Exception as exc:  # noqa: BLE001
            QMessageBox.warning(self, self.tr.t("requestFailed"), str(exc))

    def focus_section(self, section_id: str) -> None:
        focus_named_section(self, section_id)


class HistoryPage(QWidget):
    def __init__(self, tr: Translator, parent: QWidget | None = None) -> None:
        super().__init__(parent)
        self.tr = tr
        layout = QVBoxLayout(self)
        filters = QHBoxLayout()
        self.filter = QLineEdit()
        self.reason = QComboBox()
        filters.addWidget(self.filter)
        filters.addWidget(self.reason)
        self.list = QListWidget()
        layout.addLayout(filters)
        layout.addWidget(self.list)
        self._events: list[dict[str, Any]] = []
        self.filter.textChanged.connect(self._render)
        self.reason.currentIndexChanged.connect(self._render)

    def retranslate(self) -> None:
        self.filter.setPlaceholderText(self.tr.t("filterHistory"))
        current = self.reason.currentData()
        self.reason.clear()
        self.reason.addItem(self.tr.t("allEvents"), "")
        self.reason.addItem(self.tr.t("eventFailover"), "failover")
        self.reason.addItem(self.tr.t("eventFailback"), "failback")
        self.reason.addItem(self.tr.t("eventManual"), "manual")
        if current:
            idx = self.reason.findData(current)
            if idx >= 0:
                self.reason.setCurrentIndex(idx)

    def update_history(self, events: list[dict[str, Any]] | None) -> None:
        self.retranslate()
        self._events = list(events or [])
        self._render()

    def _render(self) -> None:
        self.list.clear()
        needle = self.filter.text().strip().lower()
        kind = self.reason.currentData() or ""
        shown = 0
        for event in self._events:
            blob = " ".join(
                str(event.get(k) or "") for k in ("time", "from", "to", "reason", "mode")
            ).lower()
            if needle and needle not in blob:
                continue
            reason = str(event.get("reason") or "").lower()
            mode = str(event.get("mode") or "").lower()
            if kind == "manual" and mode != "manual":
                continue
            if kind == "failback" and "recover" not in reason and "failback" not in reason:
                continue
            if kind == "failover" and ("recover" in reason or mode == "manual"):
                continue
            text = (
                f"{ltr(event.get('time') or '')}  "
                f"{ltr(event.get('from') or '?')} → {ltr(event.get('to') or '?')}  "
                f"{event.get('reason') or ''}  ({event.get('mode') or ''})"
            )
            self.list.addItem(text)
            shown += 1
        if shown == 0:
            self.list.addItem(self.tr.t("noSwitches"))


class SettingsPage(QWidget):
    def __init__(
        self,
        tr: Translator,
        store: SettingsStore,
        on_apply: Callable[[], None],
        parent: QWidget | None = None,
    ) -> None:
        super().__init__(parent)
        self.tr = tr
        self.store = store
        self.on_apply = on_apply
        inner = QWidget()
        layout = QVBoxLayout(inner)
        self.connection = QGroupBox()
        self.connection.setObjectName("settings.connection")
        cform = QFormLayout(self.connection)
        self.socket_edit = QLineEdit()
        self.url_edit = QLineEdit()
        self.password_edit = QLineEdit()
        self.password_edit.setEchoMode(QLineEdit.EchoMode.Password)
        self.connect_btn = QPushButton()
        cform.addRow(self.socket_edit)
        cform.addRow(self.url_edit)
        self.password_box = QGroupBox()
        self.password_box.setObjectName("settings.password")
        pform = QFormLayout(self.password_box)
        pform.addRow(self.password_edit)
        pform.addRow(self.connect_btn)
        self.language_box = QGroupBox()
        self.language_box.setObjectName("settings.language")
        self.language = QComboBox()
        QVBoxLayout(self.language_box).addWidget(self.language)
        self.notify_box = QGroupBox()
        self.notify_box.setObjectName("settings.notify")
        self.notify = QCheckBox()
        QVBoxLayout(self.notify_box).addWidget(self.notify)
        self.auto_box = QGroupBox()
        self.auto_box.setObjectName("settings.autostart")
        self.autostart = QCheckBox()
        QVBoxLayout(self.auto_box).addWidget(self.autostart)
        self.theme_box = QGroupBox()
        self.theme_box.setObjectName("settings.theme")
        self.theme_label = QLabel()
        self.theme_label.setWordWrap(True)
        QVBoxLayout(self.theme_box).addWidget(self.theme_label)
        for box in (
            self.connection,
            self.password_box,
            self.language_box,
            self.notify_box,
            self.auto_box,
            self.theme_box,
        ):
            layout.addWidget(box)
        layout.addStretch()
        root = QVBoxLayout(self)
        root.addWidget(_scroll(inner))
        self.connect_btn.clicked.connect(self._save)
        self.language.currentIndexChanged.connect(self._save_language)
        self.notify.toggled.connect(self._save_notify)
        self.autostart.toggled.connect(self._save_autostart)
        self._ready = False

    def retranslate(self) -> None:
        self._ready = False
        self.connection.setTitle(self.tr.t("desktopConnection"))
        self.password_box.setTitle(self.tr.t("password"))
        self.language_box.setTitle(self.tr.t("language"))
        self.notify_box.setTitle(self.tr.t("desktopNotifications"))
        self.notify.setText(self.tr.t("desktopNotificationsHelp"))
        self.auto_box.setTitle(self.tr.t("startOnLogin"))
        self.autostart.setText(self.tr.t("startOnLoginHelp"))
        self.theme_box.setTitle(self.tr.t("themeFollowSystem"))
        self.theme_label.setText(self.tr.t("themeFollowSystemHelp"))
        self.connect_btn.setText(self.tr.t("connect"))
        self.socket_edit.setPlaceholderText(self.tr.t("socketPath"))
        self.url_edit.setPlaceholderText(self.tr.t("daemonUrl"))
        self.password_edit.setPlaceholderText(self.tr.t("password"))
        current = self.language.currentData()
        self.language.clear()
        self.language.addItem(self.tr.t("languageAuto"), "auto")
        for code in LANGS:
            self.language.addItem(LANGUAGE_NAMES[code], code)
        lang = current or self.store.get("language") or "auto"
        idx = self.language.findData(lang)
        if idx >= 0:
            self.language.setCurrentIndex(idx)
        self.socket_edit.setText(str(self.store.get("socket_path") or ""))
        self.url_edit.setText(str(self.store.get("base_url") or ""))
        self.password_edit.setText(str(self.store.get("password") or ""))
        self.notify.setChecked(bool(self.store.get("notifications")))
        self.autostart.setChecked(autostart_enabled() or bool(self.store.get("autostart")))
        self._ready = True

    def focus_section(self, section_id: str) -> None:
        focus_named_section(self, section_id)

    def _save(self) -> None:
        self.store.set("socket_path", self.socket_edit.text().strip())
        self.store.set("base_url", self.url_edit.text().strip())
        self.store.set("password", self.password_edit.text())
        self.store.save()
        self.on_apply()

    def _save_language(self) -> None:
        if not self._ready:
            return
        self.store.set("language", self.language.currentData() or "auto")
        self.store.save()
        self.on_apply()

    def _save_notify(self, enabled: bool) -> None:
        if not self._ready:
            return
        self.store.set("notifications", enabled)
        self.store.save()

    def _save_autostart(self, enabled: bool) -> None:
        if not self._ready:
            return
        self.store.set("autostart", enabled)
        self.store.save()
        set_autostart(enabled)
