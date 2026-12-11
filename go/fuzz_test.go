package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzCheck feeds arbitrary text through the path main takes for user text: normalise, fix and
// check, with the shipped rules. It runs with whichever engine the build tags select, so
// `go test -fuzz=FuzzCheck` covers PCRE2 and `go test -tags regexp2 -fuzz=FuzzCheck` covers
// regexp2. A panic, a hang or a finding that points outside its line fails the run.
func FuzzCheck(f *testing.F) {
	seeds, err := filepath.Glob("../testdata/cases/*.md")
	if err != nil || len(seeds) == 0 {
		f.Fatalf("no seed corpus in ../testdata/cases: %v", err)
	}
	for _, p := range seeds {
		b, err := os.ReadFile(p)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	rules, vs := loadRules(rulesDir)
	f.Fuzz(func(t *testing.T, raw []byte) {
		text := normalise(raw)
		texts := []string{text}
		// fix ends the process with exit code 2 through die when the text holds a line separator
		// that Python's splitlines knows and "\n" does not (\x0b, \x0c, \x1c to \x1e, \x85, U+2028,
		// U+2029), because it cannot keep that break. That is known behaviour of --fix and is
		// reported, so the fuzz test leaves such text out of the fix path and still checks it.
		if len(splitLines(text)) == len(strings.Split(text, "\n")) {
			fixed, _ := fix("fuzz.md", text, rules)
			texts = append(texts, fixed)
		}
		for _, s := range texts {
			findings, _ := check("fuzz.md", s, rules, vs)
			for _, fd := range findings {
				if fd.Line < 1 || fd.Column < 1 {
					t.Fatalf("finding outside the text: line %d column %d", fd.Line, fd.Column)
				}
				if fd.Match != nil && !utf8.ValidString(*fd.Match) {
					t.Fatalf("match is not valid UTF-8: %q", *fd.Match)
				}
			}
		}
	})
}
