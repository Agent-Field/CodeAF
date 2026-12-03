package factory

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

// ── AN ORGANIZATION'S LIBRARY ──────────────────────────────────────────────
//
// An organization keeps one Library on its server (org-space DESIGN
// §2.1): pages that everyone in the organization reads, and that every
// chat the server runs can search. The rules:
//
//   - NOTHING REACHES IT ON ITS OWN (OWNER-DECISIONS §5). A page arrives
//     because a person chose Add to Library on a file, or wrote one there.
//     It learns from chats only once the operator opts in
//     (org_learning.go), and a learned page waits for review.
//   - IT IS THE ORGANIZATION'S. Once added, a page is everyone's to read,
//     whatever the file it came from; the person who added it and the
//     operator may change or remove it.
//   - My space has no Library of its own: a person's pages are already theirs.

// OrgLibraryPage is one page of the organization's Library.
type OrgLibraryPage struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Body is the page's words, as Markdown.
	Body string `json:"body"`
	// By is the handle of the person who added it.
	By string `json:"by"`
	// From is the file it was added from, when it was; it names a place, and
	// the page stays whatever happens to the file.
	From *OrgLibraryFrom `json:"from,omitempty"`
	// Folder is where its person filed it: a collection, then a topic.
	Folder    []string  `json:"folder,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// Learned marks a page learning wrote under the organization's policy
	// (org_learning.go), By OrgLearnedBy. Held is a learned page waiting for
	// the operator's review: no member lists, opens, searches or cites it,
	// and no agent reads it. ReviewedBy accepted it.
	Learned bool `json:"learned,omitempty"`
	Held    bool `json:"held,omitempty"`
	// LearnedFrom names the records the learning call that wrote it read,
	// by their headings ("<project> / <chat or job>", "Drive / <file>"), at
	// most OrgLearnedFromMost.
	LearnedFrom []string `json:"learned_from,omitempty"`
	// ReviewedBy and ReviewedAt also say who last marked the words reviewed
	// (the operator accepting a learned page, or a changeable person marking
	// it); a change to the words clears them.
	ReviewedBy string     `json:"reviewed_by,omitempty"`
	ReviewedAt *time.Time `json:"reviewed_at,omitempty"`
}

// OrgLearnedFromMost bounds the records a learned page names.
const OrgLearnedFromMost = 8

// OrgLearnedBy is the By of a page learning wrote.
const OrgLearnedBy = "learning"

// Published is the pages everyone reads: every page but a held one.
func (l OrgLibrary) Published() OrgLibrary {
	out := make(OrgLibrary, len(l))
	for id, p := range l {
		if !p.Held {
			out[id] = p
		}
	}
	return out
}

// OrgLibraryFrom is where a Library page was added from.
type OrgLibraryFrom struct {
	Workstream string `json:"workstream"`
	File       string `json:"file,omitempty"`
}

// OrgLibrary is every page, by id.
type OrgLibrary map[string]OrgLibraryPage

var markdownLink = regexp.MustCompile(`\[\[[^\]\n]+\]\]|\[[^\]\n]*\]\([^)\s]+[^)]*\)`)

// LibraryLinkCount is how many links a page's Markdown makes: inline
// [words](target) links and [[page]] links, each counted where it is written.
func LibraryLinkCount(body string) int {
	return len(markdownLink.FindAllStringIndex(body, -1))
}

// LibraryFolderMost is how deep a folder goes (a collection, then a topic),
// and LibraryFolderNameMost the runes in one name.
const (
	LibraryFolderMost     = 2
	LibraryFolderNameMost = 80
)

// LibraryFolder trims a folder a person sent, refusing one deeper than a
// collection and a topic, a blank name, or a name too long.
func LibraryFolder(folder []string) ([]string, error) {
	if len(folder) > LibraryFolderMost {
		return nil, errors.New("a folder is a collection, then at most one topic")
	}
	out := make([]string, 0, len(folder))
	for _, name := range folder {
		name = strings.TrimSpace(name)
		if name == "" {
			return nil, errors.New("a folder name is not blank")
		}
		if len([]rune(name)) > LibraryFolderNameMost {
			return nil, errors.New("a folder name is at most 80 characters")
		}
		out = append(out, name)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// LibraryCollection is one collection and how many pages are filed in it.
type LibraryCollection struct {
	Title string `json:"title"`
	Pages int    `json:"pages"`
}

// LibraryCollections lists the collections pages are filed in, by title,
// matching titles without regard to case (the first spelling met is kept).
func LibraryCollections(pages []OrgLibraryPage) []LibraryCollection {
	at := map[string]int{}
	out := []LibraryCollection{}
	for _, p := range pages {
		if len(p.Folder) == 0 {
			continue
		}
		key := strings.ToLower(p.Folder[0])
		i, ok := at[key]
		if !ok {
			i = len(out)
			at[key] = i
			out = append(out, LibraryCollection{Title: p.Folder[0]})
		}
		out[i].Pages++
	}
	return out
}
