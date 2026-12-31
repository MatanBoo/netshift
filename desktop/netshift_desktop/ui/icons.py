"""App and tray icons."""

from __future__ import annotations

from PySide6.QtCore import QRectF, Qt
from PySide6.QtGui import QColor, QIcon, QPainter, QPixmap
from PySide6.QtSvg import QSvgRenderer

from ..paths import icon_path
from ..tray_state import TRAY_COLORS


def app_icon() -> QIcon:
    path = icon_path()
    if path.is_file():
        return QIcon(str(path))
    return QIcon(tray_pixmap("healthy"))


def tray_pixmap(state: str, size: int = 64) -> QPixmap:
    pix = QPixmap(size, size)
    pix.fill(Qt.GlobalColor.transparent)
    painter = QPainter(pix)
    painter.setRenderHint(QPainter.RenderHint.Antialiasing)
    color = QColor(TRAY_COLORS.get(state, TRAY_COLORS["down"]))
    painter.setBrush(color)
    painter.setPen(Qt.PenStyle.NoPen)
    margin = size * 0.08
    painter.drawEllipse(QRectF(margin, margin, size - 2 * margin, size - 2 * margin))
    svg = icon_path()
    if svg.is_file():
        renderer = QSvgRenderer(str(svg))
        inset = size * 0.22
        renderer.render(painter, QRectF(inset, inset, size - 2 * inset, size - 2 * inset))
    painter.end()
    return pix


def tray_icon(state: str) -> QIcon:
    icon = QIcon()
    for size in (16, 22, 24, 32, 48, 64):
        icon.addPixmap(tray_pixmap(state, size))
    return icon
