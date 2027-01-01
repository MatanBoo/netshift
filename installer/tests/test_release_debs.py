from __future__ import annotations

import hashlib
import json
import os
import tempfile
import unittest
from pathlib import Path

from netshift_installer.helper import HelperError, install
from netshift_installer.release_debs import (
    ReleaseDebError,
    download_release_debs,
    parse_checksums,
    pick_release_debs,
)


def _sha256(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


class ReleaseDebTests(unittest.TestCase):
    def test_parse_checksums(self) -> None:
        mapping = parse_checksums("abc123  netshift_1_amd64.deb\ndef456 *checksums.txt\n")
        self.assertEqual(mapping["netshift_1_amd64.deb"], "abc123")

    def test_pick_skips_release_without_desktop_when_needed(self) -> None:
        releases = [
            {
                "draft": False,
                "tag_name": "v0.6.0-beta",
                "assets": [
                    {"name": "checksums.txt", "browser_download_url": "https://example/checksums.txt"},
                    {"name": "netshift_0.6.0_amd64.deb", "browser_download_url": "https://example/netshift.deb"},
                ],
            }
        ]
        self.assertIsNone(pick_release_debs(releases, "amd64", need_desktop=True))
        chosen = pick_release_debs(releases, "amd64", need_desktop=False)
        self.assertIsNotNone(chosen)
        self.assertEqual(chosen["server"], "netshift_0.6.0_amd64.deb")

    def test_download_verifies_checksums(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            server = b"server-deb"
            desktop = b"desktop-deb"
            (root / "netshift_9.9.9_amd64.deb").write_bytes(server)
            (root / "netshift-desktop_9.9.9_all.deb").write_bytes(desktop)
            sums = (
                f"{_sha256(server)}  netshift_9.9.9_amd64.deb\n"
                f"{_sha256(desktop)}  netshift-desktop_9.9.9_all.deb\n"
            )
            (root / "checksums.txt").write_text(sums, encoding="utf-8")
            releases = [
                {
                    "draft": False,
                    "tag_name": "v9.9.9",
                    "assets": [
                        {"name": "checksums.txt", "browser_download_url": (root / "checksums.txt").as_uri()},
                        {
                            "name": "netshift_9.9.9_amd64.deb",
                            "browser_download_url": (root / "netshift_9.9.9_amd64.deb").as_uri(),
                        },
                        {
                            "name": "netshift-desktop_9.9.9_all.deb",
                            "browser_download_url": (root / "netshift-desktop_9.9.9_all.deb").as_uri(),
                        },
                    ],
                }
            ]
            releases_path = root / "releases.json"
            releases_path.write_text(json.dumps(releases), encoding="utf-8")
            os.environ["NETSHIFT_INSTALL_RELEASES_JSON"] = str(releases_path)
            try:
                files = download_release_debs(root / "out", need_desktop=True)
            finally:
                os.environ.pop("NETSHIFT_INSTALL_RELEASES_JSON", None)
            self.assertEqual(len(files), 2)
            self.assertEqual(files[0].read_bytes(), server)
            self.assertEqual(files[1].read_bytes(), desktop)

    def test_checksum_mismatch_is_rejected(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "netshift_9.9.9_amd64.deb").write_bytes(b"server-deb")
            (root / "netshift-desktop_9.9.9_all.deb").write_bytes(b"desktop-deb")
            (root / "checksums.txt").write_text(
                "00  netshift_9.9.9_amd64.deb\n00  netshift-desktop_9.9.9_all.deb\n",
                encoding="utf-8",
            )
            releases = [
                {
                    "draft": False,
                    "tag_name": "v9.9.9",
                    "assets": [
                        {"name": "checksums.txt", "browser_download_url": (root / "checksums.txt").as_uri()},
                        {
                            "name": "netshift_9.9.9_amd64.deb",
                            "browser_download_url": (root / "netshift_9.9.9_amd64.deb").as_uri(),
                        },
                        {
                            "name": "netshift-desktop_9.9.9_all.deb",
                            "browser_download_url": (root / "netshift-desktop_9.9.9_all.deb").as_uri(),
                        },
                    ],
                }
            ]
            releases_path = root / "releases.json"
            releases_path.write_text(json.dumps(releases), encoding="utf-8")
            os.environ["NETSHIFT_INSTALL_RELEASES_JSON"] = str(releases_path)
            try:
                with self.assertRaises(ReleaseDebError):
                    download_release_debs(root / "out", need_desktop=True)
            finally:
                os.environ.pop("NETSHIFT_INSTALL_RELEASES_JSON", None)


class DesktopFallbackHelperTests(unittest.TestCase):
    def setUp(self) -> None:
        self.tmp = tempfile.TemporaryDirectory()
        self.root = self.tmp.name
        os.environ["NETSHIFT_INSTALL_MOCK"] = "1"
        os.environ["NETSHIFT_INSTALL_ROOT"] = self.root

    def tearDown(self) -> None:
        self.tmp.cleanup()
        os.environ.pop("NETSHIFT_INSTALL_MOCK", None)
        os.environ.pop("NETSHIFT_INSTALL_ROOT", None)
        os.environ.pop("NETSHIFT_INSTALL_APT_AVAILABLE", None)
        os.environ.pop("NETSHIFT_INSTALL_RELEASE_DEBS_DIR", None)

    def test_missing_desktop_package_uses_release_debs(self) -> None:
        debs = Path(self.root) / "debs"
        debs.mkdir()
        (debs / "netshift_9.9.9_amd64.deb").write_bytes(b"server")
        (debs / "netshift-desktop_9.9.9_all.deb").write_bytes(b"desktop")
        os.environ["NETSHIFT_INSTALL_APT_AVAILABLE"] = "netshift"
        os.environ["NETSHIFT_INSTALL_RELEASE_DEBS_DIR"] = str(debs)
        install("desktop")
        log = (Path(self.root) / "mock-apt.log").read_text(encoding="utf-8")
        self.assertIn("install-debs", log)
        self.assertIn("netshift-desktop_9.9.9_all.deb", log)
        self.assertNotIn("install netshift-desktop", log)

    def test_missing_desktop_without_release_raises_clear_error(self) -> None:
        os.environ["NETSHIFT_INSTALL_APT_AVAILABLE"] = "netshift"
        with self.assertRaises(HelperError) as raised:
            install("desktop")
        self.assertIn("desktop_unavailable", str(raised.exception))
        log_path = Path(self.root) / "mock-apt.log"
        if log_path.is_file():
            self.assertNotIn("install netshift-desktop", log_path.read_text(encoding="utf-8"))


if __name__ == "__main__":
    unittest.main()
