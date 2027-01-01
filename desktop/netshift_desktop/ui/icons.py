"""App and tray icons."""

from __future__ import annotations

from PySide6.QtCore import QRectF, Qt
from PySide6.QtGui import QColor, QIcon, QPainter, QPixmap

from ..paths import icon_path, tray_icon_png
from ..tray_state import TRAY_COLORS

_TRAY_ICON_CACHE: dict[str, QIcon] = {}
_APP_ICON_CACHE: QIcon | None = None
_TRAY_SIZES = (16, 22, 24, 32, 48, 64)


def app_icon() -> QIcon:
    global _APP_ICON_CACHE
    if _APP_ICON_CACHE is not None:
        return _APP_ICON_CACHE
    path = icon_path()
    if path.is_file() and path.suffix.lower() != ".svg":
        _APP_ICON_CACHE = QIcon(str(path))
        return _APP_ICON_CACHE
    png = tray_icon_png("healthy", 64)
    if png is not None and png.is_file():
        _APP_ICON_CACHE = QIcon(str(png))
        return _APP_ICON_CACHE
    _APP_ICON_CACHE = QIcon(tray_pixmap("healthy"))
    return _APP_ICON_CACHE


def tray_pixmap(state: str, size: int = 64) -> QPixmap:
    png = tray_icon_png(state, size)
    if png is not None and png.is_file():
        pix = QPixmap(str(png))
        if not pix.isNull():
            return pix
    pix = QPixmap(size, size)
    pix.fill(Qt.GlobalColor.transparent)
    painter = QPainter(pix)
    painter.setRenderHint(QPainter.RenderHint.Antialiasing)
    color = QColor(TRAY_COLORS.get(state, TRAY_COLORS["down"]))
    painter.setBrush(color)
    painter.setPen(Qt.PenStyle.NoPen)
    margin = size * 0.08
    painter.drawEllipse(QRectF(margin, margin, size - 2 * margin, size - 2 * margin))
    painter.end()
    return pix


def tray_icon(state: str) -> QIcon:
    cached = _TRAY_ICON_CACHE.get(state)
    if cached is not None:
        return cached
    icon = QIcon()
    for size in _TRAY_SIZES:
        icon.addPixmap(tray_pixmap(state, size))
    _TRAY_ICON_CACHE[state] = icon
    return icon
