"""Load installer translations for the nine project languages."""

from __future__ import annotations

import json
import os
from pathlib import Path

from .constants import LANGS, LANG_NAMES, RTL_LANGS


def i18n_dir() -> Path:
    return Path(__file__).resolve().parent / "i18n"


def normalize_lang(code: str | None) -> str:
    raw = (code or "").strip().replace("_", "-")
    if not raw:
        return "en"
    primary = raw.split(".", 1)[0].split("@", 1)[0]
    primary = primary.split("-", 1)[0].lower()
    if primary in LANGS:
        return primary
    return "en"


def detect_lang(explicit: str | None = None) -> str:
    if explicit:
        return normalize_lang(explicit)
    for key in ("NETSHIFT_INSTALL_LANG", "LC_ALL", "LC_MESSAGES", "LANG", "LANGUAGE"):
        value = os.environ.get(key)
        if not value:
            continue
        # LANGUAGE can be a colon-separated priority list.
        for part in value.split(":"):
            lang = normalize_lang(part)
            if lang != "en" or part.lower().startswith("en"):
                return lang
    return "en"


def is_rtl(lang: str) -> bool:
    return normalize_lang(lang) in RTL_LANGS


def language_choices() -> list[tuple[str, str]]:
    return [(code, LANG_NAMES[code]) for code in LANGS]


def load_pack(lang: str) -> dict[str, str]:
    code = normalize_lang(lang)
    path = i18n_dir() / f"{code}.json"
    data = json.loads(path.read_text(encoding="utf-8"))
    if not isinstance(data, dict):
        raise ValueError(f"language pack {path} must be an object")
    return {str(k): str(v) for k, v in data.items()}


def english_keys() -> set[str]:
    return set(load_pack("en"))


def missing_keys(lang: str) -> list[str]:
    english = english_keys()
    pack = load_pack(lang)
    missing = sorted(english - set(pack))
    empty = sorted(key for key in english if not str(pack.get(key) or "").strip())
    extra = sorted(set(pack) - english)
    problems = [f"missing:{key}" for key in missing]
    problems.extend(f"empty:{key}" for key in empty)
    problems.extend(f"extra:{key}" for key in extra)
    return problems


class Translator:
    def __init__(self, lang: str | None = None) -> None:
        self.lang = detect_lang(lang)
        self.rtl = is_rtl(self.lang)
        self._pack = load_pack(self.lang)
        self._fallback = load_pack("en") if self.lang != "en" else self._pack

    def set_lang(self, lang: str) -> None:
        self.lang = normalize_lang(lang)
        self.rtl = is_rtl(self.lang)
        self._pack = load_pack(self.lang)
        self._fallback = load_pack("en") if self.lang != "en" else self._pack

    def t(self, key: str, **kwargs: object) -> str:
        text = self._pack.get(key) or self._fallback.get(key) or key
        if kwargs:
            try:
                return text.format(**kwargs)
            except (KeyError, IndexError, ValueError):
                return text
        return text
