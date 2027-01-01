"""Wizard flow for the graphical netshift installer."""

from __future__ import annotations

import os
import secrets
import subprocess
import sys
import threading
import time
from pathlib import Path

from .backends import TextBackend, choose_backend
from .constants import DESKTOP_LAUNCH, WEB_UI_URL
from .detect import detect_existing, is_debian_family, which
from .helper import DESKTOP_UNAVAILABLE
from .i18n import Translator
from .nogui import announce, has_display, has_terminal
from .progress import ProgressError, progress_path, read_progress_lines


def payload_root() -> Path:
    env = os.environ.get("NETSHIFT_INSTALLER_ROOT")
    if env:
        return Path(env)
    return Path(__file__).resolve().parent.parent


def license_text() -> str:
    for candidate in (
        payload_root() / "LICENSE",
        Path(__file__).resolve().parents[2] / "LICENSE",
    ):
        if candidate.is_file():
            return candidate.read_text(encoding="utf-8")
    return "Apache License 2.0\nhttps://www.apache.org/licenses/LICENSE-2.0"


def helper_path() -> Path:
    return payload_root() / "netshift-install-helper"


def launch_app(edition: str) -> None:
    if edition == "desktop" and which(DESKTOP_LAUNCH):
        subprocess.Popen([DESKTOP_LAUNCH], start_new_session=True)
        return
    opener = which("xdg-open")
    if opener:
        subprocess.Popen([opener, WEB_UI_URL], start_new_session=True)


def run_privileged(action: str, edition: str, progress_token: str, remove_repo: bool = False) -> tuple[int, str]:
    helper = helper_path()
    if not helper.is_file():
        return 1, "missing helper"
    argv = [str(helper), action, "--edition", edition, "--progress-token", progress_token]
    if remove_repo:
        argv.append("--remove-repo")
    env = os.environ.copy()
    env.pop("PYTHONPATH", None)
    if os.geteuid() == 0 or os.environ.get("NETSHIFT_INSTALL_MOCK") == "1":
        proc = subprocess.run(argv, check=False, env=env, capture_output=True, text=True)
        return proc.returncode, (proc.stdout or "") + (proc.stderr or "")
    pkexec = which("pkexec")
    if not pkexec:
        return 127, ""
    proc = subprocess.run([pkexec, *argv], check=False, env=env, capture_output=True, text=True)
    return proc.returncode, (proc.stdout or "") + (proc.stderr or "")


def poll_progress(progress_file: Path, handle, tr: Translator, stop: threading.Event) -> None:
    seen = 0
    mapping = {
        "prepare": tr.t("progress_prepare"),
        "repo": tr.t("progress_repo"),
        "update": tr.t("progress_update"),
        "install": tr.t("progress_install"),
        "service": tr.t("progress_service"),
        "uninstall": tr.t("progress_uninstall"),
        "done": tr.t("finish_title"),
    }
    while not stop.is_set():
        lines = read_progress_lines(progress_file)
        for line in lines[seen:]:
            try:
                import json

                data = json.loads(line)
            except json.JSONDecodeError:
                continue
            message = mapping.get(str(data.get("message")), str(data.get("message") or ""))
            handle.update(int(data.get("percent") or 0), message)
        seen = len(lines)
        time.sleep(0.2)


def run_action(ui, tr: Translator, action: str, edition: str, remove_repo: bool = False) -> bool:
    title = {
        "install": tr.t("progress_title"),
        "repair": tr.t("progress_repair"),
        "upgrade": tr.t("progress_upgrade"),
        "uninstall": tr.t("progress_uninstall"),
    }.get(action, tr.t("progress_title"))
    handle = ui.progress(title, tr.t("progress_prepare"))
    token = secrets.token_hex(16)
    try:
        progress_file = progress_path(token)
    except ProgressError:
        progress_file = Path("/run/netshift-installer") / f"{token}.jsonl"
    stop = threading.Event()
    thread = threading.Thread(target=poll_progress, args=(progress_file, handle, tr, stop), daemon=True)
    thread.start()
    code, output = run_privileged(action, edition, token, remove_repo=remove_repo)
    stop.set()
    thread.join(timeout=1)
    degraded = handle.degraded()
    handle.close()
    if degraded:
        ui.info(tr.t("progress_title"), tr.t("progress_install"))
    if code == 127:
        ui.error(tr.t("error_title"), tr.t("error_no_pkexec"))
        return False
    if code in (126, 127):
        ui.error(tr.t("error_title"), tr.t("error_cancelled"))
        return False
    if code != 0:
        if DESKTOP_UNAVAILABLE in output:
            ui.error(tr.t("error_title"), tr.t("error_desktop_unavailable"))
        else:
            ui.error(tr.t("error_title"), tr.t("error_helper"))
        return False
    return True


def main(argv: list[str] | None = None) -> int:
    import argparse

    parser = argparse.ArgumentParser(prog="netshift-installer")
    parser.add_argument("--lang", default="")
    parser.add_argument("--ui", default="")
    parser.add_argument("--self-test", action="store_true")
    args = parser.parse_args(argv)

    tr = Translator(args.lang or None)
    if args.self_test:
        from .detect import detect_existing as _detect
        from .i18n import LANGS, missing_keys
        from .repo import sources_list_body

        problems = []
        for lang in LANGS:
            problems.extend(f"{lang}:{item}" for item in missing_keys(lang))
        if "signed-by=/usr/share/keyrings/netshift-archive-keyring.gpg" not in sources_list_body():
            problems.append("sources list is missing signed-by")
        _detect()
        if problems:
            print("\n".join(problems))
            return 1
        print("self-test ok")
        return 0

    ui = choose_backend(args.ui or None, rtl=tr.rtl)
    if args.lang:
        ui.skip_language = True

    forced_text = (args.ui or os.environ.get("NETSHIFT_INSTALL_UI") or "").strip().lower() == "text"
    if isinstance(ui, TextBackend) and has_display() and not has_terminal() and not forced_text:
        announce(tr.t("error_title"), tr.t("error_no_gui"))
        return 1

    if not is_debian_family() and os.environ.get("NETSHIFT_INSTALL_MOCK") != "1":
        ui.error(tr.t("error_title"), tr.t("error_not_debian"))
        return 1

    existing = detect_existing()
    action = ui.welcome(tr, existing.present)
    if not action:
        return 0

    if action == "uninstall":
        if not ui.ask(tr.t("uninstall_title"), tr.t("uninstall_confirm")):
            return 0
        if not run_action(ui, tr, "uninstall", existing.edition):
            return 1
        ui.finish(tr, tr.t("finish_uninstall"), offer_launch=False)
        return 0

    accepted = ui.license(tr, license_text())
    if accepted is None:
        return 0
    if accepted is False:
        ui.error(tr.t("license_title"), tr.t("license_required"))
        return 1

    default_edition = existing.edition if existing.present else "desktop"
    edition = ui.edition(tr, default_edition)
    if not edition:
        return 0

    if action not in ("install", "repair", "upgrade"):
        action = "upgrade" if existing.present else "install"
    if existing.present and action == "install":
        action = "upgrade"

    ui.info(tr.t("progress_title"), tr.t("password_hint"))
    if not run_action(ui, tr, action, edition):
        return 1

    finish_text = tr.t("finish_install")
    if edition == "desktop":
        finish_text += "\n" + tr.t("finish_desktop_hint")
    else:
        finish_text += "\n" + tr.t("finish_server_hint")
    launch = ui.finish(tr, finish_text, offer_launch=True)
    if launch:
        launch_app(edition)
    return 0
