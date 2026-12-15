#!/usr/bin/env bash
# Exercise real commits and tags with a local stand-in for the GitHub API.
set -euo pipefail
scripts=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cd "$tmp"
git init -q -b main
git config user.name test
git config user.email test@example.org
commit() {
  git add .
  git commit -qm test
  GITHUB_SHA=$(git rev-parse HEAD)
}
export GITHUB_SHA GITHUB_REPOSITORY=example/test
gh() {
  case "$1 $2" in
    "api repos/example/test/commits/$GITHUB_SHA/pulls")
      jq -n --arg sha "$GITHUB_SHA" --argjson labels "$labels"         '[{base:{ref:"main"},merged_at:"today",merge_commit_sha:$sha,labels:$labels}]' ;;
    "api repos/example/test/commits/v1.2.4") echo "$GITHUB_SHA" ;;
    "release view") echo "$draft" ;;
    "release upload"|"release edit") echo "$2" >> calls ;;
    *) exit 1 ;;
  esac
}
export -f gh
export labels='[]' draft=true
expect() {
  local result
  result=$(bash "$scripts/version.sh")
  [[ "$result" == "$1" ]] || { echo "Expected '$1', got '$result'" >&2; exit 1; }
}
touch README.md
commit
mkdir gapps-brand
touch gapps-brand/file
commit
expect tag=v0.1.0
git tag v1.2.3
echo change > gapps-brand/file
commit
expect tag=v1.2.4
labels='[{"name":"release:major"}]' expect tag=v2.0.0
labels='[{"name":"release:minor"}]' expect tag=v1.3.0
labels='[{"name":"release:skip"}]' expect ''
if labels='[{"name":"release:minor"},{"name":"release:major"}]' bash "$scripts/version.sh" 2>/dev/null; then exit 1; fi
git tag v1.2.4
expect tag=v1.2.4
export TAG=v1.2.4
bash "$scripts/publish.sh"
draft=false bash "$scripts/publish.sh"
[[ "$(cat calls)" == $'upload\nedit' ]]
echo docs > README.md
commit
expect ''
git tag v1.2.5
GITHUB_SHA=$(git rev-parse HEAD~1)
expect ''
echo "Release checks passed"
