package serve

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"net/http"
	"path/filepath"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const (
	// chatSearchChatsMost and chatSearchHitsMost bound one search's reading.
	chatSearchChatsMost = 200
	chatSearchHitsMost  = 50
	chatSearchQueryMost = 200
	chatSearchExcerpt   = 160
)

// searchRefChatMessages finds the query's words in the caller's own chats in
// one project. It reads only the caller's seats, honours the same memory
// expiry searchRefMessage honours, and answers excerpts, never whole turns.
func (h *Handler) searchRefChatMessages(w http.ResponseWriter, r *http.Request) {
	ws, _, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" || len(query) > chatSearchQueryMost {
		h.fail(w, http.StatusBadRequest, "send q, at most 200 bytes")
		return
	}
	out := api.OrgChatSearch{Hits: []api.OrgChatHit{}}
	person := h.orgActor(r)
	if person == "" {
		h.searchRefWrite(w, out)
		return
	}
	dirs, _ := os.ReadDir(h.chatsDir(ws.ID, person))
	type chatRow struct {
		id    string
		title string
		at    string
	}
	var chats []chatRow
	for _, d := range dirs {
		if !d.IsDir() || !chatIDPattern.MatchString(d.Name()) {
			continue
		}
		meta, ok := readChatMeta(h.chatDir(ws.ID, person, d.Name()))
		if !ok {
			continue
		}
		chats = append(chats, chatRow{d.Name(), meta.Title, meta.UpdatedAt})
	}
	slices.SortFunc(chats, func(a, b chatRow) int { return strings.Compare(b.at, a.at) })
	if len(chats) > chatSearchChatsMost {
		chats, out.Truncated = chats[:chatSearchChatsMost], true
	}
	// A case-folding pattern keeps byte offsets in the original text.
	pattern := regexp.MustCompile("(?i)" + regexp.QuoteMeta(query))
	for _, c := range chats {
		seat := agentSeat{ws.ID, person, c.id}
		persona, err := h.chatPersona(ws, seat)
		if h.failed(w, err) {
			return
		}
		var cutoff time.Time
		if persona == nil {
			prefs, err := h.readAfiPreferenceState(ws.ID, person)
			if h.failed(w, err) {
				return
			}
			cutoff = prefs.expireBefore(h.clock())
		}
		path := filepath.Join(h.agentDir(seat), agentEntriesFile)
		h.agentDesk.mu.Lock()
		var entries []api.AgentEntry
		if a := h.agentDesk.agents[seat]; a != nil && a.loaded {
			entries = slices.Clone(a.entries)
		} else if info, err := os.Stat(path); err == nil && info.Size() <= 8<<20 {
			entries, _ = readAgentEntries(path)
		}
		h.agentDesk.mu.Unlock()
		for i := len(entries) - 1; i >= 0; i-- {
			row := entries[i]
			if row.Kind != "person" && row.Kind != "agent" {
				continue
			}
			if !cutoff.IsZero() {
				if at, err := time.Parse(time.RFC3339Nano, row.At); err != nil || !at.After(cutoff) {
					continue
				}
			}
			match := pattern.FindStringIndex(row.Text)
			if match == nil {
				continue
			}
			if len(out.Hits) == chatSearchHitsMost {
				out.Truncated = true
				h.searchRefWrite(w, out)
				return
			}
			out.Hits = append(out.Hits, api.OrgChatHit{Chat: c.id, Title: c.title, Seq: row.Seq, Kind: row.Kind, By: row.By, At: row.At, Excerpt: chatExcerpt(row.Text, match[0], match[1]-match[0])})
		}
	}
	h.searchRefWrite(w, out)
}

// chatExcerpt is about chatSearchExcerpt bytes of text around [at, at+n),
// cut on rune boundaries.
func chatExcerpt(text string, at, n int) string {
	start := max(0, at-(chatSearchExcerpt-n)/2)
	end := min(len(text), start+chatSearchExcerpt)
	for start > 0 && !utf8.RuneStart(text[start]) {
		start--
	}
	for end < len(text) && !utf8.RuneStart(text[end]) {
		end++
	}
	out := strings.TrimSpace(text[start:end])
	if start > 0 {
		out = "…" + out
	}
	if end < len(text) {
		out += "…"
	}
	return out
}
