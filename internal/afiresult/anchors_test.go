package afiresult

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestParseAnchors(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		clean   string
		anchors []Anchor
	}{
		{"no marker", "Nothing to do today.", "Nothing to do today.", nil},
		{"one marker", "I filed 4 tasks. [[cause: mail:18c2a, mail:18c2b]] Next up.", "I filed 4 tasks. Next up.",
			[]Anchor{{At: 16, Causes: []string{"mail:18c2a", "mail:18c2b"}}}},
		{"marker at end", "Archived it. [[cause: mail:abc]]", "Archived it.",
			[]Anchor{{At: 12, Causes: []string{"mail:abc"}}}},
		{"no space and case", "Moved it.[[ CAUSE :calendar:ev_1 ]]", "Moved it.",
			[]Anchor{{At: 9, Causes: []string{"calendar:ev_1"}}}},
		{"utf16 offsets", "Café 🎉 done. [[cause: slack:C1/1700.1]] More.", "Café 🎉 done. More.",
			[]Anchor{{At: 13, Causes: []string{"slack:C1/1700.1"}}}},
		{"dedupe and drop invalid", "Done. [[cause: mail:a, mail:a, bogus, web:x, job:fac/7]]", "Done.",
			[]Anchor{{At: 5, Causes: []string{"mail:a", "job:fac/7"}}}},
		{"no valid cause still stripped", "Done. [[cause: nope]] Then.", "Done. Then.", nil},
		{"two sentences", "A. [[cause: mail:1]] B. [[cause: run:brief/9]]", "A. B.",
			[]Anchor{{At: 2, Causes: []string{"mail:1"}}, {At: 5, Causes: []string{"run:brief/9"}}}},
		{"adjacent markers merge", "A. [[cause: mail:1]] [[cause: mail:2, mail:1]]", "A.",
			[]Anchor{{At: 2, Causes: []string{"mail:1", "mail:2"}}}},
		{"unterminated marker kept", "A. [[cause: mail:1", "A. [[cause: mail:1", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			clean, anchors := ParseAnchors(c.in)
			if clean != c.clean {
				t.Fatalf("clean = %q, want %q", clean, c.clean)
			}
			if !reflect.DeepEqual(anchors, c.anchors) {
				t.Fatalf("anchors = %#v, want %#v", anchors, c.anchors)
			}
		})
	}
}

func TestParseAnchorsCaps(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&b, "S%d. [[cause: mail:m%d]] ", i, i)
	}
	clean, anchors := ParseAnchors(b.String())
	if strings.Contains(clean, "[[") {
		t.Fatalf("marker left in %q", clean)
	}
	if len(anchors) != 32 {
		t.Fatalf("anchors = %d, want 32", len(anchors))
	}
	var many []string
	for i := 0; i < 40; i++ {
		many = append(many, fmt.Sprintf("mail:x%d", i))
	}
	_, anchors = ParseAnchors("One. [[cause: " + strings.Join(many, ",") + "]]")
	if len(anchors) != 1 || len(anchors[0].Causes) != 32 {
		t.Fatalf("causes not capped: %#v", anchors)
	}
	long := "mail:" + strings.Repeat("a", 201)
	if _, anchors = ParseAnchors("One. [[cause: " + long + "]]"); anchors != nil {
		t.Fatalf("over-long id kept: %#v", anchors)
	}
}
