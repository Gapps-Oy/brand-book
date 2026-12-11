//! Rust port of gapps-brand/scripts/check_text.py (check and --json only) on PCRE2 with JIT.
//!
//! Follows the Python structure: the vocabulary is one caseless alternation scanned over the joined
//! prose, rules that cannot cross a newline run once over the joined prose, the others per line.
//! PCRE2 runs with UTF and UCP. Python's \s is an explicit class, and in a file that has marks or
//! connector punctuation (which PCRE2's UCP \w counts as word characters and Python's does not)
//! \w, \W, \b and \B are rewritten to Python's definition.
use pcre2::bytes::{Regex, RegexBuilder};
use serde::Serialize;
use std::io::Write;
use std::path::Path;
use std::process::exit;
use std::sync::OnceLock;

const IGNORE: &str = "check-text: ignore";
const FINNISH_HEADING: &str = r"(?=#+\s.*[äöåÄÖÅ])";
const MASK: &str = r"`[^`\n]+`|\]\([^)\n]*\)|<?https?://[^\s>)]+>?|<!--.*?-->";

/// Python's str.isspace as the inside of a character class.
const PY_SPACE: &str = r"\t-\r\x1c-\x1f \x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}";
/// Python's \w, the inside of a class.
const PY_WORD: &str = r"\p{L}\p{N}_";

fn die(msg: String) -> ! {
    eprintln!("{msg}");
    exit(2)
}

fn build(pattern: &str, multi: bool) -> Regex {
    RegexBuilder::new()
        .ucp(true)
        .multi_line(multi)
        .jit(true)
        .max_jit_stack_size(Some(16 << 20))
        .build(pattern)
        .unwrap_or_else(|e| die(format!("bad pattern {pattern}: {e}")))
}

/// Rewrite \s and \S to Python's whitespace, and with `words` also \w, \W, \b, \B to Python's word.
fn python_classes(p: &str, words: bool) -> String {
    let c: Vec<char> = p.chars().collect();
    let mut out = String::new();
    let mut i = 0;
    let mut in_class = false;
    while i < c.len() {
        let ch = c[i];
        if ch == '\\' && i + 1 < c.len() {
            let d = c[i + 1];
            i += 2;
            match (d, in_class) {
                ('s', false) => out.push_str(&format!("[{PY_SPACE}]")),
                ('s', true) => out.push_str(PY_SPACE),
                ('S', false) => out.push_str(&format!("[^{PY_SPACE}]")),
                ('w', false) if words => out.push_str(&format!("[{PY_WORD}]")),
                ('w', true) if words => out.push_str(PY_WORD),
                ('W', false) if words => out.push_str(&format!("[^{PY_WORD}]")),
                ('b', false) if words => {
                    out.push_str(&format!("(?:(?<=[{PY_WORD}])(?![{PY_WORD}])|(?<![{PY_WORD}])(?=[{PY_WORD}]))"))
                }
                ('B', false) if words => {
                    out.push_str(&format!("(?:(?<=[{PY_WORD}])(?=[{PY_WORD}])|(?<![{PY_WORD}])(?![{PY_WORD}]))"))
                }
                ('S' | 'W', true) => die("\\S or \\W inside a character class is not supported".into()),
                _ => {
                    out.push('\\');
                    out.push(d);
                }
            }
            continue;
        }
        if in_class {
            if ch == ']' {
                in_class = false;
            }
        } else if ch == '[' {
            in_class = true;
            out.push(ch);
            i += 1;
            if c.get(i) == Some(&'^') {
                out.push('^');
                i += 1;
            }
            if c.get(i) == Some(&']') {
                out.push_str("\\]");
                i += 1;
            }
            continue;
        }
        out.push(ch);
        i += 1;
    }
    out
}

/// Same test as CROSSES_LINES in the Python script.
fn crosses_lines(pattern: &str) -> bool {
    pattern.contains("\\s") || pattern.contains("[^") || pattern.contains("\\W")
}

fn escape(s: &str) -> String {
    let mut o = String::new();
    for c in s.chars() {
        if "\\.+*?()[]{}|^$".contains(c) {
            o.push('\\');
        }
        o.push(c);
    }
    o
}

/// A cheap necessary condition of a rule. `text_ok` tells that it is also valid on the whole joined
/// prose, where a failure skips the rule at once; otherwise it is only valid on one line.
#[derive(Clone, Copy)]
struct Pre {
    text_ok: bool,
    f: fn(&str) -> bool,
}

fn has_any(l: &str, needles: &[&str]) -> bool {
    needles.iter().any(|n| l.contains(n))
}

/// A run of six capital letters, the condition of the isot-kirjaimet rule.
fn upper_run6(s: &str) -> bool {
    let mut n = 0;
    for c in s.chars() {
        if c.is_ascii_uppercase() || c == 'Ä' || c == 'Ö' {
            n += 1;
            if n >= 6 {
                return true;
            }
        } else {
            n = 0;
        }
    }
    false
}

/// The toistuva-sana rule needs a trailing run of one space or tab separated token to start the next
/// token. The run starts with the first character of the next token, so each place where that
/// character occurs in the earlier token is tried.
fn repeated_candidate(l: &str) -> bool {
    let mut prev = "";
    for tok in l.split([' ', '\t']).filter(|t| !t.is_empty()) {
        if let Some(c0) = tok.chars().next() {
            if prev.char_indices().any(|(i, ch)| ch == c0 && tok.starts_with(&prev[i..])) {
                return true;
            }
        }
        prev = tok;
    }
    false
}

/// A capital letter after the first word of a heading, the condition of otsikko-isot.
fn heading_capital(l: &str) -> bool {
    if !l.starts_with('#') {
        return false;
    }
    let rest = l.trim_start_matches('#').trim_start_matches(py_space);
    let rest = rest.trim_start_matches(|c| !py_space(c));
    rest.chars().any(|c| matches!(c, 'A'..='Z' | 'Å' | 'Ä' | 'Ö'))
}

/// Prefilters by exact rule pattern. A pattern that is not listed (for example after a rule edit)
/// runs without one. Every listed pattern is bounded to one line.
fn prefilter(raw: &str) -> Option<Pre> {
    let t = |f: fn(&str) -> bool| Some(Pre { text_ok: true, f });
    let l = |f: fn(&str) -> bool| Some(Pre { text_ok: false, f });
    match raw {
        r"(?<=\w)[ \t]+[-–—][ \t]+(?=\w)" => t(|x| has_any(x, &["-", "–", "—"])),
        r"(?<=\S)  +(?=\S)" => t(|x| x.contains("  ")),
        r"!{2,}" => t(|x| x.contains("!!")),
        r"\b[A-ZÄÖ]{6,}\b" => t(upper_run6),
        r"(?<=\w) \([^)]*\)" => t(|x| x.contains(" (")),
        r"[ \t]/[ \t]" => t(|x| has_any(x, &[" /", "\t/"])),
        r"(?<![\w./:])(?![A-Z]+/[A-Z]+\b)[A-Za-zÅÄÖåäö]{3,}/[A-Za-zÅÄÖåäö]{3,}(?![\w/])" => t(|x| x.contains('/')),
        r"\b\w+\(s\)" => t(|x| x.contains("(s)")),
        r"\b(?:e\.g\.|i\.e\.)" => t(|x| has_any(x, &["e.g.", "i.e."])),
        r"\w[ \t]+[,.:;](?=\s|$)" => t(|x| has_any(x, &[" ,", " .", " :", " ;", "\t,", "\t.", "\t:", "\t;"])),
        r"(?<![\w-])(\w+)[ \t]+\1\b(?!-)" => l(repeated_candidate),
        r"(?<=[a-zåäö]): (?=[a-zåäö])" => t(|x| x.contains(": ")),
        r"\bRP\b" => t(|x| x.contains("RP")),
        "—" => t(|x| x.contains('—')),
        r"\bBQ\b" => t(|x| x.contains("BQ")),
        r"\bhtp\b" => t(|x| x.contains("htp")),
        r"\bGapps (?:OY|oy)\b" => t(|x| x.contains("Gapps ")),
        r"\bMonday CRM\b" => t(|x| x.contains("Monday CRM")),
        r"\b(?:Business-ID|Business Id|BusinessID)\b" => t(|x| x.contains("Business")),
        r"^#+\s*\d+(?:\.\d+)*\.?\s" | r"^#+\s*(?:Step|Vaihe)\s+\d+\s*[-–—,:]" => l(|x| x.starts_with('#')),
        r"^{suomi}#+\s+\S+(?:\s+\S+)*?\s+-?(?P<osuma>(?!(?:{erisnimet}))(?![A-ZÅÄÖ]{2,}\b)[A-ZÅÄÖ]\w*)" => l(heading_capital),
        _ => None,
    }
}

/// A pattern compiled on first use.
struct Lazy {
    src: String,
    multi: bool,
    re: OnceLock<Regex>,
}

impl Lazy {
    fn new(src: String, multi: bool) -> Lazy {
        Lazy { src, multi, re: OnceLock::new() }
    }
    fn get(&self) -> &Regex {
        self.re.get_or_init(|| build(&self.src, self.multi))
    }
}

struct Rule {
    id: String,
    message: String,
    suggestion: String,
    severity: String,
    vocabulary: bool,
    /// Runs once over the joined prose.
    whole: bool,
    has_osuma: bool,
    /// Normal and Finnish-file variants.
    pat: Vec<Lazy>,
    pre: Option<Pre>,
}

struct Vocab {
    re: Regex,
    rules: Vec<usize>,
}

struct RuleSet {
    rules: Vec<Rule>,
    vocab: Option<Vocab>,
}

#[derive(serde::Deserialize)]
struct SanastoRow {
    termi: String,
    suositus: String,
    tyyppi: String,
    selitys: String,
}

#[derive(serde::Deserialize)]
struct RegexRow {
    id: String,
    kuvio: String,
    viesti: String,
    vakavuus: String,
}

struct Rows {
    sanasto: Vec<SanastoRow>,
    regex: Vec<RegexRow>,
}

fn read_rows(root: &Path) -> Rows {
    let read = |f: &str| root.join("vocabulary").join(f);
    let sanasto = csv::Reader::from_path(read("sanasto.csv"))
        .unwrap_or_else(|e| die(format!("sanasto.csv: {e}")))
        .deserialize::<SanastoRow>()
        .map(|r| r.unwrap_or_else(|e| die(format!("sanasto.csv: {e}"))))
        .collect();
    let regex = csv::Reader::from_path(read("regex.csv"))
        .unwrap_or_else(|e| die(format!("regex.csv: {e}")))
        .deserialize::<RegexRow>()
        .map(|r| r.unwrap_or_else(|e| die(format!("regex.csv: {e}"))))
        .collect();
    Rows { sanasto, regex }
}

fn build_set(rows: &Rows, faithful: bool) -> RuleSet {
    let mut rules: Vec<Rule> = Vec::new();
    let mut names: Vec<String> = Vec::new();
    let words = build(r"[\p{L}\p{N}_&.]+", false);
    for row in &rows.sanasto {
        for m in words.find_iter(row.suositus.as_bytes()) {
            let w = std::str::from_utf8(m.unwrap().as_bytes()).unwrap().to_string();
            if w.chars().next().map_or(false, |c| c.is_uppercase()) && !names.contains(&w) {
                names.push(w);
            }
        }
        if row.tyyppi == "erisnimi" {
            continue;
        }
        let severity = match row.tyyppi.as_str() {
            "kielletty" | "oikea_muoto" => "virhe",
            "vältä" => "huomio",
            other => die(format!("unknown tyyppi {other}")),
        };
        rules.push(Rule {
            id: row.termi.clone(),
            message: row.selitys.clone(),
            suggestion: row.suositus.clone(),
            severity: severity.into(),
            vocabulary: true,
            whole: false,
            has_osuma: false,
            pat: Vec::new(),
            pre: None,
        });
    }
    names.sort_by(|a, b| b.chars().count().cmp(&a.chars().count()).then(a.cmp(b)));
    let alternation = names.iter().map(|n| escape(n)).collect::<Vec<_>>().join("|");
    for row in &rows.regex {
        let kuvio = row.kuvio.replace("{erisnimet}", &alternation);
        let normal = kuvio.replace("{suomi}", FINNISH_HEADING);
        let fi = kuvio.replace("{suomi}", "");
        let whole = !crosses_lines(&normal);
        let prep = |p: &str| python_classes(p, faithful);
        rules.push(Rule {
            id: row.id.clone(),
            message: row.viesti.clone(),
            suggestion: String::new(),
            severity: row.vakavuus.clone(),
            vocabulary: false,
            whole,
            has_osuma: row.kuvio.contains("(?P<osuma>"),
            pat: vec![Lazy::new(prep(&normal), whole), Lazy::new(prep(&fi), whole)],
            pre: prefilter(&row.kuvio),
        });
    }
    // Longer terms first; stable, so the rest keep file order.
    rules.sort_by_key(|r| if r.vocabulary { -(r.id.chars().count() as i64) } else { 0 });
    let vocab_idx: Vec<usize> = (0..rules.len()).filter(|&i| rules[i].vocabulary).collect();
    let vocab = if vocab_idx.is_empty() {
        None
    } else {
        // Terms that start with the same letter share one alternative guarded by that letter, so a
        // position is tested once per letter and not once per term. Terms with different first
        // letters cannot match at the same position, so the order between groups does not matter.
        let first = |i: usize| rules[i].id.chars().next().unwrap();
        let grouped = vocab_idx.iter().all(|&i| first(i).is_ascii_alphanumeric());
        let mut order: Vec<usize> = Vec::new();
        let body = if grouped {
            let mut keys: Vec<char> = Vec::new();
            for &i in &vocab_idx {
                let k = first(i).to_ascii_lowercase();
                if !keys.contains(&k) {
                    keys.push(k);
                }
            }
            let mut groups = Vec::new();
            for k in keys {
                let mut alts = Vec::new();
                for &i in vocab_idx.iter().filter(|&&i| first(i).to_ascii_lowercase() == k) {
                    alts.push(format!("({})", escape(&rules[i].id)));
                    order.push(i);
                }
                groups.push(format!("(?=[{}{}])(?:{})", k, k.to_ascii_uppercase(), alts.join("|")));
            }
            groups.join("|")
        } else {
            order = vocab_idx.clone();
            vocab_idx.iter().map(|&i| format!("({})", escape(&rules[i].id))).collect::<Vec<_>>().join("|")
        };
        let lead = if faithful { format!("(?<![{PY_WORD}])") } else { r"(?<!\w)".to_string() };
        Some(Vocab { re: build(&format!("(?i){lead}(?:{body})"), false), rules: order })
    };
    RuleSet { rules, vocab }
}

#[derive(Serialize)]
struct Finding<'a> {
    file: &'a str,
    line: usize,
    column: usize,
    severity: &'a str,
    rule: &'a str,
    #[serde(rename = "match")]
    matched: Option<String>,
    message: &'a str,
    suggestion: &'a str,
}

/// Python str.isspace.
fn py_space(c: char) -> bool {
    matches!(c, '\t' | '\n' | '\x0b' | '\x0c' | '\r' | '\x1c'..='\x1f' | ' ' | '\u{85}' | '\u{a0}' | '\u{1680}'
        | '\u{2000}'..='\u{200a}' | '\u{2028}' | '\u{2029}' | '\u{202f}' | '\u{205f}' | '\u{3000}')
}

fn splitlines(text: &str) -> Vec<&str> {
    let mut out = Vec::new();
    let b = text.as_bytes();
    let mut start = 0;
    let mut iter = text.char_indices();
    while let Some((i, c)) = iter.next() {
        if matches!(c, '\n' | '\r' | '\x0b' | '\x0c' | '\x1c' | '\x1d' | '\x1e' | '\u{85}' | '\u{2028}' | '\u{2029}') {
            out.push(&text[start..i]);
            let mut end = i + c.len_utf8();
            if c == '\r' && b.get(end) == Some(&b'\n') {
                iter.next();
                end += 1;
            }
            start = end;
        }
    }
    if start < text.len() {
        out.push(&text[start..]);
    }
    out
}

/// Append the line with code, link targets, URLs and comments blanked, keeping columns.
fn push_masked(re: &Regex, line: &str, out: &mut String) {
    if !(line.contains('`') || line.contains("](") || line.contains("http") || line.contains("<!--")) {
        out.push_str(line);
        return;
    }
    let mut last = 0;
    for m in re.find_iter(line.as_bytes()) {
        let m = m.unwrap_or_else(|e| die(format!("mask: {e}")));
        out.push_str(&line[last..m.start()]);
        for _ in 0..line[m.start()..m.end()].chars().count() {
            out.push('\0');
        }
        last = m.end();
    }
    out.push_str(&line[last..]);
}

/// The masked prose lines of a file joined with \n.
struct Prose {
    text: String,
    /// Per prose line: original line number and byte range in `text`.
    lines: Vec<(usize, usize, usize)>,
}

impl Prose {
    fn new(text: &str, mask_re: &Regex) -> Prose {
        let lines = splitlines(text);
        let mut out = Prose { text: String::with_capacity(text.len()), lines: Vec::new() };
        let mut in_code = false;
        let mut in_front = lines.first().map_or(false, |l| l.trim_matches(py_space) == "---");
        for (i, line) in lines.iter().enumerate() {
            let lineno = i + 1;
            if in_front {
                if lineno > 1 && line.trim_matches(py_space) == "---" {
                    in_front = false;
                }
                continue;
            }
            let ls = line.trim_start_matches(py_space);
            if ls.starts_with("```") || ls.starts_with("~~~") {
                in_code = !in_code;
                continue;
            }
            if in_code || line.contains(IGNORE) || ls.starts_with('|') {
                continue;
            }
            if !out.lines.is_empty() {
                out.text.push('\n');
            }
            let start = out.text.len();
            push_masked(mask_re, line, &mut out.text);
            out.lines.push((lineno, start, out.text.len()));
        }
        out
    }

    /// Line number and 1-based code point column of a byte offset.
    fn locate(&self, byte: usize) -> (usize, usize) {
        let i = self.lines.partition_point(|&(_, s, _)| s <= byte) - 1;
        let (lineno, s, _) = self.lines[i];
        (lineno, columns(&self.text[s..byte]) + 1)
    }
}

/// Number of code points.
fn columns(s: &str) -> usize {
    if s.is_ascii() {
        s.len()
    } else {
        s.chars().count()
    }
}

struct Ctx {
    rows: Rows,
    normal: RuleSet,
    faithful: OnceLock<RuleSet>,
    mask_re: Regex,
    lang_fi: Regex,
    /// A character PCRE2's UCP \w counts as a word character and Python's does not.
    exotic: Regex,
}

fn is_finnish(text: &str, lang_fi: &Regex) -> bool {
    if !text.starts_with("---") {
        return false;
    }
    match text[3..].find("\n---") {
        Some(p) => lang_fi.is_match(text[..p + 3].as_bytes()).unwrap_or(false),
        None => false,
    }
}

type Found<'a> = (usize, usize, usize, Finding<'a>);

fn spans(re: &Regex, hay: &str, osuma: bool, out: &mut Vec<Option<(usize, usize)>>) {
    out.clear();
    if osuma {
        for c in re.captures_iter(hay.as_bytes()) {
            let c = c.unwrap_or_else(|e| die(format!("match: {e}")));
            out.push(c.name("osuma").map(|m| (m.start(), m.end())));
        }
    } else {
        for m in re.find_iter(hay.as_bytes()) {
            let m = m.unwrap_or_else(|e| die(format!("match: {e}")));
            out.push(Some((m.start(), m.end())));
        }
    }
}

fn check<'a>(name: &'a str, text: &str, ctx: &'a Ctx) -> Vec<Finding<'a>> {
    let prose = Prose::new(text, &ctx.mask_re);
    if prose.lines.is_empty() {
        return Vec::new();
    }
    let set = if !prose.text.is_ascii() && ctx.exotic.is_match(prose.text.as_bytes()).unwrap() {
        ctx.faithful.get_or_init(|| build_set(&ctx.rows, true))
    } else {
        &ctx.normal
    };
    let fi = is_finnish(text, &ctx.lang_fi) as usize;
    // (line, column, rule order, finding)
    let mut found: Vec<Found<'a>> = Vec::new();
    let push = |found: &mut Vec<Found<'a>>, order: usize, rule: &'a Rule, line: usize, column: usize, m: Option<&str>| {
        found.push((
            line,
            column,
            order,
            Finding {
                file: name,
                line,
                column,
                severity: &rule.severity,
                rule: &rule.id,
                matched: m.map(str::to_string),
                message: &rule.message,
                suggestion: &rule.suggestion,
            },
        ));
    };

    if let Some(v) = &set.vocab {
        for c in v.re.captures_iter(prose.text.as_bytes()) {
            let c = c.unwrap_or_else(|e| die(format!("match: {e}")));
            let idx = (1..c.len()).find(|&i| c.get(i).is_some()).unwrap() - 1;
            let rule = &set.rules[v.rules[idx]];
            let m0 = c.get(0).unwrap();
            let m = &prose.text[m0.start()..m0.end()];
            if m != rule.suggestion {
                let (line, col) = prose.locate(m0.start());
                push(&mut found, 0, rule, line, col, Some(m));
            }
        }
    }

    let mut sp: Vec<Option<(usize, usize)>> = Vec::new();
    let mut order = 0;
    for rule in set.rules.iter().filter(|r| !r.vocabulary) {
        order += 1;
        let re = rule.pat[fi].get();
        if let Some(pre) = rule.pre {
            if pre.text_ok && !(pre.f)(&prose.text) {
                continue;
            }
        }
        if rule.whole && rule.pre.is_none() {
            spans(re, &prose.text, rule.has_osuma, &mut sp);
            for s in &sp {
                match s {
                    Some((s, e)) => {
                        let (line, col) = prose.locate(*s);
                        push(&mut found, order, rule, line, col, Some(&prose.text[*s..*e]));
                    }
                    None => {
                        // The group did not take part: Python reports column 0 and no match.
                        push(&mut found, order, rule, 0, 0, None);
                    }
                }
            }
        } else {
            for &(lineno, s, e) in &prose.lines {
                let l = &prose.text[s..e];
                if let Some(pre) = rule.pre {
                    if !(pre.f)(l) {
                        continue;
                    }
                }
                spans(re, l, rule.has_osuma, &mut sp);
                for m in &sp {
                    match m {
                        Some((ms, me)) => push(&mut found, order, rule, lineno, columns(&l[..*ms]) + 1, Some(&l[*ms..*me])),
                        None => push(&mut found, order, rule, lineno, 0, None),
                    }
                }
            }
        }
    }
    found.sort_by_key(|f| (f.0, f.1, f.2));
    found.into_iter().map(|f| f.3).collect()
}

fn main() {
    let mut rules_dir: Option<String> = None;
    let mut json = false;
    let mut files = Vec::new();
    let mut args = std::env::args().skip(1);
    while let Some(a) = args.next() {
        match a.as_str() {
            "--rules" => rules_dir = args.next(),
            "--json" => json = true,
            _ => files.push(a),
        }
    }
    let Some(rules_dir) = rules_dir else {
        eprintln!("usage: check_rust_pcre2 --rules DIR [--json] FILE...");
        exit(2)
    };
    let rows = read_rows(Path::new(&rules_dir));
    let normal = build_set(&rows, false);
    let ctx = Ctx {
        normal,
        faithful: OnceLock::new(),
        mask_re: build(&python_classes(MASK, false), false),
        lang_fi: build(&python_classes(r"(?m)^lang:\s*fi\s*$", false), false),
        exotic: build(r"(?!_)[\p{Mn}\p{Pc}]", false),
        rows,
    };
    // Compile every pattern up front so the cost is not inside a worker.
    for r in &ctx.normal.rules {
        for (n, p) in r.pat.iter().enumerate() {
            if n == 0 || !r.whole {
                p.get();
            }
        }
    }

    let process = |i: usize| -> Vec<Finding> {
        let name = &files[i];
        let raw = std::fs::read_to_string(name).unwrap_or_else(|e| die(format!("{name}: {e}")));
        // Python text mode uses universal newlines.
        let text = if raw.contains('\r') { raw.replace("\r\n", "\n").replace('\r', "\n") } else { raw };
        check(name, &text, &ctx)
    };

    // Files are checked on all cores (CHECK_THREADS=1 forces one); results keep file order.
    let threads = std::env::var("CHECK_THREADS")
        .ok()
        .and_then(|v| v.parse::<usize>().ok())
        .unwrap_or_else(|| std::thread::available_parallelism().map_or(1, |n| n.get()))
        .min(files.len().max(1));
    let mut per_file: Vec<Vec<Finding>> = Vec::new();
    if threads <= 1 {
        per_file.extend((0..files.len()).map(&process));
    } else {
        let next = std::sync::atomic::AtomicUsize::new(0);
        let mut parts: Vec<Vec<(usize, Vec<Finding>)>> = Vec::new();
        std::thread::scope(|sc| {
            let hs: Vec<_> = (0..threads)
                .map(|_| {
                    sc.spawn(|| {
                        let mut mine = Vec::new();
                        loop {
                            let i = next.fetch_add(1, std::sync::atomic::Ordering::Relaxed);
                            if i >= files.len() {
                                break;
                            }
                            mine.push((i, process(i)));
                        }
                        mine
                    })
                })
                .collect();
            for h in hs {
                parts.push(h.join().unwrap());
            }
        });
        let mut all: Vec<(usize, Vec<Finding>)> = parts.into_iter().flatten().collect();
        all.sort_by_key(|x| x.0);
        per_file.extend(all.into_iter().map(|x| x.1));
    }
    let findings: Vec<Finding> = per_file.into_iter().flatten().collect();
    let mut out = std::io::BufWriter::new(std::io::stdout().lock());
    if json {
        serde_json::to_writer_pretty(&mut out, &findings).unwrap();
        writeln!(out).unwrap();
    } else {
        for f in &findings {
            let arrow = if f.suggestion.is_empty() { String::new() } else { format!("  → {}", f.suggestion) };
            let m = f.matched.as_deref().map_or("None".to_string(), |m| format!("{m:?}"));
            writeln!(out, "{}:{}:{}  {}  {}: {}{}", f.file, f.line, f.column, f.severity, m, f.message, arrow).unwrap();
        }
    }
    out.flush().unwrap();
    exit(if findings.iter().any(|f| f.severity == "virhe") { 1 } else { 0 });
}
