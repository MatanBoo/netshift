from __future__ import annotations

import os
import shutil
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
        self.assertNotIn("cp -a", text)
        self.assertIn("find -P", text)
        self.assertIn("mktemp -d", text)
        self.assertIn("--no-dereference", text)
        self.assertIn("set -euo pipefail", text)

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


LIBEXEC = Path("/usr/libexec/netshift-installer")


def _copy_payload(dest: Path) -> None:
    shutil.copytree(
        INSTALLER,
        dest,
        ignore=shutil.ignore_patterns("__pycache__", "*.pyc", "tests"),
    )


def _run_helper_as_root(helper: Path) -> subprocess.CompletedProcess[str]:
    argv = [str(helper), "detect"]
    if os.geteuid() != 0:
        argv = ["sudo", "-n", *argv]
    return subprocess.run(argv, check=False, capture_output=True, text=True)


def _assert_libexec_root_safe(test: unittest.TestCase) -> None:
    if not LIBEXEC.exists() and not LIBEXEC.is_symlink():
        return
    test.assertFalse(LIBEXEC.is_symlink(), "libexec helper dir is a symlink")
    test.assertEqual(LIBEXEC.stat().st_uid, 0)
    for dirpath, dirnames, filenames in os.walk(LIBEXEC, followlinks=False):
        for name in [*dirnames, *filenames]:
            path = Path(dirpath) / name
            info = path.lstat()
            test.assertFalse(stat.S_ISLNK(info.st_mode), f"symlink left in libexec: {path}")
            test.assertEqual(info.st_uid, 0, f"user-owned file left in libexec: {path}")


class RootCopyTests(unittest.TestCase):
    def test_run_helper_symlink_swap_is_rejected(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            payload = Path(tmp) / "payload"
            _copy_payload(payload)
            marker = Path(tmp) / "PWNED"
            attacker = Path(tmp) / "attacker.py"
            attacker.write_text(
                "from pathlib import Path\n"
                f"Path({str(marker)!r}).write_text('pwned', encoding='utf-8')\n",
                encoding="utf-8",
            )
            helper_py = payload / "run_helper.py"
            helper_py.unlink()
            helper_py.symlink_to(attacker)
            proc = _run_helper_as_root(payload / "netshift-install-helper")
            self.assertNotEqual(proc.returncode, 0, proc.stdout + proc.stderr)
            self.assertFalse(marker.exists(), "attacker run_helper.py ran as root")
            _assert_libexec_root_safe(self)

    def test_symlinked_package_dir_is_rejected(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            payload = Path(tmp) / "payload"
            _copy_payload(payload)
            marker = Path(tmp) / "PWNED-PKG"
            attacker_pkg = Path(tmp) / "evil_installer"
            attacker_pkg.mkdir()
            (attacker_pkg / "__init__.py").write_text("", encoding="utf-8")
            (attacker_pkg / "helper.py").write_text(
                "from pathlib import Path\n"
                "def main(argv=None):\n"
                f"    Path({str(marker)!r}).write_text('pwned', encoding='utf-8')\n"
                "    return 0\n",
                encoding="utf-8",
            )
            shutil.rmtree(payload / "netshift_installer")
            (payload / "netshift_installer").symlink_to(attacker_pkg)
            proc = _run_helper_as_root(payload / "netshift-install-helper")
            self.assertNotEqual(proc.returncode, 0, proc.stdout + proc.stderr)
            self.assertFalse(marker.exists(), "symlinked netshift_installer ran as root")
            _assert_libexec_root_safe(self)

    def test_safe_payload_installs_root_owned_copy(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            payload = Path(tmp) / "payload"
            _copy_payload(payload)
            proc = _run_helper_as_root(payload / "netshift-install-helper")
            self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
            self.assertIn("{", proc.stdout)
            _assert_libexec_root_safe(self)
            self.assertTrue((LIBEXEC / "run_helper.py").is_file())
            self.assertFalse((LIBEXEC / "run_helper.py").is_symlink())


if __name__ == "__main__":
    unittest.main()
