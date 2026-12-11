#!/bin/sh
# Install the Go and zig versions of go/versions.env on a Linux x86_64 CI runner, checking
# each download against its SHA-256 in versions.env, and put them first on the GitHub PATH.
# Usage: go/install-tools.sh DIR
set -eu
. "$(dirname "$0")/versions.env"
dir=$1
mkdir -p "$dir"
cd "$dir"
curl -fsSLo go.tgz "https://go.dev/dl/go$GO_VERSION.linux-amd64.tar.gz"
echo "$GO_SHA256  go.tgz" | sha256sum -c -
curl -fsSLo zig.txz "https://ziglang.org/download/$ZIG_VERSION/zig-x86_64-linux-$ZIG_VERSION.tar.xz"
echo "$ZIG_SHA256_LINUX_X86_64  zig.txz" | sha256sum -c -
tar xzf go.tgz
mkdir zig && tar xJf zig.txz -C zig --strip-components=1
rm go.tgz zig.txz
echo "$PWD/go/bin" >> "${GITHUB_PATH:-/dev/null}"
echo "$PWD/zig" >> "${GITHUB_PATH:-/dev/null}"
