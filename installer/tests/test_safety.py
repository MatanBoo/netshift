from __future__ import annotations

import ast
import unittest
from pathlib import Path


FORBIDDEN = (
    "nmcli",
    "ifdown",
    "ifup",
    "ip link set",
    "ip route del",
    "systemctl restart NetworkManager",
    "systemctl restart networking",
    "systemctl restart systemd-networkd",
)


class SafetyTests(unittest.TestCase):
    def test_helper_never_touches_network_managers(self) -> None:
        root = Path(__file__).resolve().parents[1]
        files = list((root / "netshift_installer").glob("*.py"))
        files.append(root / "netshift-install-helper")
        files.append(root / "netshift-installer")
        files.append(root / "run_helper.py")
        files.append(root / "run_gui.py")
        for path in files:
            text = path.read_text(encoding="utf-8")
            for needle in FORBIDDEN:
                self.assertNotIn(needle, text, f"{path} contains {needle}")

    def test_python_sources_parse(self) -> None:
        root = Path(__file__).resolve().parents[1] / "netshift_installer"
        for path in root.glob("*.py"):
            ast.parse(path.read_text(encoding="utf-8"), filename=str(path))


if __name__ == "__main__":
    unittest.main()
