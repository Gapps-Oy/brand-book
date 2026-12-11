# Scripts

The checker reads Markdown and plain text and reports what breaks the vocabulary and regex rules in `gapps-brand/vocabulary/`. It ships with the skill as a Go build in `gapps-brand/bin/` for Linux, macOS and Windows on x86 and ARM, which needs nothing installed. The Python checker it was ported from is the reference in the benchmark repository.

```bash
gapps-brand/bin/check-darwin-arm64 draft.md
```

## Decision

The skill uses the Go checker built with regexp2, running files in parallel.

Decided on 11 December 2026 after the comparison below. It is the fastest variant that runs on Linux, macOS and Windows from one build machine without any library, at 73 ms on continuous-ops against Python's 389 ms. The PCRE2 variants are four times as fast again but need the PCRE2 C library on every platform. The Go checker later got `--fix` and stdin, and the Python checker left the skill.

When this is revisited, note that the PCRE2 variants could ship as statically linked binaries built per platform in CI.

## Which technology is fastest

Fastest wins, so every variant could use any trick, parallel files included. Each one was ported from the Python checker and had to give exactly the same findings before it was timed. All 19 variants gave the same 4 760 findings on Gapps-Oy/continuous-ops at commit 1c3ffe1, which is 89 Markdown files and 1.1 MB.

The times are the median of 15 rounds on one 8-core laptop, from process start to exit with `--json`. Every round ran each variant once in turn, so changes in machine load hit all variants alike. Other sessions kept the load average between 8 and 15 during the run.

| Variant | Median | Ships with the skill |
|---|---|---|
| Go with PCRE2, parallel | 17.5 ms | no, needs the PCRE2 C library |
| Rust with PCRE2, parallel | 20.4 ms | no, needs the PCRE2 C library |
| Rust with PCRE2, one thread | 42.6 ms | no, needs the PCRE2 C library |
| Go with PCRE2, one thread | 51.3 ms | no, needs the PCRE2 C library |
| Rust with fancy-regex, parallel | 66.0 ms | yes, if built for each platform |
| Go with regexp2, parallel | 73.4 ms | yes, in `gapps-brand/bin` |
| Rust with fancy-regex, one thread | 127.9 ms | yes, if built for each platform |
| Java, parallel | 150.4 ms | no, needs a Java runtime |
| Go with regexp2, one thread | 238.3 ms | yes, in `gapps-brand/bin` |
| Python, forked processes | 243.1 ms | no, fork does not exist on Windows |
| Deno, one thread | 247.2 ms | no, needs Deno |
| Node, one thread | 255.8 ms | no, needs Node |
| Java, one thread | 285.5 ms | no, needs a Java runtime |
| Python 3.15 without the GIL, threads | 306.0 ms | no, needs the free-threaded build |
| Node, worker threads | 335.1 ms | no, needs Node |
| Deno, worker threads | 345.3 ms | no, needs Deno |
| Python | 388.6 ms | yes, moved to the benchmark repository |
| PyPy, forked processes | 740.6 ms | no, needs PyPy |
| PyPy | 750.3 ms | no, needs PyPy |

The rules need lookbehind, lookahead and the backreference `\1`, and that decides the race. PCRE2 compiles every pattern to machine code with its JIT, so it handles these constructs fastest. The regex engines that Go and Rust ship cannot run them at all, so regexp2 and fancy-regex run them in slower backtracking engines of their own. Python's `re` runs them in C, which is why plain Python first beat both. Node, Deno and Java land between Go and Python, and the worker threads of Node and Deno cost more than they saved on 89 files. PyPy was slower than CPython, and the cause was not profiled.

Go with regexp2 ships with the skill because it is the fastest variant that runs on every platform from one build machine without any library. It is five times as fast as Python on this corpus.

## How the speed was found

The first ports were slower than Python: Go took 880 ms and Rust 1 504 ms against Python's 564 ms. Profiling showed three causes, and every variant now has the same fixes.

The combined vocabulary regex was tested at every position of every line. A vocabulary term can only start where the first four letters of one appear, so the regex now runs only there. This alone cut Python's vocabulary time from 161 ms to 44 ms.

Each rule ran once per line, 12 640 times per rule. A rule whose pattern has no `\s`, `[^` or `\W` cannot match across a line break, so it now runs once over each file.

The Rust port compiled the vocabulary regex again for every file, which cost 640 ms on its own. Its leading lookbehind also kept it out of the fast regex crate, and a word boundary `\b` does the same job there.

The Go, Rust, JavaScript and Java ports also skip a rule on a line that lacks a character the rule needs, such as `(s)` or `!!`. These checks are written for the exact pattern text, so a changed rule loses its check and simply runs on every line.

Each language defines `\w` a little differently from Python, for example for `²` and `‿`. Every port rewrites `\w`, `\b` and their opposites to Python's definition, or uses its own faster definition only in files that contain no character where the two differ.

## Shipping the faster variants

The PCRE2 variants could ship if each platform got its own binary with PCRE2 linked in statically. That needs a build on each operating system or a cross-compiling C toolchain, for example a CI job per platform. The Rust fancy-regex variant needs the same per-platform build, but without C, so cross-compiling with `cargo` targets is enough.

Java could ship as a jlink image or a GraalVM native image per platform, which would also remove the start-up time. Deno can compile the JavaScript checker into one executable per platform with `deno compile`, at tens of megabytes each. PyPy and free-threaded Python would have to be installed by each user.

## Test results

| Input | Findings | All variants identical to Python |
|---|---|---|
| Brand book docs, 13 kB | 33 | yes |
| The docs repeated to 1 MB | 2 442 | yes |
| Finnish headings | 4 | yes |
| Mixed rules | 9 | yes |
| Vocabulary terms, nested and already correct | 27 | yes |
| Edge cases: CRLF, U+2028, `²`, `‿`, uppercase heading words | 10 | yes |
| Edge cases: `\x85`, `\x1f`, NBSP, BOM, combining marks, `ſ` and Kelvin case folding, Finnish frontmatter, empty files, six files | 52 | all but Rust with fancy-regex |
| Gapps-Oy/continuous-ops, 89 files | 4 760 | yes |

The six extra edge files came last and showed two differences. Python counts the separator `\x1f` as whitespace, so `\S` does not match it, while regexp2 and fancy-regex treat it as an ordinary character and reported a double space that Python does not. The shipped Go checker now rewrites `\s` and `\S` to Python's whitespace and gives the same findings on all seven inputs. The Rust fancy-regex variant was left as it is, because it is not used.

After the choice, the shipped Go checker was hardened for an audit. Every pattern search now stops after one second and exits with code 2 and the line number, because a backtracking pattern can run for minutes on a crafted line. With the test rule `(a+)+$` on a line of 40 letters the old binary was still running after 30 seconds and the new one stopped in 1.1 seconds. The timeout costs nothing measurable, 53.3 ms against 52.6 ms on continuous-ops. The garbage collector, which had been turned off with a 2 GB memory limit, is back at the Go default. That made the parallel run 68.6 ms instead of 52.6 ms and cut peak memory from 52 MB to 21 MB on continuous-ops and from 39 MB to 17 MB on a 1 MB file. Single-threaded the difference was 215 ms against 206 ms. All runs were 20 round-robin rounds on the same laptop and gave the same 4 760 findings as Python.

The Go checker later got `--fix` and stdin, so it covers every use of the Python checker. On the test files, every `oikea_muoto` term in prose, code, links and comments and the 89 files of continuous-ops it gives the same bytes as Python for a fixed file, a fix on stdin and a check on stdin. It also quotes matches as Python's repr does. One difference is deliberate. A line ending in `\x85` or U+2028 makes Python's `--fix` crash with a traceback, because it counts lines in two different ways, while Go stops with exit code 2 and the line number.

The parallel Rust variant with fancy-regex, the closest rival, was run through the same tests afterwards. A rule without lookaround or a backreference goes to the linear regex engine in Rust and cannot hang, so the test rule `(a+)+$` finished in 0.4 seconds. The rules `(a+)+\1$` and `(a|aa)+(?=b)` need the backtracking engine. On a line of 40 letters the Rust build from the comparison, which has no backtracking limit, was still running after 30 seconds. With the fancy-regex default limit of one million steps it stopped in 0.05 seconds with a panic and exit code 101, because the comparison code does not handle that error. Go stopped both after 1.1 seconds with exit code 2. Rust gave the 4 760 findings on continuous-ops but still differed from Python on the `\x1f` edge file. With the machine under load, the fastest of 30 round-robin rounds was 52 ms for Rust and 66 ms for Go, and peak memory was about 20 MB for both on continuous-ops.

Only the three crafted rules hung or crashed a checker. Neither Go nor Rust hit a timeout or the limit with the 25 real rules, on continuous-ops, on the 11 test files or in any CI run, so the timings above contain no hangs and need no correction. A hang would need a new rule that combines nested repetition with lookaround or a backreference, and a line that almost matches it. The choice of Go stands, because Rust would need the same error handling and whitespace fix to be equal, and 14 ms is not noticeable when one text is checked.

The shipped Go binaries were run on the continuous-ops corpus on macOS ARM, on macOS Intel under Rosetta and on Linux x86 and ARM in Debian containers, and all gave the 4 760 findings. The Linux environment of ChromeOS is Debian, so the Linux builds apply there. The Windows builds were later run in GitHub Actions and gave the same bytes as Python, findings, `--fix` and stdin included, before the Python checker was moved out.

## Vale with the same rules

Vale is an open-source prose linter in Go under the MIT license. It also runs its rules on regexp2, so it was the closest existing tool. A script turned the vocabulary into two Vale substitution rules, one per severity, which Vale joins into one regex each, and every regex row into an existence rule. `\w` and `\b` were rewritten to Python's definition, because Vale runs regexp2 in RE2 mode, where `\w` is ASCII.

Vale 3.30.0 was run on the 89 files of continuous-ops in two modes, and the Go checker gave 4 760 findings. In raw mode every rule runs on the raw file. In text mode the inline rules run on Vale's text scope, which skips code, and the rules tied to the start of a line run on the raw file with `\s` limited to one line. All variants were timed in turn over 15 rounds on one 8-core laptop under load.

| Variant | Same as Go | Go only | Vale only | Median |
|---|---|---|---|---|
| Go checker, parallel | 4 760 | 0 | 0 | 75 ms |
| Go checker, one thread | 4 760 | 0 | 0 | 233 ms |
| Vale, raw mode | 4 117 | 643 | 3 383 | 344 ms |
| Vale, text mode | 4 719 | 41 | 1 201 | 498 ms |

Peak memory was 64 MB for Vale and about 20 MB for Go. In raw mode Vale also checks code, comments and frontmatter, and a match can cross a line end, so a list or heading match starts on the line before.

None of the 1 201 extra findings in text mode is a problem the Go checker missed. 713 are in frontmatter and 80 in code blocks, almost all of them the list rule on YAML lists and code, because the line rules had to stay on the raw file. 239 are in table rows, which the Go checker skips by design, among them 103 vocabulary terms. 14 are in link texts, where Vale strips the link and leaves a space before the punctuation that follows. The remaining 155 are in prose. Vale's text scope removes Markdown markup, so `**Note:** the` becomes `Note: the` and matches the colon rule at column 1. The repeated word rule reported `is is` inside `this is` 49 times, which the pattern does not allow, and the cause was not traced.

The 41 findings only Go reports are the 19 Finnish heading findings, because Vale cannot report the `osuma` group and marks the start of the heading, plus findings next to inline code and frontmatter edges. Vale has no option that rewrites files, so `--fix` would be lost, and a joined vocabulary rule can only show the matched and suggested form, so the explanation of each term would be lost too.

Vale is six times as slow as the parallel Go checker and twice as slow as Go on one thread. It would replace a checker that already gives exactly the intended findings with one that needs workarounds and still adds false findings, so the Go checker stays. The generator and the comparison script are in the private benchmark repository.

## Build and run the comparison

The Go binaries for the skill are built with `go/build.sh`, which needs only Go and writes `gapps-brand/bin/SHA256SUMS`. The build is reproducible. The `reproducible` job of the workflow rebuilds every binary from `go/` with the Go version pinned in `go/go.mod` and fails unless the result is byte for byte the committed file. A tag `v*` runs `.github/workflows/release.yml`, which rebuilds the binaries, records their build provenance as GitHub artifact attestations and publishes them with the checksums as release assets. The workflow `.github/workflows/binaries.yml` runs each Linux, macOS and Windows binary on its own platform and fails unless all six give the same findings, fixed text and stdin output, line ends aside. Parity with Python is checked with `compare.py` in the benchmark repository before a change to `go/` is merged.

Only the chosen Go checker lives in this repository. The Python reference checker, the other variants, the test inputs and the timing scripts are in a private benchmark repository outside GitHub. Its `compare.py` checks a variant against the Python checker, and its `bench_rr.py` runs the round-robin timing used above.
