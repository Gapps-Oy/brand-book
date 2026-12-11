---
name: gapps-brand
description: Gapps brand and style library. Use when writing any text in Gapps' voice (web page, LinkedIn post, offer, support reply), when building a web UI, layout, slide or document for Gapps, or when checking a text against Gapps vocabulary and writing rules. Covers tone of voice, vocabulary, colours, fonts, logo and CSS design tokens.
---

# Gapps brand

Source of every value is gappsgroup.com/fi as read on 2026-12-11.

## Writing text

1. Read `references/brand.md` for values and tone.
2. Read `references/writing.md` for the writing rules.
3. Use the preferred terms in `vocabulary/sanasto.csv`.
4. Run the checker on the finished text and fix every `virhe` line:

```bash
python3 ~/.claude/skills/gapps-brand/scripts/check_text.py draft.md
```

Use `--json` to read the result as data. `--fix` applies the `oikea_muoto` replacements in place, or prints the fixed text when reading stdin. Proper names allowed mid-heading come from the `erisnimi` rows and every `suositus` in `sanasto.csv`; add a new product name there. A line containing `check-text: ignore` is skipped, and so are frontmatter, code blocks, table rows, inline code, link targets, URLs and HTML comments.

## Building a web UI or layout

1. Link `styles/base.css`, which imports `tokens.css`, then `styles/components.css`.
2. Use only the CSS variables in `tokens.css`. Never hard-code a colour, font or size.
3. Use `assets/logo.svg` on light backgrounds and `assets/logo-white.svg` on blue or dark ones.
4. Follow the logo and image rules in `references/brand.md`.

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
| `scripts/check_text.py` | vocabulary and regex checker |
| `assets/` | logo SVGs |
