from __future__ import annotations

import os
import stat
import subprocess
import tempfile
import unittest
from pathlib import Path

from netshift_installer.progress import ProgressError, append_progress, create_progress_file, progress_path


INSTALLER = Path(__file__).resolve().parents[1]
HELPER = INSTALLER / "netshift-install-helper"


class PrivilegeTests(unittest.TestCase):
    def test_helper_script_locks_down_python(self) -> None:
        text = HELPER.read_text(encoding="utf-8")
        self.assertIn("cd /", text)
        self.assertIn("python3 -I -P", text)
        self.assertIn("/usr/libexec/netshift-installer", text)
        self.assertNotIn("python3 -m", text)
        self.assertNotIn("PYTHONPATH", text)

    def test_malicious_cwd_package_is_not_imported(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            cwd = Path(tmp)
            marker = cwd / "imported.marker"
            pkg = cwd / "netshift_installer"
            pkg.mkdir()
            (pkg / "__init__.py").write_text(
                f"open({str(marker)!r}, 'w', encoding='utf-8').write('cwd')\n",
                encoding="utf-8",
            )
            (pkg / "helper.py").write_text(
                "def main(argv=None):\n"
                f"    open({str(marker)!r}, 'w', encoding='utf-8').write('helper')\n"
                "    return 0\n",
                encoding="utf-8",
            )
            env = os.environ.copy()
            env["PYTHONPATH"] = str(cwd)
            proc = subprocess.run(
                [str(HELPER), "detect"],
                cwd=str(cwd),
                env=env,
                check=False,
                capture_output=True,
                text=True,
            )
            self.assertEqual(proc.returncode, 0, proc.stderr)
            self.assertFalse(marker.exists(), "helper imported a CWD netshift_installer package")
            self.assertIn("{", proc.stdout)

    def test_progress_file_refuses_symlink(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            os.environ["NETSHIFT_INSTALL_PROGRESS_DIR"] = tmp
            try:
                token = "abcd1234efgh5678"
                target = Path(tmp) / "outside.jsonl"
                target.write_text("keep\n", encoding="utf-8")
                link = Path(tmp) / f"{token}.jsonl"
                link.symlink_to(target)
                with self.assertRaises(ProgressError):
                    create_progress_file(token)
                self.assertEqual(target.read_text(encoding="utf-8"), "keep\n")
            finally:
                os.environ.pop("NETSHIFT_INSTALL_PROGRESS_DIR", None)

    def test_progress_file_is_created_nofollow(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            os.environ["NETSHIFT_INSTALL_PROGRESS_DIR"] = tmp
            try:
                token = "abcd1234efgh5678"
                path = create_progress_file(token)
                self.assertEqual(path, progress_path(token))
                self.assertTrue(path.is_file())
                self.assertFalse(path.is_symlink())
                mode = path.stat().st_mode
                self.assertTrue(stat.S_ISREG(mode))
                append_progress(path, '{"percent":1}')
                self.assertIn("percent", path.read_text(encoding="utf-8"))
            finally:
                os.environ.pop("NETSHIFT_INSTALL_PROGRESS_DIR", None)


if __name__ == "__main__":
    unittest.main()
