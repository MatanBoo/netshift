from __future__ import annotations

import json
import unittest
from pathlib import Path

from netshift_installer.constants import LANGS, RTL_LANGS
from netshift_installer.i18n import detect_lang, is_rtl, load_pack, missing_keys, normalize_lang


class I18nTests(unittest.TestCase):
    def test_all_languages_complete(self) -> None:
        english = load_pack("en")
        self.assertTrue(english)
        for lang in LANGS:
            self.assertEqual(missing_keys(lang), [], lang)
            pack = load_pack(lang)
            self.assertEqual(set(pack), set(english), lang)
            for key, value in pack.items():
                self.assertTrue(str(value).strip(), f"{lang} empty {key}")

    def test_rtl_languages(self) -> None:
        self.assertTrue(is_rtl("he"))
        self.assertTrue(is_rtl("ar"))
        self.assertFalse(is_rtl("en"))
        self.assertEqual(RTL_LANGS, frozenset({"he", "ar"}))

    def test_normalize_and_detect(self) -> None:
        self.assertEqual(normalize_lang("he_IL.UTF-8"), "he")
        self.assertEqual(normalize_lang("zh-CN"), "zh")
        self.assertEqual(normalize_lang("pt_BR"), "pt")
        self.assertEqual(detect_lang("de"), "de")

    def test_packs_are_json_objects(self) -> None:
        root = Path(__file__).resolve().parents[1] / "netshift_installer" / "i18n"
        for lang in LANGS:
            data = json.loads((root / f"{lang}.json").read_text(encoding="utf-8"))
            self.assertIsInstance(data, dict)


if __name__ == "__main__":
    unittest.main()
