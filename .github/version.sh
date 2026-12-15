#!/usr/bin/env bash
set -euo pipefail

# The protected branch only allows merge commits. Compare the PR with its base.
if git diff --quiet "$GITHUB_SHA^1" "$GITHUB_SHA" -- gapps-brand; then
  exit 0
fi
labels=$(gh api "repos/$GITHUB_REPOSITORY/commits/$GITHUB_SHA/pulls" |
  jq -er --arg sha "$GITHUB_SHA" '
    [.[] | select(.base.ref == "main" and .merged_at and .merge_commit_sha == $sha)]
    | if length != 1 then error("Expected one merged main PR") else .[0] end
    | [.labels[].name | select(test("^release:(minor|major|skip)$"))]
    | if length > 1 then error("Conflicting release labels") else .[0] // "patch" end')
[[ "$labels" != release:skip ]] || exit 0
tags=$(git tag --sort=-v:refname)
while IFS= read -r tag; do
  [[ "$tag" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || continue
  major=${BASH_REMATCH[1]} minor=${BASH_REMATCH[2]} patch=${BASH_REMATCH[3]}
  if [[ "$(git rev-parse "$tag^{commit}")" == "$GITHUB_SHA" ]]; then
    echo "tag=$tag"
    exit 0
  fi
  # A newer release already includes this merge. Never publish an older tree over it.
  if git merge-base --is-ancestor "$GITHUB_SHA" "$tag"; then exit 0; fi
  git merge-base --is-ancestor "$tag" "$GITHUB_SHA"
  case "$labels" in
    release:major) echo "tag=v$((major+1)).0.0" ;;
    release:minor) echo "tag=v$major.$((minor+1)).0" ;;
    patch) echo "tag=v$major.$minor.$((patch+1))" ;;
  esac
  exit 0
done <<< "$tags"
echo "tag=v0.1.0"
