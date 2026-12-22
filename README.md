# netshift

Lightweight Linux dual-WAN failover daemon and CLI. `netshift` keeps two uplinks online at the same time, probes each one independently, and moves the IPv4 default route when the primary WAN disconnects or stays unstable.

Typical home-server layout:

- **Primary:** Ethernet or Wi-Fi (for example a TP-Link Archer T4U)
- **Backup:** Android USB tethering (`usb0` or `enx…`)

Phase 1 is the daemon, CLI, and local JSON API. The control plane is already split so a later Web UI / PWA can sit on the same Unix socket or optional loopback TCP bind.

## Architecture

```
                 ┌──────────────┐
   CLI / future  │  JSON API    │  Unix socket (optional localhost TCP)
   Web UI  ─────►│  /v1/status  │
                 │  /v1/switch  │
                 │  /v1/auto    │
                 │  /v1/history │
                 └──────┬───────┘
                        │
                 ┌──────▼───────┐
                 │    daemon    │
                 │ state machine│
                 └──┬────────┬──┘
                    │        │
         ┌──────────▼──┐  ┌──▼──────────┐
         │ per-WAN     │  │ netlink     │
         │ probes      │  │ route metric│
         │ TCP / ICMP  │  │ reconciler  │
         └─────────────┘  └─────────────┘
```

- One static Go binary: `netshift`
- Each WAN is probed on its own sockets (`SO_BINDTODEVICE` + source IP) so checks cannot leak onto the other uplink
- Multiple probe targets; a round succeeds only when a majority of targets succeed
- Rolling window tracks packet loss, average latency, and p95 latency
- Failover triggers on link/IP/gateway loss **or** sustained loss/latency
- Failback waits for a cooldown and a continuous primary recovery window
- Default-route metrics are rewritten with netlink; interfaces are never taken down
- Routing and probing sit behind Go interfaces so the state machine is unit-tested without root

## Requirements

- Linux with netlink routing (Debian 13 or another current distro)
- Go 1.24+ to build (the version shipped in Debian 13)
- `CAP_NET_ADMIN` and `CAP_NET_RAW` for the daemon (provided by the systemd unit)

## Quickstart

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

## CLI

| Command | Purpose |
| --- | --- |
| `netshift daemon [--config path]` | Run the monitoring and failover service |
| `netshift status [--json]` | Active interface, mode, per-WAN health, uptime, last switch |
| `netshift switch <primary\|backup\|iface>` | Force traffic onto one WAN and enter manual mode |
| `netshift auto` | Return to automatic failover |
| `netshift history [--limit N] [--json]` | Recent failover/failback events |
| `netshift init [--output path]` | Write a commented starter config |
| `netshift validate [--config path]` | Strictly validate a config file |
| `netshift version` | Print version and build info |

Client commands talk to the daemon over `/run/netshift/netshift.sock` by default. Override with `--socket` or by pointing `--config` at a file that sets `api.socket`.

## Configuration

Default path: `/etc/netshift/config.yaml`. See [`packaging/config.yaml`](packaging/config.yaml).

| Key | Default | Meaning |
| --- | --- | --- |
| `interfaces.primary.name` | `eth0` | Preferred WAN |
| `interfaces.backup.name` | `usb0` | Backup WAN |
| `interfaces.*.gateway` | empty | Optional static IPv4 gateway; empty means auto-detect |
| `probes.targets` | `1.1.1.1`, `8.8.8.8`, `9.9.9.9` | Probe IPs (hostnames are rejected) |
| `probes.interval` | `2s` | Time between probe rounds |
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
| `api.tcp_listen` | empty | Optional loopback `host:port` for a future UI |
| `history.path` | `/var/lib/netshift/history.jsonl` | Optional JSONL event log |
| `hooks.on_switch` | empty | Optional executable run after a switch |

Unknown YAML fields are rejected. Durations must include units (`30s`, `150ms`).

### Failover policy

1. Stay on primary while it is healthy.
2. If primary is completely down (link, IPv4 address, gateway, or 100% probe loss) and backup still has connectivity, fail over immediately.
3. If primary is unstable across the rolling window (loss **or** latency) **and** backup is healthy, fail over.
4. After a switch, wait out `cooldown`.
5. Fail back only after primary has been continuously healthy for `recovery_window`.
6. `netshift switch` enters manual mode; health changes do not move traffic until `netshift auto`.

A single dead probe target does not fail a round: with the default three targets, two must succeed.

## systemd (Debian 13)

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

The unit runs as `netshift` with only `CAP_NET_ADMIN` and `CAP_NET_RAW`. Client commands need permission to open the socket; use `sudo` or add your user to the `netshift` group and ensure `/run/netshift` is group-accessible.

Useful checks on Debian 13:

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

## Local API

All control endpoints speak JSON.

- `GET /v1/status`
- `POST /v1/switch` body `{"target":"primary"}` (`backup` or an interface name also work)
- `POST /v1/auto`
- `GET /v1/history?limit=20`

Example:

```bash
curl --unix-socket /run/netshift/netshift.sock http://localhost/v1/status
```

Set `api.tcp_listen: "127.0.0.1:9473"` only if you need a loopback TCP listener.

## Build and test

```bash
make test-race          # go test -race ./...
make build
make dist               # linux/amd64 and linux/arm64
```

Cross-compiled binaries are written to `dist/`.

## License

Apache License 2.0. See [LICENSE](LICENSE).

Copyright 2026 Matan Agai / MatanBoo.
