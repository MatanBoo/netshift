from __future__ import annotations

import os
import tempfile
import unittest
from pathlib import Path

from netshift_installer.helper import install, packages_for, repair, uninstall, upgrade
from netshift_installer.repo import sources_list_body


class HelperTests(unittest.TestCase):
    def setUp(self) -> None:
        self.tmp = tempfile.TemporaryDirectory()
        self.root = self.tmp.name
        os.environ["NETSHIFT_INSTALL_MOCK"] = "1"
        os.environ["NETSHIFT_INSTALL_ROOT"] = self.root
        os.environ.pop("NETSHIFT_INSTALL_PROGRESS", None)

    def tearDown(self) -> None:
        self.tmp.cleanup()
        os.environ.pop("NETSHIFT_INSTALL_MOCK", None)
        os.environ.pop("NETSHIFT_INSTALL_ROOT", None)

    def test_packages_for_editions(self) -> None:
        self.assertEqual(packages_for("desktop"), ["netshift-desktop"])
        self.assertEqual(packages_for("server"), ["netshift"])

    def test_install_writes_repo_once_and_installs_desktop(self) -> None:
        install("desktop")
        install("desktop")
        sources = Path(self.root) / "etc/apt/sources.list.d/netshift.list"
        self.assertEqual(sources.read_text(encoding="utf-8"), sources_list_body())
        log = (Path(self.root) / "mock-apt.log").read_text(encoding="utf-8")
        self.assertEqual(log.count("install netshift-desktop"), 2)
        self.assertNotIn("install netshift\n", log)

    def test_server_edition_installs_daemon_only(self) -> None:
        install("server")
        log = (Path(self.root) / "mock-apt.log").read_text(encoding="utf-8")
        self.assertIn("install netshift\n", log)
        self.assertNotIn("netshift-desktop", log)

    def test_repair_reinstalls(self) -> None:
        repair("desktop")
        log = (Path(self.root) / "mock-apt.log").read_text(encoding="utf-8")
        self.assertIn("reinstall netshift-desktop", log)

    def test_upgrade_reuses_existing_repo(self) -> None:
        install("desktop")
        upgrade("desktop")
        listing = list((Path(self.root) / "etc/apt/sources.list.d").iterdir())
        self.assertEqual(len(listing), 1)

    def test_uninstall_is_safe_when_missing(self) -> None:
        uninstall()
        log_path = Path(self.root) / "mock-apt.log"
        self.assertTrue(log_path.is_file())
        self.assertIn("remove netshift-desktop netshift", log_path.read_text(encoding="utf-8"))


if __name__ == "__main__":
    unittest.main()
