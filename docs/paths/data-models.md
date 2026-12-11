# Data models of the Go checker

The Go checker in `go/main.go` reads two CSV files, turns their rows into rules, reads each file into prose lines and writes findings. Every user path in this folder uses these models.

## Input

`gapps-brand/vocabulary/sanasto.csv` has one row per term with the columns `termi`, `suositus`, `tyyppi` and `selitys`. The type is `oikea_muoto`, `kielletty` or `vältä` for a term to report, or `erisnimi` for a proper name that only feeds the Finnish heading rule.

`gapps-brand/vocabulary/regex.csv` has one row per pattern rule with the columns `id`, `kuvio`, `viesti` and `vakavuus`. A pattern may hold the placeholders `{erisnimet}` and `{suomi}` and may name the reported part with the group `osuma`.

The checked files are read as UTF-8 text. Line ends are normalised as Python does, and frontmatter, code blocks, table rows, inline code, link targets, URLs and comments are left out.

## In memory

The text can also come from stdin, under the file name `<stdin>`.

Every pattern goes through one regex layer with two engines, chosen at build time by the target platform.

```mermaid
flowchart TD
    P[Pattern from regex.csv or sanasto.csv] --> W[Rewrite word and space classes to the Python definitions]
    W --> T{Target platform}
    T -- darwin or linux --> C[PCRE2 10.49 through cgo, compiled with the JIT]
    T -- windows --> R[regexp2, pure Go]
    C --> J{System allows executable memory?}
    J -- yes --> M1[JIT machine code]
    J -- no --> M2[PCRE2 interpreter, same matches and limits]
    M1 --> L1[Match and depth limit of 20 million steps]
    M2 --> L1
    R --> L2[One second clock limit per search]
    L1 --> X[Rule skipped on that line, named on stderr, exit code 2]
    L2 --> X
```

The Linux and macOS binaries link PCRE2 and compile each pattern to machine code with its JIT. When the system refuses executable memory, as SELinux or a hardened runtime can, the pattern stays with the PCRE2 interpreter, which gives the same matches under the same limits. The Windows binaries use the pure Go engine regexp2, because Arbitrary Code Guard and endpoint protection products on Windows can block the memory a JIT needs. The JIT is used where it can run because it is much faster than interpreting, and the interpreter fallback means a blocked JIT never stops the checker from working. The output of every engine and every path is byte for byte the same, so the choice of engine never changes a result. `testdata/expected` is the specification, and `testdata/run.sh` holds the rule by comparing each binary with it, on Linux and macOS also with `NO_JIT=1`.

Two environment variables exist for tests. `NO_JIT=1` makes every pattern interpreter-only, as a refused JIT would, so that the fallback is tested on hosts that allow the JIT, and Windows ignores it. `NO_PREFILTER=1` turns off every prefilter and the vocabulary gate, so that each line is tried. A prefilter may only skip lines its pattern cannot match, so a run with and without it must give the same findings, and a difference shows a wrong prefilter.

`rule` is one row of either CSV. It keeps the identifier, message, suggestion and severity, whether it comes from the vocabulary, two lazily compiled patterns for the default and the Finnish heading variant, whether the pattern has an `osuma` group, an optional quick test that skips lines the pattern cannot match and, for an `oikea_muoto` row, the pattern that `--fix` replaces with the suggestion. `lazyRe` compiles each pattern on first use.

`vocabSet` holds all vocabulary rules as one combined pattern, plus the lower-case prefixes of up to four letters that a line must contain before the pattern is tried.

`pline` is one prose line with its line number, its masked text, a lower-case copy for the prefilters, the text as code points and the text with each invalid byte as U+FFFD, which is the subject of every pattern.

`rawFinding` is a finding with the index of its rule, so findings on the same column sort in rule order.

## Output

`finding` is one reported problem with the fields `file`, `line`, `column`, `severity`, `rule`, `match`, `message` and `suggestion`. Line and column start at 1, and the column counts code points. With `--json` the findings are written as one JSON array in the order the files were given, and within a file by line, column and rule, with the vocabulary rules first and longer terms before shorter ones. Without it each finding is one text line.

With `--fix` the fixed text is written back to the file, or to stdout when it came from stdin, and the findings then go to stderr. On Windows all output uses CRLF line ends, as Python's text mode does.

The exit code is 0 when no finding has the severity `virhe`, 1 when at least one does and 2 when a file or a rule cannot be read or a rule was too slow on a line. Too slow means the PCRE2 match or depth limit of 20 million steps on Linux and macOS and one second of clock time on Windows. A rule that is too slow is skipped on that line and named on stderr with the file and line, and the rest is still checked, so that one rule cannot stall a run. Exit code 2 wins over 1, because a skipped rule means the findings may be incomplete. The case `testdata/rules-timeout` holds this in `testdata/run.sh`.
