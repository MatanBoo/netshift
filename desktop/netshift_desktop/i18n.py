"""Load Web UI language packs and desktop overlay strings."""

from __future__ import annotations

import json
from pathlib import Path
from typing import Any

from .paths import LANGS, RTL_LANGS, desktop_i18n_dir, web_i18n_dir

LANGUAGE_NAMES = {
    "en": "English",
    "he": "עברית",
    "ar": "العربية",
    "de": "Deutsch",
    "es": "Español",
    "fr": "Français",
    "pt": "Português",
    "ru": "Русский",
    "zh": "中文",
}


def _read_pack(path: Path) -> dict[str, str]:
    if not path.is_file():
        return {}
    with path.open(encoding="utf-8") as fh:
        data = json.load(fh)
    if not isinstance(data, dict):
        return {}
    return {str(k): str(v) for k, v in data.items()}


def load_language(code: str) -> dict[str, str]:
    lang = code if code in LANGS else "en"
    merged: dict[str, str] = {}
    merged.update(_read_pack(web_i18n_dir() / "en.json"))
    merged.update(_read_pack(desktop_i18n_dir() / "en.json"))
    if lang != "en":
        merged.update(_read_pack(web_i18n_dir() / f"{lang}.json"))
        merged.update(_read_pack(desktop_i18n_dir() / f"{lang}.json"))
    return merged


def is_rtl(code: str) -> bool:
    return code in RTL_LANGS


class Translator:
    def __init__(self, lang: str = "en") -> None:
        self.lang = "en"
        self.strings: dict[str, str] = {}
        self.set_language(lang)

    def set_language(self, lang: str) -> None:
        self.lang = lang if lang in LANGS else "en"
        self.strings = load_language(self.lang)

    def t(self, key: str, **kwargs: Any) -> str:
        text = self.strings.get(key) or key
        if kwargs:
            try:
                return text.format(**kwargs)
            except (KeyError, IndexError, ValueError):
                return text
        return text

    @property
    def rtl(self) -> bool:
        return is_rtl(self.lang)


def desktop_keys() -> set[str]:
    pack = _read_pack(desktop_i18n_dir() / "en.json")
    return set(pack)


def missing_keys(lang: str) -> list[str]:
    english = load_language("en")
    pack = load_language(lang)
    missing = [key for key in english if not str(pack.get(key) or "").strip()]
    extra_desktop = desktop_keys()
    overlay = _read_pack(desktop_i18n_dir() / f"{lang}.json")
    for key in extra_desktop:
        if key not in overlay or not str(overlay.get(key) or "").strip():
            if key not in missing:
                missing.append(key)
    return missing
