<p align="center">
  <img src="internal/web/static/icons/icon.svg" width="88" height="88" alt="netshift logo">
</p>

<h1 align="center">netshift</h1>

<p align="center">
  <a href="https://github.com/MatanBoo/netshift/releases"><img src="https://img.shields.io/github/v/release/MatanBoo/netshift" alt="Release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/MatanBoo/netshift" alt="License: Apache-2.0"></a>
  <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/MatanBoo/netshift" alt="Go version"></a>
  <a href="https://github.com/MatanBoo/netshift/actions/workflows/ci.yml"><img src="https://github.com/MatanBoo/netshift/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://ko-fi.com/pizzaboo"><img alt="Ko-fi" src="https://img.shields.io/badge/Support%20on-Ko--fi-FF5E5B?logo=ko-fi&logoColor=white"></a>
  <a href="https://x.com/MatanBoo1"><img alt="X (Twitter)" src="https://img.shields.io/badge/Follow-%40MatanBoo1-000000?logo=x&logoColor=white"></a>
</p>

<p align="center">
  <a href="https://matanboo.github.io/netshift/">Website</a> ·
  <a href="https://github.com/MatanBoo/netshift/releases">Releases</a> ·
  <a href="docs/docker.md">Docker</a> ·
  <a href="docs/raspberry-pi.md">Raspberry Pi</a> ·
  <a href="docs/debian-packaging.md">Debian packaging</a>
</p>

<p align="center">
  <b>Keep your Linux server online when the internet drops.</b><br>
  netshift watches two or more uplinks (Ethernet, Wi-Fi, phone USB tethering) and moves traffic to the next healthy one automatically.
</p>

<p align="center">
  <img src="docs/assets/demo.gif" width="860" alt="Animated diagram: a home server running netshift connected to the internet through Ethernet, Wi-Fi and phone USB tethering. Ethernet goes down and traffic moves to Wi-Fi, Wi-Fi goes down and traffic moves to phone USB tethering, then the links recover and optional Load Balancing splits traffic across Ethernet and Wi-Fi.">
</p>

- **Two or more uplinks, kept online together.** An ordered priority chain across Ethernet, Wi-Fi, USB tethering, or other NICs, with automatic failback.
- **Reacts to bad connections, not only dead cables.** Each WAN is probed on its own sockets, and failover also triggers on sustained packet loss or latency.
- **Phone tethering without extra setup.** Built-in Auto-DHCP brings up an Android or iPhone USB tether and gets an IPv4 lease.
- **One static binary.** Daemon, SSH-friendly CLI, and a web dashboard / mobile PWA. No Node.js or separate dashboard package.
- **Optional load balancing.** Split traffic across healthy links with Linux ECMP (off by default).

**Install on a systemd Linux host (one line):**

```bash
curl -fsSL https://raw.githubusercontent.com/MatanBoo/netshift/main/scripts/install.sh | sudo sh
```

This installs the latest published release. Then open `http://<server-lan-ip>:8085` and check `sudo netshift status`. More options (APT repository, `.deb` / `.rpm`, Docker, source) are under [Installation](#quick-start--installation). This README describes the current `main` branch; some features, such as passwordless access over USB tethering, are newer than the `v0.6.0-beta` release and are available now by [building from source](#5-build-from-source).

It is a good fit for a home server or small office that pairs Ethernet or Wi-Fi with Android or iPhone USB tethering. Existing `primary` + `backup` configs keep working with no changes.

## Contents

- [Load Balancing demo](#load-balancing-demo)
- [Installation](#quick-start--installation)
- [Example: three uplinks](#example-three-uplinks)
- [Compared with doing it by hand](#compared-with-doing-it-by-hand)
- [Key Features](#key-features)
- [Performance](#performance)
- [Real-World Performance & Footprint](#real-world-performance--footprint)
- [Configuration](#configuration)
- [Web UI and mobile PWA](#web-ui-and-mobile-pwa)
- [Android App (APK)](#android-app-apk)
- [Desktop app (Linux)](#desktop-app-linux)
- [FAQ](#faq)
- [Support](#support)

## Load Balancing demo

Optional Load Balancing mode can split parallel downloads across two healthy WANs so each flow leaves with a different public IP. This 27-second clip shows that path: four downloads stall at a per-IP cap on one uplink, then Load Balancing sends some of them through Ethernet and the rest through Wi-Fi.

<p align="center">
  <a href="https://matanboo.github.io/netshift/#demo">
    <img src="site/assets/load-balancing-demo.jpg" width="240" alt="netshift Load Balancing demo splitting downloads across Ethernet 203.0.113.14 and Wi-Fi 198.51.100.42">
  </a>
</p>

<p align="center">
  <a href="https://matanboo.github.io/netshift/#demo">Watch the demo on the project site</a>
  ·
  <a href="https://www.instagram.com/reel/DhXCyFkM8Q4/">Watch on Instagram</a>
</p>

## Quick Start / Installation

Project site: [https://matanboo.github.io/netshift/](https://matanboo.github.io/netshift/). After a successful install, open the Web UI at `http://<server-lan-ip>:8085` and confirm health with `netshift status`.

### 1. Graphical installer (Debian / Ubuntu desktop)

The easy path on a Debian or Ubuntu desktop is the graphical installer. Download `netshift-installer.run` from [GitHub Releases](https://github.com/MatanBoo/netshift/releases), allow executing the file if the browser saved it without the execute bit, then double-click it. The wizard walks through Next, Next, Finish with no terminal commands.

It asks for your password through the normal PolicyKit dialog, adds the signed APT repository so later updates arrive with the rest of the system, and lets you choose the desktop edition (default) or the server edition. If netshift is already installed, Setup offers Upgrade or Repair instead of installing a second copy. The same wizard can uninstall netshift. Setup does not take the current internet connection down.

On KDE the wizard uses `kdialog`. On GNOME and other desktops it uses `zenity` when that tool is present, then GTK. Both `kdialog` and `zenity` ship with the usual KDE and GNOME desktops.

`.deb` files from the same release also open in Discover and GNOME Software on double-click.

### 2. APT repository (Debian / Ubuntu / Raspberry Pi OS)

The signed repository lives at [https://matanboo.github.io/netshift/apt/](https://matanboo.github.io/netshift/apt/). Use a `signed-by` keyring. Do not use deprecated `apt-key`.

```bash
sudo apt-get update
sudo apt-get install -y ca-certificates curl gnupg
sudo install -d -m 0755 /usr/share/keyrings
curl -fsSL https://matanboo.github.io/netshift/apt/gpg.key \
  | sudo gpg --dearmor -o /usr/share/keyrings/netshift-archive-keyring.gpg
echo "deb [arch=amd64,arm64 signed-by=/usr/share/keyrings/netshift-archive-keyring.gpg] https://matanboo.github.io/netshift/apt stable main" \
  | sudo tee /etc/apt/sources.list.d/netshift.list
sudo apt-get update
sudo apt-get install -y netshift
```

This works on Debian 12/13, Ubuntu 22.04/24.04, and 64-bit Raspberry Pi OS. See [docs/raspberry-pi.md](docs/raspberry-pi.md) for USB tethering notes.

### 3. Headless servers (one-line install)

On a systemd Linux host, this downloads the latest public GitHub Release, verifies the SHA256 checksum, installs `/usr/local/bin/netshift`, writes a first-run config if needed, and starts the service:

```bash
curl -fsSL https://raw.githubusercontent.com/MatanBoo/netshift/main/scripts/install.sh | sudo sh
```

Pin a version or remove the service later:

```bash
curl -fsSL https://raw.githubusercontent.com/MatanBoo/netshift/main/scripts/install.sh | sudo sh -s -- --version v0.6.0-beta
curl -fsSL https://raw.githubusercontent.com/MatanBoo/netshift/main/scripts/install.sh | sudo sh -s -- --uninstall
```

The installer never overwrites an existing `/etc/netshift/config.yaml`. Uninstall leaves that file and `/var/lib/netshift` in place.

### 4. Desktop Linux (`.deb` / `.rpm`)

Download the matching package from [GitHub Releases](https://github.com/MatanBoo/netshift/releases):

- Debian, Ubuntu, Mint, or Raspberry Pi OS: double-click `netshift_*.deb`, or run `sudo apt install ./netshift_*.deb`
- Fedora, RHEL, or Rocky: double-click `netshift_*.rpm`, or run `sudo dnf install ./netshift_*.rpm`

The package installs the same systemd service, creates the `netshift` user, and starts the daemon. If `/etc/netshift/config.yaml` is still the unedited packaged template, post-install detects the current default-route interface as primary and a secondary USB, Ethernet, or Wi-Fi NIC as backup. Upgrades never clobber an edited config.

### 5. Docker and Raspberry Pi

Docker needs host networking so the daemon can see real WAN interfaces:

```bash
git clone https://github.com/MatanBoo/netshift.git
cd netshift
docker compose up -d --build
```

Details: [docs/docker.md](docs/docker.md). On a 64-bit Pi, prefer the APT instructions above or the `arm64` `.deb`; [docs/raspberry-pi.md](docs/raspberry-pi.md) covers USB tethering and low-footprint tips.

### 6. Build from source

```bash
sudo apt update
sudo apt install -y git golang-go make

git clone https://github.com/MatanBoo/netshift.git
cd netshift
make build
sudo install -m 0755 bin/netshift /usr/local/bin/netshift

# Generate a starter config. Detects live interfaces and gateways when possible.
sudo mkdir -p /etc/netshift
sudo netshift init --output /etc/netshift/config.yaml
sudoedit /etc/netshift/config.yaml   # confirm primary/backup names

sudo netshift validate --config /etc/netshift/config.yaml
```

Run in the foreground while testing:

```bash
sudo netshift daemon --config /etc/netshift/config.yaml
# another terminal
sudo netshift status
sudo netshift status --json
```

## Example: three uplinks

A minimal `/etc/netshift/config.yaml` for Ethernet first, Wi-Fi second, and phone USB tethering last. Replace the interface names with the ones on your server. Leave `gateway` empty to auto-detect it.

```yaml
interfaces:
  chain:
    - name: eth0
      gateway: ""
    - name: wlan0
      gateway: ""
    - name: usb0      # or "auto" to detect a USB tether by driver
      gateway: ""

web:
  enabled: true
  listen: 0.0.0.0:8085
```

If you replace an existing config, keep its `web` section to preserve your password and other dashboard settings. The built-in default without `web.listen` is `127.0.0.1:8080` (local access only).

Check the file, restart the service to load it, then see what each link is doing:

```bash
sudo netshift validate --config /etc/netshift/config.yaml && sudo systemctl restart netshift
sudo netshift interfaces
sudo netshift status
```

All other settings keep their defaults. See [Configuration](#configuration) for common settings, and [`packaging/config.yaml`](packaging/config.yaml) for the commented template.

## Compared with doing it by hand

| | By hand (scripts, `ip route`, cron) | netshift |
| --- | --- | --- |
| Detecting a bad link | Usually only link down, unless you write your own checks | Link, address, gateway, or sustained loss / latency, probed per WAN |
| Flapping | Easy to switch back and forth | Cooldown after a switch, and failback only after a continuous recovery window |
| USB tethering | Bring the link up and run DHCP yourself | Built-in Auto-DHCP and USB detection |
| DNS, conntrack, IPv6, `rp_filter` | Easy to forget after a switch | Handled by default, each can be turned off |
| NetworkManager / systemd-networkd | Can overwrite your routes | Coexists and re-applies route metrics after drift |
| Visibility | Logs you build yourself | Web dashboard, CLI, history, optional alerts, Prometheus `/metrics` |

## Key Features

- **Instability-based failover.** Each WAN is probed on its own sockets. Failover triggers on link, address, or gateway loss **or** sustained packet loss and latency, not only a down cable.
- **Hysteresis and cooldown.** After a switch, `failover.cooldown` holds the new path. Failback waits until primary stays healthy for `failover.recovery_window`.
- **Built-in Auto-DHCP for USB tethering.** Toggleable in the Web UI. Brings a backup tether UP and leases IPv4 with a built-in DHCPv4 client when NetworkManager is not already doing that job.
- **Cellular Saver.** Eco standby slows backup cellular probes (30s by default) while primary is healthy, then escalates to the fast 2s cadence the moment primary degrades.
- **Toggleable multi-channel notifications.** Discord, Telegram, ntfy, Slack, email (SMTP), Pushover, Gotify, Microsoft Teams, and a generic webhook, each with its own enable switch plus a master mute.
- **Persistent runtime state.** Dashboard changes to Auto-DHCP, Cellular Saver, notifications, thresholds, data-cap policy, and usage counters survive restarts in `/var/lib/netshift/state.json`.
- **Live interface counters and cellular data cap.** RX/TX usage is accumulated from sysfs, survives USB reconnects, and can alert or pause automatic failover when a cap is reached.
- **24h / 7d history charts.** Compact latency and packet-loss buckets persist in `/var/lib/netshift/metrics.json`.
- **Safe failover self-test.** The dashboard can switch to backup for a few seconds and always returns to primary from a server-side timer.
- **Embedded Web UI and mobile PWA.** Live WAN health, sparklines, history, manual override, nine dashboard languages with Hebrew and Arabic RTL, and optional password protection, installable on Android and iPhone.
- **Android status display APK.** A lightweight native kiosk app that turns a USB-tethered backup phone into an always-on full-screen WAN dashboard.
- **3+ WAN priority chain.** Ordered failover and failback across Ethernet, Wi-Fi, USB tethering, or any other NICs, with staggered default-route metrics.
- **Failover hooks.** Optional `on_failover`, `on_failback`, and `on_degraded` scripts run asynchronously with a timeout and are recorded in history.
- **Linux DNS failover compatibility.** `dns.mode` defaults to `auto`. After a WAN switch, netshift re-syncs `systemd-resolved` or `/etc/resolv.conf`, flushes caches, and applies public fallback resolvers only when the active WAN DNS is missing or unreachable. VPN interfaces and healthy local/LAN resolvers stay untouched.
- **Per-interface speedtest.** Bound HTTP download/upload tests can measure a standby WAN without moving server traffic.
- **Prometheus and Home Assistant.** Unauthenticated `/metrics` plus an authenticated Home Assistant REST summary.
- **SSH CLI parity.** Every live dashboard control is also available over the local Unix socket: interfaces, hooks, DNS, conntrack, IPv6, USB/modem auto-recovery, speedtest, integrations, Cellular Saver, usage, data cap, failover test, thresholds, profiles, network-manager coexistence, load balancing, history metrics, notifications, Web UI password recovery, and the default dashboard language.
- **Built-in failover profiles.** `balanced` matches the current defaults, `gaming` reacts faster to lag and loss, `server` stays conservative, and `custom` appears when thresholds are edited by hand. Profiles apply live and persist in `state.json`.
- **Linux network-manager coexistence.** `network_manager: auto` detects NetworkManager, `systemd-networkd`, `netplan`, and `dhcpcd`. Auto-DHCP skips WAN links those managers already own, so netshift does not start a second DHCP client. Route-drift reconciliation watches netlink changes and re-applies default-route metrics after Wi-Fi reconnects or DHCP renewals without fighting the host manager. DNS compatibility leaves a managed `resolv.conf` symlink in place unless the active WAN DNS is a public/ISP resolver that fails a probe.
- **Optional local load balancing.** `load_balance.mode` is `off` by default. `auto` keeps traffic on the primary until sustained throughput or latency-under-load, then splits with Linux ECMP. `on` always splits eligible healthy links. Cellular Saver and metered links stay excluded unless `allow_metered` is enabled.
- **Linux VPN compatibility.** `vpn.mode` defaults to `auto`. netshift detects WireGuard, OpenVPN, Tailscale, Proton, Mullvad, NordVPN, ZeroTier, and IPsec tunnels, never treats them as WANs, never rewrites VPN split-defaults or policy tables, keeps health probes bound to the physical WAN, migrates VPN endpoint `/32` routes on failover without touching LAN, gateway, loopback, or local-subnet routes, and pauses ECMP while a full-tunnel VPN is active. Mesh-only Tailscale does not pause load balancing. Configured PPPoE `ppp*` WANs stay manageable.
- **Docker / Podman / VM bridge protection.** Container and VM virtual interfaces (`docker0`, `br-*`, `veth*`, `virbr*`, `podman*`, `cni*`, `flannel*`, `cilium*`, `lxc*`, `lxdbr*`, `incusbr*`, `cali*`, `kube-ipvs*`, `vxlan*`) are never treated as WAN links and never have their routes rewritten. `conntrack.mode` defaults to `auto`: after failover, netshift deletes only NAT/MASQUERADE conntrack entries pinned to the old WAN IP so containers and LAN clients can reconnect. It never runs a blanket `conntrack -F` flush.
- **IPv6 dual-WAN failover.** `ipv6.mode` defaults to `auto`. Dual-stack WANs keep `::/0` metrics aligned with IPv4. If failover lands on an IPv4-only backup, the leftover primary IPv6 default is suppressed so clients do not hang, then restored when the primary recovers or the daemon stops. VPN, link-local, and container IPv6 routes stay untouched. IPv4-only hosts are a silent no-op.
- **Automatic Linux `rp_filter` handling.** `rp_filter.mode` defaults to `auto`. Strict reverse-path filtering (`max(all, iface) = 1`) silently drops dual-WAN return packets. Auto loosens managed WAN interfaces, and `all` when needed, from `1` to `2`. It never writes `0`. Read-only `/proc/sys` degrades with a status note instead of failing the daemon.
- **USB / modem auto-recovery.** Enabled by default. If a USB tether or cellular modem stays administratively up but loses upstream internet, netshift soft-bounces the link, renews DHCP, then tries a USB reset. It never fights an intentional disconnect: admin-down, unplugged, rfkill, NetworkManager disconnected, and a short anti-fight latch after recovery all skip the bounce. Toggle it from the Web UI or `netshift recovery`.
- **`netshift doctor` diagnostics.** One read-only command checks the daemon and `0600` config, WAN health, `rp_filter`, firewall (`ufw` / `firewalld` / `nftables` / `iptables`), VPN, DNS, network managers, docker/conntrack, IPv6, and USB/modem auto-recovery. The same report is available over the API and in the Web UI. Exit code is `0` unless a check is `FAIL`.
- **Safe config apply with automatic rollback.** `netshift config apply <path> --confirm` snapshots the known-good config, applies the new file, and starts a 60s timer. Confirm from the CLI or the mobile PWA banner, or the previous config and routes are restored automatically. Applying a YAML file keeps live Web UI settings that the file does not mention, and removes leftover IPv4 default routes from interfaces that left the chain.
- **One-click redacted support bundle.** `netshift support-bundle` and the Diagnostics screen download a `.tar.gz` with version, redacted config, status, doctor, network state, history, and recent logs. Passwords, tokens, webhook URLs, and hashes are stripped. The daemon keeps a bounded in-memory log so `logs.txt` still has recent redacted lines when systemd sandboxing blocks the host journal.
- **Raw config requires a Web UI password.** Viewing or applying `config.yaml` from the dashboard or `/api/v1/config` is blocked until a password is set. Local `netshift config` over the Unix socket stays available for root/SSH administration.

## Performance

netshift runs on very weak hardware and barely uses it.

Laptop measurements used an **HP Laptop 15-bw0xx** with an AMD A9-9420 (2 cores, 2016-era low-end), 7.4 GB RAM, Debian 13 with KDE Plasma, and Wi-Fi to a phone hotspot.

| Measurement | Result |
| --- | --- |
| Laptop, version 0.6.2: daemon RSS | about 17 MB, 10 threads |
| Laptop, version 0.6.2: daemon CPU, 30 s sample | about 1.4% of one core |
| Laptop, version 0.6.2: daemon CPU, 76 minute average | 3.5% of one core |
| Laptop, version 0.6.2: desktop app CPU | about 0.9% |
| CI, version 0.6.3 (PR 42), 60 s idle: daemon CPU | 48 ms in 60 s (0.08%), down 53% from 102 ms |
| CI, version 0.6.3 (PR 42), 60 s idle: daemon voluntary context switches | 1270, down from 2844 |
| CI, version 0.6.3 (PR 42), 60 s idle: daemon RSS | about 20 MB |
| CI, version 0.6.3 (PR 42), 60 s idle: desktop app CPU | 0.03%, down 64% |
| CI, version 0.6.3 (PR 42), 60 s idle: desktop app RSS | 88 MB when visible and 64 MB when minimized to tray, down 29% |

Laptop measurements of 0.6.3 are coming.

## Real-World Performance & Footprint

These figures come from a live test on Matan's home server.

| Item | Measurement |
| --- | --- |
| Hardware | **HP Compaq Elite 8300 MT** (Intel Core i7-3770 @ 3.40 GHz, 16 GB DDR3-1600 RAM, Debian 13 trixie, kernel 6.12) |
| Stripped static binary | **8.8 MiB** |
| Memory | **~14 MB RAM** (peak 16.2 MB) |
| CPU | **~0.5%** |
| Live failover | **~9.2s** automatic switchover to USB tethering under simulated packet loss |
| Cellular Saver escalate | Backup probing rose from 30s → 2s in **4.1s** |
| Automatic failback | Clean return after the 60s recovery window (**~82.6s** total) |

## Architecture

```
   CLI ──────────► Unix socket JSON API
                         │
   Browser / PWA ─► embedded Web UI + /api/v1  (SSE live updates)
                         │
                 ┌───────▼───────┐
                 │    daemon     │
                 │ state machine │
                 └──┬─────────┬──┘
                    │         │
         ┌──────────▼──┐  ┌───▼──────────┐
         │ per-WAN     │  │ netlink      │
         │ probes      │  │ route metric │
         │ TCP / ICMP  │  │ reconciler   │
         └─────────────┘  └──────────────┘
```

- One static Go binary: `netshift` (HTML, CSS, JS, icons, and the service worker are `//go:embed`ded)
- Each WAN is probed on its own sockets (`SO_BINDTODEVICE` + source IP) so checks cannot leak onto the other uplink
- Multiple probe targets; a round succeeds only when a majority of targets succeed
- Rolling window tracks packet loss, average latency, and p95 latency
- Failover triggers on link/IP/gateway loss **or** sustained loss/latency
- Failback waits for a cooldown and a continuous primary recovery window
- Default-route metrics are rewritten with netlink; the primary WAN is never taken down
- Optional Auto-DHCP brings a USB tethering / backup link UP and leases IPv4 with a built-in DHCPv4 client
- Eco Standby slows backup probes while the primary WAN is healthy, then snaps back to the fast interval on any primary degradation
- Runtime Web UI settings persist in `/var/lib/netshift/state.json` so they survive daemon restarts. The daemon rewrites that file only when the serialized state changes, with a 5-minute usage fallback and a final write on shutdown, to limit SD-card wear.
- Routing and probing sit behind Go interfaces so the state machine is unit-tested without root

## Requirements

- Linux with netlink routing and systemd (Debian 13 or another current distro)
- Go 1.24+ to build from source (the version shipped in Debian 13)
- `CAP_NET_ADMIN`, `CAP_NET_RAW`, and `CAP_NET_BIND_SERVICE` for the daemon (provided by the systemd unit)

## CLI

| Command | Purpose |
| --- | --- |
| `netshift daemon [--config path]` | Run the monitoring and failover service |
| `netshift status [--json]` | Active interface, mode, per-WAN health, uptime, last switch |
| `netshift switch <primary\|backup\|iface>` | Force traffic onto one WAN and enter manual mode |
| `netshift auto` | Return to automatic failover |
| `netshift auto-dhcp [on\|off]` | Show or toggle built-in backup DHCP / USB bring-up |
| `netshift cellular-saver [on\|off] [--interval 30s] [--interfaces usb0,usb1] [--json]` | Show or update Cellular Saver |
| `netshift usage [reset] [--json]` | Per-interface RX/TX/total usage, or reset the counters |
| `netshift data-cap [on\|off] [--limit 5GB\|500MB] [--action alert\|pause] [--interfaces usb0] [--json]` | Show or update the cellular data cap |
| `netshift test-failover [--duration 15s] [--json]` | Run the timed backup self-test and wait for primary to return |
| `netshift thresholds [--latency 150ms] [--loss 20] [--interval 2s] [--cooldown 30s] [--recovery 60s] [--json]` | Show or update live failover / probe thresholds |
| `netshift profile [set <balanced\|gaming\|server>] [--json]` | Show the current profile and presets, or apply one live |
| `netshift nm [status\|mode <auto\|enabled\|disabled>] [--json]` | Show detected network managers or change coexistence mode |
| `netshift netmgr [status\|mode <auto\|enabled\|disabled>] [--json]` | Alias for `netshift nm` covering NetworkManager, systemd-networkd, netplan, and dhcpcd |
| `netshift balance [status\|set <off\|auto\|on>\|off\|auto\|on] [--allow-metered on\|off] [--weight iface=N] [--overflow-mbps N] [--overflow-latency-ms N] [--cooldown N] [--json]` | Show or update local load balancing |
| `netshift vpn [status\|mode <auto\|protect\|off>] [--json]` | Show detected VPN tunnels or change VPN coexistence mode |
| `netshift metrics [--range 24h\|7d] [--json]` | Historical latency and packet-loss buckets |
| `netshift notify [list\|on\|off\|test [channel]] [--json]` | List channels, master mute, or send a test alert |
| `netshift notify <channel> [on\|off\|set\|test]` | Enable, configure, or test Discord, Telegram, ntfy, webhook, Slack, email, Pushover, Gotify, or Teams |
| `netshift web-auth [status\|set\|disable]` | Show, set, or recover Web UI password protection |
| `netshift web lang [list\|auto\|code]` | Show, list, or set the default Web UI language |
| `netshift web trust-usb [on\|off\|status]` | Allow passwordless dashboard access over USB tethering |
| `netshift interfaces [--json]` | List every WAN with priority, role, state, metric, latency, and loss |
| `netshift interfaces reorder <iface1,iface2,...>` | Persist a new priority order |
| `netshift hooks [on\|off] [--on-failover cmd] [--on-failback cmd] [--on-degraded cmd] [--test event] [--json]` | Show, edit, or dry-run failover hooks |
| `netshift dns [status\|mode <auto\|off>\|flush] [--json]` | Show, set, or flush Linux DNS failover compatibility |
| `netshift conntrack [status\|mode <auto\|off>\|flush] [--json]` | Show, set, or flush targeted NAT conntrack cleanup |
| `netshift ipv6 [status\|mode <auto\|off>] [--json]` | Show or set IPv6 dual-WAN default-route failover |
| `netshift rpfilter [status\|mode <auto\|off>] [--json]` | Show or set automatic Linux reverse-path filtering |
| `netshift recovery [status\|enable\|disable\|set\|trigger <iface>] [--after 30s] [--cooldown 120s] [--scope usb\|all] [--max-attempts N] [--hook cmd] [--json]` | Show, toggle, tune, or manually run USB / modem auto-recovery |
| `netshift doctor [--json]` | Run read-only daemon, WAN, rp_filter, firewall, VPN, DNS, netmgr, conntrack, IPv6, and recovery checks |
| `netshift speedtest [iface] [--json]` | Run or show a per-interface speedtest |
| `netshift integrations [--json]` | Print Prometheus and Home Assistant endpoints plus sample YAML |
| `netshift history [--limit N] [--json]` | Recent failover/failback events |
| `netshift init [--output path]` | Write a commented starter config |
| `netshift validate [--config path]` | Strictly validate a config file |
| `netshift completion <bash\|zsh\|fish>` | Print a shell completion script |
| `netshift version` | Print version and build info |

Client commands talk to the daemon over `/run/netshift/netshift.sock` by default. Override with `--socket` or by pointing `--config` at a file that sets `api.socket`. After a packaged or one-line install, run client commands with `sudo` or add your user to the `netshift` group.

`netshift status` prints live RX/TX/total usage and, when enabled, Cellular Saver and Data Cap state. `netshift web-auth set` prompts without echoing the password; use `--password-stdin` for scripts. `netshift web-auth disable` is the SSH recovery path if the dashboard password is forgotten. `netshift notify` never prints raw webhook URLs, bot tokens, or other secrets.

## Configuration

Default path: `/etc/netshift/config.yaml`. See [`packaging/config.yaml`](packaging/config.yaml).

One-line and package installs bind the Web UI to `0.0.0.0:8085`. `netshift init` still writes the loopback default `127.0.0.1:8080`.

| Key | Default | Meaning |
| --- | --- | --- |
| `interfaces.primary.name` | `eth0` | Highest-priority WAN when `interfaces.chain` is omitted |
| `interfaces.backup.name` | `usb0` | Lowest-priority WAN, or `auto` to detect a USB tether |
| `interfaces.chain` | primary then backup | Optional ordered list of 2, 3, or more WANs |
| `interfaces.*.gateway` | empty | Optional static IPv4 gateway; empty means auto-detect |
| `interfaces.*.dns` | empty | Optional per-WAN DNS servers advertised in status |
| `dns.mode` | `auto` | `auto` re-syncs DNS after failover, `off` leaves the host resolver untouched |
| `dns.fallback_servers` | `1.1.1.1`, `8.8.8.8`, `9.9.9.9` | Public resolvers used when the active WAN DNS is missing or unreachable |
| `conntrack.mode` | `auto` | `auto` deletes NAT conntrack entries pinned to the old WAN IP after failover, `off` leaves conntrack untouched |
| `ipv6.mode` | `auto` | `auto` keeps IPv6 default-route metrics aligned with IPv4 and suppresses a leftover primary `::/0` when the backup is IPv4-only; `off` leaves IPv6 routes untouched |
| `rp_filter.mode` | `auto` | `auto` loosens strict `rp_filter=1` to `2` on managed WANs and never writes `0`; `off` leaves host sysctls untouched |
| `network_manager` | `auto` | `auto` coexists with NetworkManager, systemd-networkd, and dhcpcd; `enabled` always reconciles route metrics; `disabled` turns harmony off |
| `auto_dhcp` | `true` | Bring backup / USB tethering links up and lease IPv4 |
| `auto_detect_usb` | `true` | If backup is missing or down, detect `rndis_host` / `cdc_*` USB NICs |
| `eco_standby` | `true` | Cellular Saver master switch |
| `cellular_saver.interfaces` | empty (backup) | Standby interfaces Cellular Saver may slow down |
| `cellular_saver.interval_seconds` | `30` | Slow probe cadence in seconds (`5`–`300`) |
| `state_file` | `/var/lib/netshift/state.json` | Runtime UI/API overrides that survive restarts |
| `probes.targets` | `1.1.1.1`, `8.8.8.8`, `9.9.9.9` | Probe IPs (hostnames are rejected) |
| `probes.interval` | `2s` | Time between probe rounds |
| `probes.standby_probe_interval` | `30s` | Same slow cadence as `cellular_saver.interval_seconds` |
| `probes.timeout` | `1s` | Per-round timeout |
| `probes.methods` | `tcp`, `icmp` | Probe methods; no `ping` shell-outs |
| `probes.tcp_ports` | `443`, `53` | TCP ports tried in order |
| `probes.window` | `30s` | Rolling health window |
| `failover.packet_loss_threshold` | `20` | Percent loss that marks a WAN unstable |
| `failover.latency_threshold` | `150ms` | Average latency that marks a WAN unstable |
| `failover.min_samples` | `5` | Rounds required before loss/latency decisions |
| `failover.cooldown` | `30s` | Hold time after any switch |
| `failover.recovery_window` | `60s` | Continuous primary health required before failback |
| `routing.active_metric` | `100` | Default-route metric for the active WAN |
| `routing.standby_metric` | `500` | Default-route metric for the standby WAN |
| `api.socket` | `/run/netshift/netshift.sock` | CLI / API socket |
| `api.tcp_listen` | empty | Optional loopback `host:port` for the raw JSON API |
| `web.enabled` | `true` | Serve the embedded dashboard and PWA |
| `web.listen` | `127.0.0.1:8080` | Web UI bind address (`0.0.0.0:8085` after the installer or package) |
| `web.password` | empty | Optional password for HTTP Basic, Bearer, or the in-app login |
| `web.token` | empty | Optional separate bearer token |
| `web.language` | empty / auto | Default dashboard language (`en`, `he`, `ar`, `ru`, `es`, `pt`, `fr`, `de`, `zh`) |
| `history.path` | `/var/lib/netshift/history.jsonl` | Optional JSONL event log |
| `hooks.on_switch` | empty | Legacy executable run after a switch when newer hook keys are empty |
| `hooks.on_failover` / `on_failback` / `on_degraded` | empty | Asynchronous hook commands |
| `hooks.timeout` | `15s` | Hook timeout |
| `dns.mode` | `auto` | `auto` re-syncs DNS after failover, `off` leaves the host resolver untouched |
| `dns.fallback_servers` | `1.1.1.1`, `8.8.8.8`, `9.9.9.9` | Public resolvers used when the active WAN DNS is missing or unreachable |
| `conntrack.mode` | `auto` | `auto` deletes NAT conntrack entries pinned to the old WAN IP after failover, `off` leaves conntrack untouched |
| `ipv6.mode` | `auto` | `auto` keeps IPv6 default-route metrics aligned with IPv4 and suppresses a leftover primary `::/0` when the backup is IPv4-only; `off` leaves IPv6 routes untouched |
| `rp_filter.mode` | `auto` | `auto` loosens strict `rp_filter=1` to `2` on managed WANs and never writes `0`; `off` leaves host sysctls untouched |
| `network_manager` | `auto` | `auto` coexists with NetworkManager, systemd-networkd, and dhcpcd; `enabled` always reconciles route metrics; `disabled` turns harmony off |
| `prometheus.enabled` | `true` | Serve Prometheus text at `/metrics` |
| `notifications.enabled` | `false` | Master switch for Discord, Telegram, ntfy, Slack, email, Pushover, Gotify, Teams, and webhook alerts |
| `load_balance.mode` | `off` | `off` classic failover, `auto` Smart Overflow, `on` always split |
| `load_balance.allow_metered` | `false` | Allow Cellular Saver / metered / data-capped links into Auto and On |
| `load_balance.overflow_mbps` | `40` | Auto mode throughput trigger on the primary WAN |
| `load_balance.overflow_latency_ms` | `80` | Auto mode latency-under-load trigger |
| `load_balance.cooldown_sec` | `30` | Calm window before Auto returns to single-primary |
| `load_balance.weights` | equal (`1`) | Optional per-interface ECMP weights (`>= 1`) |
| `vpn.mode` | `auto` | `auto` protects full-tunnel VPNs, `protect` pauses ECMP for any tunnel, `off` disables automatic VPN roaming and ECMP pause |

Unknown YAML fields are rejected. Durations must include units (`30s`, `150ms`).

### Failover policy

1. Stay on the highest-priority healthy WAN.
2. If the active WAN is completely down (link, IPv4 address, gateway, or 100% probe loss), fail over immediately to the next usable WAN in the chain.
3. If the active WAN is unstable across the rolling window (loss **or** latency) **and** a lower-priority WAN is healthy, fail over.
4. After a switch, wait out `cooldown`.
5. Fail back up the chain only after a higher-priority WAN has been continuously healthy for `recovery_window`.
6. `netshift switch` enters manual mode; health changes do not move traffic until `netshift auto`.
7. The active WAN gets `routing.active_metric` (default 100). Standby WANs get staggered higher metrics starting at `routing.standby_metric`.

A single dead probe target does not fail a round: with the default three targets, two must succeed.

## systemd

The one-line installer and the `.deb` / `.rpm` packages install `/etc/systemd/system/netshift.service`, enable it, and start it. For a source build:

```bash
sudo useradd --system --home /var/lib/netshift --shell /usr/sbin/nologin netshift
sudo make install
sudo netshift init --output /etc/netshift/config.yaml
sudoedit /etc/netshift/config.yaml

sudo systemctl daemon-reload
sudo systemctl enable --now netshift
sudo systemctl status netshift
sudo netshift status
```

The unit runs as `netshift` with `User=netshift`, `StateDirectory=netshift`, `CAP_NET_ADMIN`, `CAP_NET_RAW`, and `CAP_NET_BIND_SERVICE` (the last is needed to bind the DHCPv4 client port). Port `8085` does not need extra bind capabilities. Client commands need permission to open the socket; use `sudo` or add your user to the `netshift` group and ensure `/run/netshift` is group-accessible.

Useful checks:

```bash
# Confirm both WANs are up before starting the daemon
ip -br addr
ip route show default

# Watch metrics after a switch
ip route show default
journalctl -u netshift -f

# Simulate primary loss (replace eth0 with your primary)
sudo ip link set eth0 down
sudo netshift status
sudo ip link set eth0 up
```

USB tethering interfaces often disappear and return as the same name with a new address. The daemon re-inspects link, address, and gateway on every probe round and reconciles default-route metrics if NetworkManager or `systemd-networkd` renews DHCP routes.

To remove a one-line install while keeping config and state:

```bash
curl -fsSL https://raw.githubusercontent.com/MatanBoo/netshift/main/scripts/install.sh | sudo sh -s -- --uninstall
# optional cleanup:
# sudo rm -rf /etc/netshift /var/lib/netshift
```

## Auto-DHCP and USB tethering

On a headless server, plugging in an Android phone often creates a predictable name such as `enxXXXXXXXXXXXX` instead of `usb0`, and the link stays DOWN until something runs DHCP. With `auto_dhcp: true` (the default), netshift:

1. Detects a USB tethering netdev by driver (`rndis_host`, `cdc_ether`, `cdc_ncm`, `ipheth`, `qmi_wwan`, `cdc_mbim`) when the backup name is `auto` or the configured backup is missing/down.
2. Brings that backup link UP. The primary WAN is never touched.
3. Requests an IPv4 lease with the built-in DHCPv4 client, applies the address, and installs the backup default route at `routing.standby_metric` so it cannot beat the primary.
4. Renews the lease in the background, and stops immediately if Auto-DHCP is turned off or the USB device is unplugged.

If the backup interface already has an IPv4 address and default route, Auto-DHCP leaves it alone. Auto-DHCP also skips a backup that NetworkManager, systemd-networkd, or dhcpcd already manages. Disable the feature with `auto_dhcp: false`, `netshift auto-dhcp off`, or the **Auto-DHCP** switch in the Web UI when you want the OS manager to own DHCP exclusively.

The systemd service runs as `netshift`, so `/etc/netshift/config.yaml` is usually read-only. Toggling Auto-DHCP, Eco Standby, or notifications from the UI still updates the running daemon and writes `/var/lib/netshift/state.json` (`0600`). On the next start, those runtime overrides are loaded after `config.yaml`. Delete `state.json` to fall back to the YAML file.

## Cellular Saver (Eco Standby)

USB-tethered phones keep their cellular radio awake when a standby link is probed every 2 seconds. Cellular Saver is **on by default**. While the active WAN is healthy, selected standby interfaces are probed every `cellular_saver.interval_seconds` (`30` by default, `5`–`300`). An empty interface list means the backup WAN.

The active link always stays on `probes.interval`. The moment that active link drops or degrades, selected interfaces immediately return to full-speed probing. The health window expands to cover the slower cadence so the UI does not mark a healthy standby link as stale or degraded.

Configure it in `config.yaml` or from the collapsible **Cellular Saver** section in the dashboard. `POST /api/v1/eco-standby` accepts `enabled`, `interfaces`, and `interval_seconds`, including the older `{"enabled":true}` body.

## Web UI and mobile PWA

The dashboard is served by the daemon itself. After `netshift` is running:

```bash
sudo netshift status          # prints the Web UI listen address when enabled
```

After a one-line or package install, open `http://<server-lan-ip>:8085`. A source `netshift init` config listens on `http://127.0.0.1:8080` until you change `web.listen`. The page shows the active WAN, Auto / Manual Override, daemon uptime, per-interface health, live latency sparklines, data usage, a 24h/7d history chart, failover history, an **Auto-DHCP** toggle, **Cellular Data Cap**, **Test Failover**, collapsible **Cellular Saver** and **Advanced Settings**, and a native-name language menu for English, עברית, العربية, Русский, Español, Português, Français, Deutsch, and 中文. Status pills cover Healthy, Degraded, Down, Active, and Standby. Dark and light mode follow the system theme, with a manual toggle. Hebrew and Arabic switch the layout to RTL. Until a browser saves a language choice, the dashboard uses `web.language` when set, otherwise the browser language, otherwise English.

Live updates use Server-Sent Events at `/api/v1/events`. If the stream drops, the UI falls back to polling.

### Reach it from a phone on the LAN or Tailscale

Installer and package configs already bind `0.0.0.0:8085`. For a source install, edit `/etc/netshift/config.yaml`:

```yaml
web:
  enabled: true
  listen: 0.0.0.0:8085
  password: "choose-a-long-password"
  token: ""
```

Then restart the daemon: `sudo systemctl restart netshift`. From a phone or laptop, open `http://<server-lan-ip>:8085` or `http://<tailscale-name>:8085`.

Leave `password` empty only on a trusted network. When a password or token is set, `/api/` requires HTTP Basic Auth, `Authorization: Bearer …`, or the in-app login form. The Unix-socket CLI is unchanged.

To keep the UI local-only, set `listen: 127.0.0.1:8085` and use an SSH tunnel:

```bash
ssh -L 8085:127.0.0.1:8085 user@homelab
```

### Install the PWA

- **Android / Chrome:** open the dashboard, then Menu → Install app / Add to Home screen.
- **iPhone / Safari:** open the dashboard, tap Share → Add to Home Screen.

The installed app caches the shell (HTML, CSS, JS, icons). Live `/api/` responses are never cached.

## Android App (APK)

A native Android companion lives in [`android/`](android/). It is a full control surface for the same daemon API as the Web UI, plus a one-tap fullscreen kiosk mode for a spare phone that stays plugged into the Linux server over USB tethering — for example a Samsung Galaxy A12 on LineageOS 20 / Android 13.

The app uses a native bottom-navigation layout: Status, Links, Network, Events, and Settings. Status stays the live dashboard. Links, Network, and Settings open as named menus, and the search icon autocompletes those menu names in the current UI language. It covers live WAN cards, Auto/Primary/Backup switching, load balancing, priority reorder, failover profiles and thresholds, Auto-DHCP, VPN/DNS/network-manager/conntrack/IPv6/rp_filter/recovery, speedtest, doctor, support bundle, Cellular Saver, data usage and cap, notifications, hooks, password protection, passwordless USB tethering, integrations, raw YAML config with Safe Apply confirm/rollback, and the failover timeline. The language control cycles English, עברית, العربية, Русский, Español, Português, Français, Deutsch, and 中文, stays in sync with the daemon `web.language` setting, and flips the layout to RTL for Hebrew and Arabic. The kiosk screen keeps the color-coded always-on display: green when the primary WAN is healthy, amber on failover, and red when the active link is degraded or the server is unreachable.

### Install on a Galaxy A12 (or any Android 5.0+ phone)

1. Download `netshift-android.apk` from [GitHub Releases](https://github.com/MatanBoo/netshift/releases) if the release includes it. The `v0.6.0-beta` release and earlier ones do not include an APK; for now, [build it locally](#build-the-apk) and copy the resulting APK to `netshift-android.apk`.
2. Enable USB debugging on the phone, or copy the APK onto the device and allow installs from that source.
3. Sideload:

```bash
adb install -r netshift-android.apk
```

4. Open **netshift**. On first launch the app searches USB tethering (`rndis0`, `usb0`, `ncm0`, `eth*`) and shows **Searching for netshift over USB...**. Tap **Auto-connect over USB** to retry. If the server is found and no password is required — or **Allow passwordless access over USB tethering** is on — the dashboard opens immediately. If a password is required, the USB URL is filled in and the app asks only for the password. You can also enter the server URL (`http://<server-lan-ip>:8085`, the USB-tether gateway, or a Tailscale name such as `http://<tailscale-name>:8085`), optionally add the Web UI password, tap **Test connection**, then **Save**.
5. Leave the phone on a stand next to the server. **Keep screen on** is enabled by default (and also while charging). Night dim schedule defaults to 22:00–07:00; tap the screen to wake, and failover/outage alerts also restore brightness. **Start on boot** relaunches the dashboard after a reboot.

The app talks to the same Web UI API as the dashboard: `POST /api/v1/login` (session cookie `netshift_session` plus `Authorization: Bearer`), `GET /api/v1/events` for live SSE snapshots, and the same mutation endpoints used by the browser. If SSE drops, it reconnects and falls back to polling `/api/v1/status`. Successful Web UI or Android mutations push a fresh SSE snapshot immediately so both surfaces stay in sync. Cleartext HTTP is allowed so LAN, USB tethering, and Tailscale URLs work without TLS. If the USB-tether DHCP address changes after a replug or reboot, the app retries the last good URL, an optional fallback URL, then re-runs USB discovery on port 8085 before scanning the local `/24`. Setup errors distinguish timeout/firewall, connection refused/wrong port, unreachable host, DNS, and password failures. Optional older-server endpoints that return 404 are hidden instead of crashing the app.

Passwordless USB access is off by default (`web.trust_usb_tether` / `netshift web trust-usb on`). When enabled, only a phone whose TCP peer address is on the server USB tether subnet can skip the dashboard password. LAN, Wi-Fi, Tailscale, and `X-Forwarded-For` still require the password.

The APK supports Android 5.0+ (`minSdk 21`) so older spare phones can be reused as dedicated displays.

### Build the APK

```bash
cd android
./gradlew testDebugUnitTest
./gradlew assembleDebug     # app/build/outputs/apk/debug/app-debug.apk
./gradlew assembleRelease   # sideload-signed release APK
```

The current release workflow is configured to attach `netshift-android.apk` to new tagged GitHub Releases (not included in `v0.6.0-beta` or earlier). Pull requests that touch `android/` also upload a debug APK artifact from the Android workflow.

## Desktop app (Linux)

A native Qt desktop client lives in [`desktop/`](desktop/). It is aimed at everyday Linux machines (home PCs and gaming laptops), not at a server dashboard. Debian 13 (trixie) is the first target; the PySide6 UI is portable for a later Windows build.

The window uses sidebar navigation (Overview, Links, Network, History, Settings), menu search with autocomplete, a system tray icon that follows the active link, desktop notifications, and the same nine languages as the Web UI, including Hebrew and Arabic RTL. Closing the window leaves the app in the tray. Start-on-login is an XDG autostart entry and can be toggled in Settings.

The app is a client of the local daemon. It prefers `/run/netshift/netshift.sock` when the current user can open it (add the user to the `netshift` group), then falls back to `http://127.0.0.1:8085` and the Web UI password. Live updates use `/api/v1/events`, with reconnect and polling if the stream drops. Every action goes through the daemon API, so the CLI, Web UI, Android app, and desktop stay in sync.

Once the package is published:

```bash
sudo apt install netshift-desktop
```

`netshift-desktop` depends on the `netshift` daemon package, so APT installs and starts the service automatically. On a laptop the desktop package binds the Web UI to `127.0.0.1:8085`, leaves NetworkManager in charge of Wi-Fi and Ethernet, sets `auto_dhcp` off, sets primary to `auto` so the current Wi-Fi or Ethernet uplink is followed across roam and sleep, and sets backup to `auto` so a phone USB or Bluetooth tether or a second adapter can appear later. A port with no carrier, address, or gateway is not a connection. With one usable link the daemon stays in monitor-only mode and the app says there is no backup yet. Installing `netshift` alone still uses the existing server defaults: explicit interfaces such as `eth0` and `usb0`, and the LAN Web UI listen address when configured. The same safety rules apply on a server: a missing or cable-less backup never takes the primary default route with it, and Auto-DHCP does not run on a NIC with no carrier.

Until then, run it from a checkout after installing the Qt bindings:

```bash
sudo apt install python3-pyside6.qtwidgets
PYTHONPATH=desktop python3 -m netshift_desktop
```

If the daemon is missing or stopped, the window stays responsive and shows **Install / Start service**. That button uses PolicyKit (`pkexec`) to run the same action as `sudo netshift service start` (or install the package first). The package adds the installing user (`SUDO_USER` or `PKEXEC_UID`) to the `netshift` group when that user is known. Otherwise join the group yourself and log out and back in:

```bash
sudo usermod -aG netshift $USER
```

## Notifications

`netshift` can send failover, failback, manual-switch, and link up/down alerts to Discord, Telegram, ntfy, Slack, email (SMTP with STARTTLS on 587 or implicit TLS on 465), Pushover, Gotify, Microsoft Teams, or a generic JSON webhook. Delivery is asynchronous with a short HTTP timeout, so a slow endpoint never delays routing.

Configure channels in `/etc/netshift/config.yaml`, from the dashboard **Alerts & Automation** category, or with `netshift notify <channel> set`:

```yaml
notifications:
  enabled: true          # master mute switch; saved URLs/tokens stay in place
  events:
    failover: true
    failback: true
    manual: true
    link_down: true
    link_up: true
  discord:
    enabled: true
    webhook_url: "https://discord.com/api/webhooks/..."
  telegram:
    enabled: false
    bot_token: ""
    chat_id: ""
  ntfy:
    enabled: false
    server_url: https://ntfy.sh
    topic: ""
    token: ""
  webhook:
    enabled: false
    url: ""
    headers: {}
  slack:
    enabled: false
    webhook_url: ""
  email:
    enabled: false
    host: smtp.example.com
    port: 587
    username: ""
    password: ""
    from: netshift@example.com
    to: ops@example.com
  pushover:
    enabled: false
    api_token: ""
    user_key: ""
    priority: ""
  gotify:
    enabled: false
    server_url: ""
    app_token: ""
    priority: 5
  teams:
    enabled: false
    webhook_url: ""
```

Each channel has its own `enabled` flag, so you can turn Discord off without deleting the webhook URL. The Web UI master toggle mutes every channel in one click.

- `GET /api/v1/notifications` returns the live settings with secrets masked
- `POST /api/v1/notifications` updates the master switch, event triggers, and channel settings
- `POST /api/v1/notifications/test` sends a real test (`{"channel":"discord"}` or all enabled channels)

When `web.password` or `web.token` is set, those endpoints use the same auth as the rest of `/api/`. Notification changes persist to `state.json` even when `config.yaml` is read-only.

### Preview without a multi-WAN lab

```bash
go run -tags preview ./internal/web/preview
```

That serves the real embedded UI against sample primary/backup state, sparklines, and history.

## Local API

Unix-socket control endpoints speak JSON.

- `GET /v1/status`
- `GET /v1/balance`
- `POST /v1/balance` body `{"mode":"auto","allow_metered":false,"overflow_mbps":40}`
- `GET /v1/vpn`
- `POST /v1/vpn` body `{"mode":"auto"}`
- `POST /v1/switch` body `{"target":"primary"}` (`backup` or an interface name also work)
- `POST /v1/auto`
- `POST /v1/auto-dhcp` body `{"enabled":true}`
- `POST /v1/eco-standby` body `{"enabled":true,"interfaces":["usb0"],"interval_seconds":30}`
- `GET /v1/history?limit=20`
- `POST /v1/usage/reset`
- `GET /v1/metrics?range=24h` (`7d` also works)
- `POST /v1/failover/test` body `{"duration_seconds":15}` (max 60)
- `POST /v1/data-cap` body `{"enabled":true,"limit_value":20,"limit_unit":"GB","action":"alert_only"}`
- `POST /v1/thresholds` body `{"latency_threshold_ms":150,"packet_loss_threshold":20,"probe_interval":"2s"}`
- `GET /v1/notifications`
- `POST /v1/notifications` body `{"enabled":false}`
- `POST /v1/notifications/test`
- `GET /v1/auth`
- `POST /v1/auth` body `{"action":"set","password":"..."}` or `{"action":"disable"}`
- `GET /v1/web-lang`
- `POST /v1/web-lang` body `{"language":"he"}` or `{"language":"auto"}`

The Web UI uses the same operations under `/api/v1/`, plus `GET /api/v1/events` for SSE, `GET /api/v1/auth-status`, `GET /api/v1/ui`, `POST /api/v1/login`, and `POST /api/v1/auth`. Dashboard password changes still require the current password; the Unix-socket `/v1/auth` recovery path does not. `GET /api/v1/status` includes `eco_standby`, `cellular_saver`, `backup_probe_interval`, per-interface usage, `data_cap`, and live `thresholds`.

Example:

```bash
curl --unix-socket /run/netshift/netshift.sock http://localhost/v1/status
```

Set `api.tcp_listen: "127.0.0.1:9473"` only if you need a loopback TCP bind of the raw JSON API.

## Build and test

```bash
make test-race          # go test -race ./...
make build
make dist               # linux/amd64 and linux/arm64
```

Cross-compiled binaries are written to `dist/`. The current release workflow publishes `.tar.gz`, `.deb`, `.rpm`, `netshift-android.apk`, and `checksums.txt`. Releases up to `v0.6.0-beta` do not include the APK.

Android companion:

```bash
cd android
./gradlew testDebugUnitTest assembleDebug assembleRelease
```

## FAQ

**Does netshift take my main connection down?**

No, not when switching between connections. Failover changes default-route metrics so traffic leaves through the chosen link. Separately, USB / modem auto-recovery (enabled by default) can briefly bounce a stalled USB link, including a USB adapter used as the primary connection, or any interface if you set `recovery.scope: all`. Disable it with `netshift recovery disable`.

**Will it use my phone's cellular data all the time?**

By default, no. Traffic stays on the highest-priority healthy link, and Cellular Saver slows probes on the standby phone link. Load Balancing is off by default, and cellular / metered links stay out of it unless `load_balance.allow_metered` is enabled.

**Does it work with Tailscale, WireGuard, or other VPNs?**

Yes. `vpn.mode: auto` detects common VPN tunnels, never treats them as WANs, and moves VPN endpoint routes along on failover.

**Does it work with Docker?**

Yes. Container and VM interfaces such as `docker0` and `br-*` are never treated as WAN links. To run netshift itself in a container, see [docs/docker.md](docs/docker.md).

**Can I run it on a Raspberry Pi?**

Yes, on 64-bit Raspberry Pi OS with the APT repository or the `arm64` `.deb`. See [docs/raspberry-pi.md](docs/raspberry-pi.md).

**How do I undo a bad config change from the dashboard?**

Use Safe Apply. In the dashboard, leave **Safe Apply (60s auto-rollback)** enabled when saving the YAML editor; netshift restores the previous config unless you confirm within 60 seconds, and you can roll back immediately from the banner. From the CLI, `netshift config apply <path> --confirm` restores the previous config and routes if you do not confirm within 60 seconds.

## Support

netshift is free and open source. If you enjoy using it and want to support development, you can buy me a coffee on [Ko-fi](https://ko-fi.com/pizzaboo).

Follow the project's news and updates on X: [@MatanBoo1](https://x.com/MatanBoo1).

## License

Apache License 2.0. See [LICENSE](LICENSE).

Copyright 2026 Matan Agai / MatanBoo.
