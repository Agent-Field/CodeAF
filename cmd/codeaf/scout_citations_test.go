package main

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestScoutCitations(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "src", "a.go"), "func Start() {}\n"+strings.Repeat("// lines\n", 39)+"func Start() {}\n// end\n")
	for _, tt := range []struct {
		answer, want string
		cite         scoutCitation
	}{
		{"`Start` (src/a.go:3)", "", scoutCitation{"src/a.go", 3, true, 0, ""}},
		{"`Start` at `src/a.go:28-29`", "`Start` at `src/a.go:41-42`", scoutCitation{"src/a.go", 41, true, 28, ""}},
		{"src/a.go:17 — `Start`", "src/a.go:1 — `Start`", scoutCitation{"src/a.go", 1, true, 17, ""}},
		{"`Star` src/a.go:1", "", scoutCitation{"src/a.go", 1, false, 0, ""}},
		{"`Start` src/a.go:11", "", scoutCitation{"src/a.go", 11, true, 0, ""}},
		{"src/a.go:42-43", "", scoutCitation{"src/a.go", 42, false, 0, ""}},
		{"src/a.go:43", "", scoutCitation{"src/a.go", 43, false, 0, ""}},
		{"src/a.go:0", "", scoutCitation{"src/a.go", 0, false, 0, ""}},
		{"missing.go:3", "", scoutCitation{"missing.go", 3, false, 0, ""}},
		{"../outside.go:4", "", scoutCitation{"../outside.go", 4, false, 0, ""}},
	} {
		if tt.want == "" {
			tt.want = tt.answer
		}
		got, cites := scoutCitations(t.Context(), dir, tt.answer)
		if got != tt.want || !reflect.DeepEqual(cites, []scoutCitation{tt.cite}) {
			t.Errorf("%q: got %q %+v, want %q %+v", tt.answer, got, cites, tt.want, tt.cite)
		}
	}
	write(t, filepath.Join(dir, "lib", "unique.go"), "package lib\nfunc Only() {}\n")
	write(t, filepath.Join(dir, "x", "dup.go"), "package x\n")
	write(t, filepath.Join(dir, "y", "dup.go"), "package y\n")
	write(t, filepath.Join(dir, "node_modules", "m", "unique.go"), "package m\n")
	got, cites := scoutCitations(t.Context(), dir, "`Only` in unique.go:1 and dup.go:1")
	if got != "`Only` in lib/unique.go:1 and dup.go:1" || len(cites) != 2 ||
		!reflect.DeepEqual(cites[0], scoutCitation{"lib/unique.go", 1, true, 0, "unique.go"}) || cites[1].OK || cites[1].ResolvedFrom != "" {
		t.Fatalf("bare names: %q %+v", got, cites)
	}
	got, _ = scoutCitations(t.Context(), dir, "Both live in x/dup.go (see dup.go:1).")
	if got != "Both live in x/dup.go (see x/dup.go:1)." {
		t.Fatalf("named path: %q", got)
	}
	got, cites = scoutCitations(t.Context(), dir, "`Start` src/a.go:15, missing.go:20 and `src/a.go:42`.")
	if got != "`Start` src/a.go:1, missing.go:20 and `src/a.go:42`." || len(cites) != 3 || !cites[2].OK {
		t.Fatalf("multiple citations: %q %+v", got, cites)
	}
}
