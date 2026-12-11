# Scripts

The checker `gapps-brand/scripts/check_text.py` checks Markdown and plain text against the vocabulary and regex rules in `gapps-brand/vocabulary/`. It needs only Python 3 and its standard library.

```bash
python3 gapps-brand/scripts/check_text.py draft.md
```

## Speed of Python, Go and Rust

The `benchmark/` folder holds a Go and a Rust port of the checker and the script that timed them. All three gave identical findings on the same files, compared as JSON, so the times below measure the same work.

| Input | Findings | Python | Go | Rust |
|---|---|---|---|---|
| Brand book docs, 13 kB, 269 lines | 33 | 43.8 ms | 16.2 ms | 32.6 ms |
| The same docs repeated to 1 MB, 19 906 lines | 2 442 | 598 ms | 868 ms | 854 ms |
| Gapps-Oy/continuous-ops at 1c3ffe1, 89 Markdown files, 1.1 MB | 4 760 | 564 ms | 880 ms | 1 504 ms |

Each time is the median of 10 runs, measured from process start to exit with `--json` on an Apple M1, after one warm-up run. Python was 3.15.2, Go 1.27.4 with regexp2 1.12.0, and Rust 1.100.1 with fancy-regex 0.14.0.

Python is the fastest on large inputs. The rules need lookbehind, lookahead and the backreference `\1`, which the standard regex engines of Go and Rust do not support. The ports therefore use regexp2 and fancy-regex, which run those patterns in their own backtracking engines, while Python's `re` runs them in C. Go and Rust win only on a single small document, where Python's start-up of about 30 ms dominates.

The checker stays in Python. A single document checks in about 40 ms, which nobody notices.

## Test results

The comparison covered six inputs. Five are test files that exercise every rule, nested and already correct vocabulary terms, code blocks, links, frontmatter and Finnish headings. The sixth is all Markdown in Gapps-Oy/continuous-ops. The Go port was also checked against CRLF line ends, U+2028 line breaks and characters where Python and .NET disagree on `\w`.

| Input | Python | Go | Rust |
|---|---|---|---|
| Brand book docs | 33 | 33, identical | 33, identical |
| 1 MB of repeated docs | 2 442 | 2 442, identical | 2 442, identical |
| Finnish headings | 4 | 4, identical | 4, identical |
| Mixed rules | 9 | 9, identical | 9, identical |
| Vocabulary terms | 27 | 27, identical | 27, identical |
| continuous-ops | 4 760 | 4 760, identical | 4 760, identical |

Combining the 49 vocabulary terms into one regex, instead of one regex per term, cut Python's check time on 1 MB from 948 ms to 555 ms with identical findings.

## Run the comparison again

Build the ports, list the files to check and run the timing script from the folder the file paths are relative to.

```bash
(cd benchmark/go && go build -o /tmp/check_go .)
(cd benchmark/rust && cargo build --release && cp target/release/check_rust /tmp/check_rust)
python3 benchmark/bench_cli.py files.txt DIR 10 \
  "python=python3 gapps-brand/scripts/check_text.py" \
  "go=/tmp/check_go --rules gapps-brand" \
  "rust=/tmp/check_rust --rules gapps-brand"
```

Use absolute paths for the checkers and for `--rules` when DIR is another folder.
