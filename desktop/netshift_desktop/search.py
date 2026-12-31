"""Autocomplete over sidebar pages and section names, matching the Android app."""

from __future__ import annotations

import unicodedata
from dataclasses import dataclass

from .i18n import Translator
from .menu import ALL, PAGES, MenuNode, page_node


@dataclass(frozen=True)
class SearchEntry:
    id: str
    page: str
    section_id: str | None
    title: str
    path: str
    english_title: str
    english_path: str


@dataclass(frozen=True)
class SearchHit:
    entry: SearchEntry
    score: int


def normalize(raw: str) -> str:
    if not raw:
        return ""
    decomposed = unicodedata.normalize("NFD", raw)
    out: list[str] = []
    pending_space = False
    for ch in decomposed:
        cat = unicodedata.category(ch)
        if cat in {"Mn", "Mc", "Me"}:
            continue
        code = ord(ch)
        if code in {0x200E, 0x200F, 0xFEFF} or 0x202A <= code <= 0x202E or 0x2066 <= code <= 0x2069:
            continue
        if ch.isspace() or ch in "›>/·-–—":
            pending_space = bool(out)
            continue
        if pending_space:
            out.append(" ")
            pending_space = False
        out.append(ch)
    return "".join(out).lower().strip()


def words(normalized: str) -> list[str]:
    if not normalized:
        return []
    return [part for part in normalized.split(" ") if part]


def build_index(lang: str) -> list[SearchEntry]:
    local = Translator(lang)
    english = Translator("en")
    sep = " › "
    entries: list[SearchEntry] = []
    for node in PAGES:
        title = local.t(node.title_key)
        en_title = english.t(node.title_key)
        entries.append(
            SearchEntry(node.id, node.page, None, title, title, en_title, en_title)
        )
    for node in ALL:
        if not node.section:
            continue
        parent = page_node(node.page)
        title = local.t(node.title_key)
        en_title = english.t(node.title_key)
        parent_title = local.t(parent.title_key)
        en_parent = english.t(parent.title_key)
        entries.append(
            SearchEntry(
                node.id,
                node.page,
                node.id,
                title,
                parent_title + sep + title,
                en_title,
                en_parent + sep + en_title,
            )
        )
    return entries


def query(entries: list[SearchEntry], raw_query: str) -> list[SearchHit]:
    q = normalize(raw_query)
    if not q:
        return []
    hits: list[SearchHit] = []
    for entry in entries:
        score = score_entry(entry, q)
        if score is None:
            continue
        hits.append(SearchHit(entry, score))
    hits.sort(key=lambda hit: (-hit.score, len(hit.entry.path), hit.entry.title))
    return hits


def score_entry(entry: SearchEntry, normalized_query: str) -> int | None:
    local = best_match(
        normalized_query, normalize(entry.title), normalize(entry.path)
    )
    english = best_match(
        normalized_query, normalize(entry.english_title), normalize(entry.english_path)
    )
    english_score = None if english is None else english - 40
    candidates = [s for s in (local, english_score) if s is not None]
    if not candidates:
        return None
    return max(candidates)


def best_match(query_text: str, title: str, path: str) -> int | None:
    title_score = field_score(query_text, title, title_boost=8)
    path_score = field_score(query_text, path, title_boost=0)
    scores = [s for s in (title_score, path_score) if s is not None]
    return max(scores) if scores else None


def field_score(query_text: str, field: str, title_boost: int) -> int | None:
    if not field:
        return None
    if field == query_text:
        return 120 + title_boost
    if field.startswith(query_text):
        return 100 + title_boost
    field_words = words(field)
    if any(word.startswith(query_text) for word in field_words):
        return 80 + title_boost
    if query_text in field:
        return 50 + title_boost
    q_words = words(query_text)
    if len(q_words) > 1 and all(
        qw in field or any(word.startswith(qw) for word in field_words) for qw in q_words
    ):
        prefix_words = sum(
            1 for qw in q_words if any(word.startswith(qw) for word in field_words)
        )
        return 40 + prefix_words + title_boost
    return None


def node_by_id(node_id: str) -> MenuNode | None:
    for node in ALL:
        if node.id == node_id:
            return node
    return None
