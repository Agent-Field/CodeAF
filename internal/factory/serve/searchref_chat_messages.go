package serve

import (
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"net/http"
	"path/filepath"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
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
	ws, v, ok := h.findWorkstream(w, r)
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
	type chatRow struct {
		owner string
		id    string
		title string
		at    string
	}
	var chats []chatRow
	add := func(owner string, shared bool) {
		dirs, _ := os.ReadDir(h.chatsDir(ws.ID, owner))
		for _, d := range dirs {
			if !d.IsDir() || !chatIDPattern.MatchString(d.Name()) {
				continue
			}
			// Another person's chat is read only when it is registered to
			// them in this project and shared with the caller: the same test
			// searchRefChat makes before it names one.
			if shared && !h.chatSharedWith(ws, v, owner, d.Name()) {
				continue
			}
			meta, ok := readChatMeta(h.chatDir(ws.ID, owner, d.Name()))
			if !ok {
				continue
			}
			chats = append(chats, chatRow{owner, d.Name(), meta.Title, meta.UpdatedAt})
		}
	}
	add(person, false)
	if !ws.Space {
		people, _ := os.ReadDir(filepath.Join(h.config.Store.Root(), agentDirName, ws.ID, "people"))
		for _, p := range people {
			if p.IsDir() && p.Name() != person {
				add(p.Name(), true)
			}
		}
	}
	slices.SortFunc(chats, func(a, b chatRow) int { return strings.Compare(b.at, a.at) })
	if len(chats) > chatSearchChatsMost {
		chats, out.Truncated = chats[:chatSearchChatsMost], true
	}
	// A case-folding pattern keeps byte offsets in the original text.
	pattern := regexp.MustCompile("(?i)" + regexp.QuoteMeta(query))
	for _, c := range chats {
		entries, err := h.chatSearchLines(ws, agentSeat{ws.ID, c.owner, c.id})
		if h.failed(w, err) {
			return
		}
		for i := len(entries) - 1; i >= 0; i-- {
			row := entries[i]
			match := pattern.FindStringIndex(row.Text)
			if match == nil {
				continue
			}
			if len(out.Hits) == chatSearchHitsMost {
				out.Truncated = true
				h.searchRefWrite(w, out)
				return
			}
			owner := ""
			if c.owner != person {
				owner = c.owner
			}
			out.Hits = append(out.Hits, api.OrgChatHit{Chat: c.id, Owner: owner, Title: c.title, Seq: row.Seq, Kind: row.Kind, By: row.By, At: row.At, Excerpt: chatExcerpt(row.Text, match[0], match[1]-match[0])})
		}
	}
	h.searchRefWrite(w, out)
}

// chatSharedWith says whether owner's chat in ws is registered to them there
// and shared with v for view: the one test search and its windows make before
// reading another person's chat.
func (h *Handler) chatSharedWith(ws factory.OrgWorkstream, v wsViewer, owner, chat string) bool {
	resource, exists, err := h.config.Store.Resource("chat", chat)
	return err == nil && exists && resource.Owner.Kind == factory.ShareToPerson && resource.Owner.ID == owner &&
		resource.Parent == workstreamResource(ws).ref && can(v, h.registeredResource(resource, ws).item, acl.VerbView)
}

// chatSearchLines are a chat's person and agent lines that search may read:
// steps and tool records never, and nothing older than the owner's memory
// expiry when the chat is Afi's.
func (h *Handler) chatSearchLines(ws factory.OrgWorkstream, seat agentSeat) ([]api.AgentEntry, error) {
	persona, err := h.chatPersona(ws, seat)
	if err != nil {
		return nil, err
	}
	var cutoff time.Time
	if persona == nil {
		prefs, err := h.readAfiPreferenceState(ws.ID, seat.person)
		if err != nil {
			return nil, err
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
	return slices.DeleteFunc(entries, func(row api.AgentEntry) bool {
		if row.Kind != "person" && row.Kind != "agent" {
			return true
		}
		if cutoff.IsZero() {
			return false
		}
		at, err := time.Parse(time.RFC3339Nano, row.At)
		return err != nil || !at.After(cutoff)
	}), nil
}

const (
	chatWindowBefore = 2
	chatWindowAfter  = 1
	chatWindowText   = 600
)

// searchRefChatWindow is the lines around one search hit: the caller's own
// chat, or (owner set, never in a private space) another person's chat shared
// with them, the same chats searchRefChatMessages reads. Anything else is
// not found, so a window never says a chat exists that search would not.
func (h *Handler) searchRefChatWindow(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	person, owner, chat := h.orgActor(r), strings.TrimSpace(q.Get("owner")), q.Get("chat")
	seq, err := strconv.Atoi(q.Get("seq"))
	if err != nil || seq < 1 {
		h.fail(w, http.StatusBadRequest, "message sequence is required")
		return
	}
	if owner == "" {
		owner = person
	}
	readable := person != "" && chatIDPattern.MatchString(chat) &&
		(owner == person || !ws.Space && h.chatSharedWith(ws, v, owner, chat)) &&
		h.chatExists(agentSeat{ws.ID, owner, chat})
	if !readable {
		h.fail(w, http.StatusNotFound, errChatNotHere.Error())
		return
	}
	entries, err := h.chatSearchLines(ws, agentSeat{ws.ID, owner, chat})
	if h.failed(w, err) {
		return
	}
	out := api.OrgChatWindow{Lines: []api.OrgChatLine{}}
	hit := slices.IndexFunc(entries, func(row api.AgentEntry) bool { return row.Seq == seq })
	if hit >= 0 {
		for _, row := range entries[max(0, hit-chatWindowBefore):min(len(entries), hit+chatWindowAfter+1)] {
			out.Lines = append(out.Lines, api.OrgChatLine{Seq: row.Seq, Kind: row.Kind, By: row.By, At: row.At, Text: chatWindowWords(row.Text)})
		}
	}
	h.searchRefWrite(w, out)
}

// chatWindowWords is a window line's words, cut on a rune near chatWindowText bytes.
func chatWindowWords(text string) string {
	if len(text) <= chatWindowText {
		return text
	}
	end := chatWindowText
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return strings.TrimSpace(text[:end]) + "…"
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
