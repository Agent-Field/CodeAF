package serve

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

const hostedCanvasPath = "/v1/hosted/canvases"
const hostedCanvasSearchLimit = 20

// hostedCanvasSearchVisits is the most canvases one search asks canvas-core
// about. A title lives in canvas-core, so each canvas looked at is one call to
// it; without a bound, a query that matches nothing walked every canvas in the
// organization. The filed project's canvases and then the newest come first,
// and the answer says "more" when the bound stopped the search.
const hostedCanvasSearchVisits = 100
const hostedCanvasDetailLimit = 256 << 10

var hostedCanvasFrame = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

type hostedCanvasSummary struct {
	ID         string        `json:"id"`
	Title      string        `json:"title"`
	Link       string        `json:"link"`
	Workstream string        `json:"workstream,omitempty"`
	Outline    []hostedFrame `json:"frames,omitempty"`
	Trashed    string        `json:"-"`
}

type hostedFrame struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Link string `json:"link"`
}

// hostedCanvasViewer is who a hosted session reads a canvas as. A session's
// transcript and workspace are read by its whole audience, now and after a
// later share, so it reads a canvas as nobody in particular: a picture try its
// author has neither shared nor used stays out (canvas-core's viewer rule),
// whoever started the session.
func hostedCanvasViewer(row store.Resource) string {
	return "session:" + row.ID
}

func (h *Handler) hostedCanvasReaders(row store.Resource) []Viewer {
	chat := h.resourceItem(row, factory.OrgWorkstream{})
	acc := h.access()
	audience := acc.audienceOf(chat)
	people := map[string]bool{row.Owner.ID: true}
	for _, handle := range audience.Persons {
		people[handle] = true
	}
	for _, team := range audience.Teams {
		for _, handle := range h.Membership().Members(team) {
			people[handle] = true
		}
	}
	if audience.Org {
		for _, member := range h.memberList() {
			people[member.Handle] = true
		}
	}
	var readers []Viewer
	for handle := range people {
		v := h.viewerOf(handle)
		v.acc = acc
		// Hosted transcripts do not grant an operator access by virtue of the
		// operator role. Bots can only narrow a person's existing access.
		if can(v, chat, acl.VerbView) {
			readers = append(readers, v)
		}
	}
	return readers
}

func (h *Handler) hostedCanvasReadable(readers []Viewer, c factory.OrgCanvas) bool {
	if len(readers) == 0 {
		return false
	}
	item := h.canvasItem(c)
	return !slices.ContainsFunc(readers, func(v Viewer) bool { return !can(v, item, acl.VerbView) })
}

func (h *Handler) hostedCanvasRequest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		h.fail(w, http.StatusMethodNotAllowed, "Canvas access from a session is read-only.")
		return
	}
	hs := h.config.Hosted.state
	bearerRow, live := hs.bearers.lookup(bearer(r), h.clock())
	if !live || !h.teamAllows(bearerRow.person) {
		h.fail(w, http.StatusUnauthorized, "This session's access has ended. Reopen the session.")
		return
	}
	if !h.CanvasesServed() || h.config.Store == nil {
		h.fail(w, http.StatusNotFound, "Canvas access is unavailable in this session.")
		return
	}
	row, ok := h.hostedCanvasSession(w, bearerRow.session, bearerRow.person)
	if !ok {
		return
	}
	params := r.URL.Query()
	if !params.Has("id") {
		h.searchHostedCanvases(w, r, row)
		return
	}
	id := params.Get("id")
	if !canvasIDShape.MatchString(id) {
		h.hostedCanvasMissing(w)
		return
	}
	c, found, err := h.config.Store.Canvas(id)
	if h.failed(w, err) {
		return
	}
	if !found || !h.hostedCanvasReadable(h.hostedCanvasReaders(row), c) {
		h.hostedCanvasMissing(w)
		return
	}
	summary, err := h.hostedCanvasSummary(r, c)
	if h.canvasFailed(w, err) {
		return
	}
	if summary.Trashed != "" {
		h.hostedCanvasMissing(w)
		return
	}
	if sha := params.Get("sha"); params.Has("sha") {
		if !canvasSha.MatchString(sha) {
			h.fail(w, http.StatusNotFound, "Asset not found.")
			return
		}
		// THE ASSET IS OPENED BEFORE ITS CANVAS BECOMES A SOURCE. An asset
		// canvas-core does not have, or does not show the session's
		// viewer, or whose file cannot be opened, delivers nothing, so it
		// records nothing: the chat's readers stay as they were. One that
		// opened is recorded at the last access check
		// (keepHostedCanvasInputs) before a header or a byte of it is sent,
		// so whoever loses the canvas later loses the chat with it.
		a, ok := h.openCanvasAsset(w, r, c, sha, hostedCanvasViewer(row))
		if !ok {
			return
		}
		if !h.keepHostedCanvasInputs(w, row, []factory.OrgCanvas{c}) {
			a.f.Close()
			return
		}
		a.serve(w)
		return
	}
	h.readHostedCanvas(w, r, row, c, summary)
}

// hostedCanvasSession is the registered chat a session bearer speaks for, when
// its owner (and the person whose turn is running) may still view it. It has
// already answered when ok is false.
//
// THE CHATS' REGISTRY LOCK IS HELD FOR THIS READ ONLY, never across a search or
// a canvas read: those ask canvas-core many times, a delete waits for the
// write lock, and a waiting writer holds every other hosted list, read and
// wire open behind it. keepHostedCanvasInputs reads the row again under the
// lock before it records a source, so a chat deleted meanwhile gets none.
func (h *Handler) hostedCanvasSession(w http.ResponseWriter, session, person string) (store.Resource, bool) {
	hs := h.config.Hosted.state
	hs.registry.RLock()
	defer hs.registry.RUnlock()
	row, found, err := h.config.Store.Resource(store.SessionKind, session)
	if h.failed(w, err) {
		return row, false
	}
	if !found || !hostedRegistration(row) || row.Owner.ID != person {
		hostedNoSuchChatWrite(w)
		return row, false
	}
	chat := h.resourceItem(row, factory.OrgWorkstream{})
	owner := h.viewerOf(row.Owner.ID)
	if !can(owner, chat, acl.VerbView) {
		hostedNoSuchChatWrite(w)
		return row, false
	}
	// Asker attribution is an additional restriction. Authorization comes
	// from the whole audience, independently of which window queued a turn.
	if asker := hs.askerOf(row.ID); asker != "" && !can(h.viewerOf(asker), chat, acl.VerbView) {
		hostedNoSuchChatWrite(w)
		return row, false
	}
	return row, true
}

func (h *Handler) hostedCanvasMissing(w http.ResponseWriter) {
	h.fail(w, http.StatusNotFound, "Canvas not available to everyone in this session.")
}

func (h *Handler) hostedCanvasSummary(r *http.Request, c factory.OrgCanvas) (hostedCanvasSummary, error) {
	var summary struct {
		Title   string        `json:"title"`
		Outline []hostedFrame `json:"outline"`
		Trashed string        `json:"trashed"`
	}
	if err := h.rpc(r.Context(), c.ID, map[string]any{"cmd": "summary"}, &summary); err != nil {
		return hostedCanvasSummary{}, err
	}
	link := "workaf://canvas/" + c.ID
	for i := range summary.Outline {
		summary.Outline[i].Link = link + "#" + summary.Outline[i].ID
	}
	return hostedCanvasSummary{ID: c.ID, Title: summary.Title, Link: link, Workstream: c.Workstream, Outline: summary.Outline, Trashed: summary.Trashed}, nil
}

func (h *Handler) searchHostedCanvases(w http.ResponseWriter, r *http.Request, row store.Resource) {
	all, err := h.config.Store.Canvases()
	if h.failed(w, err) {
		return
	}
	readers := h.hostedCanvasReaders(row)
	// The canvases of the project the chat is filed in come first.
	filed := h.hostedProjectLinks()[row.ID]
	preferred := map[string]bool{filed: filed != ""}
	if scope := strings.TrimSpace(r.URL.Query().Get("workstream")); scope != "" {
		workstreams, err := h.config.Store.Workstreams()
		if h.failed(w, err) {
			return
		}
		preferred = map[string]bool{scope: true}
		for _, ws := range workstreams {
			if strings.EqualFold(ws.Name, scope) {
				item := workstreamItem(ws)
				if !slices.ContainsFunc(readers, func(v Viewer) bool { return !can(v, item, acl.VerbView) }) {
					preferred[ws.ID] = true
				}
			}
		}
	}
	canvases := make([]factory.OrgCanvas, 0, len(all))
	for _, c := range all {
		canvases = append(canvases, c)
	}
	inScope := func(c factory.OrgCanvas) bool { return preferred[c.Workstream] }
	slices.SortFunc(canvases, func(a, b factory.OrgCanvas) int {
		if inScope(a) != inScope(b) {
			if inScope(a) {
				return -1
			}
			return 1
		}
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return b.CreatedAt.Compare(a.CreatedAt)
		}
		return strings.Compare(a.ID, b.ID)
	})
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("query")))
	matches := []hostedCanvasSummary{}
	var named []factory.OrgCanvas
	visited, more := 0, false
	for _, c := range canvases {
		if r.Context().Err() != nil {
			// Whoever asked has gone; nothing more is read for them.
			return
		}
		if !h.hostedCanvasReadable(readers, c) {
			continue
		}
		if visited == hostedCanvasSearchVisits {
			more = true
			break
		}
		visited++
		summary, err := h.hostedCanvasSummary(r, c)
		if err != nil || summary.Trashed != "" {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(summary.Title), query) &&
			!slices.ContainsFunc(summary.Outline, func(f hostedFrame) bool { return strings.Contains(strings.ToLower(f.Name), query) }) {
			continue
		}
		summary.Outline = nil
		matches = append(matches, summary)
		named = append(named, c)
		if len(matches) == hostedCanvasSearchLimit {
			break
		}
	}
	// EVERY CANVAS A SEARCH NAMES IS A SOURCE. The answer goes into the
	// model's conversation, which the session keeps: the tool's output stays
	// in the transcript, and a reply can repeat a title. A frame's name can be
	// what matched, so even which canvases were found says something of what
	// they hold. Each title answered is of a canvas everyone in the session may
	// view now (hostedCanvasReadable above), but a reader who joins later, or
	// one who loses the canvas, would read it all the same. So every canvas
	// answered is recorded as the session's source before its title is, and
	// the canvas-source rule (hostedCanvasSources) asks for it on every later
	// read.
	//
	// NO CANVAS IS EXEMPT, HOWEVER OPEN IT IS NOW. A canvas reaches every
	// member only through a grant to the organization, on the canvas itself
	// or on its project, and either can be given an end or removed; the
	// canvas or its project can be made private; the canvas can be moved to
	// another project. A canvas has no visibility of its own that the
	// organization's members are sure to keep for the life of a transcript,
	// so a canvas open to everyone today is recorded like any other. While it
	// stays open, its source asks nothing any member lacks.
	if !h.keepHostedCanvasInputs(w, row, named) {
		return
	}
	answer := map[string]any{"canvases": matches}
	if more {
		// Not every canvas was looked at: a narrower search (a
		// workstream, a canvas link) reaches the rest.
		answer["more"] = true
	}
	h.write(w, http.StatusOK, answer)
}

func (h *Handler) readHostedCanvas(w http.ResponseWriter, r *http.Request, row store.Resource, c factory.OrgCanvas, summary hostedCanvasSummary) {
	result := map[string]any{"canvas": summary}
	viewer := hostedCanvasViewer(row)
	var snapshot struct {
		Nodes []struct {
			ID     string          `json:"id"`
			Parent string          `json:"parent"`
			Type   string          `json:"type"`
			Props  json.RawMessage `json:"props"`
		} `json:"nodes"`
	}
	if h.canvasFailed(w, h.rpc(r.Context(), c.ID, map[string]any{"cmd": "viewer_snapshot", "viewer": viewer}, &snapshot)) {
		return
	}
	var assets []json.RawMessage
	if h.canvasFailed(w, h.rpc(r.Context(), c.ID, map[string]any{"cmd": "assets", "viewer": viewer}, &assets)) {
		return
	}
	// The list names what save_asset can fetch: an asset some node of the
	// session's own view shows. Nothing else is named, whatever canvas-core
	// listed.
	shown := map[string]bool{}
	for _, node := range snapshot.Nodes {
		var props struct {
			Asset string `json:"asset"`
		}
		if json.Unmarshal(node.Props, &props) == nil && props.Asset != "" {
			shown[props.Asset] = true
		}
	}
	assets = slices.DeleteFunc(assets, func(raw json.RawMessage) bool {
		var a struct {
			Sha string `json:"sha"`
		}
		return json.Unmarshal(raw, &a) != nil || !shown[a.Sha]
	})
	result["assets"] = nonNil(assets)
	if frame := r.URL.Query().Get("frame"); frame != "" {
		if !hostedCanvasFrame.MatchString(frame) || !slices.ContainsFunc(summary.Outline, func(f hostedFrame) bool { return f.ID == frame }) {
			h.fail(w, http.StatusNotFound, "Frame not found in this canvas.")
			return
		}
		parents := make(map[string]string, len(snapshot.Nodes))
		for _, node := range snapshot.Nodes {
			parents[node.ID] = node.Parent
		}
		nodes := snapshot.Nodes[:0]
		for _, node := range snapshot.Nodes {
			for id, n := node.ID, 0; id != "" && n <= len(parents); id, n = parents[id], n+1 {
				if id == frame {
					nodes = append(nodes, node)
					break
				}
			}
		}
		result["nodes"] = nodes
		var marks struct {
			Marks []canvasMark `json:"marks"`
		}
		if h.canvasFailed(w, h.rpc(r.Context(), c.ID, map[string]any{"cmd": "viewer_marks", "viewer": viewer}, &marks)) {
			return
		}
		// The frame's comments are told as threads (canvas_comments.go): each
		// first comment with who wrote it, its replies and whether it was
		// resolved. A reply under a comment this view is not shown is left out.
		threads := slices.DeleteFunc(canvasThreads(marks.Marks), func(t canvasThread) bool { return t.Frame != frame })
		result["comments"] = nonNil(threads)
		result["link"] = summary.Link + "#" + frame
	}
	raw, err := json.Marshal(result)
	if h.failed(w, err) {
		return
	}
	if len(raw) > hostedCanvasDetailLimit {
		h.fail(w, http.StatusRequestEntityTooLarge, "This canvas frame has too much content to read in one call.")
		return
	}
	if h.keepHostedCanvasInputs(w, row, []factory.OrgCanvas{c}) {
		h.write(w, http.StatusOK, json.RawMessage(raw))
	}
}

// keepHostedCanvasInputs records the canvases a session is about to be given
// the content of, or a canvas's name (searchHostedCanvases), as its
// sources, before any of it is returned. A later share does not open the
// transcript or workspace to a reader missing a source.
//
// THE LAST CHECK AND THE RECORD ARE ONE STEP. The canvases were checked when
// the read began, but canvas-core was asked many times since, and a share,
// a grant or the canvas's own record may have changed meanwhile. So the chat
// is read again, and its audience now and each canvas's access now are asked
// of what is committed, while the store holds the lock every grant, share and
// canvas record change takes; the sources are written in that same step and
// only when the answer is yes. A refusal writes nothing, so a chat the
// session was refused from leaves its readers as they were. An answer that is
// given has its sources kept first, so whoever loses a source later loses the
// chat with it. Sources are only ever added, so one a concurrent read kept is
// never taken away.
func (h *Handler) keepHostedCanvasInputs(w http.ResponseWriter, row store.Resource, canvases []factory.OrgCanvas) bool {
	if len(canvases) == 0 {
		return true
	}
	ids := make([]string, len(canvases))
	for i, c := range canvases {
		ids[i] = c.ID
	}
	hs := h.config.Hosted.state
	if hs.beforeCanvasSources != nil {
		hs.beforeCanvasSources()
	}
	// The registry lock was let go for the read (hostedCanvasSession). It is
	// taken again here so a chat deleted meanwhile is not given a source row
	// after its own were removed.
	hs.registry.RLock()
	defer hs.registry.RUnlock()
	err := h.config.Store.KeepSessionCanvasesIf(row.ID, ids, func() error {
		current, found, err := h.config.Store.Resource(store.SessionKind, row.ID)
		if err != nil {
			return err
		}
		if !found || !hostedRegistration(current) || current.Owner.ID != row.Owner.ID {
			return errHostedChatGone
		}
		readers := h.hostedCanvasReaders(current)
		index := h.hostedCanvasSources()
		for _, id := range ids {
			c, found, err := index.canvas(id)
			if err != nil {
				return err
			}
			if !found || !h.hostedCanvasReadable(readers, c) {
				return errHostedCanvasRefused
			}
		}
		return nil
	})
	switch {
	case errors.Is(err, errHostedChatGone):
		hostedNoSuchChatWrite(w)
		return false
	case errors.Is(err, errHostedCanvasRefused):
		h.hostedCanvasMissing(w)
		return false
	}
	return !h.failed(w, err)
}

// errHostedChatGone and errHostedCanvasRefused are keepHostedCanvasInputs'
// refusals, told apart from a store that failed.
var (
	errHostedChatGone      = errors.New("the chat is gone")
	errHostedCanvasRefused = errors.New("a canvas is not readable by everyone in the chat")
)

// mayReadHostedCanvasInputs is whether v may view every canvas the session
// read from, for a door that asks about one chat and one reader; owner is the
// chat's owner. A door that asks about several of either makes one
// hostedCanvasSources and asks it.
func (h *Handler) mayReadHostedCanvasInputs(v Viewer, session, owner string) bool {
	return h.hostedCanvasSources().mayRead(v, session, owner)
}

// hostedCanvasSources answers the canvas-source rule for any number of chats
// and readers from ONE READ OF THE CANVAS INDEX. The index is one document
// that holds every canvas of the organization, and store.Canvas decodes all of
// it to answer for one id. Asked per source, a list of chats decoded it once
// for every source of every chat, and a share with the whole organization once
// for every source and every member, inside the request that made the grant.
// One of these reads the index once, each source's project once and each
// chat's source list once, and reads no index at all while no chat it is asked
// about has a source. It lives for one request or one notice: it remembers
// what it read and is never kept.
//
// THE RULE. A reader needs view on every canvas the chat read from.
//
//   - A SOURCE THAT NO LONGER EXISTS ASKS NOTHING: a deleted canvas cannot be
//     shared again, so holding it against a reader would close the chat to
//     everyone for good, its owner included. Only a canvas whose own record
//     is gone is such a source.
//   - A CANVAS WHOSE RECORD EXISTS IS ALWAYS ASKED, BY ITS OWN RECORD. While
//     its project exists, the project's owner, shares and privacy reach it
//     (canvasItemIn). A project that was removed for good contributes
//     nothing: the canvas is then its record's owner's, with its own shares
//     and grants, exactly as every other door reads it (canvasItem). It is
//     still alive, still restricted, and its owner can still share it, so a
//     chat that read it stays closed to whoever that record does not let in.
//     An earlier build asked nothing of such a canvas, which opened the chat
//     to every person it was shared with the moment an operator purged the
//     project, people who had been refused until then included.
//   - A canvas that still exists and was unshared keeps refusing, and so does
//     a source, or a source's project, that cannot be read from the store.
//   - THE CHAT'S OWNER IS ASKED AS THEMSELVES. A hosted chat opens to nobody
//     by the operator's role alone, so everyone else is asked without it. The
//     owner holds the chat by owning it, and is asked with every right they
//     have: an operator's own chat is not closed to them over a canvas they
//     can open. An owner who cannot open a source is refused like anyone.
type hostedCanvasSources struct {
	h        *Handler
	read     bool
	canvases factory.OrgCanvases
	err      error
	projects map[string]hostedSourceProject
	items    map[string]*Item
	sessions map[string]hostedSessionSources
}

// hostedSourceProject is one read of a source's project: kept is false when
// the server holds no such project any more, and ws is then empty.
type hostedSourceProject struct {
	ws   factory.OrgWorkstream
	kept bool
	err  error
}

// hostedSessionSources is the access shape of each source of one chat that
// still asks something; ok is false when the sources could not be read.
type hostedSessionSources struct {
	items []Item
	ok    bool
}

func (h *Handler) hostedCanvasSources() *hostedCanvasSources {
	return &hostedCanvasSources{h: h, projects: map[string]hostedSourceProject{}, items: map[string]*Item{}, sessions: map[string]hostedSessionSources{}}
}

// mayRead is whether v may view every source of the session that owner owns.
func (s *hostedCanvasSources) mayRead(v Viewer, session, owner string) bool {
	sources := s.of(session)
	if !sources.ok {
		return false
	}
	if v.Handle == "" || v.Handle != owner {
		v = hostedWithoutOperator(v)
	}
	return !slices.ContainsFunc(sources.items, func(it Item) bool { return !can(v, it, acl.VerbView) })
}

// hides is whether res is a hosted chat that the source rule closes to v. The
// routes that speak of a chat as a resource (its record, grants, people and
// the resource list) ask it, so they answer what the chat's own doors do.
func (s *hostedCanvasSources) hides(v Viewer, res accessResource) bool {
	return res.ref.Kind == store.SessionKind && hostedIDForm.MatchString(res.ref.ID) && !s.mayRead(v, res.ref.ID, res.item.Owner.ID)
}

// ── READING A CHAT IS NOT MANAGING IT ──────────────────────────────────────
//
// THE SOURCE RULE PROTECTS WHAT A CHAT HOLDS: its conversation, its files,
// its title and where it is filed, and what it read. Whoever cannot open
// every source is refused all of that, the chat's own owner included.
//
// WHO THE CHAT IS SHARED WITH IS NOT ITS CONTENT. The chat's owner, and
// whoever holds manage on it (managesHostedChat), can always
//
//   - read its record, which says its owner, its visibility and their own
//     role, marked [api.ReasonSourceUnavailable] and without a label,
//   - list its grants and the people who reach it,
//   - remove a grant,
//   - lower someone's role, which a client writes as the lower grant first and
//     the removal of the higher one after (access_grants.go grantOnlyLowers),
//   - take it out of its project (fileHostedChat), and
//   - stop or delete it (hostedEnd, which never asked the source rule).
//
// A chat keeps running on its owner's sandbox, Git identity and spend, so an
// owner who lost a source must still be able to take it back from the people
// it is shared with. Nothing on those routes is read from the chat itself.
//
// EVERYTHING ELSE STAYS CLOSED TO THEM AND SAYS WHY: opening the chat, its
// wire, its project, and any route that would share it further or copy it out
// (a grant to someone new or at a higher role, a move, a mention, a shared copy) answer 403
// with hostedSourceClosed and the reason [api.ReasonSourceUnavailable]. The
// sentence names the kind of thing they can no longer open, never which one.
// To anyone who does not hold the chat this way it is still no chat at all.

// hostedSourceClosed is what a chat's owner or manager is told on a door the
// source rule keeps closed to them.
const hostedSourceClosed = "This chat read a canvas you can no longer open, so its conversation and files are closed to you. " +
	"Ask for access to that canvas to open the chat again. You can still see and remove who the chat is shared with, or delete it."

// errHostedSourceClosed is hostedSourceClosed as an error, for a door that
// decides before it answers (fileHostedChat).
var errHostedSourceClosed = errors.New(hostedSourceClosed)

// managesHostedChat is whether v holds the chat itself: its owner, or someone
// who holds manage on it. The operator's role is counted as the policy gives
// it; governing the organization's sharing alone is not holding the chat.
func managesHostedChat(v Viewer, chat Item) bool {
	return v.Handle != "" && (v.owns(chat) || can(v, chat, acl.VerbManage))
}

// hostedSourceRefused answers a chat's door for someone the source rule
// refuses: why, to whoever holds the chat; no such chat, to anyone else.
func (h *Handler) hostedSourceRefused(w http.ResponseWriter, v Viewer, chat Item) {
	if managesHostedChat(v, chat) {
		h.refuse(w, http.StatusForbidden, hostedSourceClosed, api.ReasonSourceUnavailable, "", nil, "")
		return
	}
	hostedNoSuchChatWrite(w)
}

func (s *hostedCanvasSources) of(session string) hostedSessionSources {
	if known, ok := s.sessions[session]; ok {
		return known
	}
	var out hostedSessionSources
	ids, err := s.h.config.Store.SessionCanvases(session)
	if err == nil {
		out.ok = true
		for _, id := range ids {
			it, err := s.item(id)
			if err != nil {
				out = hostedSessionSources{}
				break
			}
			if it != nil {
				out.items = append(out.items, *it)
			}
		}
	}
	s.sessions[session] = out
	return out
}

// canvas is the canvas's record from this request's one read of the index.
func (s *hostedCanvasSources) canvas(id string) (factory.OrgCanvas, bool, error) {
	if !s.read {
		s.read = true
		s.canvases, s.err = s.h.config.Store.Canvases()
	}
	c, found := s.canvases[id]
	return c, found && s.err == nil, s.err
}

// item is the access shape of source id, and nil when the source asks nothing:
// when no canvas is kept by that id.
func (s *hostedCanvasSources) item(id string) (*Item, error) {
	if it, ok := s.items[id]; ok {
		return it, nil
	}
	c, found, err := s.canvas(id)
	if err != nil {
		return nil, err
	}
	var it *Item
	if found {
		var project hostedSourceProject
		if c.Workstream != "" {
			var known bool
			if project, known = s.projects[c.Workstream]; !known {
				project.ws, project.kept, project.err = s.h.config.Store.Workstream(c.Workstream)
				s.projects[c.Workstream] = project
			}
			if project.err != nil {
				return nil, project.err
			}
		}
		// A project that is gone leaves project.ws empty, so the canvas is
		// shaped from its own record alone.
		shape := canvasItemIn(c, project.ws)
		it = &shape
	}
	s.items[id] = it
	return it, nil
}
