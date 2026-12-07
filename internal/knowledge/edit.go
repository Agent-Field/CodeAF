package knowledge

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var ErrPageChanged = errors.New("knowledge page changed; reopen it before saving or deleting")
var ErrInvalidTitle = fmt.Errorf("use a title of 1 to %d characters on one line", MaxTitleRunes)

// MaxTitleRunes bounds labels at the metadata door for every reader.
const MaxTitleRunes = 200

// Human overrides are separate database records. Publishing generated pages
// always overlays the latest committed edits and tombstones in its transaction.
type pageOverride struct {
	Review               *PageReview  `json:"review,omitempty"`
	ReviewFingerprint    string       `json:"review_fingerprint,omitempty"`
	Topic                *string      `json:"topic,omitempty"`
	ManualCollection     string       `json:"manual_collection,omitempty"`
	ManualFolder         string       `json:"manual_folder,omitempty"`
	Draft                bool         `json:"draft,omitempty"`
	Title                string       `json:"title,omitempty"`
	TitleAliases         []string     `json:"title_aliases,omitempty"`
	ChoicesOnly          bool         `json:"choices_only,omitempty"`
	Resolutions          []Resolution `json:"resolutions,omitempty"`
	ID                   string       `json:"id"`
	Deleted              bool         `json:"deleted,omitempty"`
	Markdown             string       `json:"markdown,omitempty"`
	UpdatedAt            string       `json:"updated_at"`
	EvidenceBaselineHash string       `json:"evidence_baseline_hash,omitempty"`

	KeptPassage *projectPassage `json:"kept_passage,omitempty"`
}

func evidenceFingerprint(evidence []Evidence) string {
	keys := []string{}
	for _, item := range evidence {
		keys = append(keys, identity([]any{item.Source, item.Quote, item.TS, item.Role}))
	}
	return identity(sortedUnique(keys))
}

// PageMarkdown returns the editable article body; source citations stay outside
// the editor because editing a sentence does not verify it against old evidence.
func PageMarkdown(page Page) string {
	if page.HumanEdited {
		return page.Markdown
	}
	var sections []string
	for _, section := range page.Sections {
		var parts []string
		if section.Heading != "" {
			parts = append(parts, "## "+section.Heading)
		}
		for _, paragraph := range section.Paragraphs {
			text := []rune(paragraph.Text)
			for i := len(paragraph.InlineLinks) - 1; i >= 0; i-- {
				link := paragraph.InlineLinks[i]
				if link.Start < 0 || link.End > len(text) || link.End <= link.Start {
					continue
				}
				label := link.Label
				if label == "" {
					label = string(text[link.Start:link.End])
				}
				text = append(append(append([]rune{}, text[:link.Start]...), []rune("[["+link.ID+"|"+label+"]]")...), text[link.End:]...)
			}
			parts = append(parts, string(text))
		}
		sections = append(sections, strings.Join(parts, "\n\n"))
	}
	return strings.Join(sections, "\n\n")
}

func (v *Vault) EditPage(id, expectedRevision, markdown string) error {
	_, err := v.SavePage(id, expectedRevision, markdown)
	return err
}

// SavePage returns the exact revision made by this write for an editor that
// may publish the draft in its next request.
func (v *Vault) SavePage(id, expectedRevision, markdown string) (Page, error) {
	return v.changePage(id, expectedRevision, pageOverride{Markdown: markdown})
}

// RenamePage changes a label without turning generated prose into a manual edit.
// The id, scope and folder stay stable, and earlier labels remain link aliases.
func (v *Vault) RenamePage(id, expectedRevision, title string) error {
	title = strings.TrimSpace(title)
	if !validTitle(title) {
		return ErrInvalidTitle
	}
	_, err := v.changePage(id, expectedRevision, pageOverride{Title: title, ChoicesOnly: true})
	return err
}
func (v *Vault) DeletePage(id, expectedRevision string) error {
	_, err := v.changePage(id, expectedRevision, pageOverride{Deleted: true})
	return err
}
func (v *Vault) changePage(id, revision string, override pageOverride) (Page, error) {
	if revision == "" {
		return Page{}, ErrPageChanged
	}
	return v.changeLibraryPage(id, revision, func(_ *sql.Tx, page Page, prior pageOverride) (pageOverride, error) {
		renaming := override.Title != ""
		if !renaming && !override.Deleted {
			if err := validatePageBody(override.Markdown, prior.Draft); err != nil {
				return prior, err
			}
		}
		override = mergeTitleChange(page, prior, override)
		override.ManualCollection, override.ManualFolder, override.Draft = prior.ManualCollection, prior.ManualFolder, prior.Draft
		override.Topic = prior.Topic
		override.KeptPassage = prior.KeptPassage
		override.Review, override.ReviewFingerprint = prior.Review, prior.ReviewFingerprint
		if override.Deleted {
			override.Markdown = PageMarkdown(page)
		}
		if len(override.Resolutions) == 0 {
			override.Resolutions = page.Resolutions
		}
		if !renaming || prior.ID == "" {
			override.EvidenceBaselineHash = evidenceFingerprint(page.Evidence)
		}
		override.UpdatedAt = ""
		return override, nil
	})
}

// mergeTitleChange keeps body edits and their evidence baseline independent of
// a rename, and keeps a later body edit from erasing a person's chosen label.
func mergeTitleChange(page Page, prior, next pageOverride) pageOverride {
	if next.Title == "" {
		next.Title, next.TitleAliases = prior.Title, prior.TitleAliases
		return next
	}
	title := next.Title
	if prior.ID != "" {
		next = prior
	}
	next.Title = title
	next.TitleAliases = sortedUnique(append(next.TitleAliases, page.Title))
	return next
}
func applyPageOverrides(pages []Page, overrides map[string]pageOverride, hold holdRule) ([]Page, error) {
	kept := make([]Page, 0, len(pages))
	visible := map[string]bool{}
	for _, page := range pages {
		if override, ok := overrides[page.ID]; ok {
			if override.Deleted {
				continue
			}
			page.Resolutions = override.Resolutions
			page.Collection, page.Draft = override.ManualCollection, override.Draft
			if override.ManualCollection != "" && (len(page.Folder) == 0 || page.Folder[0] != override.ManualFolder) {
				page.Folder = []string{override.ManualFolder}
			}
			page.Folder = applyTopicChange(page.Folder, override.Topic)
			if override.Title != "" {
				page.Title, page.TitleEdited = override.Title, true
				page.Aliases = sortedUnique(append(page.Aliases, override.TitleAliases...))
			}
			if !override.ChoicesOnly {
				page.HumanEdited = true
				page.HumanEditedAt = override.UpdatedAt
				page.Links = nil
				page.Backlinks = nil
				page.Markdown = override.Markdown
				page.Sections = manualSections(override.Markdown)
				page.Claims = nil
				page.NeedsEditorialUpdate = override.ManualCollection == "" && (override.EvidenceBaselineHash == "" || override.EvidenceBaselineHash != evidenceFingerprint(page.Evidence))
				page.LearningState = "human_edited"
			}
		}
		change := overrides[page.ID]
		page.Review = change.Review
		page.ReviewPending = change.Review != nil && reviewable(page) && reviewFingerprint(page) != change.ReviewFingerprint
		page.Held = hold.held(page)
		if page.Held && change.Review == nil {
			page.ReviewPending = reviewable(page)
		}
		visible[page.ID] = !page.Draft && !page.Held
		kept = append(kept, page)
	}
	labels := map[string]string{}
	ambiguous := map[string]bool{}
	for _, p := range kept {
		if p.Draft || p.Held {
			continue
		}
		for _, label := range append([]string{p.Title}, p.Aliases...) {
			key := strings.ToLower(label)
			if prior, ok := labels[key]; ok && prior != p.ID {
				ambiguous[key] = true
			}
			labels[key] = p.ID
		}
	}
	for i := range kept {
		page := &kept[i]
		page.Links = visibleLinks(page.Links, visible)
		page.Backlinks = visibleLinks(page.Backlinks, visible)
		for si := range page.Sections {
			for pi := range page.Sections[si].Paragraphs {
				para := &page.Sections[si].Paragraphs[pi]
				var links []InlineLink
				for _, link := range para.InlineLinks {
					if visible[link.ID] {
						links = append(links, link)
					}
				}
				if page.HumanEdited {
					links = nil
					literals := wikiLiteral.FindAllStringIndex(para.Text, -1)
					for _, span := range wikiReference.FindAllStringSubmatchIndex(para.Text, -1) {
						protected := false
						for _, literal := range literals {
							if span[0] < literal[1] && span[1] > literal[0] {
								protected = true
								break
							}
						}
						if protected {
							continue
						}
						target := para.Text[span[2]:span[3]]
						label := target
						if span[4] >= 0 {
							label = para.Text[span[4]:span[5]]
						}
						if !visible[target] {
							key := strings.ToLower(target)
							if ambiguous[key] {
								continue
							}
							target = labels[key]
						}
						if !visible[target] || target == page.ID {
							continue
						}
						links = append(links, InlineLink{Start: len([]rune(para.Text[:span[0]])), End: len([]rune(para.Text[:span[1]])), ID: target, Label: label})
						found := false
						for _, l := range page.Links {
							if l.ID == target {
								found = true
								break
							}
						}
						if !found {
							page.Links = append(page.Links, Link{ID: target, Kind: "mention", Reason: "Linked in human-edited article"})
						}
					}
				}
				para.InlineLinks = links
			}
		}
	}
	incoming := map[string][]Link{}
	for _, page := range kept {
		if page.Draft || page.Held {
			continue
		}
		seen := map[string]bool{}
		for _, section := range page.Sections {
			for _, para := range section.Paragraphs {
				for _, link := range para.InlineLinks {
					if !seen[link.ID] {
						incoming[link.ID] = append(incoming[link.ID], Link{ID: page.ID, Kind: "mention"})
						seen[link.ID] = true
					}
				}
			}
		}
	}
	for i := range kept {
		page := &kept[i]
		var backlinks []Link
		for _, link := range page.Backlinks {
			if link.Kind != "mention" {
				backlinks = append(backlinks, link)
			}
		}
		page.Backlinks = append(backlinks, incoming[page.ID]...)
		if err := setPageRevision(page); err != nil {
			return nil, err
		}
	}

	return kept, nil
}

func setPageRevision(page *Page) error {
	page.Revision = ""
	raw, err := json.Marshal(page)
	if err != nil {
		return err
	}
	page.Revision = hash(string(raw))
	return nil
}

var wikiLiteral = regexp.MustCompile("(?s)```.*?```|~~~.*?~~~|`+[^`]*`+|https?://\\S+|!?\\[[^\\]]*\\]\\([^)]*\\)")

var wikiReference = regexp.MustCompile(`\[\[([^\]|]+)(?:\|([^\]]+))?\]\]`)

func visibleLinks(links []Link, visible map[string]bool) []Link {
	var kept []Link
	for _, link := range links {
		if visible[link.ID] {
			kept = append(kept, link)
		}
	}
	return kept
}
func manualSections(markdown string) []Section {
	var sections []Section
	current := Section{}
	var lines []string
	flush := func() {
		text := strings.Trim(strings.Join(lines, "\n"), "\n")
		if text != "" {
			current.Paragraphs = append(current.Paragraphs, Paragraph{Text: text})
		}
		lines = nil
	}
	fenced := false
	for _, line := range strings.Split(markdown, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			fenced = !fenced
		}
		if !fenced && strings.HasPrefix(line, "## ") {
			flush()
			if current.Heading != "" || len(current.Paragraphs) > 0 {
				sections = append(sections, current)
			}
			current = Section{Heading: strings.TrimPrefix(line, "## ")}
			continue
		}
		lines = append(lines, line)
	}
	flush()
	if current.Heading != "" || len(current.Paragraphs) > 0 {
		sections = append(sections, current)
	}
	return sections
}

type overrideReader interface {
	Query(string, ...any) (*sql.Rows, error)
}

func readOverrides(db overrideReader) (map[string]pageOverride, error) {
	rows, err := db.Query("SELECT payload FROM overrides ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]pageOverride{}
	for rows.Next() {
		var raw string
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		var override pageOverride
		if err = json.Unmarshal([]byte(raw), &override); err != nil {
			return nil, err
		}
		result[override.ID] = override
	}
	return result, rows.Err()
}
