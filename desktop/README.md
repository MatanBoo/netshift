# netshift desktop

Native Qt/PySide6 client for the local `netshift` daemon. Debian 13 first; the UI layer is portable for a later Windows build.

```bash
sudo apt install python3 python3-pyside6.qtwidgets python3-pyside6.qtsvg
PYTHONPATH=desktop python3 -m netshift_desktop --demo
```

Unit tests:

```bash
QT_QPA_PLATFORM=offscreen PYTHONPATH=desktop python3 -m unittest discover -s desktop/tests -v
```

The Debian package depends on `netshift`, ships a polkit helper for **Install / Start service**, and applies laptop-friendly daemon defaults.

Debian package (from this directory, with the parent repo present so Web UI language packs can be installed):

```bash
dpkg-buildpackage -us -uc -b
```
