"""Privileged install, repair, upgrade, and uninstall operations."""

from __future__ import annotations

import json
import os
import shutil
import subprocess
import tempfile
import urllib.request
from pathlib import Path

from .constants import (
    APT_KEY_ASCII_URL,
    APT_KEY_FINGERPRINT,
    APT_KEY_URL,
    PACKAGE_DESKTOP,
    PACKAGE_SERVER,
    SERVICE_NAME,
)
from .detect import connectivity_ok, default_route_snapshot, dpkg_installed
from .repo import (
    fingerprints_match,
    key_file_fingerprints,
    remove_repo_files,
    repo_already_configured,
    write_repo_files,
)

PROGRESS_ENV = "NETSHIFT_INSTALL_PROGRESS"


class HelperError(RuntimeError):
    pass


def _mock() -> bool:
    return os.environ.get("NETSHIFT_INSTALL_MOCK", "") == "1"


def _progress_path() -> Path | None:
    raw = os.environ.get(PROGRESS_ENV, "")
    return Path(raw) if raw else None


def report(percent: int, message: str) -> None:
    path = _progress_path()
    payload = {"percent": max(0, min(100, percent)), "message": message}
    line = json.dumps(payload, ensure_ascii=False)
    print(line, flush=True)
    if path is not None:
        path.parent.mkdir(parents=True, exist_ok=True)
        with path.open("a", encoding="utf-8") as fh:
            fh.write(line + "\n")


def run(argv: list[str], env: dict[str, str] | None = None) -> subprocess.CompletedProcess[str]:
    merged = os.environ.copy()
    if env:
        merged.update(env)
    return subprocess.run(argv, check=False, capture_output=True, text=True, env=merged)


def need_root() -> None:
    if _mock():
        return
    if os.geteuid() != 0:
        raise HelperError("the install helper must run as root")


def apt_env() -> dict[str, str]:
    return {
        "DEBIAN_FRONTEND": "noninteractive",
        "APT_LISTCHANGES_FRONTEND": "none",
        "NEEDRESTART_MODE": "l",
    }


def download(url: str, dest: Path) -> None:
    override = os.environ.get("NETSHIFT_INSTALL_KEY_FILE")
    key_urls = {
        APT_KEY_URL,
        APT_KEY_ASCII_URL,
        os.environ.get("NETSHIFT_KEY_URL", ""),
        os.environ.get("NETSHIFT_KEY_ASCII_URL", ""),
    }
    if override and url in key_urls:
        dest.write_bytes(Path(override).read_bytes())
        return
    req = urllib.request.Request(url, headers={"User-Agent": "netshift-installer"})
    with urllib.request.urlopen(req, timeout=60) as resp:
        dest.write_bytes(resp.read())


def ensure_download_tools() -> None:
    if _mock():
        return
    need = []
    if not shutil.which("gpg"):
        need.append("gnupg")
    if not Path("/etc/ssl/certs/ca-certificates.crt").exists():
        need.append("ca-certificates")
    if need:
        proc = run(["apt-get", "install", "-y", *need], env=apt_env())
        if proc.returncode != 0:
            raise HelperError(proc.stderr.strip() or "could not install download tools")


def install_repo() -> None:
    report(10, "repo")
    if _mock():
        key_file = os.environ.get("NETSHIFT_INSTALL_KEY_FILE")
        key_bytes = Path(key_file).read_bytes() if key_file else b"mock-key"
        write_repo_files(key_bytes)
        return

    ensure_download_tools()
    with tempfile.TemporaryDirectory(prefix="netshift-key-") as tmp:
        key_path = Path(tmp) / "netshift-archive-keyring.gpg"
        key_url = os.environ.get("NETSHIFT_KEY_URL", APT_KEY_URL)
        try:
            download(key_url, key_path)
        except Exception:
            ascii_path = Path(tmp) / "gpg.key"
            download(os.environ.get("NETSHIFT_KEY_ASCII_URL", APT_KEY_ASCII_URL), ascii_path)
            proc = run(["gpg", "--batch", "--yes", "--dearmor", "-o", str(key_path), str(ascii_path)])
            if proc.returncode != 0:
                raise HelperError("could not decode the netshift APT key")
        fingerprints = key_file_fingerprints(key_path)
        if not any(fingerprints_match(fp, APT_KEY_FINGERPRINT) for fp in fingerprints):
            raise HelperError("APT key fingerprint mismatch")
        write_repo_files(key_path.read_bytes())


def apt_update() -> None:
    report(30, "update")
    if _mock():
        return
    proc = run(["apt-get", "update"], env=apt_env())
    if proc.returncode != 0:
        raise HelperError(proc.stderr.strip() or "apt-get update failed")


def packages_for(edition: str) -> list[str]:
    if edition == "desktop":
        return [PACKAGE_DESKTOP]
    return [PACKAGE_SERVER]


def apt_install(packages: list[str], reinstall: bool = False) -> None:
    report(55, "install")
    if _mock():
        log = Path(os.environ.get("NETSHIFT_INSTALL_ROOT", "/tmp")) / "mock-apt.log"
        log.parent.mkdir(parents=True, exist_ok=True)
        with log.open("a", encoding="utf-8") as fh:
            fh.write(("reinstall " if reinstall else "install ") + " ".join(packages) + "\n")
        return
    argv = ["apt-get", "install", "-y"]
    if reinstall:
        argv.append("--reinstall")
    argv.extend(packages)
    proc = run(argv, env=apt_env())
    if proc.returncode != 0:
        raise HelperError(proc.stderr.strip() or "apt-get install failed")


def apt_remove(packages: list[str]) -> None:
    report(55, "uninstall")
    present = [pkg for pkg in packages if _mock() or dpkg_installed(pkg)]
    if not present:
        return
    if _mock():
        log = Path(os.environ.get("NETSHIFT_INSTALL_ROOT", "/tmp")) / "mock-apt.log"
        with log.open("a", encoding="utf-8") as fh:
            fh.write("remove " + " ".join(present) + "\n")
        return
    proc = run(["apt-get", "remove", "-y", *present], env=apt_env())
    if proc.returncode != 0:
        raise HelperError(proc.stderr.strip() or "apt-get remove failed")


def apply_desktop_defaults() -> None:
    helper = Path("/usr/libexec/netshift/apply-desktop-defaults")
    if helper.is_file() and os.access(helper, os.X_OK) and not _mock():
        run([str(helper)])


def enable_service() -> None:
    report(80, "service")
    if _mock():
        return
    if not shutil.which("systemctl") or not Path("/run/systemd/system").exists():
        return
    run(["systemctl", "daemon-reload"])
    run(["systemctl", "enable", SERVICE_NAME])
    active = run(["systemctl", "is-active", "--quiet", SERVICE_NAME])
    if active.returncode != 0:
        start = run(["systemctl", "start", SERVICE_NAME])
        if start.returncode != 0:
            raise HelperError(start.stderr.strip() or "could not start netshift.service")


def add_installing_user_to_group() -> None:
    if _mock():
        return
    uid = os.environ.get("PKEXEC_UID") or ""
    user = ""
    if uid.isdigit():
        proc = run(["getent", "passwd", uid])
        if proc.returncode == 0 and proc.stdout:
            user = proc.stdout.split(":", 1)[0]
    if not user:
        sudo_user = os.environ.get("SUDO_USER", "")
        if sudo_user and sudo_user != "root":
            user = sudo_user
    if user and shutil.which("usermod"):
        run(["usermod", "-aG", "netshift", user])


def assert_route_preserved(before: str) -> None:
    after = default_route_snapshot()
    if before and not after:
        raise HelperError("default route disappeared during install")
    if not _mock() and before and not connectivity_ok():
        raise HelperError("network connectivity was lost during install")


def install(edition: str, reinstall: bool = False) -> None:
    need_root()
    before = default_route_snapshot()
    report(5, "prepare")
    install_repo()
    apt_update()
    apt_install(packages_for(edition), reinstall=reinstall)
    if edition == "desktop":
        apply_desktop_defaults()
        add_installing_user_to_group()
    enable_service()
    assert_route_preserved(before)
    report(100, "done")


def repair(edition: str) -> None:
    install(edition, reinstall=True)


def upgrade(edition: str) -> None:
    need_root()
    before = default_route_snapshot()
    report(5, "prepare")
    if not repo_already_configured():
        install_repo()
    apt_update()
    apt_install(packages_for(edition), reinstall=False)
    if edition == "desktop":
        apply_desktop_defaults()
        add_installing_user_to_group()
    enable_service()
    assert_route_preserved(before)
    report(100, "done")


def uninstall(remove_repo: bool = False) -> None:
    need_root()
    before = default_route_snapshot()
    report(10, "uninstall")
    apt_remove([PACKAGE_DESKTOP, PACKAGE_SERVER])
    if remove_repo:
        remove_repo_files()
    if not _mock() and shutil.which("systemctl") and Path("/run/systemd/system").exists():
        run(["systemctl", "daemon-reload"])
    assert_route_preserved(before)
    report(100, "done")


def main(argv: list[str] | None = None) -> int:
    import argparse

    parser = argparse.ArgumentParser(prog="netshift-install-helper")
    parser.add_argument("action", choices=("install", "repair", "upgrade", "uninstall", "detect"))
    parser.add_argument("--edition", choices=("desktop", "server"), default="desktop")
    parser.add_argument("--remove-repo", action="store_true")
    parser.add_argument("--progress-file", default="")
    args = parser.parse_args(argv)
    if args.progress_file:
        os.environ[PROGRESS_ENV] = args.progress_file
    try:
        if args.action == "detect":
            from .detect import detect_existing

            info = detect_existing()
            print(json.dumps(info.__dict__, ensure_ascii=False))
            return 0
        if args.action == "install":
            install(args.edition)
        elif args.action == "repair":
            repair(args.edition)
        elif args.action == "upgrade":
            upgrade(args.edition)
        else:
            uninstall(remove_repo=args.remove_repo)
    except HelperError as exc:
        report(100, f"error:{exc}")
        print(str(exc), flush=True)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
