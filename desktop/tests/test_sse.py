from __future__ import annotations

import json
import unittest

import envsetup  # noqa: F401

from netshift_desktop.sse import SSEParser, parse_snapshot


class SSEParserTests(unittest.TestCase):
    def test_snapshot_event(self) -> None:
        parser = SSEParser()
        payload = {"status": {"active": "eth0"}, "history": []}
        raw = f"event: snapshot\ndata: {json.dumps(payload)}\n\n"
        frames = parser.feed(raw)
        self.assertEqual(len(frames), 1)
        self.assertEqual(frames[0][0], "snapshot")
        parsed = parse_snapshot(frames[0][1])
        self.assertEqual(parsed["status"]["active"], "eth0")

    def test_split_chunks_and_comments(self) -> None:
        parser = SSEParser()
        self.assertEqual(parser.feed(": ping\n"), [])
        self.assertEqual(parser.feed("event: snapshot\n"), [])
        self.assertEqual(parser.feed("data: {\"status\":"), [])
        frames = parser.feed(" {\"active\": \"wlan0\"}}\n\n")
        self.assertEqual(frames[0][0], "snapshot")
        parsed = parse_snapshot(frames[0][1])
        self.assertEqual(parsed["status"]["active"], "wlan0")

    def test_multiline_data(self) -> None:
        parser = SSEParser()
        frames = parser.feed("data: hello\ndata: world\n\n")
        self.assertEqual(frames[0][1], "hello\nworld")


if __name__ == "__main__":
    unittest.main()
