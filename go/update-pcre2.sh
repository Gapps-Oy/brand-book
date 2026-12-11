#!/bin/sh
# Replace go/pcre2 with the files the checker compiles from an unpacked PCRE2 release.
# Usage: go/update-pcre2.sh DIR, where DIR is the unpacked pcre2-X.Y release whose signature
# has been checked. The source is copied unchanged; config.h, pcre2.h and pcre2_chartables.c
# are the generic copies PCRE2 ships for builds without configure. Needs a C compiler as cc.
# go/pcre2 is an unmodified copy of the release, holding only the files the checker compiles,
# and only this script replaces it. A security update of PCRE2 is therefore a copy, and the
# diff against the release shows nothing of ours that a later update could lose.
set -eu
src=$(cd "$1" && pwd)
cd "$(dirname "$0")"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/pcre2/src"
cp -R "$src/src/." "$tmp/pcre2/src/"
cp "$src/src/config.h.generic" "$tmp/pcre2/src/config.h"
cp "$src/src/pcre2.h.generic" "$tmp/pcre2/src/pcre2.h"
cp "$src/src/pcre2_chartables.c.dist" "$tmp/pcre2/src/pcre2_chartables.c"
cp -R "$src/deps" "$tmp/pcre2/deps"
cp c_*.c "$tmp/"
# Every source file and header the wrappers reach on this host. sljit is kept whole, because
# the JIT backend it includes depends on the target architecture.
(cd "$tmp" && for f in c_*.c; do
  cc -MM -Ipcre2/src -DHAVE_CONFIG_H -DPCRE2_CODE_UNIT_WIDTH=8 -DSUPPORT_JIT -DSUPPORT_UNICODE -DPCRE2_STATIC "$f"
done) | tr ' \\' '\n\n' | grep '^pcre2/src/[^/]*$' | sort -u > "$tmp/files.txt"
new="$tmp/new/pcre2"
mkdir -p "$new/src" "$new/deps/sljit"
cp "$src/LICENCE.md" "$new/"
cp "$src/deps/sljit/LICENSE" "$new/deps/sljit/"
cp -R "$src/deps/sljit/sljit_src" "$new/deps/sljit/"
while read -r f; do cp "$tmp/$f" "$new/src/"; done < "$tmp/files.txt"
rm -rf pcre2
mv "$new" pcre2
