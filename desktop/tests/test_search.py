from __future__ import annotations

import unittest

import envsetup  # noqa: F401

from netshift_desktop.search import build_index, normalize, query


class SearchTests(unittest.TestCase):
    def test_hebrew_prefix(self) -> None:
        index = build_index("he")
        hits = query(index, "שרשרת")
        self.assertTrue(hits)
        self.assertEqual(hits[0].entry.id, "links.priority")
        self.assertIn("שרשרת", hits[0].entry.title)

    def test_hebrew_niqqud_ignored(self) -> None:
        self.assertEqual(normalize("שַׁרְשֶׁרֶת"), "שרשרת")
        index = build_index("he")
        plain = [hit.entry.id for hit in query(index, "שרשרת")]
        pointed = [hit.entry.id for hit in query(index, "שַׁרְשֶׁרֶת")]
        self.assertEqual(plain, pointed)

    def test_english_prefix(self) -> None:
        index = build_index("en")
        hits = query(index, "load")
        self.assertTrue(hits)
        self.assertEqual(hits[0].entry.id, "links.balance")
        overview = query(index, "Over")
        self.assertEqual(overview[0].entry.id, "overview")

    def test_german_prefix_and_english_fallback(self) -> None:
        index = build_index("de")
        hits = query(index, "Last")
        self.assertTrue(hits)
        self.assertEqual(hits[0].entry.id, "links.balance")
        self.assertTrue(hits[0].entry.title.startswith("Last"))
        fallback = query(index, "Priority")
        self.assertTrue(any(hit.entry.id == "links.priority" for hit in fallback))

    def test_no_results(self) -> None:
        index = build_index("en")
        self.assertEqual(query(index, "zzzz-no-such-menu"), [])
        self.assertEqual(query(index, ""), [])
        self.assertEqual(query(index, "   "), [])


if __name__ == "__main__":
    unittest.main()
