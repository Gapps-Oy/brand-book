//go:build windows || regexp2

package main

// The regexp2 tag builds this engine elsewhere so that tests can compare it.
// On Windows the checker uses the pure Go regexp2 engine instead of PCRE2 with JIT, because
// Arbitrary Code Guard and EDR products there can block the executable memory a JIT needs.
// Linux and macOS use PCRE2 with JIT (rx_pcre2.go). The output of both engines is
// byte-identical, and testdata/expected holds that.
//
// regexp2 has no step limit, so a slow rule is stopped by a one second clock on each search
// (matchTimeout). The rule is then skipped on that line and the run ends with exit code 2, so
// that one rule cannot stall a run.

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/dlclark/regexp2/v2"
)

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

func escape(s string) string { return regexp2.Escape(s) }

type rxOpts uint8

const (
	optNone      rxOpts = 0
	optMultiline rxOpts = 1
	optIgnore    rxOpts = 2
)

// rx is a compiled regexp2 pattern.
type rx struct {
	re   *regexp2.Regexp
	ncap int
}

// compile compiles with Python-faithful space and word classes.
func compile(p string, opts rxOpts) *rx {
	p = strings.ReplaceAll(p, "(?P<", "(?<")
	p = pyWordClasses(pySpaceClasses(p))
	o := regexp2.None
	if opts&optMultiline != 0 {
		o |= regexp2.Multiline
	}
	if opts&optIgnore != 0 {
		o |= regexp2.IgnoreCase
	}
	re, err := regexp2.Compile(p, o)
	if err != nil {
		die(fmt.Errorf("pattern %q: %v", p, err))
	}
	// A backtracking pattern can run for minutes on a crafted line; stop it instead.
	re.MatchTimeout = matchTimeout
	n := 0
	for _, g := range re.GetGroupNumbers() {
		n = max(n, g+1)
	}
	return &rx{re: re, ncap: n}
}

func (r *rx) group(name string) int { return r.re.GroupNumberFromName(name) }

// matchTimeout bounds one search of one pattern over one line or file.
const matchTimeout = time.Second

// errLimit is a search stopped by matchTimeout.
var errLimit = errors.New("match timeout")

type worker struct{}

var rxWorkers = sync.Pool{New: func() any { return &worker{} }}

func getWorker() *worker  { return rxWorkers.Get().(*worker) }
func putWorker(w *worker) { rxWorkers.Put(w) }

// subj is one subject as runes, which regexp2 matches on.
type subj struct{ rs []rune }

func newSubj(rs []rune, _, _ string) *subj { return &subj{rs: rs} }
func subjOf(s string) *subj                { return &subj{rs: []rune(s)} }

// match is one match in rune indexes; g holds start, end pairs, -1 for a group not taking part.
type match struct {
	sub *subj
	g   []int
}

func (m *match) start() int { return m.g[0] }
func (m *match) str() string {
	return string(m.sub.rs[m.g[0]:m.g[1]])
}
func (m *match) groupStr(i int) (int, string, bool) {
	if i < 0 || 2*i >= len(m.g) || m.g[2*i] < 0 {
		return 0, "", false
	}
	return m.g[2*i], string(m.sub.rs[m.g[2*i]:m.g[2*i+1]]), true
}

// each calls emit for every match of r in s. It stops with errLimit on a timeout.
func (w *worker) each(r *rx, s *subj, emit func(m *match) bool) error {
	g := make([]int, 2*r.ncap)
	m, err := r.re.FindRunesMatch(s.rs)
	for err == nil && m != nil {
		for i := 0; i < r.ncap; i++ {
			g[2*i], g[2*i+1] = -1, -1
			if gr := m.GroupByNumber(i); gr != nil && len(gr.Captures) > 0 {
				g[2*i], g[2*i+1] = gr.RuneIndex, gr.RuneIndex+gr.RuneLength
			}
		}
		if !emit(&match{sub: s, g: g}) {
			return nil
		}
		m, err = r.re.FindNextMatch(m)
	}
	if err != nil {
		return errLimit
	}
	return nil
}

// matchString reports whether r matches s; a search stopped by the timeout counts as no match.
func (r *rx) matchString(s string) bool {
	ok, _ := r.re.MatchString(s)
	return ok
}

// all returns every match of r in s.
func (r *rx) all(s string) []string {
	var out []string
	getWorker().each(r, subjOf(s), func(m *match) bool { out = append(out, m.str()); return true })
	return out
}
