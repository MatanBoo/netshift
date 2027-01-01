from __future__ import annotations

import unittest
from unittest.mock import patch

from netshift_installer.backends import KDialogProgress
from netshift_installer.desktop_bus import QDBUS_CANDIDATES, call_progress, find_qdbus


class DesktopBusTests(unittest.TestCase):
    def test_probe_order(self) -> None:
        self.assertEqual(QDBUS_CANDIDATES, ("qdbus6", "qdbus-qt6", "qdbus"))

        def which(name: str) -> str | None:
            return "/usr/bin/qdbus-qt6" if name == "qdbus-qt6" else None

        with patch("netshift_installer.desktop_bus.which", side_effect=which):
            self.assertEqual(find_qdbus(), "/usr/bin/qdbus-qt6")

    def test_prefers_qdbus6_over_later_names(self) -> None:
        def which(name: str) -> str | None:
            mapping = {
                "qdbus6": "/usr/bin/qdbus6",
                "qdbus-qt6": "/usr/bin/qdbus-qt6",
                "qdbus": "/usr/bin/qdbus",
            }
            return mapping.get(name)

        with patch("netshift_installer.desktop_bus.which", side_effect=which):
            self.assertEqual(find_qdbus(), "/usr/bin/qdbus6")

    def test_falls_back_to_gdbus(self) -> None:
        calls: list[list[str]] = []

        def which(name: str) -> str | None:
            return "/usr/bin/gdbus" if name == "gdbus" else None

        def run(argv, **kwargs):
            calls.append(list(argv))
            return None

        with patch("netshift_installer.desktop_bus.which", side_effect=which), patch(
            "netshift_installer.desktop_bus.subprocess.run", side_effect=run
        ):
            self.assertTrue(call_progress("org.kde.kdialog-1 /ProgressDialog", "setProgress", "10"))
        self.assertEqual(calls[0][0], "/usr/bin/gdbus")
        self.assertIn("org.kde.kdialog.ProgressDialog.setProgress", calls[0])

    def test_missing_bus_tools_do_not_raise(self) -> None:
        with patch("netshift_installer.desktop_bus.which", return_value=None):
            self.assertFalse(call_progress("org.kde.kdialog-1 /ProgressDialog", "close"))
            handle = KDialogProgress("org.kde.kdialog-1 /ProgressDialog")
            handle.update(40, "Installing packages")
            handle.close()
            self.assertTrue(handle.degraded())

    def test_filenotfound_does_not_crash_progress(self) -> None:
        with patch("netshift_installer.desktop_bus.find_qdbus", return_value="/usr/bin/qdbus6"), patch(
            "netshift_installer.desktop_bus.subprocess.run", side_effect=FileNotFoundError("qdbus6")
        ):
            handle = KDialogProgress("org.kde.kdialog-1 /ProgressDialog")
            handle.update(10, "prepare")
            handle.close()
            self.assertTrue(handle.degraded())


if __name__ == "__main__":
    unittest.main()
