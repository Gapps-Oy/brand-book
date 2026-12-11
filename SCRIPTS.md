# Scripts

The checker reads Markdown and plain text and reports what breaks the vocabulary and regex rules in `gapps-brand/vocabulary/`. It ships with the skill as a Go build in `gapps-brand/bin/` for Linux, macOS and Windows on x86 and ARM, which needs nothing installed. The Python checker it was ported from is the reference in the benchmark repository.

```bash
gapps-brand/bin/check-darwin-arm64 draft.md
```

## Decision

The skill uses the Go checker, running files in parallel, with PCRE2 and its JIT on Linux and macOS and regexp2 on Windows.

Changed on 11 December 2026 from regexp2 on every platform. PCRE2 with JIT is two to four times as fast on large inputs and builds for every platform from one Linux machine with `zig cc`. Windows keeps regexp2, because Arbitrary Code Guard and endpoint protection there can block the executable memory a JIT needs. Where Linux or macOS refuses that memory, PCRE2 falls back to its interpreter. A slow rule now stops at the PCRE2 step limit on Linux and macOS and at the one-second clock on Windows, and the message says the rule was too slow.

The first decision follows.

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

After the choice, the shipped Go checker was hardened for an audit. Every pattern search now stops after one second, because a backtracking pattern can run for minutes on a crafted line. With the test rule `(a+)+$` on a line of 40 letters the old binary was still running after 30 seconds and the new one stopped in 1.1 seconds. The timeout costs nothing measurable, 53.3 ms against 52.6 ms on continuous-ops. The garbage collector, which had been turned off with a 2 GB memory limit, is back at the Go default. That made the parallel run 68.6 ms instead of 52.6 ms and cut peak memory from 52 MB to 21 MB on continuous-ops and from 39 MB to 17 MB on a 1 MB file. Single-threaded the difference was 215 ms against 206 ms. All runs were 20 round-robin rounds on the same laptop and gave the same 4 760 findings as Python.

The Go checker later got `--fix` and stdin, so it covers every use of the Python checker. On the test files, every `oikea_muoto` term in prose, code, links and comments and the 89 files of continuous-ops it gives the same bytes as Python for a fixed file, a fix on stdin and a check on stdin. It also quotes matches as Python's repr does. One difference is deliberate. A line ending in `\x85` or U+2028 makes Python's `--fix` crash with a traceback, because it counts lines in two different ways, while Go stops with exit code 2 and the line number.

The parallel Rust variant with fancy-regex, the closest rival, was run through the same tests afterwards. A rule without lookaround or a backreference goes to the linear regex engine in Rust and cannot hang, so the test rule `(a+)+$` finished in 0.4 seconds. The rules `(a+)+\1$` and `(a|aa)+(?=b)` need the backtracking engine. On a line of 40 letters the Rust build from the comparison, which has no backtracking limit, was still running after 30 seconds. With the fancy-regex default limit of one million steps it stopped in 0.05 seconds with a panic and exit code 101, because the comparison code does not handle that error. Go stopped both after 1.1 seconds with exit code 2. Rust gave the 4 760 findings on continuous-ops but still differed from Python on the `\x1f` edge file. With the machine under load, the fastest of 30 round-robin rounds was 52 ms for Rust and 66 ms for Go, and peak memory was about 20 MB for both on continuous-ops.

Only the three crafted rules hung or crashed a checker. Neither Go nor Rust hit a timeout or the limit with the 25 real rules, on continuous-ops, on the 11 test files or in any CI run, so the timings above contain no hangs and need no correction. A hang would need a new rule that combines nested repetition with lookaround or a backreference, and a line that almost matches it. The choice of Go stands, because Rust would need the same error handling and whitespace fix to be equal, and 14 ms is not noticeable when one text is checked.

The shipped Go binaries were run on the continuous-ops corpus on macOS ARM, on macOS Intel under Rosetta and on Linux x86 and ARM in Debian containers, and all gave the 4 760 findings. The Linux environment of ChromeOS is Debian, so the Linux builds apply there. The Windows builds were later run in GitHub Actions and gave the same bytes as Python, findings, `--fix` and stdin included, before the Python checker was moved out.

## Ideas taken from Vale

The source of the Vale prose linter, which is MIT licensed and also runs on regexp2, was read for techniques the Go checker could adopt. Four variants were built on the current checker, and a fifth combines them. Variant 1 to 3 adds an environment variable that turns every prefilter off for testing, replaces the per-prefix search of the vocabulary prefilter with one Aho-Corasick pass per line and derives prefilters from a pattern's required literals where no hand-written one exists. Variant 1 to 4 also converts each line to runes once instead of once per rule. Variant 1 to 3 and 5 also runs the rules of one file in parallel. Variant 1 to 3 and 6 also reports a rule that times out with its name, file and line and keeps checking the rest.

All five gave byte for byte the same output as the current checker on the test files and on the 89 files of continuous-ops, with the prefilters on and off, and the same `--fix` and stdin output. No current rule got a derived prefilter, because the only rule without a hand-written one, the list rule, is built from character classes. Each time is the median of 20 round-robin rounds of all six on one 8-core laptop.

| Variant | continuous-ops, parallel | continuous-ops, one thread | One 1 MB file, parallel | One 1 MB file, one thread |
|---|---|---|---|---|
| Current | 70.6 ms | 210.2 ms | 179.5 ms | 179.7 ms |
| 1 to 3 | 68.9 ms | 198.4 ms | 163.6 ms | 170.1 ms |
| 1 to 4 | 63.3 ms | 195.7 ms | 161.8 ms | 164.6 ms |
| 1 to 3 and 5 | 70.5 ms | 200.5 ms | 108.4 ms | 166.8 ms |
| 1 to 3 and 6 | 69.8 ms | 202.5 ms | 163.1 ms | 167.0 ms |
| 1 to 6 | 63.8 ms | 197.3 ms | 107.8 ms | 163.8 ms |

The Aho-Corasick gate saves about 6 percent on one thread. Converting lines to runes once saves another 5 ms on many files. Rules in parallel do nothing for many small files, because the files already fill the cores, but cut a single large file from 180 ms to 108 ms. Reporting timeouts per rule costs nothing, and on a crafted rule it printed the other findings and exited with code 2, where the current checker stops with no findings.

Variant 1 to 6 combines all of them. It gave the same output as the others, gave the same findings and timeout messages in 20 runs with eight threads, and is the fastest or within a millisecond of it in every column: 10 percent faster than the current checker on many files and 40 percent faster on one large file. It was adopted as the shipped checker. A rule that times out is now skipped on that line with a message on stderr that names the file, line and rule, the other rules and files are still checked, and the exit code is 2. `go test` in `go/` checks that derived prefilters alone give the same findings as no prefilter on this repository's Markdown files. The other variants are in the private benchmark repository.

## Simpler code against speed

A review of the shipped checker against the user paths asked which speed mechanisms could go. Two metrics were used. Quality is the number of findings, and every variant below gave the same findings: 12 in `testdata/cases/draft.md`, 4 on README.md, 4 760 on continuous-ops and 2 442 in a 1 MB file. Performance is the median run time on small inputs, one draft and README.md, and on large ones, the 89 files of continuous-ops and the 1 MB file, on one 8-core laptop under load.

| Variant | Draft | README | continuous-ops | 1 MB file |
|---|---|---|---|---|
| Shipped | 4.2 ms | 4.0 ms | 63.7 ms | 115.3 ms |
| Before the Vale ideas | 4.2 ms | 4.0 ms | 69.4 ms | 177.6 ms |
| Python word classes only | 4.0 ms | 4.0 ms | 61.7 ms | 104.5 ms |
| No joined-text search | 4.1 ms | 4.0 ms | 61.7 ms | 106.5 ms |
| No hand-written prefilters | 4.3 ms | 4.1 ms | 136.4 ms | 211.4 ms |
| No Aho-Corasick gate | 4.2 ms | 4.3 ms | 78.0 ms | 230.1 ms |
| One worker | 4.0 ms | 4.2 ms | 195.8 ms | 162.9 ms |
| All five above removed | 4.6 ms | 4.9 ms | 735.3 ms | 843.8 ms |

Small inputs take 4 to 5 ms whatever is removed, so no mechanism matters to the language model or terminal paths. On large inputs only two removals cost nothing: always using Python's word classes, and checking every rule line by line instead of over the joined file. A simplified checker combines those two with a clean-up. Every pattern, the masking ones included, is compiled in one place with the timeout, the test of mechanisms is replaced by `testdata/`, and the prefilter switch is renamed `NO_PREFILTER`. It is 93 lines shorter, passes every case in `testdata/` and gave byte for byte the same output on continuous-ops with and without `NO_PREFILTER=1`.

The same run also timed the Go port with PCRE2 from the comparison above.

| Variant | Draft | README | continuous-ops | 1 MB file |
|---|---|---|---|---|
| Shipped | 4.6 ms | 4.2 ms | 63.8 ms | 106.4 ms |
| Simplified | 4.8 ms | 4.3 ms | 59.7 ms | 99.9 ms |
| Go with PCRE2, parallel | 5.1 ms | 4.7 ms | 16.9 ms | 34.7 ms |
| Go with PCRE2, one thread | 6.8 ms | 6.1 ms | 41.5 ms | 36.3 ms |

Go with PCRE2 gave the same findings as JSON and is three to four times as fast on large inputs, but no faster on one draft. It fails most cases in `testdata/`, because it was built only for the timing comparison. It has no `--fix` and no stdin, needs `--rules`, quotes matches with double quotes, and a rule that hits the PCRE2 match limit stops the whole run with no findings. It also links the PCRE2 C library dynamically, so it cannot ship as one file per platform without a static build in CI.

## Go with PCRE2 compiled in

The PCRE2 10.49 C source, JIT included, was compiled into the simplified checker with cgo. Every feature stayed: `--fix`, stdin, the rules lookup, Python word classes and quoting, and the per-rule limit, which becomes a PCRE2 match and depth limit instead of a clock. It passes every case in `testdata/` and gave byte for byte the same output on continuous-ops. With `zig cc` it builds for all six platforms with no PCRE2 library needed at run time. Both Linux builds and the macOS Intel build gave the same output as the shipped checker; the Windows builds were not run.

A pure Go PCRE2, translated from C by machine, was also tried. It has no JIT and no Windows build.

| Variant | Findings | Draft | README | continuous-ops | 1 MB file |
|---|---|---|---|---|---|
| Shipped | 12, 4, 4 760, 2 442 | 4.4 ms | 4.4 ms | 71.8 ms | 123.1 ms |
| Simplified | 12, 4, 4 760, 2 442 | 4.4 ms | 4.4 ms | 68.2 ms | 119.4 ms |
| Simplified with PCRE2 and JIT | 12, 4, 4 760, 2 442 | 4.9 ms | 4.9 ms | 36.4 ms | 32.1 ms |
| Pure Go PCRE2, no JIT | 12, 4, 4 760, 2 442 | 7.4 ms | 7.5 ms | 131.6 ms | 546.9 ms |

The machine was under load from other work during this run, so large-input times are higher than in the tables above; the order held in every run. PCRE2 with JIT is two to four times as fast on large inputs and half a millisecond slower on one draft, because compiling the patterns to machine code takes time at start. Its binaries are 4.4 to 9.6 MB against about 3 MB now, and building them needs a C compiler for each platform.

## Build and run the comparison

The Go binaries for the skill are built with `go/build.sh`, which needs Go and zig in the versions of `go/versions.env` and writes `gapps-brand/bin/SHA256SUMS`. The build is reproducible. The `reproducible` job of the workflow rebuilds every binary from `go/` with those versions and fails unless the result is byte for byte the committed file. A tag `v*` runs `.github/workflows/release.yml`, which rebuilds the binaries, records their build provenance as GitHub artifact attestations and publishes them with the checksums as release assets. The workflow `.github/workflows/binaries.yml` runs each Linux, macOS and Windows binary on its own platform with `testdata/run.sh`, which runs one case per user path and fails unless the findings, fixed text, stderr and exit code match `testdata/expected` byte for byte, line ends aside. `testdata/expected` is the specification of the checker. A change that finds more or less updates it with `testdata/run.sh BINARY --update`, and the reviewer of the pull request judges the change from its diff. Matching the Python checker is no longer required. It was the evidence that the port from Python broke nothing, and the expected output matched Python when it was first written.

Only the chosen Go checker lives in this repository. The Python reference checker, the other variants, the test inputs and the timing scripts are in a private benchmark repository outside GitHub. Its `compare.py` checks a variant against the Python checker, and its `bench_rr.py` runs the round-robin timing used above.
