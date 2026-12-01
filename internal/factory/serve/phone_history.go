package serve

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
	"github.com/Agent-Field/codeaf/internal/phonehistory"
)

func (h *Handler) phoneHistoryRoutes() {
	h.read("/v1/workstreams/{id}/phone/history", h.orgPhoneHistory)
	h.read("/v1/workstreams/{id}/phone/history/index", h.orgPhoneHistory)
	h.read("/v1/phone/search", h.orgPhoneSearch)
}

func orgPhoneLimit(r *http.Request) (int, bool) {
	raw := r.URL.Query().Get("limit")
	if raw == "" {
		return phonehistory.Limit(0)
	}
	limit, err := strconv.Atoi(raw)
	if err != nil || limit == 0 {
		return 0, false
	}
	return phonehistory.Limit(limit)
}

func (h *Handler) orgPhoneHistory(w http.ResponseWriter, r *http.Request) {
	ws, _, ok := h.findWorkstream(w, r)
	if !ok || h.authFailed(w, r) {
		return
	}
	limit, ok := orgPhoneLimit(r)
	p := r.URL.Query()
	anchor, before, turn := p.Get("anchor"), p.Get("before"), p.Get("turn")
	index := strings.HasSuffix(r.URL.Path, "/index")
	if !ok || len(anchor) > 240 || len(before) > 240 || len(turn) > 120 ||
		before != "" && (anchor != "" || turn != "") || anchor != "" && turn != "" ||
		index && (anchor != "" || turn != "") {
		h.fail(w, http.StatusUnprocessableEntity, "bad_call")
		return
	}
	person := h.orgActor(r)
	if h.authFailed(w, r) {
		return
	}
	if person == "" {
		h.fail(w, http.StatusNotFound, errChatNotHere.Error())
		return
	}
	chat, ok := h.chatOf(w, ws, person, p.Get("chat"))
	if !ok {
		return
	}
	entries := []phonehistory.Entry{}
	err := h.walkPhoneOrgHistory(agentSeat{ws.ID, person, chat}, func(e phonehistory.Entry) {
		entries = append(entries, e)
	})
	if h.failed(w, err) {
		return
	}
	var result any
	if index {
		result, err = phonehistory.Turns(entries, before, limit)
	} else {
		result, err = phonehistory.Entries(entries, before, anchor, turn, limit)
	}
	if errors.Is(err, phonehistory.ErrAnchor) {
		h.fail(w, http.StatusConflict, err.Error())
	} else if !h.failed(w, err) {
		h.write(w, http.StatusOK, result)
	}
}

func (h *Handler) walkPhoneOrgHistory(seat agentSeat, visit func(phonehistory.Entry)) error {
	path := filepath.Join(h.agentDir(seat), agentEntriesFile)
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 64<<10), 4<<20)
	lastSeq := 0
	for scan.Scan() {
		var e api.AgentEntry
		if json.Unmarshal(scan.Bytes(), &e) != nil || e.Seq <= lastSeq {
			continue
		}
		lastSeq = e.Seq
		at, _ := time.Parse(time.RFC3339Nano, e.At)
		author := e.By
		if author == "" {
			author = e.Kind
		}
		visit(phonehistory.Entry{ID: strconv.Itoa(e.Seq), Turn: e.Turn, Kind: e.Kind, Author: author, Text: e.Text, At: at})
	}
	return scan.Err()
}

func (h *Handler) orgPhoneSearch(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) {
		return
	}
	p := r.URL.Query()
	term := p.Get("query")
	if r.URL.Path == "/v1/phone/search" && !p.Has("query") {
		term = p.Get("q")
	}
	query := strings.ToLower(strings.TrimSpace(term))
	sp, kind := p.Get("space"), p.Get("kind")
	chatID, inChat := p.Get("chat"), p.Has("chat")
	library := r.URL.Path == "/v1/phone/library/search"
	if library && (kind != "" || sp != "" || inChat) {
		h.fail(w, http.StatusUnprocessableEntity, "bad_call")
		return
	}
	limit, ok := orgPhoneLimit(r)
	if !ok || query == "" || len(query) > 256 || len(sp) > 120 ||
		!slices.Contains([]string{"", "message", "chat", "page", "job", "person", "library_page", "workstream"}, kind) ||
		inChat && (len(chatID) > 120 || sp == "" || kind != "" && kind != "chat" && kind != "message") ||
		kind == "library_page" && sp != "" {
		h.fail(w, http.StatusUnprocessableEntity, "bad_call")
		return
	}
	if library {
		kind = "library_page"
	}
	scope := []string{query, sp, kind}
	if inChat {
		scope = append(scope, chatID)
	}
	fingerprint := phonefeed.Revision(scope)
	after := ""
	if cursor := p.Get("cursor"); cursor != "" {
		hash, tail, ok := strings.Cut(cursor, ".")
		raw, err := base64.RawURLEncoding.DecodeString(tail)
		if !ok || hash != fingerprint || err != nil || len(raw) == 0 || len(raw) > 500 {
			h.fail(w, http.StatusConflict, "cursor_reset")
			return
		}
		after = string(raw)
	}
	type hit struct {
		key string
		row phonehistory.Hit
	}
	hits := make([]hit, 0, limit+1)
	add := func(row phonehistory.Hit, text string) {
		key := strings.Join([]string{row.Kind, row.Space, row.Container, row.ID}, "\x00")
		if key <= after || len(hits) > limit && key >= hits[limit].key || (kind != "" && row.Kind != kind) {
			return
		}
		excerpt, found := phonehistory.Excerpt(text, query)
		if !found && row.Kind != "message" {
			excerpt, found = phonehistory.Excerpt(row.Title, query)
		}
		if !found {
			return
		}
		row.Excerpt = excerpt
		row.Title = phonefeed.DisplayText(row.Title, 240)
		i, duplicate := slices.BinarySearchFunc(hits, key, func(h hit, key string) int { return strings.Compare(h.key, key) })
		if !duplicate {
			hits = slices.Insert(hits, i, hit{key: key, row: row})
			hits = hits[:min(len(hits), limit+1)]
		}
	}
	writeHits := func() {
		out := phonehistory.Search{V: phonehistory.Version, Hits: []phonehistory.Hit{}}
		if len(hits) > limit {
			out.Next = fingerprint + "." + base64.RawURLEncoding.EncodeToString([]byte(hits[limit-1].key))
			hits = hits[:limit]
		}
		for _, hit := range hits {
			out.Hits = append(out.Hits, hit.row)
		}
		h.write(w, http.StatusOK, out)
	}
	if kind == "library_page" {
		if _, ok := h.libraryCaller(w, r); !ok || h.authFailed(w, r) {
			return
		}
		if h.addPhoneLibraryHits(w, add) {
			writeHits()
		}
		return
	}
	viewer, err := h.wsViewer(r)
	if h.authFailed(w, r) || h.failed(w, err) {
		return
	}
	if kind == "" && sp == "" && viewer.Handle != "" && h.spacesServed() {
		if !h.addPhoneLibraryHits(w, add) {
			return
		}
	}
	spaces, err := h.config.Store.Workstreams()
	if h.failed(w, err) {
		return
	}
	person := h.orgActor(r)
	for id, ws := range spaces {
		if (sp != "" && id != sp) || !viewer.canSee(ws) {
			continue
		}
		if !inChat && !ws.Space && (kind == "" || kind == "workstream") {
			add(phonehistory.Hit{Kind: "workstream", Space: id, ID: id, Title: ws.Name, At: ws.UpdatedAt}, "")
		}
		if !inChat && (kind == "" || kind == "page") {
			for _, page := range ws.Pages {
				at, _ := time.Parse(time.RFC3339Nano, page.UpdatedAt)
				add(phonehistory.Hit{Kind: "page", Space: id, ID: page.ID, Title: page.Title, Author: page.UpdatedBy, At: at}, page.BodyMD)
			}
		}
		if !inChat && (kind == "" || kind == "person") {
			for _, member := range h.workstreamPeople(ws, h.personNames()) {
				if member.Kind != api.MemberTeam {
					add(phonehistory.Hit{Kind: "person", Space: id, ID: member.ID, Title: member.Name}, member.ID)
				}
			}
		}
		if person != "" && (kind == "" || kind == "chat" || kind == "message") {
			chats := append(h.myChats(id, person, false), api.AgentChat{Title: "Afi"})
			for _, chat := range chats {
				if inChat && chat.ID != chatID {
					continue
				}
				add(phonehistory.Hit{Kind: "chat", Space: id, ID: chat.ID, Title: chat.Title}, "")
				if kind == "chat" {
					continue
				}
				err := h.walkPhoneOrgHistory(agentSeat{id, person, chat.ID}, func(e phonehistory.Entry) {
					if e.Kind == api.AgentEntryPerson || e.Kind == api.AgentEntryAgent {
						add(phonehistory.Hit{Kind: "message", Space: id, Container: chat.ID, ID: e.ID,
							Anchor: e.ID, Author: e.Author, Title: chat.Title, At: e.At}, e.Text)
					}
				})
				if h.failed(w, err) {
					return
				}
			}
		}
	}
	if !inChat && h.seam.Load != nil && (kind == "" || kind == "job") {
		s, err := h.seam.Load()
		if h.failed(w, err) {
			return
		}
		s, _, _ = h.forViewer(r, s)
		sw, err := h.repoSwitch()
		if h.authFailed(w, r) || h.failed(w, err) {
			return
		}
		jobSpace := map[int]string{}
		for id, ws := range spaces {
			if viewer.canSee(ws) {
				for _, job := range ws.Jobs {
					jobSpace[job] = id
				}
			}
		}
		for _, it := range onlyOn(s, sw).Items {
			id := jobSpace[it.ID]
			if (sp == "" || id == sp) && !factory.IsDismissed(it, person) {
				add(phonehistory.Hit{Kind: "job", Space: id, ID: strconv.Itoa(it.ID), Title: it.Title, Author: it.Author, At: it.Changed}, it.Body)
			}
		}
	}
	if h.authFailed(w, r) {
		return
	}
	writeHits()
}

func (h *Handler) addPhoneLibraryHits(w http.ResponseWriter, add func(phonehistory.Hit, string)) bool {
	pages, err := h.config.Store.OrgLibrary()
	if h.failed(w, err) {
		return false
	}
	for _, page := range pages {
		add(phonehistory.Hit{Kind: "library_page", ID: page.ID, Title: page.Title, Author: page.By, At: page.UpdatedAt}, page.Body)
	}
	return true
}
