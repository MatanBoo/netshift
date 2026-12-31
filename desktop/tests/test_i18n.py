from __future__ import annotations

import json
import unittest
from pathlib import Path

import envsetup  # noqa: F401

from netshift_desktop.i18n import desktop_keys, load_language, missing_keys
from netshift_desktop.paths import LANGS, desktop_i18n_dir, web_i18n_dir


class I18nTests(unittest.TestCase):
    def test_all_languages_complete(self) -> None:
        english = load_language("en")
        self.assertTrue(english)
        desktop = desktop_keys()
        self.assertTrue(desktop)
        for lang in LANGS:
            pack_path = desktop_i18n_dir() / f"{lang}.json"
            overlay = json.loads(pack_path.read_text(encoding="utf-8"))
            self.assertEqual(set(overlay), desktop, f"{lang} desktop keys differ")
            missing = missing_keys(lang)
            self.assertEqual(missing, [], f"{lang} missing {missing}")
            loaded = load_language(lang)
            for key in english:
                self.assertTrue(str(loaded.get(key) or "").strip(), f"{lang} empty {key}")

    def test_web_packs_exist(self) -> None:
        for lang in LANGS:
            path = web_i18n_dir() / f"{lang}.json"
            self.assertTrue(path.is_file(), path)
            data = json.loads(Path(path).read_text(encoding="utf-8"))
            self.assertIn("priorityChain", data)
            self.assertIn("loadBalancing", data)


if __name__ == "__main__":
    unittest.main()
