package serve

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── where a Library page is filed, and what it links to ──
//
// A page is filed by its person under a collection and, inside it, a topic.
// A collection is no record of its own: it is the name pages are filed under,
// so it lives while a page is in it. A name already in use is kept as it is
// spelled, so "billing" files a page into "Billing".

// libraryFolder checks a folder as a person sent it, against every page but
// self.
func libraryFolder(raw []string, all factory.OrgLibrary, self string) ([]string, error) {
	if len(raw) > api.OrgLibraryFolderDepth {
		return nil, errors.New("a Library page is filed under a collection and a topic, no deeper")
	}
	folder := make([]string, 0, len(raw))
	for _, name := range raw {
		name = strings.Join(strings.Fields(name), " ")
		switch {
		case name == "":
			return nil, errors.New("a Library folder needs a name")
		case utf8.RuneCountInString(name) > api.OrgLibraryFolderNameMost:
			return nil, fmt.Errorf("a Library folder's name is at most %d characters", api.OrgLibraryFolderNameMost)
		}
		folder = append(folder, name)
	}
	// Each name takes the spelling a page already filed under that place has.
	for id, p := range all {
		if id == self {
			continue
		}
		for i := range folder {
			if i >= len(p.Folder) || !slices.EqualFunc(folder[:i], p.Folder[:i], strings.EqualFold) {
				break
			}
			if strings.EqualFold(folder[i], p.Folder[i]) {
				folder[i] = p.Folder[i]
			}
		}
	}
	return folder, nil
}

// libraryCollections is each collection pages are filed in, by title.
func libraryCollections(all factory.OrgLibrary) []api.OrgLibraryCollection {
	count := map[string]int{}
	for _, p := range all {
		if len(p.Folder) > 0 {
			count[p.Folder[0]]++
		}
	}
	out := make([]api.OrgLibraryCollection, 0, len(count))
	for title, n := range count {
		out = append(out, api.OrgLibraryCollection{ID: title, Title: title, Pages: n})
	}
	slices.SortFunc(out, func(a, b api.OrgLibraryCollection) int { return cmp.Compare(a.Title, b.Title) })
	return out
}

// A link is [[target]] or [[target|words]], where target is a page's id or
// its title in any case. Code is not read for links.
var (
	libraryLinkPattern = regexp.MustCompile(`\[\[([^\[\]|]+)(?:\|[^\[\]]*)?\]\]`)
	libraryCodePattern = regexp.MustCompile("(?s)```.*?```|~~~.*?~~~|`+[^`]*`+")
)

// libraryLinks finds which page a link names.
type libraryLinks struct {
	ids    factory.OrgLibrary
	titles map[string]string
}

func newLibraryLinks(all factory.OrgLibrary) libraryLinks {
	titles := make(map[string]string, len(all))
	for id, p := range all {
		key := strings.ToLower(strings.Join(strings.Fields(p.Title), " "))
		if have, ok := titles[key]; !ok || id < have {
			titles[key] = id
		}
	}
	return libraryLinks{ids: all, titles: titles}
}

// from is how many other pages p links to, each once.
func (l libraryLinks) from(p factory.OrgLibraryPage) int {
	seen := map[string]bool{}
	for _, m := range libraryLinkPattern.FindAllStringSubmatch(libraryCodePattern.ReplaceAllString(p.Body, ""), -1) {
		target := strings.Join(strings.Fields(m[1]), " ")
		id := target
		if _, ok := l.ids[id]; !ok {
			id = l.titles[strings.ToLower(target)]
		}
		if id != "" && id != p.ID {
			seen[id] = true
		}
	}
	return len(seen)
}
