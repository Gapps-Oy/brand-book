# Brand Book, B.B.O.O.K
Gapps brand and style library for language models and web development: tone of voice, vocabulary CSV, design tokens as CSS, logos and a text checker for Linux, macOS and Windows.

## Skill

The [gapps-brand](gapps-brand/SKILL.md) skill tells a language model how to write and build in the Gapps style.

Install it for Claude Code by copying the folder:

```bash
cp -R gapps-brand ~/.claude/skills/
```

Check a text:

```bash
gapps-brand/bin/check-darwin-arm64 draft.md
```

The exit code is 0 when no finding is a `virhe`, 1 when one is and 2 when a file or the rules cannot be read or a rule was too slow on a line.

On Linux and macOS the checker runs PCRE2 with its JIT and falls back to the PCRE2 interpreter when the system refuses executable memory. On Windows it runs the pure Go engine regexp2, because Windows security features can block a JIT. Both give the same output. `NO_JIT=1` forces the interpreter and `NO_PREFILTER=1` turns the prefilters off, both for tests.

## Build

`go/build.sh` builds all six binaries and `gapps-brand/bin/SHA256SUMS`. It needs Go and zig in the versions of `go/versions.env`, and fails on any C compiler warning. The build is reproducible, and CI requires the committed binaries to match it. On Wednesday a workflow updates Go, zig and PCRE2 in a pull request, and Dependabot updates the Go modules and the actions. On Thursday a release review draws up the release note, and a human approves it. Nothing is published unless the build, `go vet`, `go test`, govulncheck and the compiler are clean, the required checks pass and the reviewer approves the tag. See [CI](docs/paths/ci.md).

The checker, the choice of Go and its speed against other ports and the test results are described in [SCRIPTS.md](SCRIPTS.md).

The user paths of the checker and its data models are described in [docs/paths](docs/paths/data-models.md): [language model](docs/paths/language-model.md), [terminal](docs/paths/terminal.md) and [CI](docs/paths/ci.md).

Security reports go through [SECURITY.md](SECURITY.md).
