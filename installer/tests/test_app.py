from __future__ import annotations

import os
import unittest

from netshift_installer.app import license_text, main
from netshift_installer.backends import TextBackend, ZenityBackend, choose_backend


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


if __name__ == "__main__":
    unittest.main()
