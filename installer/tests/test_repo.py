from __future__ import annotations

import os
import tempfile
import unittest
from pathlib import Path

from netshift_installer.constants import APT_KEY_FINGERPRINT, KEYRING_PATH, SOURCES_LIST_PATH
from netshift_installer.repo import (
    fingerprints_match,
    parse_gpg_fingerprints,
    remove_repo_files,
    repo_already_configured,
    sources_list_body,
    write_repo_files,
)


COLON = """
pub:-:4096:1:708B73FF9C79F453:1798147870:::scSC::::::23::0:
fpr:::::::::DF08E341EF0B1C0B1A1A008A708B73FF9C79F453:
uid:-::::1798147870::D81B050FABE109C15200ABDFA4C9C5420EB357AC::netshift APT Repository <noreply@matanboo.github.io>::::::::::0:
"""


class RepoTests(unittest.TestCase):
    def test_sources_list_uses_signed_by(self) -> None:
        body = sources_list_body()
        self.assertIn("signed-by=/usr/share/keyrings/netshift-archive-keyring.gpg", body)
        self.assertIn("https://matanboo.github.io/netshift/apt/", body)
        self.assertNotIn("apt-key", body)

    def test_fingerprint_parser(self) -> None:
        fps = parse_gpg_fingerprints(COLON)
        self.assertEqual(fps, [APT_KEY_FINGERPRINT])
        self.assertTrue(fingerprints_match("df08 e341 ef0b 1c0b 1a1a 008a 708b 73ff 9c79 f453"))
        self.assertFalse(fingerprints_match("0000000000000000000000000000000000000000"))

    def test_write_repo_is_idempotent(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            first = write_repo_files(b"key-bytes", root=tmp)
            second = write_repo_files(b"key-bytes", root=tmp)
            self.assertEqual(first["created"], "written")
            self.assertEqual(second["created"], "unchanged")
            sources = Path(tmp) / SOURCES_LIST_PATH.lstrip("/")
            keyring = Path(tmp) / KEYRING_PATH.lstrip("/")
            self.assertTrue(sources.is_file())
            self.assertTrue(keyring.is_file())
            self.assertEqual(sources.read_text(encoding="utf-8"), sources_list_body())
            self.assertTrue(repo_already_configured(tmp))
            # A second write must not create a duplicate sources file.
            listing = list((Path(tmp) / "etc/apt/sources.list.d").iterdir())
            self.assertEqual(len(listing), 1)
            removed = remove_repo_files(tmp)
            self.assertTrue(removed)
            self.assertFalse(repo_already_configured(tmp))


if __name__ == "__main__":
    unittest.main()
