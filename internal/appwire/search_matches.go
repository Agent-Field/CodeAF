package appwire

import (
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// SearchMatch locates a query occurrence in the named response field. Its
// half-open offsets count UTF-16 code units for direct use by desktop clients.
type SearchMatch struct {
	Field string `json:"field" enum:"title,excerpt"`
	Start int    `json:"start"`
	End   int    `json:"end"`
	// SectionStart locates the heading line for a match in Markdown prose.
	SectionStart *int `json:"section_start,omitempty"`
}

var searchMarkdown = goldmark.New()

func annotateSearchMatches(groups []HitGroup, query string) {
	pattern, err := regexp.Compile("(?i)" + regexp.QuoteMeta(query))
	if err != nil {
		return
	}
	for _, group := range groups {
		for i := range group.Hits {
			hit := &group.Hits[i]
			hit.Matches = fieldMatches(hit.Matches, pattern, "title", hit.Title, false)
			hit.Matches = fieldMatches(hit.Matches, pattern, "excerpt", hit.Excerpt, hit.Kind == HitMessage)
		}
	}
}

func fieldMatches(out []SearchMatch, pattern *regexp.Regexp, field, value string, markdown bool) []SearchMatch {
	found := pattern.FindAllStringIndex(value, -1)
	if len(found) == 0 {
		return out
	}
	var headings []int
	if markdown {
		source := []byte(value)
		for node := searchMarkdown.Parser().Parse(text.NewReader(source)).FirstChild(); node != nil; node = node.NextSibling() {
			if node.Kind() == ast.KindHeading && node.Lines().Len() > 0 {
				contentStart := node.Lines().At(0).Start
				headings = append(headings, strings.LastIndexByte(value[:contentStart], '\n')+1)
			}
		}
	}
	var section *int
	byteOffset, chars := 0, 0
	for _, match := range found {
		for len(headings) > 0 && headings[0] <= match[0] {
			start := utf16Length(value[:headings[0]])
			section = &start
			headings = headings[1:]
		}
		chars += utf16Length(value[byteOffset:match[0]])
		start := chars
		chars += utf16Length(value[match[0]:match[1]])
		out = append(out, SearchMatch{Field: field, Start: start, End: chars, SectionStart: section})
		byteOffset = match[1]
	}
	return out
}

func utf16Length(value string) int {
	count := 0
	for _, r := range value {
		count += utf16.RuneLen(r)
	}
	return count
}
