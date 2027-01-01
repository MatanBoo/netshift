"""Reusable native widgets: cards, latency graph, empty states."""

from __future__ import annotations

from PySide6.QtCore import QPointF, Qt
from PySide6.QtGui import QColor, QPainter, QPainterPath, QPen
from PySide6.QtWidgets import (
    QFrame,
    QHBoxLayout,
    QLabel,
    QPushButton,
    QSizePolicy,
    QVBoxLayout,
    QWidget,
)

from ..formatutil import format_bytes, format_latency, format_loss, ltr
from ..i18n import Translator


class Card(QFrame):
    def __init__(self, parent: QWidget | None = None) -> None:
        super().__init__(parent)
        self.setObjectName("card")
        self.setFrameShape(QFrame.Shape.StyledPanel)
        layout = QVBoxLayout(self)
        layout.setContentsMargins(14, 12, 14, 12)
        layout.setSpacing(8)
        self.body = layout


class EmptyState(QWidget):
    def __init__(self, parent: QWidget | None = None) -> None:
        super().__init__(parent)
        layout = QVBoxLayout(self)
        layout.setAlignment(Qt.AlignmentFlag.AlignCenter)
        self.title = QLabel()
        self.title.setObjectName("heroTitle")
        self.title.setWordWrap(True)
        self.title.setAlignment(Qt.AlignmentFlag.AlignCenter)
        self.detail = QLabel()
        self.detail.setWordWrap(True)
        self.detail.setAlignment(Qt.AlignmentFlag.AlignCenter)
        self.detail.setObjectName("heroMeta")
        self.action = QPushButton()
        self.action.setObjectName("emptyAction")
        self.action.hide()
        self.status = QLabel()
        self.status.setWordWrap(True)
        self.status.setAlignment(Qt.AlignmentFlag.AlignCenter)
        self.status.setObjectName("heroMeta")
        layout.addWidget(self.title)
        layout.addWidget(self.detail)
        layout.addWidget(self.action)
        layout.addWidget(self.status)

    def set_text(self, title: str, detail: str) -> None:
        self.title.setText(title)
        self.detail.setText(detail)

    def set_action(self, label: str, visible: bool = True) -> None:
        self.action.setText(label)
        self.action.setVisible(visible and bool(label))

    def set_status(self, text: str) -> None:
        self.status.setText(text)



class LatencyGraph(QWidget):
    def __init__(self, parent: QWidget | None = None) -> None:
        super().__init__(parent)
        self._points: list[float] = []
        self.setMinimumHeight(120)
        self.setSizePolicy(QSizePolicy.Policy.Expanding, QSizePolicy.Policy.Fixed)

    def set_samples(self, samples: list[dict]) -> None:
        points = []
        for sample in samples[-48:]:
            if sample.get("success") is False:
                points.append(0.0)
            else:
                try:
                    points.append(float(sample.get("latency_ms") or 0))
                except (TypeError, ValueError):
                    points.append(0.0)
        self._points = points
        self.update()

    def paintEvent(self, event) -> None:  # noqa: N802
        painter = QPainter(self)
        painter.setRenderHint(QPainter.RenderHint.Antialiasing)
        rect = self.rect().adjusted(8, 8, -8, -8)
        painter.fillRect(self.rect(), self.palette().base())
        if len(self._points) < 2:
            painter.setPen(self.palette().placeholderText().color())
            painter.drawText(rect, Qt.AlignmentFlag.AlignCenter, "—")
            return
        peak = max(self._points) or 1.0
        path = QPainterPath()
        for idx, value in enumerate(self._points):
            x = rect.left() + (rect.width() * idx / (len(self._points) - 1))
            y = rect.bottom() - (rect.height() * (value / (peak * 1.15)))
            point = QPointF(x, y)
            if idx == 0:
                path.moveTo(point)
            else:
                path.lineTo(point)
        pen = QPen(QColor("#0f766e"))
        pen.setWidth(2)
        painter.setPen(pen)
        painter.drawPath(path)


class LinkCard(Card):
    def __init__(self, tr: Translator, parent: QWidget | None = None) -> None:
        super().__init__(parent)
        self.tr = tr
        self.title = QLabel()
        self.title.setObjectName("metric")
        self.meta = QLabel()
        self.meta.setObjectName("heroMeta")
        self.meta.setWordWrap(True)
        row = QHBoxLayout()
        self.rx = QLabel()
        self.tx = QLabel()
        self.health = QLabel()
        row.addWidget(self.rx)
        row.addWidget(self.tx)
        row.addStretch()
        row.addWidget(self.health)
        self.body.addWidget(self.title)
        self.body.addWidget(self.meta)
        self.body.addLayout(row)

    def update_iface(self, iface: dict, active: bool) -> None:
        name = iface.get("name") or "?"
        role = iface.get("role") or ""
        state = iface.get("state") or "unknown"
        self.title.setText(f"{ltr(name)}  ·  {self.tr.t(role) if role in {'primary', 'backup'} else role}")
        addr = iface.get("address") or self.tr.t("noAddress")
        gw = iface.get("gateway") or "—"
        ping = format_latency(iface)
        loss = format_loss(iface)
        self.meta.setText(
            f"{ltr(addr)}  {self.tr.t('gw')} {ltr(gw)}  ·  {self.tr.t('ping')} {ltr(ping)}  ·  {self.tr.t('loss')} {ltr(loss)}"
        )
        self.rx.setText(f"{self.tr.t('rx')} {ltr(format_bytes(iface.get('rx_bytes')))}")
        self.tx.setText(f"{self.tr.t('tx')} {ltr(format_bytes(iface.get('tx_bytes')))}")
        label = self.tr.t(state) if state in {"healthy", "degraded", "down", "unknown"} else state
        if active:
            label = f"{self.tr.t('active')} · {label}"
        self.health.setText(label)
