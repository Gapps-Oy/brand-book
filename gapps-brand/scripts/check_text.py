#!/usr/bin/env python3
"""Check a text against the Gapps vocabulary and regex rules.

Usage: check_text.py [--json] [--fix] [FILE ...]
Reads stdin when no file is given. Exits 1 when any `virhe` is found.
"""
import argparse
import csv
import json
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
SEVERITY = {"kielletty": "virhe", "oikea_muoto": "virhe", "vältä": "huomio"}


def load_rules():
    rules = []
    with open(ROOT / "vocabulary" / "sanasto.csv", encoding="utf-8") as f:
        for row in csv.DictReader(f):
            pattern = re.compile(r"(?<!\w)" + re.escape(row["termi"]), re.IGNORECASE)
            rules.append({
                "id": row["termi"], "pattern": pattern,
                "message": row["selitys"], "suggestion": row["suositus"],
                "severity": SEVERITY[row["tyyppi"]], "fixable": row["tyyppi"] == "oikea_muoto",
            })
    with open(ROOT / "vocabulary" / "regex.csv", encoding="utf-8") as f:
        for row in csv.DictReader(f):
            rules.append({
                "id": row["id"], "pattern": re.compile(row["kuvio"]),
                "message": row["viesti"], "suggestion": "",
                "severity": row["vakavuus"], "fixable": False,
            })
    return rules


def check(name, text, rules):
    findings = []
    for lineno, line in enumerate(text.splitlines(), 1):
        for rule in rules:
            for m in rule["pattern"].finditer(line):
                if m.group(0) == rule["suggestion"]:
                    continue
                findings.append({
                    "file": name, "line": lineno, "column": m.start() + 1,
                    "severity": rule["severity"], "rule": rule["id"],
                    "match": m.group(0), "message": rule["message"],
                    "suggestion": rule["suggestion"],
                })
    return sorted(findings, key=lambda f: (f["line"], f["column"]))


def fix(text, rules):
    for rule in rules:
        if rule["fixable"]:
            text = rule["pattern"].sub(lambda m, r=rule: r["suggestion"], text)
    return text


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("files", nargs="*")
    parser.add_argument("--json", action="store_true", help="print findings as JSON")
    parser.add_argument("--fix", action="store_true", help="apply oikea_muoto replacements in place")
    args = parser.parse_args()

    rules = load_rules()
    sources = [(p, Path(p).read_text(encoding="utf-8")) for p in args.files] or [("<stdin>", sys.stdin.read())]

    findings = []
    for name, text in sources:
        if args.fix and name != "<stdin>":
            text = fix(text, rules)
            Path(name).write_text(text, encoding="utf-8")
        findings += check(name, text, rules)

    if args.json:
        print(json.dumps(findings, ensure_ascii=False, indent=2))
    else:
        for f in findings:
            arrow = f"  → {f['suggestion']}" if f["suggestion"] else ""
            print(f"{f['file']}:{f['line']}:{f['column']}  {f['severity']}  {f['match']!r}: {f['message']}{arrow}")
    return 1 if any(f["severity"] == "virhe" for f in findings) else 0


if __name__ == "__main__":
    sys.exit(main())
