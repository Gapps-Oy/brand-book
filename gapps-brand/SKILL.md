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

Use `--json` to read the result as data. Without files the checker reads stdin. `--fix` applies the `oikea_muoto` replacements in place, or prints the fixed text when reading stdin. Proper names allowed mid-heading come from the `erisnimi` rows and every `suositus` in `sanasto.csv`, so a new product name is added there. A line containing `check-text: ignore` is skipped, and so are frontmatter, code blocks, table rows, inline code, link targets, URLs and HTML comments.

## Checking with the local MCP server

The same binary also runs as a local MCP server over stdio: `check-<os>-<cpu> mcp`, for example `~/.claude/skills/gapps-brand/bin/check-darwin-arm64 mcp`. Register that command as a stdio MCP server in your client as its own documentation describes. When the server is configured in the client, use it. Otherwise run the binary on a file as above.

The server offers three tools:

| Tool | Input | Output |
|---|---|---|
| `check_text` | `text`, optional `filename` hint | `findings`, each with `line`, `column`, `rule`, `severity`, `match` and `message` |
| `fix_text` | `text` | `fixed` text and the `applied` replacements, each with `rule`, `line`, `column`, `from` and `to` |
| `rules_info` | none | `vocabulary_version`, `engine` and `limits` |

The server opens no file, socket or credential of its own. Claude reads and writes the source with the source's own tool and the user's own rights:

**Chat draft.** Call `check_text` with the draft and show the findings. On the user's yes, call `fix_text` and show the fixed text and the applied replacements.

**File in a local repository.** Read the file, call `check_text` and show the findings. On the user's yes, call `fix_text`, read the file again and write the fix only if the content is unchanged since the check.

**Google Doc.** Read the doc text and its revision id with the user's own Drive tool, call `check_text` and show the findings. On the user's yes, read the revision id again, and if it changed, check the new text first. Then replace each matched text in place as a small replacement, so formatting, comments and links stay, or add comments if the user prefers. Never rewrite the whole doc body. The checker never sees a Drive credential.

**GitHub pull request.** Read the changed Markdown files at the head commit with the user's own GitHub tool and call `check_text` for each. On the user's yes, post the fixes as review suggestions, commit them to the pull request branch or push them to a new branch, as the user chooses. If the head commit changed, check again. Never push without the user's yes or to `main`.

## Building a web UI or layout

Link `styles/base.css`, which imports `tokens.css`, and then `styles/components.css`. Use only the CSS variables in `tokens.css` and never hard-code a colour, font or size. `base.css` loads the Inter font from `assets/fonts`, and for a document or slide outside the browser install `assets/fonts/InterVariable.ttf`. Put `assets/logo.svg` on light backgrounds and `assets/logo-white.svg` on blue or dark ones, and follow the logo and image rules in `references/brand.md`.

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
| `bin/` | vocabulary and regex checker built for each platform, also a local MCP server with `mcp` |
| `assets/` | logo SVGs |
| `assets/fonts/` | Inter font, with its license in `OFL.txt` |
