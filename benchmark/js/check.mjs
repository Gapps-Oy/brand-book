// Gapps text checker, JavaScript port of gapps-brand/scripts/check_text.py.
// Runs on Node and Deno. Usage: check.mjs --rules DIR [--json] [--threads N] FILE...
// CHECK_THREADS=1 (or --threads 1) forces a single thread.
import fs from "node:fs";
import path from "node:path";
import os from "node:os";
import process from "node:process";
import { Worker, isMainThread, parentPort, workerData } from "node:worker_threads";

const IGNORE = "check-text: ignore";
const SEVERITY = { "erisnimi": "", "kielletty": "virhe", "oikea_muoto": "virhe", "vältä": "huomio" };
const FINNISH_HEADING = String.raw`(?=#+\s.*[äöåÄÖÅ])`;
const PW = String.raw`\p{L}\p{Nd}\p{Nl}\p{No}_`;
const PS = String.raw`\t-\r\x1c-\x1f \x85\xa0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000`;
const SPACE_RE = new RegExp(`^[${PS}]+|[${PS}]+$`, "gu");
const LSTRIP_RE = new RegExp(`^[${PS}]+`, "u");
const LINE_BREAK = /[\n\v\f\x1c-\x1e\x85\u2028\u2029]/;
const SURR = /[\ud800-\udfff]/;

// Translate a Python pattern to a JS pattern for the u flag. Returns [source, extraFlags].
function translate(p) {
  let flags = "";
  if (p.startsWith("(?i)")) { p = p.slice(4); flags += "i"; }
  let out = "", inClass = false;
  for (let i = 0; i < p.length; i++) {
    const c = p[i];
    if (c === "\\" && i + 1 < p.length) {
      const n = p[++i];
      if (inClass) {
        if (n === "w") out += PW;
        else if (n === "s") out += PS;
        else if (n === "d") out += String.raw`\p{Nd}`;
        else if (n === "W" || n === "S" || n === "D") throw new Error(`unsupported \\${n} in class: ${p}`);
        else out += "\\" + n;
      } else if (n === "w") out += `[${PW}]`;
      else if (n === "W") out += `[^${PW}]`;
      else if (n === "s") out += `[${PS}]`;
      else if (n === "S") out += `[^${PS}]`;
      else if (n === "d") out += String.raw`\p{Nd}`;
      else if (n === "D") out += String.raw`\P{Nd}`;
      else if (n === "b") out += `(?:(?<=[${PW}])(?![${PW}])|(?<![${PW}])(?=[${PW}]))`;
      else if (n === "B") out += `(?:(?<=[${PW}])(?=[${PW}])|(?<![${PW}])(?![${PW}]))`;
      else out += "\\" + n;
      continue;
    }
    if (!inClass && c === "(" && p.startsWith("(?P<", i)) { out += "(?<"; i += 3; continue; }
    if (c === "[" && !inClass) inClass = true;
    else if (c === "]" && inClass) inClass = false;
    out += c;
  }
  return [out, flags];
}
function pyRe(p, flags = "") {
  const [src, extra] = translate(p);
  return new RegExp(src, "u" + flags + extra);
}
const esc = (s) => s.replace(/[\\^$.*+?()[\]{}|\/]/g, "\\$&");
const cpLen = (s) => { let n = s.length; if (SURR.test(s)) { n = 0; for (const _ of s) n++; } return n; };

function parseCSV(text) {
  const rows = []; let row = [], f = "", q = false, i = 0, any = false;
  while (i < text.length) {
    const c = text[i];
    if (q) {
      if (c === '"') { if (text[i + 1] === '"') { f += '"'; i++; } else q = false; } else f += c;
    } else if (c === '"') { q = true; any = true; }
    else if (c === ",") { row.push(f); f = ""; any = true; }
    else if (c === "\n" || c === "\r") {
      if (c === "\r" && text[i + 1] === "\n") i++;
      if (any || f !== "" || row.length) { row.push(f); rows.push(row); }
      row = []; f = ""; any = false;
    } else { f += c; any = true; }
    i++;
  }
  if (any || f !== "" || row.length) { row.push(f); rows.push(row); }
  const head = rows[0];
  return rows.slice(1).map((r) => Object.fromEntries(head.map((h, k) => [h, r[k]])));
}
const readCSV = (p) => parseCSV(fs.readFileSync(p, "utf8").replace(/^﻿/, ""));

function loadRules(root) {
  const rules = [], names = new Set();
  for (const row of readCSV(path.join(root, "vocabulary", "sanasto.csv"))) {
    for (const m of row.suositus.matchAll(/[\p{L}\p{Nd}\p{Nl}\p{No}_&.]+/gu)) if (/^\p{Uppercase}/u.test(m[0])) names.add(m[0]);
    if (row.tyyppi === "erisnimi") continue;
    rules.push({ id: row.termi, vocabulary: true, message: row.selitys, suggestion: row.suositus, severity: SEVERITY[row.tyyppi] });
  }
  const alternation = [...names].sort((a, b) => cpLen(b) - cpLen(a)).map(esc).join("|");
  for (const row of readCSV(path.join(root, "vocabulary", "regex.csv"))) {
    const kuvio = row.kuvio.replaceAll("{erisnimet}", alternation);
    const pat = kuvio.replaceAll("{suomi}", FINNISH_HEADING), patFi = kuvio.replaceAll("{suomi}", "");
    rules.push({ id: row.id, vocabulary: false, message: row.viesti, suggestion: "", severity: row.vakavuus, pat, patFi, pre: PREFILTERS[row.kuvio] });
  }
  const key = (r) => (r.vocabulary ? -cpLen(r.id) : 0);
  rules.sort((a, b) => key(a) - key(b)); // stable
  return rules;
}


// Cheap necessary conditions for a match, keyed by the exact regex.csv pattern. A pattern that
// is not listed (for example after a rule edit) runs on every line.
const ASCII = /^[\x00-\x7f]*$/;
const has = (...subs) => (t) => subs.some((x) => t.includes(x));
// Case-insensitive rules: ASCII text is checked in lower case, anything else always passes.
const hasCI = (sub) => (t) => !ASCII.test(t) || t.toLowerCase().includes(sub);
const PY_WORD_CHAR = /[\p{L}\p{Nd}\p{Nl}\p{No}_]$/u;
function repeatedWordCandidate(t) {
  let prev = "";
  for (const tok of t.split(/[ \t]+/)) {
    if (tok === "") continue;
    if (prev !== "") {
      let i = prev.length;
      while (i > 0) {
        const cp = prev.codePointAt(i - 1 - (i >= 2 && prev.charCodeAt(i - 1) >= 0xdc00 && prev.charCodeAt(i - 1) <= 0xdfff ? 1 : 0));
        const w = String.fromCodePoint(cp);
        if (!/^[\p{L}\p{Nd}\p{Nl}\p{No}_]$/u.test(w)) break;
        i -= w.length;
      }
      if (i < prev.length && tok.startsWith(prev.slice(i))) return true;
    }
    prev = tok;
  }
  return false;
}
const UPPER6 = /[A-ZÄÖ]{6}/;
const PREFILTERS = {
  "(?<=\\w)[ \\t]+[-–—][ \\t]+(?=\\w)": has("-", "–", "—"),
  "(?<=\\S)  +(?=\\S)": has("  "),
  "!{2,}": has("!!"),
  "\\b[A-ZÄÖ]{6,}\\b": (t) => UPPER6.test(t),
  "(?<=\\w) \\([^)]*\\)": has(" ("),
  "[ \\t]/[ \\t]": has(" /", "\t/"),
  "(?<![\\w./:])(?![A-Z]+/[A-Z]+\\b)[A-Za-zÅÄÖåäö]{3,}/[A-Za-zÅÄÖåäö]{3,}(?![\\w/])": has("/"),
  "\\b\\w+\\(s\\)": has("(s)"),
  "(?i)\\besim\\.": hasCI("esim."),
  "(?i)\\bts\\.": hasCI("ts."),
  "\\b(?:e\\.g\\.|i\\.e\\.)": has("e.g.", "i.e."),
  "\\w[ \\t]+[,.:;](?=\\s|$)": has(" ,", " .", " :", " ;", "\t,", "\t.", "\t:", "\t;"),
  "(?<![\\w-])(\\w+)[ \\t]+\\1\\b(?!-)": repeatedWordCandidate,
  "^#+\\s*\\d+(?:\\.\\d+)*\\.?\\s": (t) => t.startsWith("#"),
  "(?<=[a-zåäö]): (?=[a-zåäö])": has(": "),
  "\\bRP\\b": has("RP"),
  "—": has("—"),
  "^#+\\s*(?:Step|Vaihe)\\s+\\d+\\s*[-–—,:]": (t) => t.startsWith("#"),
  "\\bBQ\\b": has("BQ"),
  "\\bhtp\\b": has("htp"),
  "\\bGapps (?:OY|oy)\\b": has("Gapps "),
  "\\bMonday CRM\\b": has("Monday CRM"),
  "\\b(?:Business-ID|Business Id|BusinessID)\\b": has("Business"),
  "^\\s*(?:[-*+•]|\\d+[.)])\\s+": (t) => /^[-*+•\d]/u.test(t.replace(LSTRIP_RE, "")),
  "^{suomi}#+\\s+\\S+(?:\\s+\\S+)*?\\s+-?(?P<osuma>(?!(?:{erisnimet}))(?![A-ZÅÄÖ]{2,}\\b)[A-ZÅÄÖ]\\w*)": (t) => t.startsWith("#"),
};

const CROSSES_LINES = /\\s|\[\^|\\W/;
function compile(rules) {
  const vocab = [];
  rules.forEach((r) => { if (r.vocabulary) vocab.push(r); });
  let vocabRe = null, keys = [];
  if (vocab.length) {
    vocabRe = new RegExp(`(?<![${PW}])(?:` + vocab.map((r) => `(${esc(r.id)})`).join("|") + ")", "giu");
    keys = [...new Set(vocab.map((r) => [...r.id.toLowerCase()].slice(0, 4).join("")))];
  }
  const whole = [], perLine = [];
  rules.forEach((r, index) => {
    if (r.vocabulary) return;
    const osuma = r.pat.includes("(?P<osuma>");
    const mk = (p, extra) => pyRe(p, "g" + extra + (osuma ? "d" : ""));
    if (CROSSES_LINES.test(r.pat)) perLine.push({ index, rule: r, osuma, re: [mk(r.pat, ""), mk(r.patFi, "")] });
    else whole.push({ index, rule: r, osuma, re: [mk(r.pat, "m"), mk(r.patFi, "m")] });
  });
  return { vocabRe, vocab, keys, whole, perLine };
}

const MASK = pyRe("`[^`\\n]+`|\\]\\([^)\\n]*\\)|<?https?://[^\\s>)]+>?|<!--.*?-->", "g");
function mask(line) {
  if (!line.includes("`") && !line.includes("<") && !line.includes("](") && !line.includes("http")) return line;
  return line.replace(MASK, (m) => "\x00".repeat(cpLen(m)));
}
const strip = (s) => s.replace(SPACE_RE, "");

function proseLines(text) {
  const lines = text.split(LINE_BREAK);
  if (lines[lines.length - 1] === "") lines.pop();
  const nos = [], texts = [];
  let inCode = false, inFront = lines.length > 0 && strip(lines[0]) === "---";
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i], no = i + 1;
    if (inFront) { if (no > 1 && strip(line) === "---") inFront = false; continue; }
    const ls = line.replace(LSTRIP_RE, "");
    if (ls.startsWith("```") || ls.startsWith("~~~")) { inCode = !inCode; continue; }
    if (inCode || line.includes(IGNORE) || ls.startsWith("|")) continue;
    nos.push(no); texts.push(mask(line));
  }
  return [nos, texts];
}

const LANG_FI = pyRe("^lang:\\s*fi\\s*$", "m");
function isFinnish(text) {
  if (!text.startsWith("---")) return false;
  const end = text.indexOf("\n---", 3);
  return end > 0 && LANG_FI.test(text.slice(0, end));
}

function lineOf(starts, pos) {
  let lo = 0, hi = starts.length - 1;
  while (lo < hi) { const mid = (lo + hi + 1) >> 1; if (starts[mid] <= pos) lo = mid; else hi = mid - 1; }
  return lo;
}
function* matches(re, s) {
  re.lastIndex = 0;
  let m;
  while ((m = re.exec(s)) !== null) {
    yield m;
    if (m[0] === "") { const c = s.codePointAt(m.index); re.lastIndex = m.index + (c > 0xffff ? 2 : 1); }
  }
}
function mkFinding(name, lineno, rule, m, osuma, lineText, lineStart) {
  let idx = m.index, str = m[0];
  if (osuma) {
    const g = m.indices.groups.osuma;
    if (g === undefined) { idx = -1; str = null; } else { idx = g[0]; str = m.groups.osuma; }
  }
  const col = idx < 0 ? -lineStart : cpLen(lineText.slice(0, idx - lineStart)) + 1;
  return { file: name, line: lineno, column: col, severity: rule.severity, rule: rule.id, match: str, message: rule.message, suggestion: rule.suggestion };
}

function check(name, text, C) {
  const found = [];
  const k = isFinnish(text) ? 1 : 0;
  const [nos, texts] = proseLines(text);
  const n = texts.length;
  if (C.vocabRe && n) {
    const ascii = /^[\x00-\x7f]*$/;
    const cand = [];
    for (let i = 0; i < n; i++) {
      const t = texts[i];
      if (ascii.test(t)) {
        const lo = t.toLowerCase();
        let hit = false;
        for (const key of C.keys) if (lo.includes(key)) { hit = true; break; }
        if (!hit) continue;
      }
      cand.push(i);
    }
    if (cand.length) {
      const starts = []; let pos = 0, joined = "";
      for (let j = 0; j < cand.length; j++) { starts.push(pos); const t = texts[cand[j]]; joined += (j ? "\n" : "") + t; pos += t.length + (j ? 1 : 0); }
      // recompute starts exactly
      pos = 0; for (let j = 0; j < cand.length; j++) { starts[j] = pos; pos += texts[cand[j]].length + 1; }
      for (const m of matches(C.vocabRe, joined)) {
        let g = 1; while (m[g] === undefined) g++;
        const rule = C.vocab[g - 1];
        if (m[0] !== rule.suggestion) {
          const j = lineOf(starts, m.index), li = cand[j];
          found.push([-1, mkFinding(name, nos[li], rule, m, false, texts[li], starts[j])]);
        }
      }
    }
  }
  for (let i = 0; i < n; i++) {
    for (const pl of C.perLine) {
      if (pl.rule.pre && !pl.rule.pre(texts[i])) continue;
      for (const m of matches(pl.re[k], texts[i])) found.push([pl.index, mkFinding(name, nos[i], pl.rule, m, pl.osuma, texts[i], 0)]);
    }
  }
  if (C.whole.length && n) {
    const all = [];
    for (let i = 0; i < n; i++) all.push(i);
    let fullJoined = null, fullStarts = null;
    for (const w of C.whole) {
      let cand = all, joined, starts;
      if (w.rule.pre) { cand = all.filter((i) => w.rule.pre(texts[i])); if (!cand.length) continue; }
      if (cand === all && fullJoined !== null) { joined = fullJoined; starts = fullStarts; }
      else {
        starts = []; let pos = 0;
        for (let j = 0; j < cand.length; j++) { starts.push(pos); pos += texts[cand[j]].length + 1; }
        joined = cand.map((i) => texts[i]).join("\n");
        if (cand === all) { fullJoined = joined; fullStarts = starts; }
      }
      for (const m of matches(w.re[k], joined)) {
        const j = lineOf(starts, m.index), li = cand[j];
        found.push([w.index, mkFinding(name, nos[li], w.rule, m, w.osuma, texts[li], starts[j])]);
      }
    }
  }
  found.sort((a, b) => a[1].line - b[1].line || a[1].column - b[1].column || a[0] - b[0]);
  return found.map((x) => x[1]);
}

function readText(file) {
  const buf = fs.readFileSync(file);
  const t = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(buf);
  return t.replaceAll("\r\n", "\n").replaceAll("\r", "\n");
}

function pyRepr(s) {
  const q = s.includes("'") && !s.includes('"') ? '"' : "'";
  let o = q;
  for (const ch of s) {
    const c = ch.codePointAt(0);
    if (ch === q || ch === "\\") o += "\\" + ch;
    else if (ch === "\n") o += "\\n"; else if (ch === "\r") o += "\\r"; else if (ch === "\t") o += "\\t";
    else if (c < 0x20 || c === 0x7f) o += "\\x" + c.toString(16).padStart(2, "0");
    else o += ch;
  }
  return o + q;
}

function runPool(files, C, counter, results) {
  for (;;) {
    const i = Atomics.add(counter, 0, 1);
    if (i >= files.length) return;
    results[i] = check(files[i], readText(files[i]), C);
  }
}

if (!isMainThread && workerData && workerData.worker) {
  const { root, files, counterBuf } = workerData;
  const C = compile(loadRules(root));
  const results = {};
  runPool(files, C, new Int32Array(counterBuf), results);
  parentPort.postMessage(results);
} else {
  const args = process.argv.slice(2);
  let root = null, asJSON = false, threads = 0;
  try { threads = Number(process.env.CHECK_THREADS) || 0; } catch { /* no env permission, use --threads */ }
  const files = [];
  for (let i = 0; i < args.length; i++) {
    if (args[i] === "--rules") root = args[++i];
    else if (args[i] === "--json") asJSON = true;
    else if (args[i] === "--threads") threads = Number(args[++i]);
    else files.push(args[i]);
  }
  if (!root) { console.error("usage: check.mjs --rules DIR [--json] [--threads N] FILE..."); process.exit(2); }
  const cpus = (os.availableParallelism ? os.availableParallelism() : os.cpus().length);
  if (!threads) threads = cpus;
  // Small inputs are not worth the worker start-up cost.
  let total = 0;
  for (const f of files) total += fs.statSync(f).size;
  if (total < 200000) threads = 1;
  threads = Math.max(1, Math.min(threads, files.length));
  const rules = loadRules(root);
  const C = compile(rules);
  const results = new Array(files.length);
  const counterBuf = new SharedArrayBuffer(4);
  const counter = new Int32Array(counterBuf);
  const pending = [];
  for (let t = 1; t < threads; t++) {
    const w = new Worker(new URL(import.meta.url), { workerData: { worker: true, root, files, counterBuf } });
    pending.push(new Promise((res, rej) => { w.on("message", (r) => { for (const k in r) results[k] = r[k]; res(); }); w.on("error", rej); }));
  }
  runPool(files, C, counter, results);
  await Promise.all(pending);
  const all = results.flat();
  let out;
  if (asJSON) out = JSON.stringify(all, null, 2) + "\n";
  else out = all.map((f) => `${f.file}:${f.line}:${f.column}  ${f.severity}  ${pyRepr(f.match ?? "")}: ${f.message}${f.suggestion ? "  → " + f.suggestion : ""}\n`).join("");
  fs.writeSync(1, out);
  process.exit(all.some((f) => f.severity === "virhe") ? 1 : 0);
}
