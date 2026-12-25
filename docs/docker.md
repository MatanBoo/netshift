# Docker and Docker Compose

`netshift` needs the host network stack. Run it with `network_mode: host` and `CAP_NET_ADMIN` / `CAP_NET_RAW`. A bridged container cannot see `usb0`, `wlan0`, or the host default route.

The image is a multi-stage build: a static Go binary on Alpine with `ca-certificates` (HTTPS notifications and speedtest) and `/bin/sh` (optional failover hooks). Routing uses netlink, so `iproute2` is not installed.

## Quick start

```bash
git clone https://github.com/MatanBoo/netshift.git
cd netshift
docker compose up -d --build
```

Open `http://<host-lan-ip>:8085`. Check health with:

```bash
docker exec netshift netshift status
```

The packaged config listens on `0.0.0.0:8085` and expects `eth0` + `usb0`. Edit the config volume before relying on failover:

```bash
docker run --rm -v netshift_netshift-config:/cfg alpine cat /cfg/config.yaml
```

Or bind-mount a host directory in `docker-compose.yml`:

```yaml
volumes:
  - ./netshift-config:/etc/netshift
```

Put a copy of [`packaging/config.yaml`](../packaging/config.yaml) in that directory and set the real interface names.

## Capabilities and privileges

The Compose file adds only `NET_ADMIN` and `NET_RAW`. Docker already grants `NET_BIND_SERVICE`, which the built-in DHCPv4 client needs for UDP/68. Do not use `--privileged` unless a locked-down runtime strips those capabilities.

## Persistence

| Path | Purpose |
| --- | --- |
| `/etc/netshift` | `config.yaml` |
| `/var/lib/netshift` | `state.json`, history, metrics, usage |

## Reverse path filtering

Dual-WAN failover and ECMP need loose reverse-path filtering. With `rp_filter.mode: auto`, netshift writes `2` on managed WAN interfaces when the effective value is strict `1`. It never disables filtering. If the container cannot write `/proc/sys`, doctor reports the problem and the daemon keeps running. Prefer host networking so those sysctls are the host values.

## Host containers and conntrack

When netshift itself runs on a Docker, Podman, LXC, or libvirt host, container and VM bridges such as `docker0`, `br-*`, `virbr*`, and `podman*` are never selected as WAN links. After a WAN failover, `conntrack.mode: auto` deletes only NAT entries pinned to the previous WAN IP. Install `conntrack` on the host if you want that cleanup; a missing binary is reported as unavailable and does not block failover.

## DNS compatibility

If `dns.mode` is `auto` and `resolvectl` is absent, `netshift` may rewrite `/etc/resolv.conf` when the current public/ISP resolvers fail a probe on the active WAN. Inside Docker that is the container file unless you bind-mount the host resolver. Set `dns.mode: off` unless you mount `/etc/resolv.conf`.

## USB tethering

Plug the phone into the host. Auto-DHCP can bring the tether up from inside the container because the host network namespace is shared. Keep NetworkManager from fighting the same NIC, or turn Auto-DHCP off if the host already leases IPv4.

## Raspberry Pi

Use a 64-bit OS so the `arm64` image and `.deb` match `aarch64`. See [raspberry-pi.md](raspberry-pi.md).
