package knowledge

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ClaimDetail carries the claim's recorded origin, never an inference from its
// author's role. An agent's synthesis and report are different kinds of evidence.
type ClaimDetail struct {
	ID          string     `json:"id"`
	Text        string     `json:"text"`
	Kind        string     `json:"kind"`
	SourceKinds []string   `json:"source_kinds"`
	Status      string     `json:"status"`
	Evidence    []Evidence `json:"evidence"`
}
type SourceLocation struct {
	Session string `json:"session"`
	ID      string `json:"id"`
	Role    string `json:"role"`
	TS      string `json:"ts"`
}
type ChangeDetail struct {
	Before string `json:"before"`
	After  string `json:"after"`
	Reason string `json:"reason"`
}
type PageDetail struct {
	LastConfirmedAt  *time.Time     `json:"last_confirmed_at"`
	Changes          []ChangeDetail `json:"changes"`
	EditableMarkdown string         `json:"editable_markdown"`
	Page
	ClaimDetails []ClaimDetail             `json:"claim_details"`
	Sources      map[string]SourceLocation `json:"sources"`
	// FromChats marks a page learning from chats wrote, as [LearnedFromChats]
	// reads it: the Library says "From your chats" on it.
	FromChats bool `json:"from_chats,omitempty"`
	// AlsoFromChats is every other page learned from one of the same chats
	// (an evidence source in the same session), changes waiting in review
	// first, at most AlsoFromChatsMost. Hello knowledge.also_from_chats.
	AlsoFromChats []SiblingPage `json:"also_from_chats,omitempty"`
}

// SiblingPage is another page learned from the same chat.
type SiblingPage struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	ReviewPending bool   `json:"review_pending,omitempty"`
	// Lessons are the claims on that page whose evidence comes from one of
	// the same chats, in page order, at most SiblingLessonsMost. Hello
	// knowledge.also_from_chats_lessons.
	Lessons []SiblingLesson `json:"lessons,omitempty"`
}

// SiblingLesson is one claim another page learned from the same chat.
type SiblingLesson struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// AlsoFromChatsMost is how many sibling pages a read lists.
const AlsoFromChatsMost = 20

// SiblingLessonsMost is how many lessons a sibling page lists.
const SiblingLessonsMost = 3

// pageClaimIDs is every claim a page carries, page-level first, then its
// paragraphs', each once.
func pageClaimIDs(p Page) []string {
	seen := map[string]bool{}
	var out []string
	add := func(ids []string) {
		for _, id := range ids {
			if id != "" && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	add(p.Claims)
	for _, s := range p.Sections {
		for _, para := range s.Paragraphs {
			add(para.Claims)
		}
	}
	return out
}

// pageSources is every evidence source a page cites: on the page, in its
// paragraphs, and on its claims (claimSources, claim id to sources).
func pageSources(p Page, claimSources map[string][]string) map[string]bool {
	out := map[string]bool{}
	for _, c := range p.Claims {
		for _, s := range claimSources[c] {
			out[s] = true
		}
	}
	for _, e := range p.Evidence {
		out[e.Source] = true
	}
	for _, s := range p.Sections {
		for _, para := range s.Paragraphs {
			for _, e := range para.Evidence {
				out[e.Source] = true
			}
		}
	}
	return out
}

// siblingPages lists the other pages citing a source in one of sessions.
func siblingPages(db *sql.DB, id string, sessions map[string]bool, sources document, claims []document) ([]SiblingPage, error) {
	claimSources := map[string][]string{}
	claimText := map[string]string{}
	for _, c := range claims {
		claimText[textValue(c["id"])] = textValue(c["text"])
		for _, e := range items(c["evidence"]) {
			claimSources[textValue(c["id"])] = append(claimSources[textValue(c["id"])], textValue(e["source"]))
		}
	}
	fromSessions := func(source string) bool {
		return sessions[textValue(object(sources[source])["session"])]
	}
	rows, err := db.Query("SELECT id, payload FROM pages WHERE id<>?", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SiblingPage
	for rows.Next() {
		var other, raw string
		if err := rows.Scan(&other, &raw); err != nil {
			return nil, err
		}
		var p Page
		if json.Unmarshal([]byte(raw), &p) != nil {
			continue
		}
		for source := range pageSources(p, claimSources) {
			if fromSessions(source) {
				sibling := SiblingPage{ID: other, Title: p.Title, ReviewPending: p.ReviewPending}
				for _, claim := range pageClaimIDs(p) {
					if len(sibling.Lessons) == SiblingLessonsMost {
						break
					}
					if text := claimText[claim]; text != "" && slices.ContainsFunc(claimSources[claim], fromSessions) {
						sibling.Lessons = append(sibling.Lessons, SiblingLesson{ID: claim, Text: text})
					}
				}
				out = append(out, sibling)
				break
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.SortStableFunc(out, func(a, b SiblingPage) int {
		if a.ReviewPending != b.ReviewPending {
			if a.ReviewPending {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Title, b.Title)
	})
	if len(out) > AlsoFromChatsMost {
		out = out[:AlsoFromChatsMost]
	}
	return out, nil
}

// ReadDetail pins the page and its provenance to the same publication. Source
// bodies stay in the vault; the desk receives only locators and cited quotes.
func (v *Vault) ReadDetail(id string) (PageDetail, error) {
	db, err := v.database()
	if err != nil {
		return PageDetail{}, err
	}
	defer db.Close()
	if _, err = db.Exec("BEGIN DEFERRED"); err != nil {
		return PageDetail{}, err
	}
	defer db.Exec("ROLLBACK")
	var raw string
	if err = db.QueryRow("SELECT payload FROM pages WHERE id=?", id).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return PageDetail{}, os.ErrNotExist
		}
		return PageDetail{}, err
	}
	var result PageDetail
	if err = json.Unmarshal([]byte(raw), &result.Page); err != nil {
		return result, err
	}
	result.Page.libraryFacts()
	if review := result.Review; review != nil && review.Decision == ReviewAccepted &&
		!result.ReviewPending && len(result.Evidence) != 0 && reviewable(result.Page) {
		if at, err := time.Parse(time.RFC3339Nano, review.At); err == nil && !at.IsZero() {
			utc := at.UTC()
			result.LastConfirmedAt = &utc
		}
	}
	result.EditableMarkdown = PageMarkdown(result.Page)
	result.FromChats = LearnedFromChats(result.Page)
	published, err := stateDocument(db, "published")
	if err != nil {
		return result, err
	}
	for i := range result.Conflicts {
		result.Conflicts[i].ID = ConflictID(result.Conflicts[i])
	}
	wanted := map[string]bool{}
	for _, c := range result.Claims {
		wanted[c] = true
	}
	for _, s := range result.Sections {
		for _, p := range s.Paragraphs {
			for _, c := range p.Claims {
				wanted[c] = true
			}
		}
	}
	for _, c := range result.Conflicts {
		for _, id := range c.Claims {
			wanted[id] = true
		}
	}
	for _, choice := range result.Resolutions {
		for _, id := range choice.Claims {
			wanted[id] = true
		}
	}
	result.Changes = []ChangeDetail{}
	relations := items(published["relations"])
	adjacent := map[string][]string{}
	for _, r := range relations {
		if textValue(r["kind"]) == "supersedes" {
			before, after := textValue(r["to"]), textValue(r["from"])
			adjacent[before] = append(adjacent[before], after)
			adjacent[after] = append(adjacent[after], before)
		}
	}
	queue := []string{}
	for id := range wanted {
		queue = append(queue, id)
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, next := range adjacent[id] {
			if !wanted[next] {
				wanted[next] = true
				queue = append(queue, next)
			}
		}
	}
	for _, r := range relations {
		before, after := textValue(r["to"]), textValue(r["from"])
		if textValue(r["kind"]) == "supersedes" && wanted[before] && wanted[after] {
			result.Changes = append(result.Changes, ChangeDetail{Before: before, After: after, Reason: textValue(r["reason"])})
		}
	}
	result.ClaimDetails = []ClaimDetail{}
	for _, c := range items(published["claims"]) {
		if wanted[textValue(c["id"])] {
			data, _ := json.Marshal(c)
			var detail ClaimDetail
			if err = json.Unmarshal(data, &detail); err != nil {
				return result, err
			}
			detail.SourceKinds = append([]string{}, stringsValue(evidenceBasis(object(published["sources"]), items(c["evidence"]))["source_kinds"])...)
			result.ClaimDetails = append(result.ClaimDetails, detail)
		}
	}
	result.Sources = map[string]SourceLocation{}
	sources := object(published["sources"])
	evidence := append([]Evidence{}, result.Evidence...)
	for _, claim := range result.ClaimDetails {
		evidence = append(evidence, claim.Evidence...)
	}
	for _, e := range evidence {
		if source, ok := sources[e.Source]; ok {
			data, _ := json.Marshal(source)
			var location SourceLocation
			if err = json.Unmarshal(data, &location); err != nil {
				return result, err
			}
			result.Sources[e.Source] = location
		}
	}
	sessions := map[string]bool{}
	for _, location := range result.Sources {
		if location.Session != "" {
			sessions[location.Session] = true
		}
	}
	if len(sessions) > 0 {
		if result.AlsoFromChats, err = siblingPages(db, id, sessions, sources, items(published["claims"])); err != nil {
			return result, err
		}
	}
	restorePageQuoteFormatting(&result, sources)
	return result, nil
}

// Quote validation folds whitespace. Reading restores only the cited substring
// from its original source, so Markdown keeps its lines without exposing the
// surrounding conversation or changing the stored evidence.
func quoteMarkdown(quote, source string) string {
	if quote == "" || source == "" || strings.Contains(source, quote) {
		return quote
	}
	words := strings.Fields(quote)
	for i := range words {
		words[i] = regexp.QuoteMeta(words[i])
	}
	pattern, err := regexp.Compile(strings.Join(words, `[[:space:]\p{Z}\x{85}]+`))
	if err != nil {
		return quote
	}
	if found := pattern.FindString(source); found != "" {
		return found
	}
	return quote
}

func restorePageQuoteFormatting(page *PageDetail, sources document) {
	cache := map[[2]string]string{}
	restore := func(evidence []Evidence) {
		for i := range evidence {
			e := &evidence[i]
			key := [2]string{e.Source, e.Quote}
			formatted, found := cache[key]
			if !found {
				formatted = quoteMarkdown(e.Quote, textValue(object(sources[e.Source])["text"]))
				cache[key] = formatted
			}
			e.Quote = formatted
		}
	}
	restore(page.Evidence)
	for i := range page.ClaimDetails {
		restore(page.ClaimDetails[i].Evidence)
	}
	for i := range page.Sections {
		for j := range page.Sections[i].Paragraphs {
			restore(page.Sections[i].Paragraphs[j].Evidence)
		}
	}
}

// ConflictID survives reordering of the two accounts between publications.
func ConflictID(c Conflict) string { return identity(sortedUnique(c.Claims)) }
