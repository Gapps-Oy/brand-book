#!/bin/sh
# Build the checker for every platform into gapps-brand/bin, with the Go and zig versions of
# go/versions.env. Linux and macOS binaries link PCRE2 through cgo with zig cc as the C
# compiler; Windows binaries are pure Go with regexp2. A C compiler warning fails the build,
# through -Werror in the cgo flags of rx_pcre2.go, so that a new warning is read and not missed.
# The build is reproducible: versions are pinned in versions.env, -trimpath and an empty build
# id keep paths out of the binary, and CI rebuilds every binary and fails unless it is identical
# to the committed one, so a binary can be traced to its source.
set -eu
cd "$(dirname "$0")"
. ./versions.env
export GOTOOLCHAIN="go$GO_VERSION" GOFLAGS=-trimpath CGO_CFLAGS=-O2
have=$(zig version)
[ "$have" = "$ZIG_VERSION" ] || { echo "zig $have, versions.env wants $ZIG_VERSION" >&2; exit 1; }
out=../gapps-brand/bin
mkdir -p "$out"
ld="-s -w -buildid="
# macOS libraries come from zig's SDK stubs, which lack libresolv; Go's os package imports it
# dynamically on darwin, so darwin/libresolv.tbd names the three symbols for the linker.
tbd=$(pwd)/darwin
cgo() { # goos goarch zig-target ldflags
  CGO_ENABLED=1 GOOS=$1 GOARCH=$2 CC="zig cc -target $3" CGO_LDFLAGS="-L$tbd" \
    go build -buildvcs=false -ldflags="$ld $4" -o "$out/check-$1-$2" .
}
cgo linux amd64 x86_64-linux-musl "-linkmode external -extldflags -static"
cgo linux arm64 aarch64-linux-musl "-linkmode external -extldflags -static"
cgo darwin amd64 x86_64-macos ""
cgo darwin arm64 aarch64-macos ""
for arch in amd64 arm64; do
  CGO_ENABLED=0 GOOS=windows GOARCH=$arch go build -buildvcs=false -ldflags="$ld" -o "$out/check-windows-$arch.exe" .
done
# Checksums of every binary, so a copy can be checked against the build.
cd "$out"
if command -v sha256sum >/dev/null 2>&1; then sha256sum check-* > SHA256SUMS; else shasum -a 256 check-* > SHA256SUMS; fi
