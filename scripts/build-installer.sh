#!/bin/sh
# Build a single self-contained graphical installer for Debian/Ubuntu desktops.
#
#   sh scripts/build-installer.sh [output-dir]
#
# Writes netshift-installer.run. The target machine does not need makeself.

set -eu

ROOT=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
OUT_DIR=${1:-"$ROOT/dist"}
STAGE=$(mktemp -d)
trap 'rm -rf "$STAGE"' EXIT

mkdir -p "$OUT_DIR" "$STAGE/payload/netshift_installer/i18n"

cp -a "$ROOT/installer/netshift_installer/." "$STAGE/payload/netshift_installer/"
find "$STAGE/payload" -name '__pycache__' -type d -prune -exec rm -rf {} +
find "$STAGE/payload" -name '*.pyc' -delete
cp "$ROOT/installer/netshift-installer" "$STAGE/payload/netshift-installer"
cp "$ROOT/installer/netshift-install-helper" "$STAGE/payload/netshift-install-helper"
cp "$ROOT/installer/run_gui.py" "$STAGE/payload/run_gui.py"
cp "$ROOT/installer/run_helper.py" "$STAGE/payload/run_helper.py"
cp "$ROOT/LICENSE" "$STAGE/payload/LICENSE"
chmod 0755 "$STAGE/payload/netshift-installer" "$STAGE/payload/netshift-install-helper" \
	"$STAGE/payload/run_gui.py" "$STAGE/payload/run_helper.py"

ARCHIVE="$STAGE/payload.tar.gz"
tar -C "$STAGE/payload" -czf "$ARCHIVE" .

RUN="$OUT_DIR/netshift-installer.run"
{
	cat <<'EOF'
#!/bin/sh
# netshift graphical installer for Debian and Ubuntu desktops.
# Double-click this file, then follow Next, Next, Finish.
set -eu

if ! command -v python3 >/dev/null 2>&1; then
	if command -v zenity >/dev/null 2>&1; then
		zenity --error --text="python3 is required to run netshift Setup."
	elif command -v kdialog >/dev/null 2>&1; then
		kdialog --error "python3 is required to run netshift Setup."
	elif command -v notify-send >/dev/null 2>&1; then
		notify-send "netshift Setup" "python3 is required to run netshift Setup."
	elif command -v xmessage >/dev/null 2>&1; then
		xmessage -center "python3 is required to run netshift Setup."
	else
		echo "netshift installer: python3 is required" >&2
	fi
	exit 1
fi

TMPDIR_ROOT=${TMPDIR:-/tmp}
WORKDIR=$(mktemp -d "$TMPDIR_ROOT/netshift-installer.XXXXXX")
cleanup() {
	rm -rf "$WORKDIR"
}
trap cleanup EXIT INT HUP TERM

ARCHIVE_LINE=$(awk '/^__NETSHIFT_ARCHIVE__/ { print NR + 1; exit 0 }' "$0")
tail -n +"$ARCHIVE_LINE" "$0" | tar -xz -C "$WORKDIR"
chmod 0755 "$WORKDIR/netshift-installer" "$WORKDIR/netshift-install-helper" \
	"$WORKDIR/run_gui.py" "$WORKDIR/run_helper.py"

# Keep the extracted payload available to pkexec after this wrapper continues.
export NETSHIFT_INSTALLER_ROOT="$WORKDIR"

# Re-extract into a directory that survives until the wizard exits. The trap
# above would delete WORKDIR too early if we exec, so run the wizard as a child.
"$WORKDIR/netshift-installer" "$@"
status=$?
exit "$status"

__NETSHIFT_ARCHIVE__
EOF
	cat "$ARCHIVE"
} >"$RUN"

chmod 0755 "$RUN"
printf 'wrote %s\n' "$RUN"
