# Raspberry Pi

Use 64-bit Raspberry Pi OS (`aarch64`). The published packages and APT repository ship `arm64` builds for Pi 3, Pi 4, Pi 5, and other 64-bit boards. 32-bit `armhf` is not published.

## APT install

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

Confirm the architecture first:

```bash
uname -m    # aarch64
```

The one-line installer and the `arm64` `.deb` from [GitHub Releases](https://github.com/MatanBoo/netshift/releases) work the same way.

## USB tethering on Pi OS

1. Enable USB tethering on the phone.
2. Plug the phone into the Pi.
3. Leave `auto_dhcp: true` (the package default) so netshift can bring the tether up and lease IPv4 when NetworkManager, systemd-networkd, or dhcpcd is not already doing that.
4. Set `interfaces.primary.name` to the Pi uplink (`eth0`, `wlan0`, or `end0` on some Pi OS images) and `interfaces.backup.name` to `auto` or the tether name (`usb0` / `enx…`).

```bash
ip -br addr
sudo netshift status
```

If NetworkManager, systemd-networkd, or dhcpcd already manages the tether, Auto-DHCP skips that interface automatically. You can still turn Auto-DHCP off with `sudo netshift auto-dhcp off`.

USB / modem auto-recovery is on by default. If the phone stays visible as `usb0` / `enx…` but probes fail, netshift bounces that link unless you took it down yourself. Disable it with `sudo netshift recovery disable`.

## Low-footprint tips

- Prefer Raspberry Pi OS Lite. The daemon is a single static binary and used about 14 MB RAM on the Debian 13 test host.
- Keep Cellular Saver on so a standby phone is probed every 30s instead of every 2s.
- Bind the Web UI to the LAN only if you need it: the package default is `0.0.0.0:8085`. Set a password before exposing it beyond a trusted network. Raw config view/apply in the dashboard stays blocked until that password exists.
- Runtime state is written to `/var/lib/netshift/state.json` only when settings or usage actually change, which reduces SD-card wear on Pi hosts.
- Docker also works on 64-bit Pi OS; see [docker.md](docker.md). Host networking is required.

## systemd

The `.deb` enables `netshift.service`. Useful checks:

```bash
sudo systemctl status netshift
sudo netshift status
journalctl -u netshift -f
```
