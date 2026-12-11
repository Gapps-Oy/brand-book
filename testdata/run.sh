#!/usr/bin/env bash
# Runs the cases that depend on the Gapps vocabulary with the given published checker binary
# and compares the data model that docs/paths/language-model.md and terminal.md describe.
# The fields of a finding are file, line, column, severity, rule, match, message and suggestion.
# The other compared outputs are the exit code and, for --fix, the fixed text. Bytes such as
# key order, spacing and the text of stderr are not compared, because the findings are feedback on
# prose and engines and platforms need not print identically. The cases of the engine itself, such as
# a missing rules folder or a rule that is too slow, are tested in regexp-checker.
# With --update it writes the expected data instead.
# Usage: testdata/run.sh BINARY [--update]
set -u
cd "$(dirname "$0")/.." || exit 2
bin="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
update="${2:-}"
out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT
draft=testdata/cases/draft.md

# json_fields reads a JSON array of findings on stdin and prints one tab separated line per
# finding with the data-model fields, in a fixed order.
json_fields() {
  jq -r '.[] | [.file, .line, .column, .severity, .rule, .match, .message, .suggestion] | map(tostring) | @tsv' | tr -d '\r'
}

# text_fields reads findings as text lines on stdin and prints the same tab separated fields.
# A line is FILE:LINE:COLUMN, two spaces, SEVERITY, two spaces, "MATCH": MESSAGE with the match quoted as Go's strconv.Quote does and, when
# there is a suggestion, two spaces, an arrow and the suggestion. The rule is not on the line.
text_fields() {
  local t=$'\t'
  tr -d '\r' | sed -E -n \
    -e "s/^(.*):([0-9]+):([0-9]+)  ([a-z]+)  \"(.*)\": (.*)  → (.*)\$/\\1${t}\\2${t}\\3${t}\\4${t}-${t}\\5${t}\\6${t}\\7/p" \
    -e "t" \
    -e "s/^(.*):([0-9]+):([0-9]+)  ([a-z]+)  \"(.*)\": (.*)\$/\\1${t}\\2${t}\\3${t}\\4${t}-${t}\\5${t}\\6${t}/p"
}

# exit_of NAME CMD... runs a case, keeps stdout and stderr for the caller and records the exit code.
exit_of() {
  local name="$1"; shift
  "$@" > "$out/$name.stdout" 2> "$out/$name.stderr"
  echo "exit $?" > "$out/$name.exit"
}

# Language model: findings as JSON.
exit_of llm-json "$bin" --json "$draft"
json_fields < "$out/llm-json.stdout" > "$out/llm-json.findings"
# The PCRE2 interpreter, which also runs when the system refuses JIT memory, gives the same
# findings as the JIT. Windows ignores NO_JIT.
NO_JIT=1 exit_of nojit-json "$bin" --json "$draft"
json_fields < "$out/nojit-json.stdout" > "$out/nojit-json.findings"

# Language model: --fix on a file rewrites it and prints the findings of the fixed text.
mkdir -p "$out/work" && cp "$draft" "$out/work/draft.md"
(cd "$out/work" && "$bin" --fix --json draft.md > "$out/llm-fix-file.stdout" 2> "$out/llm-fix-file.stderr"; echo "exit $?" > "$out/llm-fix-file.exit")
tr -d '\r' < "$out/work/draft.md" > "$out/llm-fix-file.fixed"
json_fields < "$out/llm-fix-file.stdout" > "$out/llm-fix-file.findings"
# Language model: --fix on stdin prints the fixed text and the findings on stderr.
exit_of llm-fix-stdin "$bin" --fix < "$draft"
tr -d '\r' < "$out/llm-fix-stdin.stdout" > "$out/llm-fix-stdin.fixed"
text_fields < "$out/llm-fix-stdin.stderr" > "$out/llm-fix-stdin.findings"

# Person in a terminal: findings as text lines.
exit_of terminal "$bin" "$draft"
text_fields < "$out/terminal.stdout" > "$out/terminal.findings"
exit_of terminal-stdin "$bin" < "$draft"
text_fields < "$out/terminal-stdin.stdout" > "$out/terminal-stdin.findings"

# Only the data model is kept for comparison.
mkdir "$out/data"
for n in llm-json llm-fix-file llm-fix-stdin terminal terminal-stdin; do
  cp "$out/$n.exit" "$out/data/$n.exit"
  cp "$out/$n.findings" "$out/data/$n.findings"
done
cp "$out/llm-fix-file.fixed" "$out/llm-fix-stdin.fixed" "$out/data/"

status=0
# The interpreter and the JIT agree on the exit code and the findings.
diff "$out/llm-json.exit" "$out/nojit-json.exit" || status=1
diff "$out/llm-json.findings" "$out/nojit-json.findings" || status=1
# A case with no parsed finding means the parsing or the binary failed, not that the text is clean.
for n in llm-json terminal terminal-stdin; do
  [ -s "$out/$n.findings" ] || { echo "no findings parsed in $n"; status=1; }
done

if [ "$update" = "--update" ]; then
  rm -rf testdata/expected && cp -R "$out/data" testdata/expected
  echo "updated testdata/expected"
  exit 0
fi
diff -r testdata/expected "$out/data" && [ "$status" = 0 ] && echo "all cases match testdata/expected"
