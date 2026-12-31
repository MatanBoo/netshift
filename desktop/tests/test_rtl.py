from __future__ import annotations

import unittest

import envsetup  # noqa: F401

from PySide6.QtCore import Qt
from PySide6.QtWidgets import QApplication

from netshift_desktop.i18n import is_rtl
from netshift_desktop.paths import LANGS


def layout_for(lang: str) -> Qt.LayoutDirection:
    return Qt.LayoutDirection.RightToLeft if is_rtl(lang) else Qt.LayoutDirection.LeftToRight


class RtlTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.app = QApplication.instance() or QApplication(["test-rtl"])

    def test_hebrew_and_arabic_are_rtl(self) -> None:
        self.assertTrue(is_rtl("he"))
        self.assertTrue(is_rtl("ar"))
        self.assertEqual(layout_for("he"), Qt.LayoutDirection.RightToLeft)
        self.assertEqual(layout_for("ar"), Qt.LayoutDirection.RightToLeft)

    def test_other_languages_are_ltr(self) -> None:
        for lang in LANGS:
            if lang in {"he", "ar"}:
                continue
            self.assertFalse(is_rtl(lang), lang)
            self.assertEqual(layout_for(lang), Qt.LayoutDirection.LeftToRight)


if __name__ == "__main__":
    unittest.main()
