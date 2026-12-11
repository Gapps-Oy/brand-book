package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dlclark/regexp2"
)

const ignoreMarker = "check-text: ignore"
const finnishHeading = `(?=#+\s.*[äöåÄÖÅ])`

var severityMap = map[string]string{"erisnimi": "", "kielletty": "virhe", "oikea_muoto": "virhe", "vältä": "huomio"}

// matchTimeout bounds one search of one pattern over one line or file.
const matchTimeout = time.Second

var maskRe = regexp2.MustCompile("`[^`\\n]+`|\\]\\([^)\\n]*\\)|<?https?://[^\\s>)]+>?|<!--.*?-->", regexp2.None)
var langFi = regexp2.MustCompile(`^lang:\s*fi\s*$`, regexp2.Multiline)
var wordsRe = compile(`[\w&.]+`, regexp2.None)

// lazyRe compiles a pattern on first use. Safe for concurrent callers.
type lazyRe struct {
	once sync.Once
	src  string
	opts regexp2.RegexOptions
	py   bool
	re   *regexp2.Regexp
}

func (l *lazyRe) get() *regexp2.Regexp {
	l.once.Do(func() { l.re = compileV(l.src, l.opts, l.py) })
	return l.re
}

type rule struct {
	id, message, suggestion, severity string
	vocabulary                        bool
	// pat[py][fi]: py selects Python-faithful word classes, fi the Finnish heading variant.
	pat      [2][2]*lazyRe
	hasOsuma bool
	lineSafe bool
	pre      func(*pline) bool
	// fix replaces the term with the suggestion; only oikea_muoto rules have one.
	fix *lazyRe
}

type finding struct {
	File       string  `json:"file"`
	Line       int     `json:"line"`
	Column     int     `json:"column"`
	Severity   string  `json:"severity"`
	Rule       string  `json:"rule"`
	Match      *string `json:"match"`
	Message    string  `json:"message"`
	Suggestion string  `json:"suggestion"`
}

func die(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(2)
}

func readCSV(path string) []map[string]string {
	f, err := os.Open(path)
	if err != nil {
		die(err)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		die(err)
	}
	var rows []map[string]string
	for _, rec := range recs[1:] {
		row := map[string]string{}
		for i, h := range recs[0] {
			if i < len(rec) {
				row[h] = rec[i]
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// Python's \w is alphanumeric (L, Nd, Nl, No) plus underscore, unlike .NET's \w, which adds
// Mn and Pc and drops No. Rewrite \w, \W, \b and \B so they follow Python.
const pyWord = `\p{L}\p{Nd}\p{Nl}\p{No}_`

func pyWordClasses(p string) string {
	var b strings.Builder
	inClass := false
	for i := 0; i < len(p); i++ {
		c := p[i]
		if c == '\\' && i+1 < len(p) {
			n := p[i+1]
			i++
			switch {
			case n == 'w' && inClass:
				b.WriteString(pyWord)
			case n == 'w':
				b.WriteString("[" + pyWord + "]")
			case n == 'W' && !inClass:
				b.WriteString("[^" + pyWord + "]")
			case n == 'b' && !inClass:
				b.WriteString("(?:(?<=[" + pyWord + "])(?![" + pyWord + "])|(?<![" + pyWord + "])(?=[" + pyWord + "]))")
			case n == 'B' && !inClass:
				b.WriteString("(?:(?<=[" + pyWord + "])(?=[" + pyWord + "])|(?<![" + pyWord + "])(?![" + pyWord + "]))")
			default:
				b.WriteByte('\\')
				b.WriteByte(n)
			}
			continue
		}
		if c == '[' && !inClass {
			inClass = true
		} else if c == ']' && inClass {
			inClass = false
		}
		b.WriteByte(c)
	}
	return b.String()
}

// pySpaceClasses makes \s and \S follow Python, whose whitespace also covers the
// separators \x1c to \x1f that .NET \s leaves out.
func pySpaceClasses(p string) string {
	var b strings.Builder
	inClass := false
	for i := 0; i < len(p); i++ {
		c := p[i]
		if c == '\\' && i+1 < len(p) {
			n := p[i+1]
			i++
			switch {
			case n == 's' && inClass:
				b.WriteString(`\s\x1c-\x1f`)
			case n == 's':
				b.WriteString(`[\s\x1c-\x1f]`)
			case n == 'S' && !inClass:
				b.WriteString(`[^\s\x1c-\x1f]`)
			default:
				b.WriteByte('\\')
				b.WriteByte(n)
			}
			continue
		}
		if c == '[' && !inClass {
			inClass = true
		} else if c == ']' && inClass {
			inClass = false
		}
		b.WriteByte(c)
	}
	return b.String()
}

func compile(p string, opts regexp2.RegexOptions) *regexp2.Regexp {
	return compileV(p, opts, true)
}

// compileV compiles with Python-faithful word classes when py is set, and with the native
// (faster) .NET word classes otherwise.
func compileV(p string, opts regexp2.RegexOptions, py bool) *regexp2.Regexp {
	p = strings.ReplaceAll(p, "(?P<", "(?<")
	p = pySpaceClasses(p)
	if py {
		p = pyWordClasses(p)
	}
	re, err := regexp2.Compile(p, opts)
	if err != nil {
		die(fmt.Errorf("pattern %q: %v", p, err))
	}
	// A backtracking pattern can run for minutes on a crafted line; stop it instead.
	re.MatchTimeout = matchTimeout
	return re
}

func newLazy(src string, opts regexp2.RegexOptions, py bool) *lazyRe {
	return &lazyRe{src: src, opts: opts, py: py}
}

func containsAny(s string, subs ...string) bool {
	for _, x := range subs {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}

func isPyWord(r rune) bool {
	return r == '_' || unicode.In(r, unicode.L, unicode.Nd, unicode.Nl, unicode.No)
}

// repeatedWordCandidate is a necessary condition of the toistuva-sana rule: the trailing word
// run of one space or tab separated token starts the next token.
func repeatedWordCandidate(s string) bool {
	prev := ""
	for len(s) > 0 {
		for len(s) > 0 && (s[0] == ' ' || s[0] == '\t') {
			s = s[1:]
		}
		if len(s) == 0 {
			break
		}
		end := strings.IndexAny(s, " \t")
		if end < 0 {
			end = len(s)
		}
		tok := s[:end]
		s = s[end:]
		if prev != "" {
			i := len(prev)
			for i > 0 {
				r, sz := utf8.DecodeLastRuneInString(prev[:i])
				if !isPyWord(r) {
					break
				}
				i -= sz
			}
			if i < len(prev) && strings.HasPrefix(tok, prev[i:]) {
				return true
			}
		}
		prev = tok
	}
	return false
}

func upperRun6(s string) bool {
	n := 0
	for _, r := range s {
		if (r >= 'A' && r <= 'Z') || r == 'Ä' || r == 'Ö' {
			n++
			if n >= 6 {
				return true
			}
		} else {
			n = 0
		}
	}
	return false
}

// prefilters maps an exact regex.csv pattern to a cheap necessary condition for a match on a
// line. A pattern that is not listed (for example after a rule edit) runs on every line.
var prefilters = map[string]func(*pline) bool{
	`(?<=\w)[ \t]+[-–—][ \t]+(?=\w)`: func(l *pline) bool { return containsAny(l.text, "-", "–", "—") },
	`(?<=\S)  +(?=\S)`:               func(l *pline) bool { return strings.Contains(l.text, "  ") },
	`!{2,}`:                          func(l *pline) bool { return strings.Contains(l.text, "!!") },
	`\b[A-ZÄÖ]{6,}\b`:                func(l *pline) bool { return upperRun6(l.text) },
	`(?<=\w) \([^)]*\)`:              func(l *pline) bool { return strings.Contains(l.text, " (") },
	`[ \t]/[ \t]`:                    func(l *pline) bool { return containsAny(l.text, " /", "\t/") },
	`(?<![\w./:])(?![A-Z]+/[A-Z]+\b)[A-Za-zÅÄÖåäö]{3,}/[A-Za-zÅÄÖåäö]{3,}(?![\w/])`: func(l *pline) bool { return strings.Contains(l.text, "/") },
	`\b\w+\(s\)`:          func(l *pline) bool { return strings.Contains(l.text, "(s)") },
	`(?i)\besim\.`:        func(l *pline) bool { return strings.Contains(l.lower, "esim.") },
	`(?i)\bts\.`:          func(l *pline) bool { return strings.Contains(l.lower, "ts.") },
	`\b(?:e\.g\.|i\.e\.)`: func(l *pline) bool { return containsAny(l.text, "e.g.", "i.e.") },
	`\w[ \t]+[,.:;](?=\s|$)`: func(l *pline) bool {
		return containsAny(l.text, " ,", " .", " :", " ;", "\t,", "\t.", "\t:", "\t;")
	},
	`(?<![\w-])(\w+)[ \t]+\1\b(?!-)`: func(l *pline) bool { return repeatedWordCandidate(l.text) },
	`^#+\s*\d+(?:\.\d+)*\.?\s`:       func(l *pline) bool { return strings.HasPrefix(l.text, "#") },
	`(?<=[a-zåäö]): (?=[a-zåäö])`:    func(l *pline) bool { return strings.Contains(l.text, ": ") },
	`\bRP\b`:                         func(l *pline) bool { return strings.Contains(l.text, "RP") },
	`—`:                              func(l *pline) bool { return strings.Contains(l.text, "—") },
	`^#+\s*(?:Step|Vaihe)\s+\d+\s*[-–—,:]`: func(l *pline) bool { return strings.HasPrefix(l.text, "#") },
	`\bBQ\b`:              func(l *pline) bool { return strings.Contains(l.text, "BQ") },
	`\bhtp\b`:             func(l *pline) bool { return strings.Contains(l.text, "htp") },
	`\bGapps (?:OY|oy)\b`: func(l *pline) bool { return strings.Contains(l.text, "Gapps ") },
	`\bMonday CRM\b`:      func(l *pline) bool { return strings.Contains(l.text, "Monday CRM") },
	`\b(?:Business-ID|Business Id|BusinessID)\b`:                                                   func(l *pline) bool { return strings.Contains(l.text, "Business") },
	`^{suomi}#+\s+\S+(?:\s+\S+)*?\s+-?(?P<osuma>(?!(?:{erisnimet}))(?![A-ZÅÄÖ]{2,}\b)[A-ZÅÄÖ]\w*)`: func(l *pline) bool { return strings.HasPrefix(l.text, "#") },
}

// crossesNewline reports whether a pattern may match a line break and so cannot run on joined lines.
func crossesNewline(kuvio string) bool {
	return containsAny(kuvio, `\s`, `\S`, `\W`, `\D`, `[^`, `\n`, `\r`, `\v`, `\f`, `(?s`, `\p{`, `\P{`)
}

type vocabSet struct {
	rules    []*rule
	pat      [2]*lazyRe
	prefixes []string
}

func loadRules(root string) ([]rule, *vocabSet) {
	var rules []rule
	names := map[string]bool{}
	for _, row := range readCSV(filepath.Join(root, "vocabulary", "sanasto.csv")) {
		m, _ := wordsRe.FindStringMatch(row["suositus"])
		for m != nil {
			w := m.String()
			r, _ := utf8.DecodeRuneInString(w)
			if unicode.IsUpper(r) {
				names[w] = true
			}
			m, _ = wordsRe.FindNextMatch(m)
		}
		if row["tyyppi"] == "erisnimi" {
			continue
		}
		r := rule{id: row["termi"], vocabulary: true,
			message: row["selitys"], suggestion: row["suositus"], severity: severityMap[row["tyyppi"]]}
		if row["tyyppi"] == "oikea_muoto" {
			r.fix = newLazy(`(?<!\w)`+regexp2.Escape(row["termi"]), regexp2.IgnoreCase, true)
		}
		rules = append(rules, r)
	}
	var nl []string
	for n := range names {
		nl = append(nl, n)
	}
	sort.Slice(nl, func(i, j int) bool {
		a, b := utf8.RuneCountInString(nl[i]), utf8.RuneCountInString(nl[j])
		if a != b {
			return a > b
		}
		return nl[i] < nl[j]
	})
	for i, n := range nl {
		nl[i] = regexp2.Escape(n)
	}
	alternation := strings.Join(nl, "|")
	for _, row := range readCSV(filepath.Join(root, "vocabulary", "regex.csv")) {
		raw := row["kuvio"]
		kuvio := strings.ReplaceAll(raw, "{erisnimet}", alternation)
		r := rule{id: row["id"], message: row["viesti"], severity: row["vakavuus"],
			hasOsuma: strings.Contains(kuvio, "(?P<osuma>"), pre: prefilters[raw],
			lineSafe: !crossesNewline(kuvio) && !strings.Contains(kuvio, "{suomi}")}
		for py := 0; py < 2; py++ {
			r.pat[py][0] = newLazy(strings.ReplaceAll(kuvio, "{suomi}", finnishHeading), regexp2.Multiline, py == 1)
			r.pat[py][1] = newLazy(strings.ReplaceAll(kuvio, "{suomi}", ""), regexp2.Multiline, py == 1)
		}
		rules = append(rules, r)
	}
	key := func(r rule) int {
		if r.vocabulary {
			return -utf8.RuneCountInString(r.id)
		}
		return 0
	}
	sort.SliceStable(rules, func(i, j int) bool { return key(rules[i]) < key(rules[j]) })

	vs := &vocabSet{}
	var parts []string
	startsWord := true
	seen := map[string]bool{}
	for i := range rules {
		if !rules[i].vocabulary {
			continue
		}
		r := &rules[i]
		parts = append(parts, fmt.Sprintf("(?<v%d>%s)", len(vs.rules), regexp2.Escape(r.id)))
		vs.rules = append(vs.rules, r)
		f, _ := utf8.DecodeRuneInString(r.id)
		if !(unicode.IsLetter(f) || unicode.IsDigit(f)) {
			startsWord = false
		}
		rs := []rune(strings.ToLower(r.id))
		if len(rs) > 4 {
			rs = rs[:4]
		}
		if p := string(rs); !seen[p] {
			seen[p] = true
			vs.prefixes = append(vs.prefixes, p)
		}
	}
	if len(parts) > 0 {
		body := "(?:" + strings.Join(parts, "|") + ")"
		// Every term starts with a word character, so a word boundary equals not preceded by one.
		start := `(?<!\w)`
		if startsWord {
			start = `\b`
		}
		vs.pat[0] = newLazy(start+body, regexp2.IgnoreCase, false)
		vs.pat[1] = newLazy(`(?<!\w)`+body, regexp2.IgnoreCase, true)
	}
	return rules, vs
}

func pySpace(r rune) bool { return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f) }

func splitLines(s string) []string {
	var out []string
	start := 0
	for i, r := range s {
		switch r {
		case '\n', '\r', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
			out = append(out, s[start:i])
			start = i + utf8.RuneLen(r)
			if r == '\r' && start < len(s) && s[start] == '\n' {
				start++
			}
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

func mask(line string) string {
	if !strings.ContainsAny(line, "`<") && !strings.Contains(line, "](") && !strings.Contains(line, "http") {
		return line
	}
	out, err := maskRe.ReplaceFunc(line, func(m regexp2.Match) string {
		return strings.Repeat("\x00", m.Length)
	}, -1, -1)
	if err != nil {
		die(err)
	}
	return out
}

type pline struct {
	no    int
	text  string
	lower string
	runes int
}

// exotic reports a rune whose Python \w status differs from .NET's: Mn, Pc other than "_", Nl, No.
func exotic(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			for _, r := range s[i:] {
				if r >= 0x80 && unicode.In(r, unicode.Mn, unicode.Pc, unicode.Nl, unicode.No) {
					return true
				}
			}
			return false
		}
	}
	return false
}

func proseLines(text string) ([]pline, bool) {
	lines := splitLines(text)
	var out []pline
	inCode := false
	ex := false
	inFront := len(lines) > 0 && strings.TrimFunc(lines[0], pySpace) == "---"
	for i, line := range lines {
		no := i + 1
		if inFront {
			if no > 1 && strings.TrimFunc(line, pySpace) == "---" {
				inFront = false
			}
			continue
		}
		ls := strings.TrimLeftFunc(line, pySpace)
		if strings.HasPrefix(ls, "```") || strings.HasPrefix(ls, "~~~") {
			inCode = !inCode
			continue
		}
		if inCode || strings.Contains(line, ignoreMarker) || strings.HasPrefix(ls, "|") {
			continue
		}
		m := mask(line)
		if !ex && exotic(m) {
			ex = true
		}
		out = append(out, pline{no: no, text: m, lower: strings.ToLower(m), runes: utf8.RuneCountInString(m)})
	}
	return out, ex
}

// fix applies the oikea_muoto replacements in prose only, as the Python reference does.
func fix(text string, rules []rule) string {
	lines := strings.Split(text, "\n")
	pls, _ := proseLines(text)
	for _, pl := range pls {
		if pl.no > len(lines) {
			die(fmt.Errorf("line %d has a line break that --fix cannot keep", pl.no))
		}
		line := []rune(lines[pl.no-1])
		masked := pl.text
		for i := range rules {
			r := &rules[i]
			if r.fix == nil {
				continue
			}
			re := r.fix.get()
			var ms [][2]int
			m, err := re.FindStringMatch(masked)
			for err == nil && m != nil {
				if m.String() != r.suggestion {
					ms = append(ms, [2]int{m.Index, m.Index + m.Length})
				}
				m, err = re.FindNextMatch(m)
			}
			if err != nil {
				die(fmt.Errorf("a rule took longer than %v on line %d", matchTimeout, pl.no))
			}
			for k := len(ms) - 1; k >= 0; k-- {
				a, b := ms[k][0], ms[k][1]
				line = append(append(append([]rune{}, line[:a]...), []rune(r.suggestion)...), line[b:]...)
			}
			masked = mask(string(line))
		}
		lines[pl.no-1] = string(line)
	}
	return strings.Join(lines, "\n")
}

// native writes text with the platform's line ends, as Python's text mode does.
func native(text string) []byte {
	if runtime.GOOS == "windows" {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	return []byte(text)
}

// pyRepr quotes a string as Python's repr does.
func pyRepr(s string) string {
	q := byte('\'')
	if strings.ContainsRune(s, '\'') && !strings.ContainsRune(s, '"') {
		q = '"'
	}
	var b strings.Builder
	b.WriteByte(q)
	for _, r := range s {
		switch {
		case r == '\\' || r == rune(q):
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == ' ' || strconv.IsPrint(r):
			b.WriteRune(r)
		case r < 0x100:
			fmt.Fprintf(&b, `\x%02x`, r)
		case r < 0x10000:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			fmt.Fprintf(&b, `\U%08x`, r)
		}
	}
	b.WriteByte(q)
	return b.String()
}

func normalise(b []byte) string {
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	return strings.ReplaceAll(text, "\r", "\n")
}

func isFinnish(text string) bool {
	if !strings.HasPrefix(text, "---") {
		return false
	}
	i := strings.Index(text[3:], "\n---")
	if i < 0 {
		return false
	}
	end := i + 3
	ok, _ := langFi.MatchString(text[:end])
	return end > 0 && ok
}

type rawFinding struct {
	finding
	order int
}

// makeFinding builds a finding. col0 is the rune offset of the line start in the matched text.
func makeFinding(name string, lineno int, r *rule, m *regexp2.Match, col0 int) finding {
	f := finding{File: name, Line: lineno, Severity: r.severity, Rule: r.id, Message: r.message, Suggestion: r.suggestion}
	if r.hasOsuma {
		g := m.GroupByName("osuma")
		if g == nil || len(g.Captures) == 0 {
			f.Column = 0
			return f
		}
		c := g.Captures[len(g.Captures)-1]
		f.Column = c.Index - col0 + 1
		s := c.String()
		f.Match = &s
		return f
	}
	f.Column = m.Index - col0 + 1
	s := m.String()
	f.Match = &s
	return f
}

// scan runs re over the candidate lines, joined with newlines when joined is set (the pattern
// cannot cross a line break) and one by one otherwise, and calls emit with the line index.
func scan(re *regexp2.Regexp, lines []pline, cands []int, joined bool, emit func(li int, m *regexp2.Match, col0 int)) {
	if len(cands) == 0 {
		return
	}
	if !joined {
		for _, li := range cands {
			m, err := re.FindStringMatch(lines[li].text)
			for err == nil && m != nil {
				emit(li, m, 0)
				m, err = re.FindNextMatch(m)
			}
			if err != nil {
				die(fmt.Errorf("a rule took longer than %v on line %d", matchTimeout, lines[li].no))
			}
		}
		return
	}
	var sb strings.Builder
	starts := make([]int, len(cands))
	off := 0
	for i, li := range cands {
		if i > 0 {
			sb.WriteByte('\n')
			off++
		}
		starts[i] = off
		sb.WriteString(lines[li].text)
		off += lines[li].runes
	}
	m, err := re.FindStringMatch(sb.String())
	for err == nil && m != nil {
		k := sort.Search(len(starts), func(i int) bool { return starts[i] > m.Index }) - 1
		emit(cands[k], m, starts[k])
		m, err = re.FindNextMatch(m)
	}
	if err != nil {
		die(fmt.Errorf("a rule took longer than %v on the file", matchTimeout))
	}
}

func check(name, text string, rules []rule, vs *vocabSet) []finding {
	lines, ex := proseLines(text)
	py := 0
	if ex {
		py = 1
	}
	fi := 0
	if isFinnish(text) {
		fi = 1
	}
	var raw []rawFinding
	all := make([]int, len(lines))
	for i := range all {
		all[i] = i
	}
	if vs.pat[0] != nil {
		var cands []int
		for i := range lines {
			for _, p := range vs.prefixes {
				if strings.Contains(lines[i].lower, p) {
					cands = append(cands, i)
					break
				}
			}
		}
		scan(vs.pat[py].get(), lines, cands, true, func(li int, m *regexp2.Match, col0 int) {
			gs := m.Groups()
			for gi := 1; gi < len(gs); gi++ {
				if len(gs[gi].Captures) > 0 {
					r := vs.rules[gi-1]
					if m.String() != r.suggestion {
						raw = append(raw, rawFinding{makeFinding(name, lines[li].no, r, m, col0), -1})
					}
					break
				}
			}
		})
	}
	order := 0
	for i := range rules {
		r := &rules[i]
		if r.vocabulary {
			continue
		}
		order++
		cands := all
		if r.pre != nil {
			cands = nil
			for j := range lines {
				if r.pre(&lines[j]) {
					cands = append(cands, j)
				}
			}
		}
		o := order
		scan(r.pat[py][fi].get(), lines, cands, r.lineSafe, func(li int, m *regexp2.Match, col0 int) {
			raw = append(raw, rawFinding{makeFinding(name, lines[li].no, r, m, col0), o})
		})
	}
	sort.SliceStable(raw, func(i, j int) bool {
		a, b := &raw[i], &raw[j]
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Column != b.Column {
			return a.Column < b.Column
		}
		return a.order < b.order
	})
	findings := make([]finding, len(raw))
	for i := range raw {
		findings[i] = raw[i].finding
	}
	return findings
}

func main() {
	maskRe.MatchTimeout = matchTimeout
	langFi.MatchTimeout = matchTimeout
	args := os.Args[1:]
	root := ""
	asJSON := false
	doFix := false
	var files []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--rules":
			i++
			if i >= len(args) {
				die(fmt.Errorf("--rules needs a directory"))
			}
			root = args[i]
		case "--json":
			asJSON = true
		case "--fix":
			doFix = true
		default:
			files = append(files, args[i])
		}
	}
	if root == "" {
		// Shipped in gapps-brand/bin, so the rules are one folder up from the binary.
		exe, err := os.Executable()
		if err != nil {
			die(err)
		}
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			exe = real
		}
		root = filepath.Dir(filepath.Dir(exe))
	}
	rules, vs := loadRules(root)
	stdin := len(files) == 0
	var stdinText string
	if stdin {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			die(err)
		}
		stdinText = normalise(b)
		files = []string{"<stdin>"}
	}
	results := make([][]finding, len(files))
	var wg sync.WaitGroup
	next := 0
	var mu sync.Mutex
	workers := runtime.GOMAXPROCS(0)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				i := next
				next++
				mu.Unlock()
				if i >= len(files) {
					return
				}
				var text string
				if stdin {
					text = stdinText
				} else {
					b, err := os.ReadFile(files[i])
					if err != nil {
						die(err)
					}
					text = normalise(b)
				}
				if doFix {
					text = fix(text, rules)
					if stdin {
						os.Stdout.Write(native(text))
					} else if err := os.WriteFile(files[i], native(text), 0o644); err != nil {
						die(err)
					}
				}
				results[i] = check(files[i], text, rules, vs)
			}
		}()
	}
	wg.Wait()
	all := []finding{}
	for _, r := range results {
		all = append(all, r...)
	}
	out := os.Stdout
	if doFix && stdin {
		out = os.Stderr
	}
	var w bytes.Buffer
	exit := 0
	for _, f := range all {
		if f.Severity == "virhe" {
			exit = 1
		}
	}
	if asJSON {
		enc := json.NewEncoder(&w)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		enc.Encode(all)
	} else {
		for _, f := range all {
			m := ""
			if f.Match != nil {
				m = *f.Match
			}
			arrow := ""
			if f.Suggestion != "" {
				arrow = "  → " + f.Suggestion
			}
			fmt.Fprintf(&w, "%s:%d:%d  %s  %s: %s%s\n", f.File, f.Line, f.Column, f.Severity, pyRepr(m), f.Message, arrow)
		}
	}
	out.Write(native(w.String()))
	os.Exit(exit)
}
