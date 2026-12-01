package appwire

import (
	"regexp"

	"github.com/Agent-Field/codeaf/internal/searchtext"
)

func annotateSearchMatches(groups []HitGroup, query string) {
	pattern, err := regexp.Compile("(?i)" + regexp.QuoteMeta(query))
	if err != nil {
		return
	}
	for _, group := range groups {
		for i := range group.Hits {
			hit := &group.Hits[i]
			if hit.Kind == HitLibraryPage {
				continue // The organization host matches against the complete page.
			}
			hadExcerptMatches := hit.Kind == HitMessage && hit.Matches != nil
			hit.Matches = append(hit.Matches, searchtext.Field(pattern, "title", hit.Title, false)...)
			if !hadExcerptMatches {
				hit.Matches = append(hit.Matches, searchtext.Field(pattern, "excerpt", hit.Excerpt, hit.Kind == HitMessage)...)
			}
		}
	}
}
