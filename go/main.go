package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp/syntax"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
)

const ignoreMarker = "check-text: ignore"
const finnishHeading = `(?=#+\s.*[äöåÄÖÅ])`

var severityMap = map[string]string{"erisnimi": "", "kielletty": "virhe", "oikea_muoto": "virhe", "vältä": "huomio"}

var maskRe = compile("`[^`\\n]+`|\\]\\([^)\\n]*\\)|<?https?://[^\\s>)]+>?|<!--.*?-->", optNone)
var langFi = compile(`^lang:\s*fi\s*$`, optMultiline)
var wordsRe = compile(`[\w&.]+`, optNone)

// lazyRe compiles a pattern on first use. Safe for concurrent callers.
type lazyRe struct {
	once sync.Once
	src  string
	opts rxOpts
	re   *rx
}

func (l *lazyRe) get() *rx {
	l.once.Do(func() { l.re = compile(l.src, l.opts) })
	return l.re
}

type rule struct {
	id, message, suggestion, severity string
	vocabulary                        bool
	// pat[fi]: fi selects the Finnish heading variant.
	pat      [2]*lazyRe
	hasOsuma bool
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

// timedOut records that some rule hit the engine's limit; the run then ends with exit code 2.
var timedOut atomic.Bool

// timeoutMsg records a timeout and returns the stderr line telling which rule stopped on which
// line; callers print these in file and rule order after the run so stderr is deterministic.
func timeoutMsg(name, id string, no int) string {
	timedOut.Store(true)
	return fmt.Sprintf("%s:%d: rule %s was too slow and was skipped on this line\n", name, no, id)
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

func newLazy(src string, opts rxOpts) *lazyRe {
	return &lazyRe{src: src, opts: opts}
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

// noPrefilter, set by NO_PREFILTER=1, turns off every prefilter and the vocabulary gate so that
// each line is tried. A prefilter may only skip lines the pattern cannot match, and running
// with and without it and comparing the output is how a wrong prefilter is found.
var noPrefilter = os.Getenv("NO_PREFILTER") == "1"

// The literal derivation and the Aho-Corasick scanner below are adapted from Vale v3.30.0,
// internal/regex/prefilter.go and scan.go, Copyright (c) 2016 Joseph Kato, MIT License, see LICENSE-vale.txt.

// scanner finds whether a text holds one of a set of literals in one pass: an Aho-Corasick
// automaton laid out as a table, one lookup per byte.
type scanner struct {
	class [256]uint16
	width int
	next  []int32
	out   []bool
	empty bool
}

func newScanner(lits []string) *scanner {
	s := &scanner{width: 1}
	size := 1
	for _, lit := range lits {
		size += len(lit)
		for i := 0; i < len(lit); i++ {
			if s.class[lit[i]] == 0 {
				s.class[lit[i]] = uint16(s.width)
				s.width++
			}
		}
	}
	s.next = make([]int32, s.width, size*s.width)
	for i := range s.next {
		s.next[i] = -1
	}
	s.out = make([]bool, 1, size)
	for _, lit := range lits {
		if lit == "" {
			s.empty = true
			continue
		}
		state := 0
		for i := 0; i < len(lit); i++ {
			cell := state*s.width + int(s.class[lit[i]])
			if s.next[cell] < 0 {
				s.next[cell] = int32(len(s.out))
				for range s.width {
					s.next = append(s.next, -1)
				}
				s.out = append(s.out, false)
			}
			state = int(s.next[cell])
		}
		s.out[state] = true
	}
	fail := make([]int32, len(s.out))
	queue := make([]int32, 0, len(s.out))
	for c := range s.width {
		if child := s.next[c]; child > 0 {
			queue = append(queue, child)
		} else {
			s.next[c] = 0
		}
	}
	for len(queue) > 0 {
		state := int(queue[0])
		queue = queue[1:]
		back := int(fail[state])
		s.out[state] = s.out[state] || s.out[back]
		for c := range s.width {
			cell := state*s.width + c
			if child := s.next[cell]; child >= 0 {
				fail[child] = s.next[back*s.width+c]
				queue = append(queue, child)
			} else {
				s.next[cell] = s.next[back*s.width+c]
			}
		}
	}
	return s
}

// any reports whether text holds one of the literals, as strings.Contains on each would.
func (s *scanner) any(text string) bool {
	if s.empty {
		return true
	}
	state := 0
	for i := 0; i < len(text); i++ {
		state = int(s.next[state*s.width+int(s.class[text[i]])])
		if s.out[state] {
			return true
		}
	}
	return false
}

// maxClauses bounds the tests kept for one pattern.
const maxClauses = 4

func lookaroundAt(expr string, i int) bool {
	rest := expr[i:]
	if !strings.HasPrefix(rest, "(?") || len(rest) < 3 {
		return false
	}
	c := rest[2]
	if c == '<' && len(rest) > 3 {
		c = rest[3]
	}
	return c == '=' || c == '!'
}

// withoutLookarounds removes every lookahead and lookbehind. That only widens the language,
// so a literal the result requires is required by the original too.
func withoutLookarounds(expr string) string {
	var out []byte
	inClass := false
	for i := 0; i < len(expr); {
		c := expr[i]
		if c == '\\' && i+1 < len(expr) {
			out = append(out, c, expr[i+1])
			i += 2
			continue
		}
		if inClass {
			if c == ']' {
				inClass = false
			}
			out = append(out, c)
			i++
			continue
		}
		if c == '[' {
			inClass = true
			out = append(out, c)
			i++
			if i < len(expr) && expr[i] == '^' {
				out = append(out, '^')
				i++
			}
			if i < len(expr) && expr[i] == ']' {
				out = append(out, ']')
				i++
			}
			continue
		}
		if lookaroundAt(expr, i) {
			depth, j, cls := 0, i, false
			for ; j < len(expr); j++ {
				switch {
				case expr[j] == '\\':
					j++
					continue
				case cls:
					if expr[j] == ']' {
						cls = false
					}
					continue
				case expr[j] == '[':
					cls = true
					if j+1 < len(expr) && expr[j+1] == '^' {
						j++
					}
					if j+1 < len(expr) && expr[j+1] == ']' {
						j++
					}
					continue
				case expr[j] == '(':
					depth++
				case expr[j] == ')':
					depth--
				}
				if depth == 0 && expr[j] == ')' {
					j++
					break
				}
			}
			i = j
			continue
		}
		out = append(out, c)
		i++
	}
	return string(out)
}

// foldSafe reports whether every rune that case-folds to r lowercases to the same rune. regexp2
// matches case-insensitively by comparing unicode.ToLower of both sides, so only then does a
// case-insensitive match of r always leave unicode.ToLower(r) in the lowered line. The long s
// fails this test (it folds to s but stays itself when lowered); the Kelvin sign passes.
func foldSafe(r rune) bool {
	l := unicode.ToLower(r)
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		if unicode.ToLower(f) != l {
			return false
		}
	}
	return true
}

// litLower lowercases a literal node, or reports false when a case-insensitive rune is unsafe.
func litLower(re *syntax.Regexp) (string, bool) {
	var b strings.Builder
	for _, r := range re.Rune {
		if r == utf8.RuneError || (re.Flags&syntax.FoldCase != 0 && !foldSafe(r)) {
			return "", false
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String(), true
}

// oneRune reports the lowered rune a node always matches: a one-rune literal, or a class whose
// members all lower to one rune, such as [Ii].
func oneRune(re *syntax.Regexp) (rune, bool) {
	if re.Op == syntax.OpLiteral && len(re.Rune) == 1 {
		s, ok := litLower(re)
		if !ok {
			return 0, false
		}
		r, _ := utf8.DecodeRuneInString(s)
		return r, true
	}
	if re.Op != syntax.OpCharClass {
		return 0, false
	}
	var r rune
	n := 0
	for i := 0; i+1 < len(re.Rune); i += 2 {
		lo, hi := re.Rune[i], re.Rune[i+1]
		if hi-lo > 3 {
			return 0, false
		}
		for c := lo; c <= hi; c++ {
			if l := unicode.ToLower(c); n == 0 {
				r = l
			} else if l != r {
				return 0, false
			}
			n++
		}
	}
	return r, n > 0 && r != utf8.RuneError
}

func weight(lits []string) int {
	if len(lits) == 0 {
		return 0
	}
	n := len(lits[0])
	for _, l := range lits[1:] {
		n = min(n, len(l))
	}
	return n
}

// clauses returns tests that all hold for any match of re; each test is a set of lowered
// literals of which the lowered line must contain one.
func clauses(re *syntax.Regexp) [][]string {
	switch re.Op {
	case syntax.OpLiteral:
		if s, ok := litLower(re); ok {
			return [][]string{{s}}
		}
		return nil
	case syntax.OpCapture:
		return clauses(re.Sub[0])
	case syntax.OpConcat:
		var out [][]string
		var run strings.Builder
		flush := func() {
			if run.Len() > 0 {
				out = append(out, []string{run.String()})
				run.Reset()
			}
		}
		for _, sub := range re.Sub {
			if sub.Op == syntax.OpLiteral {
				if s, ok := litLower(sub); ok {
					run.WriteString(s)
					continue
				}
			}
			if r, ok := oneRune(sub); ok {
				run.WriteRune(r)
				continue
			}
			flush()
			out = append(out, clauses(sub)...)
		}
		flush()
		return out
	case syntax.OpAlternate:
		var all []string
		for _, sub := range re.Sub {
			var best []string
			for _, c := range clauses(sub) {
				if weight(c) > weight(best) {
					best = c
				}
			}
			if len(best) == 0 {
				return nil
			}
			all = append(all, best...)
		}
		return [][]string{all}
	case syntax.OpPlus:
		return clauses(re.Sub[0])
	case syntax.OpRepeat:
		if re.Min > 0 {
			return clauses(re.Sub[0])
		}
		return nil
	case syntax.OpCharClass:
		if r, ok := oneRune(re); ok {
			return [][]string{{string(r)}}
		}
	}
	return nil
}

func rareMark(l string) bool {
	return len(l) == 1 && strings.ContainsAny(l, "|#~`*_[]{}<>=+\\^$@&%")
}

// usable drops a clause with a one-character member that prose often holds.
func usable(clause []string) []string {
	out := make([]string, 0, len(clause))
	for _, l := range clause {
		if len(l) < 2 && !rareMark(l) {
			return nil
		}
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out
}

// requirements derives what a line must contain for kuvio to match on it. Backreferences and
// .NET-only syntax make the parse fail, and then nothing is derived.
func requirements(kuvio string) [][]string {
	re, err := syntax.Parse(withoutLookarounds(kuvio), syntax.Perl)
	if err != nil {
		return nil
	}
	var out [][]string
	for _, c := range clauses(re.Simplify()) {
		if c = usable(c); c != nil {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return weight(out[i]) > weight(out[j]) })
	if len(out) > maxClauses {
		out = out[:maxClauses]
	}
	return out
}

// derivedPrefilter turns requirements into a line test on the lowered text. A case-sensitive
// literal in the text leaves its lowered form in the lowered text, and foldSafe covers the
// case-insensitive ones, so the test is a necessary condition.
func derivedPrefilter(kuvio string) func(*pline) bool {
	tests := requirements(kuvio)
	if len(tests) == 0 {
		return nil
	}
	return func(l *pline) bool {
		for _, t := range tests {
			if !containsAny(l.lower, t...) {
				return false
			}
		}
		return true
	}
}

// ruleSem bounds the rule goroutines of all files to GOMAXPROCS, as Vale's semaphore does.
var ruleSem = make(chan struct{}, runtime.GOMAXPROCS(0))

type vocabSet struct {
	rules    []*rule
	pat      *lazyRe
	prefixes []string
	gate     *scanner
}

func loadRules(root string) ([]rule, *vocabSet) {
	var rules []rule
	names := map[string]bool{}
	for _, row := range readCSV(filepath.Join(root, "vocabulary", "sanasto.csv")) {
		for _, w := range wordsRe.all(row["suositus"]) {
			r, _ := utf8.DecodeRuneInString(w)
			if unicode.IsUpper(r) {
				names[w] = true
			}
		}
		if row["tyyppi"] == "erisnimi" {
			continue
		}
		r := rule{id: row["termi"], vocabulary: true,
			message: row["selitys"], suggestion: row["suositus"], severity: severityMap[row["tyyppi"]]}
		if row["tyyppi"] == "oikea_muoto" {
			r.fix = newLazy(`(?<!\w)`+escape(row["termi"]), optIgnore)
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
		nl[i] = escape(n)
	}
	alternation := strings.Join(nl, "|")
	for _, row := range readCSV(filepath.Join(root, "vocabulary", "regex.csv")) {
		raw := row["kuvio"]
		kuvio := strings.ReplaceAll(raw, "{erisnimet}", alternation)
		r := rule{id: row["id"], message: row["viesti"], severity: row["vakavuus"],
			hasOsuma: strings.Contains(kuvio, "(?P<osuma>"), pre: prefilters[raw]}
		if r.pre == nil {
			r.pre = derivedPrefilter(strings.ReplaceAll(kuvio, "{suomi}", ""))
		}
		r.pat[0] = newLazy(strings.ReplaceAll(kuvio, "{suomi}", finnishHeading), optMultiline)
		r.pat[1] = newLazy(strings.ReplaceAll(kuvio, "{suomi}", ""), optMultiline)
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
	seen := map[string]bool{}
	for i := range rules {
		if !rules[i].vocabulary {
			continue
		}
		r := &rules[i]
		parts = append(parts, fmt.Sprintf("(?<v%d>%s)", len(vs.rules), escape(r.id)))
		vs.rules = append(vs.rules, r)
		rs := []rune(strings.ToLower(r.id))
		if len(rs) > 4 {
			rs = rs[:4]
		}
		if p := string(rs); !seen[p] {
			seen[p] = true
			vs.prefixes = append(vs.prefixes, p)
		}
	}
	vs.gate = newScanner(vs.prefixes)
	if len(parts) > 0 {
		body := "(?:" + strings.Join(parts, "|") + ")"
		vs.pat = newLazy(`(?<!\w)`+body, optIgnore)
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
	s := subjOf(line)
	w := getWorker()
	defer putWorker(w)
	var b strings.Builder
	last := 0
	err := w.each(maskRe, s, func(m *match) bool {
		b.WriteString(string(s.rs[last:m.g[0]]))
		b.WriteString(strings.Repeat("\x00", m.g[1]-m.g[0]))
		last = m.g[1]
		return true
	})
	if err != nil {
		die(err)
	}
	if b.Len() == 0 && last == 0 {
		return line
	}
	b.WriteString(string(s.rs[last:]))
	return b.String()
}

type pline struct {
	no    int
	text  string
	lower string
	// rs holds text as runes, converted once for every rule.
	rs []rune
	// u is text with each invalid byte as U+FFFD, the subject of every pattern.
	u string
}

func proseLines(text string) []pline {
	lines := splitLines(text)
	var out []pline
	inCode := false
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
		out = append(out, pline{no: no, text: m, lower: strings.ToLower(m), rs: []rune(m), u: valid(m)})
	}
	return out
}

// fix applies the oikea_muoto replacements in prose only, as the Python reference does.
func fix(name, text string, rules []rule) (string, []string) {
	var msgs []string
	lines := strings.Split(text, "\n")
	pls := proseLines(text)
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
			w := getWorker()
			err := w.each(re, subjOf(masked), func(m *match) bool {
				if m.str() != r.suggestion {
					ms = append(ms, [2]int{m.g[0], m.g[1]})
				}
				return true
			})
			putWorker(w)
			if err != nil {
				msgs = append(msgs, timeoutMsg(name, r.id, pl.no))
				continue
			}
			for k := len(ms) - 1; k >= 0; k-- {
				a, b := ms[k][0], ms[k][1]
				line = append(append(append([]rune{}, line[:a]...), []rune(r.suggestion)...), line[b:]...)
			}
			masked = mask(string(line))
		}
		lines[pl.no-1] = string(line)
	}
	return strings.Join(lines, "\n"), msgs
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
	ok := langFi.matchString(text[:end])
	return end > 0 && ok
}

type rawFinding struct {
	finding
	order int
}

// makeFinding builds a finding.
func makeFinding(name string, lineno int, r *rule, m *match, osuma int) finding {
	f := finding{File: name, Line: lineno, Severity: r.severity, Rule: r.id, Message: r.message, Suggestion: r.suggestion}
	if r.hasOsuma {
		at, s, ok := m.groupStr(osuma)
		if !ok {
			f.Column = 0
			return f
		}
		f.Column = at + 1
		f.Match = &s
		return f
	}
	f.Column = m.start() + 1
	s := m.str()
	f.Match = &s
	return f
}

// scan runs re over the candidate lines one by one and calls emit with the line index.
// On a timeout it calls timeout with the line number and goes on.
func scan(re *rx, lines []pline, cands []int, emit func(li int, m *match), timeout func(no int)) {
	w := getWorker()
	defer putWorker(w)
	for _, li := range cands {
		pl := &lines[li]
		err := w.each(re, newSubj(pl.rs, pl.u, pl.lower), func(m *match) bool { emit(li, m); return true })
		if err != nil {
			timeout(lines[li].no)
		}
	}
}

// check returns the findings of one file and the timeout messages of its rules in rule order.
func check(name, text string, rules []rule, vs *vocabSet) ([]finding, []string) {
	lines := proseLines(text)
	fi := 0
	if isFinnish(text) {
		fi = 1
	}
	// One task per rule, the vocabulary first; each fills its own slot so the merge keeps rule
	// order for findings and timeout messages alike.
	type part struct {
		raw  []rawFinding
		msgs []string
	}
	tasks := []func() part{}
	all := make([]int, len(lines))
	for i := range all {
		all[i] = i
	}
	if vs.pat != nil {
		tasks = append(tasks, func() part {
			var p part
			cands := all
			if !noPrefilter {
				cands = nil
				for i := range lines {
					if vs.gate.any(lines[i].lower) {
						cands = append(cands, i)
					}
				}
			}
			scan(vs.pat.get(), lines, cands, func(li int, m *match) {
				for gi := 1; 2*gi < len(m.g); gi++ {
					if m.g[2*gi] >= 0 {
						r := vs.rules[gi-1]
						if m.str() != r.suggestion {
							p.raw = append(p.raw, rawFinding{makeFinding(name, lines[li].no, r, m, -1), -1})
						}
						break
					}
				}
			}, func(no int) { p.msgs = append(p.msgs, timeoutMsg(name, "vocabulary", no)) })
			return p
		})
	}
	order := 0
	for i := range rules {
		r := &rules[i]
		if r.vocabulary {
			continue
		}
		order++
		o := order
		tasks = append(tasks, func() part {
			var p part
			cands := all
			if r.pre != nil && !noPrefilter {
				cands = nil
				for j := range lines {
					if r.pre(&lines[j]) {
						cands = append(cands, j)
					}
				}
			}
			re := r.pat[fi].get()
			osuma := -1
			if r.hasOsuma {
				osuma = re.group("osuma")
			}
			scan(re, lines, cands, func(li int, m *match) {
				p.raw = append(p.raw, rawFinding{makeFinding(name, lines[li].no, r, m, osuma), o})
			}, func(no int) { p.msgs = append(p.msgs, timeoutMsg(name, r.id, no)) })
			return p
		})
	}
	parts := make([]part, len(tasks))
	var wg sync.WaitGroup
	for i, task := range tasks {
		wg.Add(1)
		ruleSem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-ruleSem }()
			parts[i] = task()
		}()
	}
	wg.Wait()
	var raw []rawFinding
	var msgs []string
	for _, p := range parts {
		raw = append(raw, p.raw...)
		msgs = append(msgs, p.msgs...)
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
	return findings, msgs
}

func main() {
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
	msgs := make([][]string, len(files))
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
					text, msgs[i] = fix(files[i], text, rules)
					if stdin {
						os.Stdout.Write(native(text))
					} else if err := os.WriteFile(files[i], native(text), 0o644); err != nil {
						die(err)
					}
				}
				var cm []string
				results[i], cm = check(files[i], text, rules, vs)
				msgs[i] = append(msgs[i], cm...)
			}
		}()
	}
	wg.Wait()
	for _, ms := range msgs {
		for _, m := range ms {
			os.Stderr.WriteString(m)
		}
	}
	all := []finding{}
	for _, r := range results {
		all = append(all, r...)
	}
	out := os.Stdout
	if doFix && stdin {
		out = os.Stderr
	}
	var w bytes.Buffer
	// Exit code 0 means no finding of severity virhe, 1 that there is one, and 2 that a file or
	// rule could not be read or a rule was skipped as too slow. Code 2 wins over 1, because a
	// skipped rule means the result may be incomplete and a caller must not treat it as checked.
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
	if timedOut.Load() {
		exit = 2
	}
	os.Exit(exit)
}

// valid returns s with each invalid byte as U+FFFD, as []rune does.
func valid(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	return string([]rune(s))
}
