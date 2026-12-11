# Brand Book, B.B.O.O.K
Gapps brand and style library for language models and web development. It holds tone of voice, vocabulary CSV, design tokens as CSS, logos and a text checker for Linux, macOS and Windows.

## Purpose

The checker gives feedback on prose. A person or a language model writes a text, and the checker points out the words and punctuation that break the Gapps vocabulary and writing rules. The prose varies in quality and a language model writes much of it, so the aim is the best possible feedback and not so much identical output from every engine and platform. It is possible to ask the software only to analyse, or also fix on the fly. The tests compare only what the user paths describe, which is the finding with its line, column, severity, rule, matched text, message and suggestion, the fixed text of `--fix` and the exit code.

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

On Linux and macOS the checker runs PCRE2 with its JIT and falls back to the PCRE2 interpreter when the system refuses executable memory. On Windows it runs the pure Go engine regexp2, because Windows security features can block a JIT. Both aim at the same findings, and each uses its own Unicode semantics for word characters, spaces and word boundaries. `NO_JIT=1` forces the interpreter and `NO_PREFILTER=1` turns the prefilters off, both for tests.

## Source

The checker is built from Go source in the private repository regexp-checker, which hands the binaries back to this repository by pull request after a human approves them. This repository holds the published binaries, the vocabulary and the release. On Wednesday regexp-checker updates Go, zig and PCRE2, and on Thursday a release review draws up the release note and a human approves it. Nothing is published unless the build, the tests and the scans are clean and the required checks pass. See [CI](docs/paths/ci.md).

The user paths of the checker are described in the documents for the [language model](docs/paths/language-model.md), the [terminal](docs/paths/terminal.md) and [CI](docs/paths/ci.md).

Security reports go through the [security policy](SECURITY.md).
