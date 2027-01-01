#!/bin/sh
# Create the netshift system user before unpacking so package files can be
# owned correctly and software centers can install the .deb cleanly.
set -eu

nologin_shell() {
	if [ -x /usr/sbin/nologin ]; then
		printf '%s\n' /usr/sbin/nologin
	elif [ -x /sbin/nologin ]; then
		printf '%s\n' /sbin/nologin
	else
		printf '%s\n' /bin/false
	fi
}

if ! getent passwd netshift >/dev/null 2>&1; then
	shell=$(nologin_shell)
	if command -v systemd-sysusers >/dev/null 2>&1; then
		systemd-sysusers >/dev/null 2>&1 || true
	fi
	if ! getent passwd netshift >/dev/null 2>&1; then
		if command -v useradd >/dev/null 2>&1; then
			useradd --system --user-group --home-dir /var/lib/netshift --shell "$shell" --comment "netshift daemon" netshift
		elif command -v adduser >/dev/null 2>&1; then
			adduser --system --group --home /var/lib/netshift --no-create-home --disabled-login --gecos "netshift daemon" netshift
		fi
	fi
fi

exit 0
