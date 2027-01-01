#!/bin/sh
# Build a signed APT repository from published GitHub Release .deb assets.
#
# Required environment:
#   APT_GPG_PRIVATE_KEY   ASCII-armored private key used to sign Release
# Optional:
#   APT_GPG_PASSPHRASE    Passphrase for that key
#   GITHUB_TOKEN          Token for GitHub API / release downloads
#   GITHUB_REPOSITORY     owner/repo (default: MatanBoo/netshift)
#   RELEASE_TAG           If set, still rebuilds from every published .deb so
#                         the pool stays complete; the tag must exist.
#   APT_OUT               Output directory (default: ./apt-dist)
#   SITE_DIR              Landing site directory copied to the Pages root
#
# Layout written to $APT_OUT:
#   pool/main/n/netshift/*.deb
#   dists/stable/main/binary-{amd64,arm64}/Packages{,.gz}
#   dists/stable/Release, InRelease, Release.gpg
#   gpg.key, netshift-archive-keyring.gpg

set -eu

REPO="${GITHUB_REPOSITORY:-MatanBoo/netshift}"
API="https://api.github.com/repos/${REPO}"
OUT="${APT_OUT:-apt-dist}"
SITE_DIR="${SITE_DIR:-site}"
PAGES_DIR="${PAGES_DIR:-pages-dist}"
TAG="${RELEASE_TAG:-}"

log() { printf '%s\n' "$*"; }
die() { printf 'build-apt-repo: %s\n' "$*" >&2; exit 1; }

need() {
	command -v "$1" >/dev/null 2>&1 || die "need $1 on PATH"
}

need curl
need gpg
need dpkg-scanpackages
need gzip
need python3
need sha256sum

if [ -z "${APT_GPG_PRIVATE_KEY:-}" ]; then
	die "APT_GPG_PRIVATE_KEY is not set. Add the ASCII-armored APT signing key as a GitHub Actions secret before publishing the repository."
fi

auth_header() {
	if [ -n "${GITHUB_TOKEN:-}" ]; then
		printf 'Authorization: Bearer %s' "$GITHUB_TOKEN"
	fi
}

api_get() {
	_api_url=$1
	if [ -n "${GITHUB_TOKEN:-}" ]; then
		curl -fsSL -H "Accept: application/vnd.github+json" -H "$(auth_header)" -H "X-GitHub-Api-Version: 2022-11-28" "$_api_url"
	else
		curl -fsSL -H "Accept: application/vnd.github+json" -H "X-GitHub-Api-Version: 2022-11-28" "$_api_url"
	fi
}

download() {
	_download_url=$1
	_download_dest=$2
	if [ -n "${GITHUB_TOKEN:-}" ]; then
		curl -fsSL -H "$(auth_header)" -o "$_download_dest" "$_download_url"
	else
		curl -fsSL -o "$_download_dest" "$_download_url"
	fi
}

workdir=$(mktemp -d)
trap 'rm -rf "$workdir"' EXIT

GNUPGHOME="${workdir}/gnupg"
export GNUPGHOME
mkdir -p "$GNUPGHOME"
chmod 0700 "$GNUPGHOME"

printf '%s\n' "$APT_GPG_PRIVATE_KEY" | gpg --batch --import >/dev/null
key_fpr=$(gpg --batch --list-secret-keys --with-colons | awk -F: '/^fpr:/ { print $10; exit }')
[ -n "$key_fpr" ] || die "imported APT_GPG_PRIVATE_KEY but found no secret key fingerprint"

gpg_sign() {
	_sign_infile=$1
	_sign_outfile=$2
	_sign_mode=$3
	if [ -n "${APT_GPG_PASSPHRASE:-}" ]; then
		passfile="${workdir}/gpg-pass"
		printf '%s' "$APT_GPG_PASSPHRASE" > "$passfile"
		chmod 0600 "$passfile"
		if [ "$_sign_mode" = "clear" ]; then
			gpg --batch --yes --pinentry-mode loopback --passphrase-file "$passfile" \
				--local-user "$key_fpr" --clearsign --output "$_sign_outfile" "$_sign_infile"
		else
			gpg --batch --yes --pinentry-mode loopback --passphrase-file "$passfile" \
				--local-user "$key_fpr" --detach-sign --armor --output "$_sign_outfile" "$_sign_infile"
		fi
	else
		if [ "$_sign_mode" = "clear" ]; then
			gpg --batch --yes --pinentry-mode loopback --local-user "$key_fpr" --clearsign --output "$_sign_outfile" "$_sign_infile"
		else
			gpg --batch --yes --pinentry-mode loopback --local-user "$key_fpr" --detach-sign --armor --output "$_sign_outfile" "$_sign_infile"
		fi
	fi
}

log "Fetching published releases for ${REPO}"
page=1
: >"${workdir}/releases.jsonl"
while :; do
	chunk="${workdir}/releases-${page}.json"
	api_get "${API}/releases?per_page=100&page=${page}" >"$chunk"
	count=$(python3 -c 'import json,sys; print(len(json.load(open(sys.argv[1]))))' "$chunk")
	[ "$count" -gt 0 ] || break
	python3 -c 'import json,sys
for rel in json.load(open(sys.argv[1])):
    print(json.dumps(rel))
' "$chunk" >>"${workdir}/releases.jsonl"
	[ "$count" -eq 100 ] || break
	page=$((page + 1))
done

python3 - "$workdir" "$TAG" <<'PY'
import json, os, sys
workdir, want = sys.argv[1], sys.argv[2]
releases = []
with open(os.path.join(workdir, "releases.jsonl"), encoding="utf-8") as fh:
    for line in fh:
        line = line.strip()
        if line:
            releases.append(json.loads(line))
published = [r for r in releases if not r.get("draft")]
if not published:
    raise SystemExit("no published GitHub Releases found")
if want:
    tags = {r.get("tag_name") for r in published}
    if want not in tags:
        raise SystemExit("release tag %s is not a published GitHub Release" % want)
assets = []
for rel in published:
    checksums = None
    debs = []
    for asset in rel.get("assets") or []:
        name = asset.get("name") or ""
        url = asset.get("browser_download_url") or ""
        if name == "checksums.txt":
            checksums = url
        elif name.endswith(".deb"):
            debs.append({"name": name, "url": url, "tag": rel.get("tag_name")})
    for deb in debs:
        deb["checksums"] = checksums or ""
        assets.append(deb)
if not assets:
    raise SystemExit("published releases contain no .deb assets")
with open(os.path.join(workdir, "debs.json"), "w", encoding="utf-8") as out:
    json.dump(assets, out)
print("published_releases=%d deb_assets=%d" % (len(published), len(assets)))
PY

rm -rf "$OUT"
mkdir -p "${OUT}/pool/main/n/netshift" \
	"${OUT}/dists/stable/main/binary-amd64" \
	"${OUT}/dists/stable/main/binary-arm64"

python3 -c 'import json,sys
for item in json.load(open(sys.argv[1])):
    print("%s\t%s\t%s" % (item["name"], item["url"], item.get("checksums") or ""))
' "${workdir}/debs.json" >"${workdir}/debs.tsv"

while IFS="$(printf '\t')" read -r name url checksums_url; do
	[ -n "$name" ] || continue
	case "$name" in
		*/*|*..*) die "refusing unexpected .deb asset name: $name" ;;
	esac
	dest="${OUT}/pool/main/n/netshift/${name}"
	log "Downloading ${name}"
	download "$url" "$dest"
	if [ -n "$checksums_url" ]; then
		sums="${workdir}/checksums-$(printf '%s' "$name" | tr -c 'A-Za-z0-9._-' '_').txt"
		download "$checksums_url" "$sums"
		expected=$(awk -v f="$name" '$2 == f { print $1; exit }' "$sums")
		[ -n "$expected" ] || die "checksums.txt has no entry for ${name}"
		actual=$(sha256sum "$dest" | awk '{ print $1 }')
		[ "$actual" = "$expected" ] || die "SHA256 mismatch for ${name}"
	fi
done <"${workdir}/debs.tsv"

deb_count=$(find "${OUT}/pool/main/n/netshift" -name '*.deb' | wc -l | tr -d ' ')
[ "$deb_count" -gt 0 ] || die "no .deb files landed in the pool"

# Filename fields must be relative to the repository root (the apt/ directory).
(
	cd "$OUT"
	dpkg-scanpackages --multiversion --arch amd64 pool/main /dev/null > dists/stable/main/binary-amd64/Packages
	dpkg-scanpackages --multiversion --arch arm64 pool/main /dev/null > dists/stable/main/binary-arm64/Packages
)

for arch in amd64 arm64; do
	pkg="${OUT}/dists/stable/main/binary-${arch}/Packages"
	[ -s "$pkg" ] || die "empty Packages index for ${arch}"
	gzip -9nc "$pkg" > "${pkg}.gz"
done

if find "${OUT}/pool/main/n/netshift" -name 'netshift-desktop_*.deb' | grep -q .; then
	for arch in amd64 arm64; do
		pkg="${OUT}/dists/stable/main/binary-${arch}/Packages"
		grep -q '^Package: netshift-desktop$' "$pkg" || die "netshift-desktop is missing from the ${arch} Packages index"
	done
	log "Indexed netshift-desktop for amd64 and arm64"
fi

python3 - "$OUT" <<'PY'
import hashlib, os, sys, time
root = sys.argv[1]
dist = os.path.join(root, "dists", "stable")
files = []
for dirpath, _, filenames in os.walk(dist):
    for name in filenames:
        if name in ("Release", "InRelease", "Release.gpg"):
            continue
        path = os.path.join(dirpath, name)
        rel = os.path.relpath(path, dist)
        files.append((rel, path))
files.sort()

def digest(path, algo):
    h = hashlib.new(algo)
    with open(path, "rb") as fh:
        for chunk in iter(lambda: fh.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()

lines = [
    "Origin: netshift",
    "Label: netshift",
    "Suite: stable",
    "Codename: stable",
    "Version: 1.0",
    "Architectures: amd64 arm64",
    "Components: main",
    "Description: Signed APT repository for netshift",
    "Date: %s" % time.strftime("%a, %d %b %Y %H:%M:%S UTC", time.gmtime()),
    "MD5Sum:",
]
for rel, path in files:
    lines.append(" %s %16d %s" % (digest(path, "md5"), os.path.getsize(path), rel))
lines.append("SHA256:")
for rel, path in files:
    lines.append(" %s %16d %s" % (digest(path, "sha256"), os.path.getsize(path), rel))
with open(os.path.join(dist, "Release"), "w", encoding="utf-8") as fh:
    fh.write("\n".join(lines) + "\n")
PY

gpg_sign "${OUT}/dists/stable/Release" "${OUT}/dists/stable/InRelease" clear
gpg_sign "${OUT}/dists/stable/Release" "${OUT}/dists/stable/Release.gpg" detach

gpg --batch --armor --export "$key_fpr" > "${OUT}/gpg.key"
gpg --batch --export "$key_fpr" > "${OUT}/netshift-archive-keyring.gpg"

cat > "${OUT}/index.html" <<'EOF'
<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>netshift APT repository</title>
  <style>
    body { font-family: "Segoe UI", sans-serif; background: #0b1220; color: #e8eef4; margin: 0; }
    main { max-width: 760px; margin: 0 auto; padding: 32px 18px; }
    a { color: #5eead4; }
    pre { background: #071018; padding: 16px; overflow-x: auto; border-radius: 12px; }
    code { font-family: ui-monospace, monospace; }
  </style>
</head>
<body>
  <main>
    <p><a href="../">← netshift</a></p>
    <h1>Signed APT repository</h1>
    <p>Debian 12/13, Ubuntu 22.04/24.04, and 64-bit Raspberry Pi OS. Use <code>signed-by</code>; do not use <code>apt-key</code>.</p>
    <pre>sudo apt-get update
sudo apt-get install -y ca-certificates curl gnupg
sudo install -d -m 0755 /usr/share/keyrings
curl -fsSL https://matanboo.github.io/netshift/apt/gpg.key \
  | sudo gpg --dearmor -o /usr/share/keyrings/netshift-archive-keyring.gpg
echo "deb [arch=amd64,arm64 signed-by=/usr/share/keyrings/netshift-archive-keyring.gpg] https://matanboo.github.io/netshift/apt stable main" \
  | sudo tee /etc/apt/sources.list.d/netshift.list
sudo apt-get update
sudo apt-get install -y netshift
sudo apt-get install -y netshift-desktop</pre>
    <p>The desktop package depends on <code>netshift</code> and starts the service with laptop-friendly defaults. The daemon package alone keeps the existing server install path.</p>
    <p>Public key: <a href="gpg.key">gpg.key</a> · keyring: <a href="netshift-archive-keyring.gpg">netshift-archive-keyring.gpg</a></p>
  </main>
</body>
</html>
EOF

# Assemble the GitHub Pages tree: landing site at /, APT repo at /apt/.
rm -rf "$PAGES_DIR"
mkdir -p "$PAGES_DIR"
if [ -d "$SITE_DIR" ]; then
	cp -a "${SITE_DIR}/." "$PAGES_DIR/"
fi
mkdir -p "${PAGES_DIR}/apt"
cp -a "${OUT}/." "${PAGES_DIR}/apt/"
touch "${PAGES_DIR}/.nojekyll"

log "APT repository ready: ${deb_count} package(s), key ${key_fpr}"
log "Pages tree: ${PAGES_DIR}"
