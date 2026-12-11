#!/bin/sh
# Build the checker for every platform into gapps-brand/bin. Needs only Go.
set -e
cd "$(dirname "$0")"
out=../gapps-brand/bin
mkdir -p "$out"
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
  os=${target%/*}; arch=${target#*/}; ext=""
  [ "$os" = windows ] && ext=.exe
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -buildvcs=false -ldflags="-s -w" -o "$out/check-$os-$arch$ext" .
done
# Checksums of every binary, so a copy can be checked against the build.
cd "$out"
if command -v sha256sum >/dev/null 2>&1; then sha256sum check-* > SHA256SUMS; else shasum -a 256 check-* > SHA256SUMS; fi
