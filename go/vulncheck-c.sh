#!/bin/sh
# Scan the C code that go/build.sh links for known vulnerabilities and exit nonzero on any match.
# PCRE2 is looked up in OSV by the git commit of tag pcre2-$PCRE2_VERSION in PCRE2Project/pcre2,
# and in NVD by CPE pcre:pcre2 with that version. musl is looked up in NVD by CPE musl-libc:musl
# when MUSL_VERSION is set in go/versions.env. A failed query also fails the script, so that a
# missing answer is never read as a clean result. NVD_API_KEY, when set, raises the NVD rate limit.
# The build compiles PCRE2_CODE_UNIT_WIDTH=8 only (go/rx_pcre2.go), so a match is not applicable
# when the functions its text names are all pcre2_*_16 or pcre2_*_32. Each such entry is printed
# with that reason and does not fail. Every other match, including one that names no function, fails.
# Usage: go/vulncheck-c.sh
set -eu
# shellcheck source=versions.env source-path=SCRIPTDIR
. "$(dirname "$0")/versions.env"
: "${PCRE2_VERSION:?PCRE2_VERSION is not set in versions.env}"
fail=0

# classify ID TEXT: print the entry, and fail unless the text names only 16 and 32 bit functions.
classify() {
  funcs=$(printf '%s' "$2" | sed -E 's/pcre2_[A-Za-z0-9_]*\.[ch]//g' | grep -oE 'pcre2_[A-Za-z0-9_]+' | sort -u || true)
  if [ -n "$funcs" ] && ! printf '%s\n' "$funcs" | grep -qvE '_(16|32)$'; then
    echo "not applicable: $1 names only $(printf '%s' "$funcs" | tr '\n' ' ') and the build uses 8 bit code units"
  else
    echo "MATCH: $1 ${funcs:+names $(printf '%s' "$funcs" | tr '\n' ' ')}" >&2
    fail=1
  fi
}

nvd() { # product-cpe-prefix version label
  cpe="cpe:2.3:a:$1:$2:*:*:*:*:*:*"
  url="https://services.nvd.nist.gov/rest/json/cves/2.0?cpeName=$cpe"
  if [ -n "${NVD_API_KEY:-}" ]; then
    body=$(curl -fsS --retry 5 --retry-delay 10 --retry-all-errors -H "apiKey: $NVD_API_KEY" "$url")
  else
    body=$(curl -fsS --retry 5 --retry-delay 10 --retry-all-errors "$url")
  fi
  n=$(printf '%s' "$body" | jq -r '.totalResults')
  case $n in ''|*[!0-9]*) echo "NVD answer for $3 has no totalResults" >&2; exit 1 ;; esac
  if [ "$n" -gt 0 ]; then
    echo "NVD: $n CVE(s) for $3 $2"
    for id in $(printf '%s' "$body" | jq -r '.vulnerabilities[].cve.id'); do
      classify "$id" "$(printf '%s' "$body" | jq -r --arg id "$id" '.vulnerabilities[].cve | select(.id == $id) | .descriptions[].value')"
    done
  else
    echo "NVD: no CVE for $3 $2"
  fi
}

# OSV, by the commit of the release tag. An annotated tag lists its commit on the ^{} line.
tag="pcre2-$PCRE2_VERSION"
refs=$(git ls-remote https://github.com/PCRE2Project/pcre2 "refs/tags/$tag" "refs/tags/$tag^{}")
commit=$(printf '%s\n' "$refs" | awk '/\^\{\}$/ {print $1}')
[ -n "$commit" ] || commit=$(printf '%s\n' "$refs" | awk 'NR==1 {print $1}')
[ -n "$commit" ] || { echo "tag $tag not found in PCRE2Project/pcre2" >&2; exit 1; }
echo "PCRE2 $PCRE2_VERSION is commit $commit"
osv=$(curl -fsS --retry 5 --retry-delay 5 --retry-all-errors -X POST https://api.osv.dev/v1/query \
  -d "{\"commit\":\"$commit\"}")
ids=$(printf '%s' "$osv" | jq -r '.vulns[]?.id')
if [ -n "$ids" ]; then
  echo "OSV: vulnerabilities for $tag at $commit"
  for id in $ids; do
    classify "$id" "$(printf '%s' "$osv" | jq -r --arg id "$id" '.vulns[] | select(.id == $id) | .summary, .details')"
  done
else
  echo "OSV: no vulnerability for $tag"
fi

nvd pcre:pcre2 "$PCRE2_VERSION" PCRE2
if [ -n "${MUSL_VERSION:-}" ]; then
  sleep 7
  nvd musl-libc:musl "$MUSL_VERSION" musl
fi
exit "$fail"
