#!/bin/sh
# Find the latest Go, zig and PCRE2 releases, verify them and write go/versions.env. A new
# PCRE2 release also replaces go/pcre2 through go/update-pcre2.sh. Any failed download, checksum
# or signature stops the script with an error. ZIG_PUBKEY is the zig minisign public key.
# Usage: ZIG_PUBKEY=... go/update-versions.sh WORKDIR
# Needs curl, jq, sha256sum or shasum, minisign, gpg, tar, xz and cc.
set -eu

# Pinned fingerprints of the primary keys whose signatures are accepted. A key file next to
# this script is trusted only when it holds a key with exactly this fingerprint, so replacing
# the file alone does not change who may sign a release.
# GO_SIGNER_FINGERPRINT is the Google Linux Packages Signing Authority key, from the fingerprint table
# at https://www.google.com/linuxrepositories/. Go release archives are signed by a subkey of
# it, and go/go-signing-key.asc is https://dl.google.com/linux/linux_signing_key.pub.
GO_SIGNER_FINGERPRINT=EB4C1BFD4F042F6DDDCCEC917721F63BD38B4796
# PCRE2_SIGNER_FINGERPRINT is the PCRE2 release signing key that SECURITY.md of the PCRE2 repository names.
PCRE2_SIGNER_FINGERPRINT=A95536204A3BB489715231282A98E77EB6F24CA8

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
# The Go archive must also carry a valid signature by a subkey of the pinned Google key.
export GNUPGHOME="$PWD/gnupg"
mkdir -p "$GNUPGHOME" && chmod 700 "$GNUPGHOME"
curl -fsSLo go.tgz "https://go.dev/dl/go$go_v.linux-amd64.tar.gz"
curl -fsSLo go.tgz.asc "https://go.dev/dl/go$go_v.linux-amd64.tar.gz.asc"
[ "$(sha go.tgz)" = "$go_sha" ]
gpg --batch --quiet --import "$go/go-signing-key.asc"
# Fields of VALIDSIG: the signing (sub)key fingerprint first, the primary key fingerprint last.
gpg --batch --status-fd 1 --verify go.tgz.asc go.tgz 2>/dev/null > go.status
grep -q "^\[GNUPG:\] VALIDSIG .* $GO_SIGNER_FINGERPRINT\$" go.status

# zig: the tarball must carry a minisign signature by the pinned key and match the index checksum.
curl -fsSL https://ziglang.org/download/index.json > zig.json
zig_v=$(jq -r 'keys_unsorted | map(select(. != "master")) | .[0]' zig.json)
zig_url=$(jq -r --arg v "$zig_v" '.[$v]["x86_64-linux"].tarball' zig.json)
zig_sha=$(jq -r --arg v "$zig_v" '.[$v]["x86_64-linux"].shasum' zig.json)
curl -fsSLo zig.tar.xz "$zig_url"
curl -fsSLo zig.tar.xz.minisig "$zig_url.minisig"
minisign -Vm zig.tar.xz -x zig.tar.xz.minisig -P "$ZIG_PUBKEY"
[ "$(sha zig.tar.xz)" = "$zig_sha" ]
# The musl version that zig links into the Linux binaries, read from zig's own library sources.
musl_h=$(tar tJf zig.tar.xz | grep '/lib/libc/musl/src/internal/version\.h$')
musl_v=$(tar xJOf zig.tar.xz "$musl_h" | sed -n 's/^#define VERSION "\(.*\)"$/\1/p')
[ -n "$musl_v" ]

# PCRE2: the release tarball must carry a valid signature by the pinned key.
tag=$(curl -fsSL https://api.github.com/repos/PCRE2Project/pcre2/releases/latest | jq -r .tag_name)
pcre2_v=${tag#pcre2-}
base="https://github.com/PCRE2Project/pcre2/releases/download/$tag/pcre2-$pcre2_v.tar.bz2"
curl -fsSLo pcre2.tar.bz2 "$base"
curl -fsSLo pcre2.tar.bz2.sig "$base.sig"
gpg --batch --quiet --import "$go/pcre2-signing-key.asc"
gpg --batch --status-fd 1 --verify pcre2.tar.bz2.sig pcre2.tar.bz2 2>/dev/null > gpg.status
grep -q "^\[GNUPG:\] VALIDSIG .* $PCRE2_SIGNER_FINGERPRINT\$" gpg.status
pcre2_sha=$(sha pcre2.tar.bz2)

# shellcheck source=/dev/null
. "$go/versions.env"
if [ "$pcre2_v" != "$PCRE2_VERSION" ]; then
  rm -rf pcre2-src && mkdir pcre2-src
  tar xjf pcre2.tar.bz2 -C pcre2-src --strip-components=1
  "$go/update-pcre2.sh" "$PWD/pcre2-src"
fi
sed -e "s/^GO_VERSION=.*/GO_VERSION=$go_v/" -e "s/^GO_SHA256=.*/GO_SHA256=$go_sha/" \
  -e "s/^ZIG_VERSION=.*/ZIG_VERSION=$zig_v/" -e "s/^ZIG_SHA256_LINUX_X86_64=.*/ZIG_SHA256_LINUX_X86_64=$zig_sha/" -e "s/^MUSL_VERSION=.*/MUSL_VERSION=$musl_v/" \
  -e "s/^PCRE2_VERSION=.*/PCRE2_VERSION=$pcre2_v/" -e "s/^PCRE2_SHA256=.*/PCRE2_SHA256=$pcre2_sha/" \
  "$go/versions.env" > versions.env.new
mv versions.env.new "$go/versions.env"
echo "Go $go_v, zig $zig_v with musl $musl_v, PCRE2 $pcre2_v"
