"""Download and verify netshift .deb files from GitHub Releases."""

from __future__ import annotations

import hashlib
import json
import os
import platform
import urllib.request
from pathlib import Path

GITHUB_API = "https://api.github.com/repos/MatanBoo/netshift/releases"
USER_AGENT = "netshift-installer"


class ReleaseDebError(RuntimeError):
    pass


def host_arch() -> str:
    machine = platform.machine().lower()
    if machine in ("x86_64", "amd64"):
        return "amd64"
    if machine in ("aarch64", "arm64"):
        return "arm64"
    return machine


def _get(url: str) -> bytes:
    req = urllib.request.Request(url, headers={"User-Agent": USER_AGENT, "Accept": "application/vnd.github+json"})
    with urllib.request.urlopen(req, timeout=60) as resp:
        return resp.read()


def _sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as fh:
        for chunk in iter(lambda: fh.read(65536), b""):
            digest.update(chunk)
    return digest.hexdigest()


def parse_checksums(text: str) -> dict[str, str]:
    mapping: dict[str, str] = {}
    for line in text.splitlines():
        parts = line.split()
        if len(parts) >= 2:
            mapping[parts[-1].lstrip("*")] = parts[0]
    return mapping


def _asset_map(release: dict) -> dict[str, str]:
    assets = {}
    for asset in release.get("assets") or []:
        name = asset.get("name") or ""
        url = asset.get("browser_download_url") or ""
        if name and url:
            assets[name] = url
    return assets


def pick_release_debs(releases: list[dict], arch: str, need_desktop: bool) -> dict[str, str] | None:
    for release in releases:
        if release.get("draft"):
            continue
        assets = _asset_map(release)
        checksums = assets.get("checksums.txt")
        server = None
        desktop = None
        for name in assets:
            if name.startswith("netshift-desktop_") and name.endswith(".deb"):
                desktop = name
            elif name.startswith("netshift_") and name.endswith(f"_{arch}.deb"):
                server = name
        if not server or not checksums:
            continue
        if need_desktop and not desktop:
            continue
        chosen = {"tag": release.get("tag_name") or "", "server": server, "checksums": "checksums.txt", "urls": assets}
        if desktop:
            chosen["desktop"] = desktop
        return chosen
    return None


def fetch_releases() -> list[dict]:
    override = os.environ.get("NETSHIFT_INSTALL_RELEASES_JSON")
    if override:
        return json.loads(Path(override).read_text(encoding="utf-8"))
    raw = _get(GITHUB_API + "?per_page=20")
    data = json.loads(raw.decode("utf-8"))
    if not isinstance(data, list):
        raise ReleaseDebError("GitHub Releases API did not return a list")
    return data


def download_verified(url: str, dest: Path, expected: str) -> None:
    dest.write_bytes(_get(url))
    actual = _sha256(dest)
    if actual != expected:
        dest.unlink(missing_ok=True)
        raise ReleaseDebError(f"SHA256 mismatch for {dest.name}")


def download_release_debs(dest_dir: Path, need_desktop: bool) -> list[Path]:
    arch = host_arch()
    chosen = pick_release_debs(fetch_releases(), arch, need_desktop=need_desktop)
    if not chosen:
        raise ReleaseDebError("no GitHub Release contains the required .deb packages")
    dest_dir.mkdir(parents=True, exist_ok=True)
    sums_path = dest_dir / "checksums.txt"
    sums_path.write_bytes(_get(chosen["urls"][chosen["checksums"]]))
    checksums = parse_checksums(sums_path.read_text(encoding="utf-8", errors="replace"))
    files: list[Path] = []
    names = [chosen["server"]]
    if need_desktop:
        names.append(chosen["desktop"])
    for name in names:
        expected = checksums.get(name)
        if not expected:
            raise ReleaseDebError(f"checksums.txt has no entry for {name}")
        path = dest_dir / name
        download_verified(chosen["urls"][name], path, expected)
        files.append(path)
    return files
