#!/usr/bin/env bash
set -euo pipefail

# Reserve the version before uploading. A retry can resume an incomplete draft.
if ! git show-ref --verify --quiet "refs/tags/$TAG"; then
  gh api "repos/$GITHUB_REPOSITORY/git/refs" -f ref="refs/tags/$TAG" -f sha="$GITHUB_SHA" --silent
fi
[[ "$(gh api "repos/$GITHUB_REPOSITORY/commits/$TAG" --jq .sha)" == "$GITHUB_SHA" ]]
if draft=$(gh release view "$TAG" --json isDraft --jq .isDraft); then
  [[ "$draft" == true ]] || exit 0
else
  gh release create "$TAG" --verify-tag --draft --title "$TAG" --generate-notes
fi
gh release upload "$TAG" gapps-brand/bin/check-* gapps-brand/bin/SHA256SUMS --clobber
gh release edit "$TAG" --draft=false
