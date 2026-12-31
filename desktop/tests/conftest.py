from __future__ import annotations

import os
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
os.environ.setdefault("NETSHIFT_WEB_I18N", str(ROOT.parent / "internal" / "web" / "static" / "i18n"))
os.environ.setdefault("NETSHIFT_DESKTOP_I18N", str(ROOT / "netshift_desktop" / "i18n"))
