#!/bin/sh
# Find the latest Go, zig and PCRE2 releases, verify them and write go/versions.env. A new
# PCRE2 release also replaces go/pcre2 through go/update-pcre2.sh. Any failed download, checksum
# or signature stops the script with an error. ZIG_PUBKEY is the zig minisign public key.
# Usage: ZIG_PUBKEY=... go/update-versions.sh WORKDIR
# Needs curl, jq, sha256sum or shasum, minisign, gpg and cc.
set -eu
: "${ZIG_PUBKEY:?ZIG_PUBKEY is not set}"
go=$(cd "$(dirname "$0")" && pwd)
work=$1
mkdir -p "$work"
cd "$work"
sha() { if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d' ' -f1; }

# Go: the download page lists the SHA-256 of every file; Go's own checksum database covers modules.
curl -fsSL 'https://go.dev/dl/?mode=json' > go.json
go_v=$(jq -r '.[0].version' go.json | sed 's/^go//')
go_sha=$(jq -r --arg f "go$go_v.linux-amd64.tar.gz" '.[0].files[] | select(.filename == $f) | .sha256' go.json)
[ -n "$go_sha" ]

# zig: the tarball must carry a minisign signature by the pinned key and match the index checksum.
curl -fsSL https://ziglang.org/download/index.json > zig.json
zig_v=$(jq -r 'keys_unsorted | map(select(. != "master")) | .[0]' zig.json)
zig_url=$(jq -r --arg v "$zig_v" '.[$v]["x86_64-linux"].tarball' zig.json)
zig_sha=$(jq -r --arg v "$zig_v" '.[$v]["x86_64-linux"].shasum' zig.json)
curl -fsSLo zig.tar.xz "$zig_url"
curl -fsSLo zig.tar.xz.minisig "$zig_url.minisig"
minisign -Vm zig.tar.xz -x zig.tar.xz.minisig -P "$ZIG_PUBKEY"
[ "$(sha zig.tar.xz)" = "$zig_sha" ]

# PCRE2: the release tarball must carry a valid signature by the pinned key.
tag=$(curl -fsSL https://api.github.com/repos/PCRE2Project/pcre2/releases/latest | jq -r .tag_name)
pcre2_v=${tag#pcre2-}
base="https://github.com/PCRE2Project/pcre2/releases/download/$tag/pcre2-$pcre2_v.tar.bz2"
curl -fsSLo pcre2.tar.bz2 "$base"
curl -fsSLo pcre2.tar.bz2.sig "$base.sig"
export GNUPGHOME="$PWD/gnupg"
mkdir -p "$GNUPGHOME" && chmod 700 "$GNUPGHOME"
gpg --batch --quiet --import "$go/pcre2-signing-key.asc"
gpg --batch --status-fd 1 --verify pcre2.tar.bz2.sig pcre2.tar.bz2 2>/dev/null > gpg.status
# go/pcre2-signing-key.asc holds only the PCRE2 release signing key that SECURITY.md of the PCRE2 repository names.
PCRE2_KEY=$(gpg --batch --with-colons --show-keys "$go/pcre2-signing-key.asc" | awk -F: '$1 == "fpr" { print $10; exit }')
grep -q "^\[GNUPG:\] VALIDSIG .* $PCRE2_KEY\$" gpg.status
pcre2_sha=$(sha pcre2.tar.bz2)

. "$go/versions.env"
if [ "$pcre2_v" != "$PCRE2_VERSION" ]; then
  rm -rf pcre2-src && mkdir pcre2-src
  tar xjf pcre2.tar.bz2 -C pcre2-src --strip-components=1
  "$go/update-pcre2.sh" "$PWD/pcre2-src"
fi
sed -e "s/^GO_VERSION=.*/GO_VERSION=$go_v/" -e "s/^GO_SHA256=.*/GO_SHA256=$go_sha/" \
  -e "s/^ZIG_VERSION=.*/ZIG_VERSION=$zig_v/" -e "s/^ZIG_SHA256_LINUX_X86_64=.*/ZIG_SHA256_LINUX_X86_64=$zig_sha/" \
  -e "s/^PCRE2_VERSION=.*/PCRE2_VERSION=$pcre2_v/" -e "s/^PCRE2_SHA256=.*/PCRE2_SHA256=$pcre2_sha/" \
  "$go/versions.env" > versions.env.new
mv versions.env.new "$go/versions.env"
echo "Go $go_v, zig $zig_v, PCRE2 $pcre2_v"
