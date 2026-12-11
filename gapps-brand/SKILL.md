---
name: gapps-brand
description: Gapps brand and style library. Use when writing any text in Gapps' voice (web page, LinkedIn post, offer, support reply), when building a web UI, layout, slide or document for Gapps, or when checking a text against Gapps vocabulary and writing rules. Covers tone of voice, vocabulary, colours, fonts, logo and CSS design tokens.
---

# Gapps brand

Source of every value is gappsgroup.com/fi as read on 2026-12-11.

## Writing text

Read `references/brand.md` for the values and tone, then `references/writing.md` for the writing rules. Use the preferred terms in `vocabulary/sanasto.csv` while writing. When the text is finished, run the checker on it and fix every `virhe` line.

```bash
~/.claude/skills/gapps-brand/bin/check-darwin-arm64 draft.md
```

The `bin` folder has the checker for every platform, named `check-<os>-<cpu>`: `check-darwin-arm64` and `check-darwin-amd64` for macOS, `check-linux-amd64` and `check-linux-arm64` for Linux and the Linux environment of ChromeOS, and `check-windows-amd64.exe` and `check-windows-arm64.exe` for Windows. Pick the one that matches `uname -sm` or, on Windows, `$env:PROCESSOR_ARCHITECTURE`. It finds the rules on its own and needs no Python.

The Python checker gives the same findings and output and is the fallback when no binary runs. On Windows the command is usually `python` instead of `python3`.

```bash
python3 ~/.claude/skills/gapps-brand/scripts/check_text.py draft.md
```

Both forms take the same options. Use `--json` to read the result as data. Without files the checker reads stdin. `--fix` applies the `oikea_muoto` replacements in place, or prints the fixed text when reading stdin. Proper names allowed mid-heading come from the `erisnimi` rows and every `suositus` in `sanasto.csv`, so a new product name is added there. A line containing `check-text: ignore` is skipped, and so are frontmatter, code blocks, table rows, inline code, link targets, URLs and HTML comments.

## Building a web UI or layout

Link `styles/base.css`, which imports `tokens.css`, and then `styles/components.css`. Use only the CSS variables in `tokens.css` and never hard-code a colour, font or size. Put `assets/logo.svg` on light backgrounds and `assets/logo-white.svg` on blue or dark ones, and follow the logo and image rules in `references/brand.md`.

## Files

| File | Content |
|---|---|
| `references/brand.md` | values, tone, titles, logo, colours, typography, imagery |
| `references/writing.md` | writing rules with examples |
| `styles/tokens.css` | design tokens as CSS variables |
| `styles/base.css` | base element styles |
| `styles/components.css` | button, card, form field, quote block |
| `vocabulary/sanasto.csv` | terms and proper names: `termi,suositus,tyyppi,selitys` |
| `vocabulary/regex.csv` | pattern rules: `id,kuvio,viesti,vakavuus` |
| `scripts/check_text.py` | vocabulary and regex checker in Python |
| `bin/` | the same checker built for each platform |
| `assets/` | logo SVGs |
