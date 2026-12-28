#!/bin/sh
# netshift one-line installer for headless Linux servers and terminal users.
#
#   curl -fsSL https://raw.githubusercontent.com/MatanBoo/netshift/main/scripts/install.sh | sudo sh
#   curl -fsSL https://raw.githubusercontent.com/MatanBoo/netshift/main/scripts/install.sh | sudo sh -s -- --version v0.1.0
#   curl -fsSL https://raw.githubusercontent.com/MatanBoo/netshift/main/scripts/install.sh | sudo sh -s -- --uninstall
#
# Downloads a public GitHub Release (no login), verifies SHA256, installs the
# static binary, writes a first-run config when none exists, and starts systemd.

set -eu

REPO="MatanBoo/netshift"
GITHUB_API="https://api.github.com/repos/${REPO}"
GITHUB_DL="https://github.com/${REPO}/releases/download"
BIN_PATH="/usr/local/bin/netshift"
UNIT_PATH="/etc/systemd/system/netshift.service"
CONF_DIR="/etc/netshift"
CONF_PATH="${CONF_DIR}/config.yaml"
STATE_DIR="/var/lib/netshift"
WEB_PORT="8085"

UNINSTALL=0
REQUESTED_VERSION=""

usage() {
	cat <<'EOF'
Install or remove netshift from GitHub Releases.

Usage:
  install.sh [--version vX.Y.Z]
  install.sh --uninstall

Options:
  --version vX.Y.Z   Install a specific release (default: latest)
  --uninstall        Stop the service and remove the binary and unit file
  -h, --help         Show this help
EOF
}

log() {
	printf '%s\n' "$*"
}

err() {
	printf 'netshift install: %s\n' "$*" >&2
}

die() {
	err "$*"
	exit 1
}

need_root() {
	if [ "$(id -u)" -ne 0 ]; then
		die "run as root, for example: curl -fsSL https://raw.githubusercontent.com/${REPO}/main/scripts/install.sh | sudo sh"
	fi
}

have() {
	command -v "$1" >/dev/null 2>&1
}

download() {
	url=$1
	dest=$2
	if have curl; then
		curl -fsSL -A "netshift-install" -o "$dest" "$url"
	elif have wget; then
		wget -q -O "$dest" "$url"
	else
		die "need curl or wget to download release assets"
	fi
}

download_stdout() {
	url=$1
	if have curl; then
		curl -fsSL -A "netshift-install" "$url"
	elif have wget; then
		wget -q -O - "$url"
	else
		die "need curl or wget to download release assets"
	fi
}

sha256_file() {
	if have sha256sum; then
		sha256sum "$1" | awk '{print $1}'
	elif have shasum; then
		shasum -a 256 "$1" | awk '{print $1}'
	else
		die "need sha256sum or shasum to verify the download"
	fi
}

detect_arch() {
	machine=$(uname -m)
	case "$machine" in
	x86_64 | amd64)
		ARCH="amd64"
		;;
	aarch64 | arm64)
		ARCH="arm64"
		;;
	*)
		die "unsupported architecture: ${machine} (need amd64 or arm64)"
		;;
	esac
}

normalize_tag() {
	raw=$1
	case "$raw" in
	v*)
		printf '%s\n' "$raw"
		;;
	*)
		printf 'v%s\n' "$raw"
		;;
	esac
}

latest_tag() {
	json=$(download_stdout "${GITHUB_API}/releases/latest") || die "could not query the latest GitHub release (is the repository public and does a release exist?)"
	tag=$(printf '%s\n' "$json" | tr ',' '\n' | sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)
	[ -n "$tag" ] || die "latest GitHub release did not include a tag_name"
	printf '%s\n' "$tag"
}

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
	if have useradd; then
		useradd --system --user-group --home-dir "$STATE_DIR" --shell "$shell" --comment "netshift daemon" netshift
	elif have adduser; then
		adduser --system --group --home "$STATE_DIR" --no-create-home --disabled-login --gecos "netshift daemon" netshift
	else
		die "need useradd or adduser to create the netshift system user"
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
	elif have ip; then
		ip -o link show | awk -F': ' '{print $2}' | cut -d'@' -f1
	fi
}

default_route_iface() {
	if have ip; then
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

	# Prefer USB / Android tether names, then a second Ethernet or Wi-Fi NIC.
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
		TEMPLATE_FALLBACK=1
	fi
	if [ -z "$BACKUP" ]; then
		BACKUP="usb0"
		TEMPLATE_FALLBACK=1
	fi
}

detect_lan_ip() {
	ip4=""
	if have ip && [ -n "${PRIMARY:-}" ]; then
		ip4=$(ip -4 -o addr show dev "$PRIMARY" 2>/dev/null | awk '{print $4}' | cut -d/ -f1 | head -n 1)
	fi
	if [ -z "$ip4" ] && have hostname; then
		ip4=$(hostname -I 2>/dev/null | awk '{print $1}')
	fi
	if [ -z "$ip4" ] && have ip; then
		ip4=$(ip -4 route get 1.1.1.1 2>/dev/null | awk '{
			for (i = 1; i <= NF; i++) {
				if ($i == "src") {
					print $(i + 1)
					exit
				}
			}
		}')
	fi
	printf '%s\n' "${ip4:-127.0.0.1}"
}

write_unit() {
	cat >"$UNIT_PATH" <<'EOF'
[Unit]
Description=netshift dual-WAN failover daemon
Documentation=https://github.com/MatanBoo/netshift
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=/usr/local/bin/netshift daemon --config /etc/netshift/config.yaml
Restart=on-failure
RestartSec=2s
TimeoutStopSec=10s

# Dedicated unprivileged user with only the capabilities required to probe,
# rewrite default-route metrics, and run the built-in DHCPv4 client.
User=netshift
Group=netshift
AmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW CAP_NET_BIND_SERVICE
NoNewPrivileges=true

RuntimeDirectory=netshift
RuntimeDirectoryMode=0750
# Creates /var/lib/netshift owned by the netshift user so runtime UI overrides
# can persist to state.json across restarts. ProtectSystem=strict still allows
# writes here because systemd mounts StateDirectory read-write.
StateDirectory=netshift
StateDirectoryMode=0750
ConfigurationDirectory=netshift
ConfigurationDirectoryMode=0750

ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
PrivateDevices=true
# Auto rp_filter mode writes net.ipv4.conf.{all,wan}.rp_filter. Keep this
# false so the daemon can loosen strict filtering from 1 to 2.
ProtectKernelTunables=false
ProtectKernelModules=true
ProtectControlGroups=true
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK
RestrictNamespaces=true
LockPersonality=true
MemoryDenyWriteExecute=true
SystemCallArchitectures=native
ReadWritePaths=/var/lib/netshift /run/netshift /etc/resolv.conf

[Install]
WantedBy=multi-user.target
EOF
	chmod 0644 "$UNIT_PATH"
	chown root:root "$UNIT_PATH"
}

write_config() {
	primary=$1
	backup=$2
	cat >"$CONF_PATH" <<EOF
# netshift configuration
# Generated by the netshift installer. Review interface names if failover
# does not pick the expected primary and backup WANs.
#
# netshift never takes the primary WAN down. When auto_dhcp is true it may
# bring a USB tethering / backup link UP and request an IPv4 lease.

interfaces:
  primary:
    # Typical Ethernet or Wi-Fi uplink.
    name: ${primary}
    # Leave empty to auto-detect the current IPv4 default gateway.
    gateway: ""
  backup:
    # Typical Android USB tether (usb0 or enxXXXXXXXXXXXX). Use "auto" to
    # detect a USB tethering netdev by driver name.
    name: ${backup}
    gateway: ""

# Bring backup / USB tethering links up and acquire IPv4 via the built-in
# DHCPv4 client. Disable if NetworkManager or dhcpcd already manages DHCP.
auto_dhcp: true
# If the backup name is missing or down, look for rndis_host / cdc_* USB NICs.
auto_detect_usb: true
# Slow selected standby probes while the active link is healthy.
# Default on. Empty interfaces means the backup WAN. The active link always
# stays on probes.interval, and any active-link drop or degrade immediately
# returns selected links to fast probing.
eco_standby: true
cellular_saver:
  enabled: true
  interfaces: []
  interval_seconds: 30
# Runtime Web UI / API overrides. Survives daemon restarts.
state_file: /var/lib/netshift/state.json

probes:
  # Probe addresses must be IPs so health checks never depend on DNS.
  targets:
    - 1.1.1.1
    - 8.8.8.8
    - 9.9.9.9
  interval: 2s
  timeout: 1s
  # tcp and/or icmp. At least one method is required.
  methods: [tcp, icmp]
  tcp_ports: [443, 53]
  # Rolling window used for packet-loss and latency decisions.
  window: 30s
  # Backup probe cadence while eco_standby is on and primary is healthy.
  standby_probe_interval: 30s

failover:
  # Fail over when sustained loss or latency crosses these thresholds.
  packet_loss_threshold: 20
  latency_threshold: 150ms
  min_samples: 5
  # Hold on backup after a switch to avoid flapping.
  cooldown: 30s
  # Primary must stay healthy this long before automatic failback.
  recovery_window: 60s

routing:
  active_metric: 100
  standby_metric: 500
  reconcile_every: 5s

api:
  socket: /run/netshift/netshift.sock
  # Optional loopback TCP bind for the raw JSON API. Leave empty to disable.
  tcp_listen: ""

web:
  # Embedded dashboard and mobile PWA served from this same binary.
  enabled: true
  # Bound on all interfaces so phones on the LAN or Tailscale can open the UI.
  listen: 0.0.0.0:${WEB_PORT}
  # Optional. When set, /api and write actions require this password
  # (HTTP Basic, Bearer token, or the in-app login form).
  password: ""
  # Optional separate bearer token. If empty, password is also accepted as a bearer token.
  token: ""

history:
  size: 100
  path: /var/lib/netshift/history.jsonl

hooks:
  # Optional executable run after a successful switch. Disabled when empty.
  # The process receives NETSHIFT_FROM, NETSHIFT_TO, NETSHIFT_REASON, NETSHIFT_MODE.
  on_switch: ""
  on_switch_timeout: 10s

notifications:
  # Master switch. Set false to mute every channel without deleting saved URLs or tokens.
  enabled: false
  events:
    failover: true
    failback: true
    manual: true
    link_down: true
    link_up: true
  discord:
    enabled: false
    webhook_url: ""
  telegram:
    enabled: false
    bot_token: ""
    chat_id: ""
  ntfy:
    enabled: false
    server_url: https://ntfy.sh
    topic: ""
    token: ""
    priority: ""
  webhook:
    enabled: false
    url: ""
    headers: {}

# VPN coexistence: auto (default), protect, or off.
vpn:
  mode: auto

# Targeted NAT conntrack cleanup after WAN failover: auto (default) or off.
conntrack:
  mode: auto

# Dual-stack IPv6 default-route failover: auto (default) or off.
ipv6:
  mode: auto

# Reverse path filtering: auto (default) or off.
rp_filter:
  mode: auto

# Linux DNS failover compatibility: auto (default) or off.
dns:
  mode: auto
  fallback_servers:
    - 1.1.1.1
    - 8.8.8.8
    - 9.9.9.9

log:
  level: info
EOF
	chmod 0600 "$CONF_PATH"
	if getent passwd netshift >/dev/null 2>&1; then
		chown netshift:netshift "$CONF_PATH"
	else
		chown root:root "$CONF_PATH"
	fi
}

extract_binary() {
	archive=$1
	workdir=$2
	case "$archive" in
	*.tar.gz | *.tgz)
		tar -xzf "$archive" -C "$workdir"
		;;
	*)
		cp "$archive" "${workdir}/netshift"
		chmod 0755 "${workdir}/netshift"
		return 0
		;;
	esac

	if [ -f "${workdir}/netshift" ]; then
		return 0
	fi
	found=$(find "$workdir" -type f -name netshift | head -n 1)
	[ -n "$found" ] || die "release archive did not contain a netshift binary"
	cp "$found" "${workdir}/netshift"
}

verify_checksum() {
	asset=$1
	file=$2
	sums=$3
	expected=$(awk -v name="$asset" '$2 == name || $2 == "*" name { print $1; exit }' "$sums")
	[ -n "$expected" ] || die "checksums.txt has no entry for ${asset}"
	actual=$(sha256_file "$file")
	if [ "$expected" != "$actual" ]; then
		die "SHA256 mismatch for ${asset}: expected ${expected}, got ${actual}"
	fi
}

install_release() {
	detect_arch
	if [ -n "$REQUESTED_VERSION" ]; then
		TAG=$(normalize_tag "$REQUESTED_VERSION")
	else
		TAG=$(latest_tag)
	fi
	VERSION=${TAG#v}

	archive="netshift_${VERSION}_linux_${ARCH}.tar.gz"
	rawbin="netshift-linux-${ARCH}"
	tmpdir=$(mktemp -d)
	# shellcheck disable=SC2064
	trap 'rm -rf "$tmpdir"' EXIT INT HUP TERM

	log "Installing netshift ${TAG} for linux/${ARCH}"

	download "${GITHUB_DL}/${TAG}/checksums.txt" "${tmpdir}/checksums.txt" || die "failed to download checksums.txt for ${TAG}"

	asset=""
	if download "${GITHUB_DL}/${TAG}/${archive}" "${tmpdir}/${archive}"; then
		asset=$archive
		verify_checksum "$asset" "${tmpdir}/${archive}" "${tmpdir}/checksums.txt"
		extract_binary "${tmpdir}/${archive}" "$tmpdir"
	elif download "${GITHUB_DL}/${TAG}/${rawbin}" "${tmpdir}/${rawbin}"; then
		asset=$rawbin
		verify_checksum "$asset" "${tmpdir}/${rawbin}" "${tmpdir}/checksums.txt"
		extract_binary "${tmpdir}/${rawbin}" "$tmpdir"
	else
		die "could not download ${archive} or ${rawbin} from release ${TAG}"
	fi

	[ -f "${tmpdir}/netshift" ] || die "downloaded asset did not yield a netshift binary"
	chmod 0755 "${tmpdir}/netshift"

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
	mkdir -p "$CONF_DIR" "$STATE_DIR" /usr/local/bin
	chown netshift:netshift "$STATE_DIR"
	chmod 0750 "$STATE_DIR"
	chmod 0755 "$CONF_DIR"

	install -m 0755 -o root -g root "${tmpdir}/netshift" "$BIN_PATH"

	TEMPLATE_FALLBACK=0
	if [ ! -f "$CONF_PATH" ]; then
		detect_links
		write_config "$PRIMARY" "$BACKUP"
		if [ "$TEMPLATE_FALLBACK" -eq 1 ]; then
			log "Wrote ${CONF_PATH} from the documented template (primary=${PRIMARY}, backup=${BACKUP})."
			log "Only one usable WAN was detected; plug in USB tethering or edit the backup name if needed."
		else
			log "Wrote ${CONF_PATH} (primary=${PRIMARY}, backup=${BACKUP})."
		fi
	else
		log "Keeping existing ${CONF_PATH}"
		PRIMARY=$(awk '/^[[:space:]]*primary:/{p=1} p && /^[[:space:]]*name:/{print $2; exit}' "$CONF_PATH")
	fi
	if [ -f "$CONF_PATH" ]; then
		chmod 0600 "$CONF_PATH"
		if getent passwd netshift >/dev/null 2>&1; then
			chown netshift:netshift "$CONF_PATH"
		fi
	fi

	write_unit

	if ! have systemctl; then
		die "systemctl is required to enable netshift.service"
	fi
	systemctl daemon-reload
	systemctl enable netshift.service
	systemctl restart netshift.service

	lan_ip=$(detect_lan_ip)
	log ""
	log "netshift ${TAG} is installed and running."
	log "Web UI:  http://${lan_ip}:${WEB_PORT}"
	log "Status:  netshift status"
	log "Logs:    journalctl -u netshift -f"
}

uninstall_netshift() {
	if have systemctl; then
		systemctl stop netshift.service >/dev/null 2>&1 || true
		systemctl disable netshift.service >/dev/null 2>&1 || true
	fi
	rm -f "$UNIT_PATH" "$BIN_PATH"
	if have systemctl; then
		systemctl daemon-reload >/dev/null 2>&1 || true
		systemctl reset-failed netshift.service >/dev/null 2>&1 || true
	fi
	log "Removed ${BIN_PATH} and ${UNIT_PATH}."
	if [ -f "$CONF_PATH" ]; then
		log "Left ${CONF_PATH} in place."
	fi
	log "Config and state were kept. To remove them later:"
	log "  sudo rm -rf /etc/netshift /var/lib/netshift"
}

while [ $# -gt 0 ]; do
	case "$1" in
	--uninstall)
		UNINSTALL=1
		;;
	--version)
		shift
		[ $# -gt 0 ] || die "--version requires a value such as v0.1.0"
		REQUESTED_VERSION=$1
		;;
	--version=*)
		REQUESTED_VERSION=${1#--version=}
		;;
	-h | --help)
		usage
		exit 0
		;;
	*)
		die "unknown option: $1"
		;;
	esac
	shift
done

need_root

if [ "$(uname -s)" != "Linux" ]; then
	die "netshift installs on Linux only"
fi

if [ "$UNINSTALL" -eq 1 ]; then
	uninstall_netshift
	exit 0
fi

install_release
