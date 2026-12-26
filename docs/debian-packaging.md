# Debian packaging

This tree includes a Debian Policy-compliant `debian/` directory so `netshift`
can be built as a source and binary package for the official archive.

The GitHub Release `.deb` / `.rpm` files are still produced with `nfpm`. Those
packages install the same man pages and shell completions.

## Build dependencies

On Debian 13 or newer:

```bash
sudo apt-get update
sudo apt-get install -y debhelper dh-sequence-golang golang-go golang-any lintian devscripts \
  golang-github-vishvananda-netlink-dev \
  golang-github-vishvananda-netns-dev \
  golang-golang-x-crypto-dev \
  golang-golang-x-net-dev \
  golang-golang-x-sys-dev \
  golang-gopkg-yaml.v3-dev
```

`go.mod` lists the same six libraries. The Debian build uses the archive
`-dev` packages and does not download modules.

## Build the package

From the repository root:

```bash
dpkg-buildpackage -us -uc -b
```

That writes `../netshift_0.5.0~beta-1_<arch>.deb`.

To build the source package as well:

```bash
dpkg-buildpackage -us -uc -S
```

A local unsigned rebuild that skips the package tests:

```bash
DEB_BUILD_OPTIONS=nocheck dpkg-buildpackage -us -uc -b
```

## Verify with lintian

```bash
lintian --fail-on error ../netshift_*.deb
lintian --fail-on error,warning ../netshift_*.deb
```

CI builds the binary package and fails on lintian errors.

## What the Debian package installs

| Path | Purpose |
| --- | --- |
| `/usr/bin/netshift` | Daemon, CLI, and embedded Web UI |
| `/usr/sbin/netshiftd` | Wrapper that runs `netshift daemon` |
| `/lib/systemd/system/netshift.service` | systemd unit |
| `/etc/netshift/config.yaml` | Default configuration |
| `/usr/lib/sysctl.d/90-netshift.conf` | Loose reverse-path filtering drop-in |
| `/usr/share/man/man1/netshift.1.gz` | CLI manual |
| `/usr/share/man/man8/netshiftd.8.gz` | Daemon manual |
| `/usr/share/man/man5/netshift.yaml.5.gz` | Configuration manual |
| `/usr/share/bash-completion/completions/netshift` | bash completion |
| `/usr/share/zsh/vendor-completions/_netshift` | zsh completion |
| `/usr/share/fish/vendor_completions.d/netshift.fish` | fish completion |

After install:

```bash
sudo systemctl status netshift
man netshift
man netshiftd
man netshift.yaml
netshift completion bash
```
