"""Wizard backends: kdialog, zenity, GTK, then a terminal fallback."""

from __future__ import annotations

import os
import shutil
import subprocess
import sys
from typing import Protocol

from .desktop_bus import call_progress, find_qdbus, which as bus_which
from .detect import desktop_environment, which
from .i18n import Translator, language_choices


class WizardBackend(Protocol):
    name: str

    def info(self, title: str, text: str) -> bool: ...
    def error(self, title: str, text: str) -> None: ...
    def ask(self, title: str, text: str) -> bool: ...
    def choose_language(self, title: str, current: str) -> str | None: ...
    def welcome(self, tr: Translator, existing: bool) -> str | None: ...
    def license(self, tr: Translator, text: str) -> bool | None: ...
    def edition(self, tr: Translator, default: str) -> str | None: ...
    def finish(self, tr: Translator, text: str, offer_launch: bool) -> bool: ...
    def progress(self, title: str, text: str) -> "ProgressHandle": ...


class ProgressHandle:
    def update(self, percent: int, text: str) -> None:
        raise NotImplementedError

    def close(self) -> None:
        raise NotImplementedError

    def degraded(self) -> bool:
        return False


def _run(argv: list[str], input_text: str | None = None) -> subprocess.CompletedProcess[str]:
    return subprocess.run(argv, check=False, capture_output=True, text=True, input=input_text)


class TextProgress(ProgressHandle):
    def update(self, percent: int, text: str) -> None:
        print(f"[{percent:3d}%] {text}", flush=True)

    def close(self) -> None:
        return


class TextBackend:
    name = "text"
    skip_language = True

    def info(self, title: str, text: str) -> bool:
        print(f"{title}\n{text}")
        return True

    def error(self, title: str, text: str) -> None:
        print(f"{title}: {text}", file=sys.stderr)

    def ask(self, title: str, text: str) -> bool:
        print(f"{title}\n{text}")
        answer = sys.stdin.readline().strip().lower()
        return answer in ("", "y", "yes")

    def choose_language(self, title: str, current: str) -> str | None:
        return current

    def welcome(self, tr: Translator, existing: bool) -> str | None:
        print(tr.t("welcome_title"))
        print(tr.t("welcome_body"))
        if existing:
            print(tr.t("existing_body"))
            print("repair / upgrade / uninstall / cancel")
            answer = sys.stdin.readline().strip().lower() or "upgrade"
        else:
            print("install / uninstall / cancel")
            answer = sys.stdin.readline().strip().lower() or "install"
        if answer in ("cancel", "c", "q"):
            return None
        return answer

    def license(self, tr: Translator, text: str) -> bool | None:
        print(tr.t("license_title"))
        print(text[:400])
        print(tr.t("license_accept") + " [Y/n]")
        answer = sys.stdin.readline().strip().lower()
        if answer in ("c", "cancel", "q"):
            return None
        return answer in ("", "y", "yes")

    def edition(self, tr: Translator, default: str) -> str | None:
        print(tr.t("edition_title"))
        print(f"desktop / server [{default}]")
        answer = sys.stdin.readline().strip().lower() or default
        if answer in ("cancel", "c"):
            return None
        return "server" if answer.startswith("s") else "desktop"

    def finish(self, tr: Translator, text: str, offer_launch: bool) -> bool:
        print(tr.t("finish_title"))
        print(text)
        return offer_launch

    def progress(self, title: str, text: str) -> ProgressHandle:
        print(title)
        print(text)
        return TextProgress()


class ZenityProgress(ProgressHandle):
    def __init__(self, proc: subprocess.Popen[str]) -> None:
        self.proc = proc

    def update(self, percent: int, text: str) -> None:
        if self.proc.stdin:
            try:
                self.proc.stdin.write(f"{percent}\n# {text}\n")
                self.proc.stdin.flush()
            except BrokenPipeError:
                return

    def close(self) -> None:
        if self.proc.stdin:
            try:
                self.proc.stdin.close()
            except BrokenPipeError:
                pass
        self.proc.wait(timeout=5)


class ZenityBackend:
    name = "zenity"

    def __init__(self, rtl: bool = False) -> None:
        self.rtl = rtl
        self.bin = which("zenity") or "zenity"
        self.skip_language = False

    def _base(self) -> list[str]:
        # Ubuntu/Debian zenity builds reject --rtl. Hebrew and Arabic still
        # show translated strings; the GTK backend applies widget direction.
        return [self.bin]

    def info(self, title: str, text: str) -> bool:
        proc = _run(self._base() + ["--info", f"--title={title}", f"--text={text}", "--width=480"])
        return proc.returncode == 0

    def error(self, title: str, text: str) -> None:
        _run(self._base() + ["--error", f"--title={title}", f"--text={text}", "--width=480"])

    def ask(self, title: str, text: str) -> bool:
        proc = _run(self._base() + ["--question", f"--title={title}", f"--text={text}", "--width=480"])
        return proc.returncode == 0

    def choose_language(self, title: str, current: str) -> str | None:
        labels = Translator(current)
        argv = self._base() + [
            "--list",
            "--radiolist",
            f"--title={title}",
            f"--text={labels.t('language')}",
            "--column=",
            "--column=id",
            "--column=Language",
            "--hide-column=2",
            "--print-column=2",
            f"--ok-label={labels.t('next')}",
            f"--cancel-label={labels.t('cancel')}",
            "--width=420",
            "--height=360",
        ]
        for code, name in language_choices():
            argv.extend(["TRUE" if code == current else "FALSE", code, name])
        proc = _run(argv)
        if proc.returncode != 0:
            return None
        return (proc.stdout or current).strip() or current

    def welcome(self, tr: Translator, existing: bool) -> str | None:
        self.rtl = tr.rtl
        if not self.skip_language:
            lang = self.choose_language(tr.t("app_title"), tr.lang)
            if lang is None:
                return None
            if lang != tr.lang:
                tr.set_lang(lang)
                self.rtl = tr.rtl
        if existing:
            argv = self._base() + [
                "--list",
                "--radiolist",
                f"--title={tr.t('existing_title')}",
                f"--text={tr.t('existing_body')}",
                "--column=",
                "--column=id",
                "--column=",
                "--hide-column=2",
                "--print-column=2",
                f"--ok-label={tr.t('next')}",
                f"--cancel-label={tr.t('cancel')}",
                "--width=560",
                "--height=320",
                "TRUE",
                "upgrade",
                tr.t("action_upgrade"),
                "FALSE",
                "repair",
                tr.t("action_repair"),
                "FALSE",
                "uninstall",
                tr.t("action_uninstall"),
            ]
        else:
            argv = self._base() + [
                "--list",
                "--radiolist",
                f"--title={tr.t('welcome_title')}",
                f"--text={tr.t('welcome_body')}",
                "--column=",
                "--column=id",
                "--column=",
                "--hide-column=2",
                "--print-column=2",
                f"--ok-label={tr.t('next')}",
                f"--cancel-label={tr.t('cancel')}",
                "--width=560",
                "--height=300",
                "TRUE",
                "install",
                tr.t("action_install"),
                "FALSE",
                "uninstall",
                tr.t("action_uninstall"),
            ]
        proc = _run(argv)
        if proc.returncode != 0:
            return None
        return (proc.stdout or "").strip() or ("upgrade" if existing else "install")

    def license(self, tr: Translator, text: str) -> bool | None:
        self.rtl = tr.rtl
        proc = subprocess.run(
            self._base()
            + [
                "--text-info",
                f"--title={tr.t('license_title')}",
                "--width=640",
                "--height=420",
                "--checkbox",
                tr.t("license_accept"),
                "--ok-label",
                tr.t("next"),
                "--cancel-label",
                tr.t("cancel"),
            ],
            check=False,
            capture_output=True,
            text=True,
            input=text,
        )
        if proc.returncode != 0:
            return None
        return True

    def edition(self, tr: Translator, default: str) -> str | None:
        self.rtl = tr.rtl
        proc = _run(
            self._base()
            + [
                "--list",
                "--radiolist",
                f"--title={tr.t('edition_title')}",
                f"--text={tr.t('edition_desktop')}: {tr.t('edition_desktop_desc')}\n{tr.t('edition_server')}: {tr.t('edition_server_desc')}",
                "--column=",
                "--column=id",
                "--column=",
                "--hide-column=2",
                "--print-column=2",
                f"--ok-label={tr.t('next')}",
                f"--cancel-label={tr.t('cancel')}",
                "--width=640",
                "--height=320",
                "TRUE" if default == "desktop" else "FALSE",
                "desktop",
                tr.t("edition_desktop"),
                "TRUE" if default == "server" else "FALSE",
                "server",
                tr.t("edition_server"),
            ]
        )
        if proc.returncode != 0:
            return None
        value = (proc.stdout or default).strip()
        return "server" if value == "server" else "desktop"

    def finish(self, tr: Translator, text: str, offer_launch: bool) -> bool:
        self.rtl = tr.rtl
        if offer_launch:
            return self.ask(tr.t("finish_title"), text + "\n\n" + tr.t("launch_app") + "?")
        self.info(tr.t("finish_title"), text)
        return False

    def progress(self, title: str, text: str) -> ProgressHandle:
        proc = subprocess.Popen(
            self._base()
            + [
                "--progress",
                f"--title={title}",
                f"--text={text}",
                "--percentage=0",
                "--auto-close",
                "--no-cancel",
                "--width=480",
            ],
            stdin=subprocess.PIPE,
            text=True,
        )
        return ZenityProgress(proc)


class KDialogProgress(ProgressHandle):
    def __init__(self, dbus_ref: str) -> None:
        self.dbus_ref = dbus_ref
        self._degraded = not bool(find_qdbus() or bus_which("gdbus"))
        self._last_text = ""

    def _call(self, method: str, *args: str) -> None:
        if not self.dbus_ref:
            self._degraded = True
            return
        try:
            ok = call_progress(self.dbus_ref, method, *args)
        except (FileNotFoundError, OSError):
            ok = False
        if not ok:
            self._degraded = True

    def update(self, percent: int, text: str) -> None:
        self._last_text = text
        self._call("setProgress", str(percent))
        self._call("setLabelText", text)

    def close(self) -> None:
        self._call("close")

    def degraded(self) -> bool:
        return self._degraded


class KDialogBackend:
    name = "kdialog"

    def __init__(self) -> None:
        self.bin = which("kdialog") or "kdialog"
        self.skip_language = False

    def info(self, title: str, text: str) -> bool:
        proc = _run([self.bin, "--title", title, "--msgbox", text])
        return proc.returncode == 0

    def error(self, title: str, text: str) -> None:
        _run([self.bin, "--title", title, "--error", text])

    def ask(self, title: str, text: str) -> bool:
        proc = _run([self.bin, "--title", title, "--yesno", text])
        return proc.returncode == 0

    def choose_language(self, title: str, current: str) -> str | None:
        argv = [self.bin, "--title", title, "--menu", "Language / שפה"]
        for code, name in language_choices():
            argv.extend([code, name])
        proc = _run(argv)
        if proc.returncode != 0:
            return None
        return (proc.stdout or current).strip() or current

    def welcome(self, tr: Translator, existing: bool) -> str | None:
        if not self.skip_language:
            lang = self.choose_language(tr.t("app_title"), tr.lang)
            if lang is None:
                return None
            if lang != tr.lang:
                tr.set_lang(lang)
        if existing:
            proc = _run(
                [
                    self.bin,
                    "--title",
                    tr.t("existing_title"),
                    "--menu",
                    tr.t("existing_body"),
                    "upgrade",
                    tr.t("action_upgrade"),
                    "repair",
                    tr.t("action_repair"),
                    "uninstall",
                    tr.t("action_uninstall"),
                ]
            )
        else:
            self.info(tr.t("welcome_title"), tr.t("welcome_body"))
            proc = _run(
                [
                    self.bin,
                    "--title",
                    tr.t("welcome_title"),
                    "--menu",
                    tr.t("welcome_body"),
                    "install",
                    tr.t("action_install"),
                    "uninstall",
                    tr.t("action_uninstall"),
                ]
            )
        if proc.returncode != 0:
            return None
        return (proc.stdout or "").strip() or ("upgrade" if existing else "install")

    def license(self, tr: Translator, text: str) -> bool | None:
        proc = subprocess.run(
            [self.bin, "--title", tr.t("license_title"), "--textbox", "-", "640", "420"],
            check=False,
            capture_output=True,
            text=True,
            input=text,
        )
        if proc.returncode != 0:
            return None
        if not self.ask(tr.t("license_title"), tr.t("license_accept")):
            return False
        return True

    def edition(self, tr: Translator, default: str) -> str | None:
        proc = _run(
            [
                self.bin,
                "--title",
                tr.t("edition_title"),
                "--radiolist",
                f"{tr.t('edition_desktop')}: {tr.t('edition_desktop_desc')}\n{tr.t('edition_server')}: {tr.t('edition_server_desc')}",
                "desktop",
                tr.t("edition_desktop"),
                "on" if default == "desktop" else "off",
                "server",
                tr.t("edition_server"),
                "on" if default == "server" else "off",
            ]
        )
        if proc.returncode != 0:
            return None
        value = (proc.stdout or default).strip()
        return "server" if value == "server" else "desktop"

    def finish(self, tr: Translator, text: str, offer_launch: bool) -> bool:
        if offer_launch:
            return self.ask(tr.t("finish_title"), text + "\n\n" + tr.t("launch_app") + "?")
        self.info(tr.t("finish_title"), text)
        return False

    def progress(self, title: str, text: str) -> ProgressHandle:
        proc = _run([self.bin, "--title", title, "--progressbar", text, "100"])
        return KDialogProgress((proc.stdout or "").strip())


class GtkProgress(ProgressHandle):
    def __init__(self, dialog, bar, label) -> None:
        self.dialog = dialog
        self.bar = bar
        self.label = label

    def update(self, percent: int, text: str) -> None:
        from gi.repository import GLib

        def _apply() -> bool:
            self.bar.set_fraction(max(0.0, min(1.0, percent / 100.0)))
            self.label.set_text(text)
            return False

        GLib.idle_add(_apply)
        while Gtk_events_pending():
            Gtk_main_iteration()

    def close(self) -> None:
        self.dialog.destroy()
        while Gtk_events_pending():
            Gtk_main_iteration()


def Gtk_events_pending() -> bool:
    from gi.repository import Gtk

    return bool(Gtk.events_pending())


def Gtk_main_iteration() -> None:
    from gi.repository import Gtk

    Gtk.main_iteration_do(False)


class GtkBackend:
    name = "gtk"

    def __init__(self, rtl: bool = False) -> None:
        import gi

        gi.require_version("Gtk", "3.0")
        from gi.repository import Gtk

        self.Gtk = Gtk
        self.rtl = rtl
        self.skip_language = False
        if not Gtk.init_check()[0]:
            raise RuntimeError("GTK could not open a display")

    def _direction(self) -> None:
        Gtk = self.Gtk
        Gtk.Widget.set_default_direction(Gtk.TextDirection.RTL if self.rtl else Gtk.TextDirection.LTR)

    def info(self, title: str, text: str) -> bool:
        self._direction()
        dialog = self.Gtk.MessageDialog(
            message_type=self.Gtk.MessageType.INFO,
            buttons=self.Gtk.ButtonsType.OK,
            text=title,
        )
        dialog.format_secondary_text(text)
        dialog.run()
        dialog.destroy()
        return True

    def error(self, title: str, text: str) -> None:
        self._direction()
        dialog = self.Gtk.MessageDialog(
            message_type=self.Gtk.MessageType.ERROR,
            buttons=self.Gtk.ButtonsType.OK,
            text=title,
        )
        dialog.format_secondary_text(text)
        dialog.run()
        dialog.destroy()

    def ask(self, title: str, text: str) -> bool:
        self._direction()
        dialog = self.Gtk.MessageDialog(
            message_type=self.Gtk.MessageType.QUESTION,
            buttons=self.Gtk.ButtonsType.YES_NO,
            text=title,
        )
        dialog.format_secondary_text(text)
        response = dialog.run()
        dialog.destroy()
        return response == self.Gtk.ResponseType.YES

    def choose_language(self, title: str, current: str) -> str | None:
        self._direction()
        labels = Translator(current)
        dialog = self.Gtk.Dialog(title=title)
        dialog.add_button(labels.t("cancel"), self.Gtk.ResponseType.CANCEL)
        dialog.add_button(labels.t("next"), self.Gtk.ResponseType.OK)
        combo = self.Gtk.ComboBoxText()
        active = 0
        for index, (code, name) in enumerate(language_choices()):
            combo.append(code, name)
            if code == current:
                active = index
        combo.set_active(active)
        dialog.get_content_area().add(combo)
        dialog.show_all()
        response = dialog.run()
        value = combo.get_active_id() or current
        dialog.destroy()
        if response != self.Gtk.ResponseType.OK:
            return None
        return value

    def welcome(self, tr: Translator, existing: bool) -> str | None:
        if not self.skip_language:
            lang = self.choose_language(tr.t("app_title"), tr.lang)
            if lang is None:
                return None
            if lang != tr.lang:
                tr.set_lang(lang)
        self.rtl = tr.rtl
        self._direction()
        dialog = self.Gtk.Dialog(title=tr.t("existing_title") if existing else tr.t("welcome_title"))
        dialog.set_default_size(520, 220)
        dialog.add_button(tr.t("cancel"), self.Gtk.ResponseType.CANCEL)
        dialog.add_button(tr.t("next"), self.Gtk.ResponseType.OK)
        box = dialog.get_content_area()
        label = self.Gtk.Label(label=tr.t("existing_body") if existing else tr.t("welcome_body"))
        label.set_line_wrap(True)
        label.set_xalign(1.0 if tr.rtl else 0.0)
        box.add(label)
        actions = (
            [("upgrade", tr.t("action_upgrade")), ("repair", tr.t("action_repair")), ("uninstall", tr.t("action_uninstall"))]
            if existing
            else [("install", tr.t("action_install")), ("uninstall", tr.t("action_uninstall"))]
        )
        group = None
        buttons = []
        for index, (value, caption) in enumerate(actions):
            btn = self.Gtk.RadioButton.new_with_label_from_widget(group, caption)
            if group is None:
                group = btn
            btn.action_value = value  # type: ignore[attr-defined]
            if index == 0:
                btn.set_active(True)
            box.add(btn)
            buttons.append(btn)
        dialog.show_all()
        response = dialog.run()
        chosen = next((btn.action_value for btn in buttons if btn.get_active()), actions[0][0])
        dialog.destroy()
        if response != self.Gtk.ResponseType.OK:
            return None
        return chosen

    def license(self, tr: Translator, text: str) -> bool | None:
        self.rtl = tr.rtl
        self._direction()
        dialog = self.Gtk.Dialog(title=tr.t("license_title"))
        dialog.set_default_size(640, 440)
        dialog.add_button(tr.t("cancel"), self.Gtk.ResponseType.CANCEL)
        dialog.add_button(tr.t("next"), self.Gtk.ResponseType.OK)
        box = dialog.get_content_area()
        scrolled = self.Gtk.ScrolledWindow()
        scrolled.set_policy(self.Gtk.PolicyType.AUTOMATIC, self.Gtk.PolicyType.AUTOMATIC)
        view = self.Gtk.TextView()
        view.set_editable(False)
        view.set_wrap_mode(self.Gtk.WrapMode.WORD)
        view.get_buffer().set_text(text)
        scrolled.add(view)
        box.pack_start(scrolled, True, True, 0)
        check = self.Gtk.CheckButton(label=tr.t("license_accept"))
        box.add(check)
        dialog.show_all()
        while True:
            response = dialog.run()
            if response != self.Gtk.ResponseType.OK:
                dialog.destroy()
                return None
            if check.get_active():
                dialog.destroy()
                return True
            self.error(tr.t("license_title"), tr.t("license_required"))

    def edition(self, tr: Translator, default: str) -> str | None:
        self.rtl = tr.rtl
        self._direction()
        dialog = self.Gtk.Dialog(title=tr.t("edition_title"))
        dialog.set_default_size(540, 260)
        dialog.add_button(tr.t("cancel"), self.Gtk.ResponseType.CANCEL)
        dialog.add_button(tr.t("next"), self.Gtk.ResponseType.OK)
        box = dialog.get_content_area()
        desktop = self.Gtk.RadioButton.new_with_label(None, f"{tr.t('edition_desktop')}\n{tr.t('edition_desktop_desc')}")
        server = self.Gtk.RadioButton.new_with_label_from_widget(desktop, f"{tr.t('edition_server')}\n{tr.t('edition_server_desc')}")
        if default == "server":
            server.set_active(True)
        box.add(desktop)
        box.add(server)
        dialog.show_all()
        response = dialog.run()
        chosen = "server" if server.get_active() else "desktop"
        dialog.destroy()
        if response != self.Gtk.ResponseType.OK:
            return None
        return chosen

    def finish(self, tr: Translator, text: str, offer_launch: bool) -> bool:
        self.rtl = tr.rtl
        self._direction()
        dialog = self.Gtk.Dialog(title=tr.t("finish_title"))
        dialog.add_button(tr.t("finish"), self.Gtk.ResponseType.OK)
        box = dialog.get_content_area()
        label = self.Gtk.Label(label=text)
        label.set_line_wrap(True)
        box.add(label)
        check = None
        if offer_launch:
            check = self.Gtk.CheckButton(label=tr.t("launch_app"))
            check.set_active(True)
            box.add(check)
        dialog.show_all()
        dialog.run()
        launch = bool(check.get_active()) if check is not None else False
        dialog.destroy()
        return launch

    def progress(self, title: str, text: str) -> ProgressHandle:
        self._direction()
        dialog = self.Gtk.Dialog(title=title)
        dialog.set_default_size(420, 120)
        box = dialog.get_content_area()
        label = self.Gtk.Label(label=text)
        bar = self.Gtk.ProgressBar()
        box.add(label)
        box.add(bar)
        dialog.show_all()
        return GtkProgress(dialog, bar, label)


def gtk_available() -> bool:
    if not os.environ.get("DISPLAY") and not os.environ.get("WAYLAND_DISPLAY"):
        return False
    try:
        import gi

        gi.require_version("Gtk", "3.0")
        from gi.repository import Gtk  # noqa: F401
    except (ImportError, ValueError):
        return False
    return True


def choose_backend(prefer: str | None = None, rtl: bool = False) -> WizardBackend:
    forced = (prefer or os.environ.get("NETSHIFT_INSTALL_UI") or "").strip().lower()
    display = bool(os.environ.get("DISPLAY") or os.environ.get("WAYLAND_DISPLAY"))
    if forced == "text" or not display:
        return TextBackend()
    desktop = desktop_environment()
    order: list[str]
    if forced in {"zenity", "kdialog", "gtk", "text"}:
        order = [forced]
    elif rtl and gtk_available():
        # GTK can mirror the wizard for Hebrew and Arabic.
        order = ["gtk", "kdialog" if desktop == "kde" else "zenity", "zenity", "kdialog", "text"]
    elif desktop == "kde":
        order = ["kdialog", "zenity", "gtk", "text"]
    else:
        order = ["zenity", "kdialog", "gtk", "text"]
    for name in order:
        if name == "kdialog" and which("kdialog"):
            return KDialogBackend()
        if name == "zenity" and which("zenity"):
            return ZenityBackend(rtl=rtl)
        if name == "gtk" and gtk_available():
            try:
                return GtkBackend(rtl=rtl)
            except Exception:
                continue
        if name == "text":
            return TextBackend()
    return TextBackend()
