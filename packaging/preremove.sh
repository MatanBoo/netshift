#!/bin/sh
# Stop and disable netshift on full package removal. Leave the service alone
# during upgrades so the new package can restart it from postinstall.

set -eu

# Debian: $1 is remove | upgrade | deconfigure | failed-upgrade
# RPM:    $1 is 0 on uninstall, 1 on upgrade
full_remove=0
case "${1:-}" in
remove | purge | 0)
	full_remove=1
	;;
esac

if [ "$full_remove" -eq 1 ]; then
	if command -v systemctl >/dev/null 2>&1; then
		systemctl stop netshift.service >/dev/null 2>&1 || true
		systemctl disable netshift.service >/dev/null 2>&1 || true
	fi
fi

exit 0
