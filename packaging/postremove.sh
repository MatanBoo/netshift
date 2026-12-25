#!/bin/sh
# Reload systemd after the unit file is gone. Config and state stay in place
# so a later reinstall keeps the previous WAN names and runtime overrides.

set -eu

# Debian: $1 is remove | purge | upgrade | disappear | failed-upgrade | abort-*
# RPM:    $1 is 0 on uninstall, 1 on upgrade
full_remove=0
case "${1:-}" in
remove | purge | 0)
	full_remove=1
	;;
esac

if [ "$full_remove" -eq 1 ]; then
	if command -v systemctl >/dev/null 2>&1; then
		systemctl daemon-reload >/dev/null 2>&1 || true
		systemctl reset-failed netshift.service >/dev/null 2>&1 || true
	fi
	if command -v setfacl >/dev/null 2>&1 && [ -e /etc/resolv.conf ]; then
		setfacl -x u:netshift /etc/resolv.conf || true
	fi
	rm -f /etc/sysctl.d/90-netshift.conf
	echo "netshift: left /etc/netshift/config.yaml and /var/lib/netshift in place."
	echo "netshift: remove them with: rm -rf /etc/netshift /var/lib/netshift"
fi

exit 0
