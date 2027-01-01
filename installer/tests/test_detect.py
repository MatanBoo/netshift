from __future__ import annotations

import os
import tempfile
import unittest
from pathlib import Path

from netshift_installer.detect import default_route_snapshot, desktop_environment, is_debian_family


class DetectTests(unittest.TestCase):
    def test_os_release_debian_family(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "os-release"
            path.write_text('ID=ubuntu\nID_LIKE=debian\n', encoding="utf-8")
            self.assertTrue(is_debian_family(path))
            path.write_text("ID=fedora\n", encoding="utf-8")
            self.assertFalse(is_debian_family(path))

    def test_desktop_environment_kde(self) -> None:
        old = os.environ.get("XDG_CURRENT_DESKTOP")
        os.environ["XDG_CURRENT_DESKTOP"] = "KDE"
        try:
            self.assertEqual(desktop_environment(), "kde")
        finally:
            if old is None:
                os.environ.pop("XDG_CURRENT_DESKTOP", None)
            else:
                os.environ["XDG_CURRENT_DESKTOP"] = old

    def test_desktop_environment_gnome(self) -> None:
        old = os.environ.get("XDG_CURRENT_DESKTOP")
        os.environ["XDG_CURRENT_DESKTOP"] = "ubuntu:GNOME"
        try:
            self.assertEqual(desktop_environment(), "gnome")
        finally:
            if old is None:
                os.environ.pop("XDG_CURRENT_DESKTOP", None)
            else:
                os.environ["XDG_CURRENT_DESKTOP"] = old

    def test_default_route_snapshot_is_readonly(self) -> None:
        before = default_route_snapshot()
        after = default_route_snapshot()
        self.assertEqual(before, after)


if __name__ == "__main__":
    unittest.main()
