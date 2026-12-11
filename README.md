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

The checker, the choice of Go and its speed against other ports and the test results are described in [SCRIPTS.md](SCRIPTS.md).

The user paths of the checker and its data models are described in [docs/paths](docs/paths/data-models.md): [language model](docs/paths/language-model.md), [terminal](docs/paths/terminal.md) and [CI](docs/paths/ci.md).

Security reports go through [SECURITY.md](SECURITY.md).
