package knowledge

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

type ReviewDecision string

const (
	ReviewAccepted ReviewDecision = "accepted"
	ReviewNotRight ReviewDecision = "not_right"
)

type PageReview struct {
	Decision         ReviewDecision `json:"decision"`
	ReviewedRevision string         `json:"reviewed_revision"`
	At               string         `json:"at"`
}

type ReviewTarget struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
}

type ReviewRequest struct {
	Decision ReviewDecision `json:"decision"`
	All      bool           `json:"all,omitempty"`
	Revision string         `json:"revision,omitempty"`
	Pages    []ReviewTarget `json:"pages,omitempty"`
}

type ReviewResult struct {
	Revision string         `json:"revision"`
	Pages    []ReviewTarget `json:"pages"`
}

// Older publications may lack these derived fields. Adding them on the read
// leaves the stored revision valid until the next publication or write.
func (p *Page) libraryFacts() {
	p.Collection = pageCollection(*p)
	if p.Review == nil {
		p.ReviewPending = reviewable(*p)
	}
}

func reviewable(p Page) bool {
	if p.Draft || (p.Kind != "" && p.Kind != "subject") || !LearnedFromChats(p) {
		return false
	}
	for _, c := range p.Conflicts {
		if c.State == "unresolved" {
			return false
		}
	}
	return true
}

func reviewFingerprint(p Page) string {
	sections := make([]any, 0, len(p.Sections))
	for _, s := range p.Sections {
		paragraphs := make([]string, 0, len(s.Paragraphs))
		for _, para := range s.Paragraphs {
			paragraphs = append(paragraphs, para.Text)
		}
		sections = append(sections, []any{s.Heading, paragraphs})
	}
	return identity([]any{sections, p.Claims, evidenceFingerprint(p.Evidence)})
}

// ReviewPages records an editorial receipt for the current learned content.
// The evidence and published prose remain available for further correction.
func (v *Vault) ReviewPages(request ReviewRequest) (ReviewResult, error) {
	if request.Decision != ReviewAccepted && request.Decision != ReviewNotRight {
		return ReviewResult{}, fmt.Errorf("%w: choose Accept or Not right", ErrInvalidLibraryChange)
	}
	if (request.All && (request.Decision != ReviewAccepted || len(request.Pages) > 0)) || (!request.All && len(request.Pages) == 0) {
		return ReviewResult{}, fmt.Errorf("%w: choose learned pages or Accept all", ErrInvalidLibraryChange)
	}
	result := ReviewResult{Pages: []ReviewTarget{}}
	err := v.writeLibrary(func(tx *sql.Tx) error {
		revision, err := stateDocument(tx, "revision")
		if err != nil {
			return err
		}
		result.Revision = textValue(revision["value"])
		if request.All && (request.Revision == "" || request.Revision != result.Revision) {
			return ErrPageChanged
		}
		pages, err := readPages(tx)
		if err != nil {
			return err
		}
		byID := make(map[string]Page, len(pages))
		targets := request.Pages
		for _, p := range pages {
			byID[p.ID] = p
			if request.All && reviewable(p) && (p.Review == nil || p.ReviewPending) {
				targets = append(targets, ReviewTarget{ID: p.ID, Revision: p.Revision})
			}
		}
		if len(targets) == 0 {
			return nil
		}
		overrides, err := readOverrides(tx)
		if err != nil {
			return err
		}
		at := time.Now().UTC().Format(time.RFC3339Nano)
		seen := map[string]bool{}
		for _, target := range targets {
			p, ok := byID[target.ID]
			if !ok {
				return os.ErrNotExist
			}
			if target.Revision == "" || target.Revision != p.Revision {
				return ErrPageChanged
			}
			if seen[p.ID] || !reviewable(p) {
				return fmt.Errorf("%w: choose distinct learned pages without unresolved conflicts", ErrInvalidLibraryChange)
			}
			seen[p.ID] = true
			next := overrides[p.ID]
			if next.ID == "" {
				next = pageOverride{ID: p.ID, ChoicesOnly: true}
			}
			next.Review = &PageReview{Decision: request.Decision, ReviewedRevision: p.Revision, At: at}
			next.ReviewFingerprint = reviewFingerprint(p)
			if err = writeOverride(tx, next); err != nil {
				return err
			}
			overrides[p.ID] = next
		}
		if err = republishPages(tx, overrides); err != nil {
			return err
		}
		revision, err = stateDocument(tx, "revision")
		if err != nil {
			return err
		}
		result.Revision = textValue(revision["value"])
		for _, target := range targets {
			p, err := readPage(tx, target.ID)
			if err != nil {
				return err
			}
			result.Pages = append(result.Pages, ReviewTarget{ID: p.ID, Revision: p.Revision})
		}
		return nil
	})
	return result, err
}

// learnedAtLayout is fixed width, so learned_at times sort as text.
const learnedAtLayout = "2006-01-02T15:04:05.000000000Z07:00"

// learnedAt is the learned_at a publication stores for p: now when learning
// changed the page's learned words since the stored payload (prior), else the
// stored time. A person's edit is not learning, so the edit itself, and a
// human-edited page's words, move it only when their evidence changes.
func learnedAt(p Page, prior string, present bool, now string) string {
	if !LearnedFromChats(p) {
		return ""
	}
	if !present {
		return now
	}
	var before Page
	if json.Unmarshal([]byte(prior), &before) != nil {
		return now
	}
	learned := func(page Page) string {
		if page.HumanEdited {
			return evidenceFingerprint(page.Evidence)
		}
		return reviewFingerprint(page)
	}
	if before.HumanEdited != p.HumanEdited || learned(before) == learned(p) {
		return before.LearnedAt
	}
	return now
}
