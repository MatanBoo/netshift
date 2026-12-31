from __future__ import annotations

import unittest

import envsetup  # noqa: F401

from netshift_desktop.tray_state import BACKUP, DEGRADED, DOWN, HEALTHY, detect_events, tray_state


def status(**kwargs):
    base = {
        "mode": "auto",
        "active": "eth0",
        "active_role": "primary",
        "interfaces": [
            {"name": "eth0", "role": "primary", "state": "healthy", "link_up": True, "loss_pct": 0},
            {"name": "wlan0", "role": "backup", "state": "healthy", "link_up": True, "loss_pct": 0},
        ],
        "vpn": {"mode": "auto", "interfaces": []},
    }
    base.update(kwargs)
    return base


class TrayStateTests(unittest.TestCase):
    def test_primary_healthy(self) -> None:
        self.assertEqual(tray_state(status(), True), HEALTHY)

    def test_on_backup(self) -> None:
        st = status(active="wlan0", active_role="backup")
        self.assertEqual(tray_state(st, True), BACKUP)

    def test_degraded(self) -> None:
        st = status()
        st["interfaces"][0]["state"] = "degraded"
        self.assertEqual(tray_state(st, True), DEGRADED)

    def test_daemon_down(self) -> None:
        self.assertEqual(tray_state(None, False), DOWN)
        self.assertEqual(tray_state(status(), False), DOWN)

    def test_failover_and_link_events(self) -> None:
        prev = status()
        curr = status(active="wlan0", active_role="backup")
        kinds = [kind for kind, _ in detect_events(prev, curr)]
        self.assertIn("failover", kinds)
        down = status()
        down["interfaces"][1]["link_up"] = False
        down["interfaces"][1]["state"] = "down"
        kinds = [kind for kind, _ in detect_events(prev, down)]
        self.assertIn("link_down", kinds)


if __name__ == "__main__":
    unittest.main()
