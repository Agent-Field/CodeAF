// Package searchtext locates matching text in the source shown by clients.
package searchtext

import (
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// Match locates a query occurrence in the named response field. Its
// half-open offsets count UTF-16 code units for direct use by desktop clients.
type Match struct {
	Field string `json:"field" enum:"title,excerpt,body"`
	Start int    `json:"start"`
	End   int    `json:"end"`
	// SectionStart locates the heading line for a match in Markdown prose.
	SectionStart *int `json:"section_start,omitempty"`
}

var searchMarkdown = goldmark.New()

// Field finds up to 50 occurrences of pattern in value.
func Field(pattern *regexp.Regexp, field, value string, markdown bool) []Match {
	return Ranges(field, value, pattern.FindAllStringIndex(value, 50), markdown)
}

// Ranges converts ordered, disjoint byte ranges into the desktop wire units.
func Ranges(field, value string, found [][]int, markdown bool) []Match {
	var out []Match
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
	headingOffset, headingChars := 0, 0
	for _, match := range found {
		for len(headings) > 0 && headings[0] <= match[0] {
			headingChars += utf16Length(value[headingOffset:headings[0]])
			headingOffset = headings[0]
			start := headingChars
			section = &start
			headings = headings[1:]
		}
		chars += utf16Length(value[byteOffset:match[0]])
		start := chars
		chars += utf16Length(value[match[0]:match[1]])
		out = append(out, Match{Field: field, Start: start, End: chars, SectionStart: section})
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

// Relevance ranks an exact name, prefix, substring, or miss, in that order.
func Relevance(name, needle string) int {
	name = strings.ToLower(name)
	switch {
	case name == needle:
		return 0
	case strings.HasPrefix(name, needle):
		return 1
	case strings.Contains(name, needle):
		return 2
	default:
		return 3
	}
}
