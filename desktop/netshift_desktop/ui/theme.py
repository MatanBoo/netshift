"""Follow the system light/dark palette with a native Qt style."""

from __future__ import annotations

from PySide6.QtCore import Qt
from PySide6.QtGui import QColor, QGuiApplication, QPalette
from PySide6.QtWidgets import QApplication


def is_dark(app: QApplication | None = None) -> bool:
    app = app or QApplication.instance()
    if app is None:
        return False
    hints = QGuiApplication.styleHints()
    scheme = getattr(hints, "colorScheme", lambda: None)()
    if scheme == Qt.ColorScheme.Dark:
        return True
    if scheme == Qt.ColorScheme.Light:
        return False
    window = app.palette().color(QPalette.ColorRole.Window)
    return window.lightness() < 128


def apply_theme(app: QApplication) -> None:
    app.setStyle("Fusion")
    dark = is_dark(app)
    pal = QPalette()
    if dark:
        pal.setColor(QPalette.ColorRole.Window, QColor("#1f2933"))
        pal.setColor(QPalette.ColorRole.WindowText, QColor("#e5e7eb"))
        pal.setColor(QPalette.ColorRole.Base, QColor("#111827"))
        pal.setColor(QPalette.ColorRole.AlternateBase, QColor("#1f2937"))
        pal.setColor(QPalette.ColorRole.Text, QColor("#e5e7eb"))
        pal.setColor(QPalette.ColorRole.Button, QColor("#273444"))
        pal.setColor(QPalette.ColorRole.ButtonText, QColor("#e5e7eb"))
        pal.setColor(QPalette.ColorRole.Highlight, QColor("#0f766e"))
        pal.setColor(QPalette.ColorRole.HighlightedText, QColor("#ecfeff"))
        pal.setColor(QPalette.ColorRole.ToolTipBase, QColor("#111827"))
        pal.setColor(QPalette.ColorRole.ToolTipText, QColor("#e5e7eb"))
        pal.setColor(QPalette.ColorRole.PlaceholderText, QColor("#9ca3af"))
    else:
        pal.setColor(QPalette.ColorRole.Window, QColor("#f4f6f8"))
        pal.setColor(QPalette.ColorRole.WindowText, QColor("#111827"))
        pal.setColor(QPalette.ColorRole.Base, QColor("#ffffff"))
        pal.setColor(QPalette.ColorRole.AlternateBase, QColor("#eef2f5"))
        pal.setColor(QPalette.ColorRole.Text, QColor("#111827"))
        pal.setColor(QPalette.ColorRole.Button, QColor("#e8eef2"))
        pal.setColor(QPalette.ColorRole.ButtonText, QColor("#111827"))
        pal.setColor(QPalette.ColorRole.Highlight, QColor("#0f766e"))
        pal.setColor(QPalette.ColorRole.HighlightedText, QColor("#ffffff"))
        pal.setColor(QPalette.ColorRole.PlaceholderText, QColor("#6b7280"))
    app.setPalette(pal)
    app.setStyleSheet(
        """
        QMainWindow, QWidget#central { background: palette(window); }
        QListWidget#sidebar {
            border: none;
            background: palette(alternate-base);
            padding: 8px 4px;
            font-size: 14px;
        }
        QListWidget#sidebar::item {
            padding: 10px 12px;
            margin: 2px 6px;
            border-radius: 8px;
        }
        QListWidget#sidebar::item:selected {
            background: palette(highlight);
            color: palette(highlighted-text);
        }
        QFrame#card {
            background: palette(base);
            border: 1px solid palette(mid);
            border-radius: 12px;
        }
        QLabel#heroTitle { font-size: 22px; font-weight: 600; }
        QLabel#heroMeta { font-size: 13px; color: palette(placeholder-text); }
        QLabel#metric { font-size: 18px; font-weight: 600; }
        QLineEdit, QComboBox, QSpinBox, QDoubleSpinBox {
            padding: 6px 8px;
            border-radius: 6px;
        }
        QPushButton {
            padding: 6px 12px;
            border-radius: 6px;
        }
        QGroupBox {
            font-weight: 600;
            margin-top: 12px;
        }
        QGroupBox::title { subcontrol-origin: margin; left: 8px; padding: 0 4px; }
        """
    )
