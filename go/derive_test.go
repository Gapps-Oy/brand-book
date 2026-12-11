package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const rulesDir = "../gapps-brand"

// TestDerived lists the derived requirements of every regex rule, hand-written prefilter or not.
func TestDerived(t *testing.T) {
	for _, row := range readCSV(rulesDir + "/vocabulary/regex.csv") {
		k := strings.ReplaceAll(row["kuvio"], "{erisnimet}", "X")
		_, hand := prefilters[row["kuvio"]]
		t.Logf("%-24s hand=%-5v derived=%q", row["id"], hand, requirements(strings.ReplaceAll(k, "{suomi}", "")))
	}
	for _, c := range []struct{ p, want string }{{`(?i)foo`, `[[foo]]`}, {`(?i)kelvin`, `[[kelvin]]`}, {`(?i)vast`, `[]`}, {`Ab(?=cd)`, `[[ab]]`}} {
		if got := fmt.Sprint(requirements(c.p)); got != c.want && !(c.want == "[]" && got == "[]") {
			t.Errorf("%s: %s", c.p, got)
		}
	}
}

// TestDerivedOnly checks that derived prefilters alone, in place of the hand-written ones,
// give the same findings as no prefilter on the repository's own Markdown files.
func TestDerivedOnly(t *testing.T) {
	var files []string
	filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if d != nil && d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if err == nil && strings.HasSuffix(p, ".md") {
			files = append(files, p)
		}
		return nil
	})
	run := func() [][]finding {
		rules, vs := loadRules(rulesDir)
		var out [][]finding
		for _, f := range files {
			fs, _ := check(f, normalise(must(os.ReadFile(f))), rules, vs)
			out = append(out, fs)
		}
		return out
	}
	saved := prefilters
	prefilters = map[string]func(*pline) bool{}
	derived := run()
	prefilters = saved
	noPrefilter = true
	none := run()
	noPrefilter = false
	if !reflect.DeepEqual(derived, none) {
		t.Fatal("derived-only differs from no prefilter")
	}
	t.Logf("derived-only equals no-prefilter on %d files", len(files))
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}
