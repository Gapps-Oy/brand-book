#!/usr/bin/env bash
# Runs one case per user path with the given checker binary and compares the
# output with testdata/expected. With --update it writes the expected output instead.
# Usage: testdata/run.sh BINARY [--update]
set -u
cd "$(dirname "$0")/.." || exit 2
bin="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
update="${2:-}"
out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT
draft=testdata/cases/draft.md

# run NAME CMD... records stdout, stderr and the exit code of one case.
run() {
  local name="$1"; shift
  "$@" > "$out/$name.stdout" 2> "$out/$name.stderr"
  echo "exit $?" > "$out/$name.exit"
}

# Language model: findings as JSON.
run llm-json "$bin" --json "$draft"
# Language model: --fix on a file rewrites it and prints the findings of the fixed text.
mkdir -p "$out/work" && cp "$draft" "$out/work/draft.md"
(cd "$out/work" && run2() { "$bin" --fix --json draft.md; }; run2 > "$out/llm-fix-file.stdout" 2> "$out/llm-fix-file.stderr"; echo "exit $?" > "$out/llm-fix-file.exit")
cp "$out/work/draft.md" "$out/llm-fix-file.fixed"
# Language model: --fix on stdin prints the fixed text and the findings on stderr.
run llm-fix-stdin "$bin" --fix < "$draft"
# Person in a terminal: findings as text lines.
run terminal "$bin" "$draft"
run terminal-stdin "$bin" < "$draft"
# Failure: the rules folder is missing.
run missing-rules "$bin" --rules testdata/cases "$draft"
rm "$out/missing-rules.stderr"
# Failure: a rule takes too long on one line, the rest is still checked.
run timeout "$bin" --rules testdata/rules-timeout testdata/cases/timeout.md
# The PCRE2 interpreter, which also runs when the system refuses JIT memory, gives the same
# findings as the JIT. Windows ignores NO_JIT. Compared with the llm-json expected output.
NO_JIT=1 run nojit-json "$bin" --json "$draft"

# Windows writes CRLF, as Python's text mode does; compare with LF.
for f in "$out"/*.*; do tr -d '\r' < "$f" > "$f.lf" && mv "$f.lf" "$f"; done
rm -rf "$out/work"

status=0
for f in stdout stderr exit; do
  diff "$out/llm-json.$f" "$out/nojit-json.$f" || status=1
  rm "$out/nojit-json.$f"
done

if [ "$update" = "--update" ]; then
  rm -rf testdata/expected && cp -R "$out" testdata/expected
  echo "updated testdata/expected"
  exit 0
fi
diff -r testdata/expected "$out" && [ "$status" = 0 ] && echo "all cases match testdata/expected"
