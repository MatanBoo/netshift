from __future__ import annotations

import os
import unittest

from unittest.mock import patch

from netshift_installer.app import license_text, main
from netshift_installer.backends import TextBackend, ZenityBackend, choose_backend
from netshift_installer.nogui import announce


class AppTests(unittest.TestCase):
    def test_license_is_apache(self) -> None:
        text = license_text()
        self.assertIn("Apache License", text)
        self.assertIn("Version 2.0", text)

    def test_self_test(self) -> None:
        self.assertEqual(main(["--self-test"]), 0)

    def test_text_backend_without_display(self) -> None:
        old_display = os.environ.pop("DISPLAY", None)
        old_wayland = os.environ.pop("WAYLAND_DISPLAY", None)
        try:
            backend = choose_backend()
            self.assertIsInstance(backend, TextBackend)
        finally:
            if old_display is not None:
                os.environ["DISPLAY"] = old_display
            if old_wayland is not None:
                os.environ["WAYLAND_DISPLAY"] = old_wayland

    def test_zenity_does_not_pass_unsupported_rtl_flag(self) -> None:
        backend = ZenityBackend(rtl=True)
        self.assertNotIn("--rtl", backend._base())

    def test_no_gui_double_click_announces_error(self) -> None:
        old_display = os.environ.get("DISPLAY")
        os.environ["DISPLAY"] = ":0"
        try:
            with patch("netshift_installer.app.choose_backend", return_value=TextBackend()), patch(
                "netshift_installer.app.has_terminal", return_value=False
            ), patch("netshift_installer.app.announce") as announced, patch(
                "netshift_installer.app.is_debian_family", return_value=True
            ):
                self.assertEqual(main([]), 1)
                announced.assert_called_once()
        finally:
            if old_display is None:
                os.environ.pop("DISPLAY", None)
            else:
                os.environ["DISPLAY"] = old_display

    def test_announce_uses_xmessage_when_available(self) -> None:
        calls: list[list[str]] = []

        def which(name: str) -> str | None:
            return "/usr/bin/xmessage" if name == "xmessage" else None

        def run(argv, **kwargs):
            calls.append(list(argv))
            return None

        with patch("netshift_installer.nogui.shutil.which", side_effect=which), patch(
            "netshift_installer.nogui.subprocess.run", side_effect=run
        ), patch.dict(os.environ, {"DISPLAY": ":0"}):
            self.assertTrue(announce("Setup", "need a GUI"))
        self.assertEqual(calls[0][0], "/usr/bin/xmessage")


if __name__ == "__main__":
    unittest.main()
