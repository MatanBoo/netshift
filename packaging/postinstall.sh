#!/bin/sh
# Create the netshift user, optionally rewrite an unedited packaged config,
# then enable and start the service so a desktop install is usable immediately.

set -eu

CONF_PATH="/etc/netshift/config.yaml"
STATE_DIR="/var/lib/netshift"
WEB_PORT="8085"

nologin_shell() {
	if [ -x /usr/sbin/nologin ]; then
		printf '%s\n' /usr/sbin/nologin
	elif [ -x /sbin/nologin ]; then
		printf '%s\n' /sbin/nologin
	else
		printf '%s\n' /bin/false
	fi
}

ensure_user() {
	if getent passwd netshift >/dev/null 2>&1; then
		return 0
	fi
	shell=$(nologin_shell)
	if command -v useradd >/dev/null 2>&1; then
		useradd --system --user-group --home-dir "$STATE_DIR" --shell "$shell" --comment "netshift daemon" netshift
	elif command -v adduser >/dev/null 2>&1; then
		adduser --system --group --home "$STATE_DIR" --no-create-home --disabled-login --gecos "netshift daemon" netshift
	else
		echo "netshift: need useradd or adduser to create the netshift system user" >&2
		exit 1
	fi
}

skip_iface() {
	name=$1
	case "$name" in
	lo | docker* | veth* | br-* | virbr* | tun* | tap* | wg* | cni* | flannel* | cilium* | kube* | kube-ipvs* | dummy* | ifb* | vnet* | lxc* | lxdbr* | incusbr* | cali* | vxlan* | podman* | tailscale* | zt* | nebula* | nordlynx* | proton* | pvpn* | mullvad* | ppp* | ipsec* | xfrm* | utun*)
		return 0
		;;
	esac
	return 1
}

is_backup_candidate() {
	name=$1
	case "$name" in
	usb* | enx* | eth* | enp* | wl*)
		return 0
		;;
	esac
	return 1
}

list_ifaces() {
	if [ -d /sys/class/net ]; then
		for path in /sys/class/net/*; do
			[ -e "$path" ] || continue
			basename "$path"
		done
	elif command -v ip >/dev/null 2>&1; then
		ip -o link show | awk -F': ' '{print $2}' | cut -d'@' -f1
	fi
}

default_route_iface() {
	if command -v ip >/dev/null 2>&1; then
		iface=$(ip -4 route show default 2>/dev/null | awk '{
			for (i = 1; i <= NF; i++) {
				if ($i == "dev") {
					print $(i + 1)
					exit
				}
			}
		}')
		if [ -n "$iface" ]; then
			printf '%s\n' "$iface"
			return 0
		fi
	fi
	if [ -r /proc/net/route ]; then
		awk '$2 == "00000000" { print $1; exit }' /proc/net/route
	fi
}

detect_links() {
	PRIMARY=$(default_route_iface || true)
	BACKUP=""
	candidates=""

	for name in $(list_ifaces); do
		skip_iface "$name" && continue
		if [ -n "$PRIMARY" ] && [ "$name" = "$PRIMARY" ]; then
			continue
		fi
		if is_backup_candidate "$name"; then
			candidates="${candidates} ${name}"
		fi
	done

	for prefix in usb enx eth enp wl; do
		for name in $candidates; do
			case "$name" in
			${prefix}*)
				BACKUP=$name
				break 2
				;;
			esac
		done
	done

	if [ -z "$PRIMARY" ]; then
		PRIMARY="eth0"
	fi
	if [ -z "$BACKUP" ]; then
		BACKUP="usb0"
	fi
}

# Rewrite only the packaged first-run template. Any user edit leaves the file alone.
is_unedited_template() {
	[ -f "$CONF_PATH" ] || return 1
	grep -q '^    name: eth0$' "$CONF_PATH" || return 1
	grep -q '^    name: usb0$' "$CONF_PATH" || return 1
	grep -q 'listen: 0.0.0.0:8085' "$CONF_PATH" || return 1
	# A generated installer config uses the same listen address but different
	# interface names, so requiring the stock eth0/usb0 pair is enough.
	return 0
}

rewrite_interfaces() {
	primary=$1
	backup=$2
	tmp=$(mktemp)
	awk -v primary="$primary" -v backup="$backup" '
		/^[[:space:]]*primary:[[:space:]]*$/ { role = "primary" }
		/^[[:space:]]*backup:[[:space:]]*$/ { role = "backup" }
		role == "primary" && $1 == "name:" {
			sub(/name:[[:space:]]*.*/, "name: " primary)
			role = ""
		}
		role == "backup" && $1 == "name:" {
			sub(/name:[[:space:]]*.*/, "name: " backup)
			role = ""
		}
		{ print }
	' "$CONF_PATH" >"$tmp"
	cat "$tmp" >"$CONF_PATH"
	rm -f "$tmp"
	chmod 0600 "$CONF_PATH"
	if getent passwd netshift >/dev/null 2>&1; then
		chown netshift:netshift "$CONF_PATH"
	fi
}

systemd_running() {
	command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]
}

ensure_user
if command -v setfacl >/dev/null 2>&1 && [ -e /etc/resolv.conf ]; then
	setfacl -m u:netshift:rw /etc/resolv.conf || true
fi
mkdir -p /etc/sysctl.d
cat > /etc/sysctl.d/90-netshift.conf <<'EOF'
# Managed by netshift: loose reverse-path filtering for policy routing.
net.ipv4.conf.all.rp_filter = 2
net.ipv4.conf.default.rp_filter = 2
EOF
sysctl -p /etc/sysctl.d/90-netshift.conf >/dev/null 2>&1 || true
mkdir -p /etc/netshift "$STATE_DIR"
chown netshift:netshift "$STATE_DIR"
chmod 0750 "$STATE_DIR"
chmod 0755 /etc/netshift
if [ -f "$CONF_PATH" ]; then
	chown netshift:netshift "$CONF_PATH"
	chmod 0600 "$CONF_PATH"
fi

if is_unedited_template; then
	detect_links
	if [ "$PRIMARY" != "eth0" ] || [ "$BACKUP" != "usb0" ]; then
		rewrite_interfaces "$PRIMARY" "$BACKUP"
		echo "netshift: configured primary=${PRIMARY} backup=${BACKUP}"
	fi
fi

if systemd_running; then
	systemctl daemon-reload
	systemctl enable netshift.service
	systemctl restart netshift.service || systemctl start netshift.service
	echo "netshift: service enabled. Open http://127.0.0.1:${WEB_PORT} or run: netshift status"
else
	echo "netshift: systemd is not running; start the daemon with: netshift daemon --config ${CONF_PATH}"
fi

exit 0
