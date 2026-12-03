package serve

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/canvasrpc"
	"github.com/Agent-Field/codeaf/internal/session"
)

// ── THE WORKSTREAM'S CANVASES, DRAWN BY THE SERVER'S AGENT ─────────────────
//
// session's ws_canvas (tools_workstream_canvas.go) hands this door one
// `canvas` command line, exactly as a laptop's agent would type it in its
// shell. The command is run by the same `canvas` program the server keeps
// its canvases with (canvasrpc), so a canvas the agent draws here is made
// the way a Personal one is. This file decides whether it may run:
//
//   - ONLY THIS WORKSTREAM'S CANVASES. A command names its canvas by id, and
//     the id must be a canvas made inside this workstream that the person
//     being answered can see; a change needs edit on it. One they cannot see
//     answers as one that does not exist.
//   - A NEW CANVAS IS MADE THE WAY A PERSON'S IS, through the same route
//     (POST /v1/canvases with the workstream), and named in Files as made by
//     Afi for the person; in a task's run it is the task's own Result.
//   - THE AGENT WRITES AS ITSELF, AS THE CANVAS'S MANAGER. canvas-core records
//     each change as [canvasrpc.AgentActor], seated through the canvas's
//     working folder exactly as the desktop app seats its manager, so it sets
//     the canvas's tokens and a person's hand on a frame still wins over it as
//     on a laptop; the organization's list says the person it answered
//     changed it.
//   - NOTHING ON THE SERVER'S DISK IS REACHABLE. A command reads only the
//     files the call carried, written into a folder of its own; a verb that
//     writes a file out, reaches another canvas, or waits is refused. A
//     failure of the server's own (a folder it could not make, a program that
//     did not run) is said in one fixed sentence, never in the system's words,
//     which name the server's paths.
//   - A READ IS THE PERSON'S OWN VIEW. The command runs as the agent, and
//     canvas-core's command line knows no viewer, so what `show`, `marks` and
//     `asset list` answer is cut here to what canvas-core's viewer-scoped
//     requests show the person being answered (canvasViewerScope): a picture
//     try its author has neither shared nor used, and what is said under it,
//     reach nobody else's agent, and `marks --unread` never uses up a comment
//     the person is not shown.
//   - AN UNREAD COMMENT IS HANDED OVER ONCE, AND ONLY FROM WHAT THE PERSON IS
//     SHOWN. `marks --unread` hands the unread comments over and marks them
//     read, in canvas-core, all of them at once. Where some comment is hidden
//     from the person that cannot be run, so the server hands over the unread
//     ones they are shown and keeps its own record of which
//     (store.TakeCanvasMarks): the next `--unread` no longer answers them,
//     and the hidden ones stay unread for whoever is shown them
//     (canvasUnreadOnce).

// canvasAgentVerbs are the commands the agent may run, and where each names
// its canvas: 1 for `show ID`, 2 for `frame add ID`. "new" and "list" name
// none.
var canvasAgentVerbs = map[string]int{
	"show": 1, "put": 1, "patch": 1, "move": 1, "del": 1, "title": 1, "link": 1, "marks": 1,
	"version": 1, "lease": 1, "writers": 1, canvasReplyVerb: 1,
	"frame": 2, "token": 2, "asset": 2, "rows": 2, "table": 2,
}

// canvasAgentReads are the verbs that change nothing, so view is enough.
var canvasAgentReads = map[string]bool{"show": true, "marks": true, "writers": true}

// canvasReplyVerb answers a comment in its own thread (`doc-reply ID THREAD
// --text T`), as the agent does on a canvas kept on a laptop. IT ASKS WHAT THE
// PERSON'S OWN REPLY ASKS (POST /v1/canvases/{id}/marks): the comment
// permission on the canvas, not edit, and a thread the person can read, so a
// comment on a picture try its author has not shared stays out of reach. A
// reply changes nothing drawn: the canvas is not marked as changed by anyone,
// and its other readers are told of the reply as they are of a person's.
const canvasReplyVerb = "doc-reply"

// errCanvasNoThread is canvas-core's own answer to a thread id that names no
// comment, said as well for one the person cannot read.
var errCanvasNoThread = errors.New("Pass the ID of a comment thread")

// errAgentNoComment is what the agent is told when the person it answers may
// read the canvas and not comment on it.
var errAgentNoComment = errors.New("the person you are answering cannot comment on this canvas")

// canvasAgentFlagsRefused are flags that would reach outside the canvas.
var canvasAgentFlagsRefused = []string{"--root", "--out", "--worker", "--wait"}

var errCanvasNotHere = errors.New("that is not one of this workstream's canvases; `list` lists them")

// CanvasesKept says the server keeps canvases, so its agent carries ws_canvas.
func (d *agentDoor) CanvasesKept() bool { return !d.space && d.h.CanvasesServed() }

// Canvas runs one of the agent's canvas commands.
func (d *agentDoor) Canvas(ctx context.Context, call session.CanvasCall) (string, error) {
	args := call.Args
	if len(args) == 0 {
		return "", errors.New("command is empty")
	}
	for _, a := range args {
		for _, refused := range canvasAgentFlagsRefused {
			if a == refused || strings.HasPrefix(a, refused+"=") {
				return "", errors.New(refused + " is not available on the organization's server")
			}
		}
	}
	verb := args[0]
	switch verb {
	case "help":
		return "Call ws_canvas with command guide for the whole guide.", nil
	case "list":
		return d.canvasList(ctx)
	case "new":
		return d.canvasNew(ctx, args)
	}
	at, ok := canvasAgentVerbs[verb]
	if !ok {
		return "", errors.New("`" + verb + "` is not available on the organization's server")
	}
	if len(args) <= at {
		return "", errors.New("`" + strings.Join(args, " ") + "` names no canvas; `list` lists this workstream's canvases")
	}
	if err := canvasAgentFiles(args, call.Files); err != nil {
		return "", err
	}
	read := canvasAgentReads[verb] || (at == 2 && args[1] == "list")
	need := factory.RoleEdit
	switch {
	case read:
		need = factory.RoleView
	case verb == canvasReplyVerb:
		need = factory.RoleComment
	}
	c, ws, err := d.agentCanvas(args[at], need)
	if err != nil {
		return "", err
	}
	if verb == canvasReplyVerb {
		return d.canvasReply(ctx, c, args, call)
	}
	if !read {
		if err := d.joinCanvas(ctx, c.ID); err != nil {
			return "", err
		}
	}
	// `marks --unread` takes the unread comments and marks every one of them
	// read. When some are not this person's to see, taking them would use up
	// comments their own reader has not been told: the command is run without
	// the flag instead, and the unread ones the person is shown are answered.
	// canvas-core still holds those as unread, so the server remembers that
	// it handed them over (canvasUnreadOnce).
	unread := verb == "marks" && slices.Contains(args, "--unread")
	unreadKept := false
	if unread {
		defer d.h.canvasUnreadTurn(c.ID)()
		hidden, err := d.canvasMarksHidden(ctx, c)
		if err != nil {
			return "", err
		}
		if hidden {
			args = slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a == "--unread" })
			unreadKept = true
		}
	}
	dir, done, err := d.canvasCallDir(c.ID, call.Files)
	if err != nil {
		return "", err
	}
	defer done()
	// The command is run for the person being answered, so a canvas program
	// that knows a viewer reads as them by itself; the cut below holds the
	// same view for one that does not.
	raw, err := d.h.config.Canvas.CommandAs(ctx, c.ID, canvasActor(d.viewer()), args, dir, []byte(call.Input))
	if err != nil {
		return "", canvasAgentError(err)
	}
	if read {
		if raw, err = d.canvasViewerScope(ctx, c, args, raw, unreadKept); err != nil {
			return "", err
		}
	}
	if unread {
		if raw, err = d.canvasUnreadOnce(c, raw, unreadKept); err != nil {
			return "", err
		}
	}
	if f, ok := d.canvasFileOf(ws, c.ID); ok {
		if read {
			d.usedByTask(ctx, f, ws)
		} else {
			d.wrote.note(f.ID)
		}
	}
	if !read {
		d.h.touchCanvas(c, d.viewer())
		d.h.publishCanvas(ctx, api.EventCanvasChanged, nil, c, factory.NormalizeHandle(d.asker))
	}
	return string(canvasAgentAnswer(raw)), nil
}

// canvasReply runs `doc-reply ID THREAD --text T` on canvas c, which the
// person may comment on. The thread must be one the person reads: canvas-core
// checks that it is a comment thread and still open, and this checks first
// that their view of the canvas shows it.
func (d *agentDoor) canvasReply(ctx context.Context, c factory.OrgCanvas, args []string, call session.CanvasCall) (string, error) {
	if len(args) < 3 || strings.HasPrefix(args[2], "-") {
		return "", errors.New("`" + canvasReplyVerb + "` names the canvas and then the comment it answers: " + canvasReplyVerb + " ID THREAD --text \"…\"")
	}
	v := d.viewer()
	var seen struct {
		Marks []canvasMark `json:"marks"`
	}
	if err := d.h.rpc(ctx, c.ID, map[string]any{"cmd": "viewer_marks", "viewer": canvasActor(v)}, &seen); err != nil {
		return "", canvasAgentError(err)
	}
	if !slices.ContainsFunc(seen.Marks, func(m canvasMark) bool { return m.ID == args[2] }) {
		return "", errCanvasNoThread
	}
	if err := d.joinCanvas(ctx, c.ID); err != nil {
		return "", err
	}
	dir, done, err := d.canvasCallDir(c.ID, call.Files)
	if err != nil {
		return "", err
	}
	defer done()
	raw, err := d.h.config.Canvas.CommandAs(ctx, c.ID, canvasActor(v), args, dir, []byte(call.Input))
	if err != nil {
		return "", canvasAgentError(err)
	}
	var reply canvasMark
	if json.Unmarshal(raw, &reply) == nil {
		// The notice says the agent and whose it was; the person is not told of their own agent's reply.
		d.h.keepCanvasCommentsFrom(c, v, "Afi · "+strings.Join(strings.Fields(d.h.personNames()(v.Handle)), " "), []canvasMark{reply})
	}
	d.h.publishCanvas(ctx, api.EventCanvasChanged, nil, c, factory.NormalizeHandle(d.asker))
	return string(canvasAgentAnswer(raw)), nil
}

// canvasViewerScope cuts a read command's answer to what the person being
// answered is shown. Which nodes, comments and assets that is stays
// canvas-core's to say: its viewer-scoped requests are asked as the person,
// and the command's answer keeps only what they name.
//
//   - `show`: a node the person's snapshot leaves out (and a sheet preview or
//     a problem that names it) is taken out of the answer.
//   - `marks`: only the marks viewer_marks lists for the person are kept.
//   - `asset list`: only the assets canvas-core lists for the person are kept.
//
// A scope that cannot be read answers nothing rather than everything.
// unreadOnly keeps, of a marks answer, the marks not yet read.
func (d *agentDoor) canvasViewerScope(ctx context.Context, c factory.OrgCanvas, args []string, raw json.RawMessage, unreadOnly bool) (json.RawMessage, error) {
	viewer := canvasActor(d.viewer())
	keepByKey := func(key string, kept map[string]bool) (json.RawMessage, error) {
		var rows []map[string]any
		if err := json.Unmarshal(raw, &rows); err != nil {
			return nil, errCanvasDoorFailed
		}
		rows = slices.DeleteFunc(rows, func(row map[string]any) bool {
			id, _ := row[key].(string)
			if read, _ := row["read"].(bool); unreadOnly && read {
				return true
			}
			return !kept[id]
		})
		return json.Marshal(nonNil(rows))
	}
	switch {
	case args[0] == "marks":
		shown, _, err := d.canvasMarksShown(ctx, c)
		if err != nil {
			return nil, err
		}
		return keepByKey("id", shown)
	case args[0] == "asset" && len(args) > 1 && args[1] == "list":
		var listed []struct {
			Sha string `json:"sha"`
		}
		if err := d.h.rpc(ctx, c.ID, map[string]any{"cmd": "assets", "viewer": viewer}, &listed); err != nil {
			return nil, canvasAgentError(err)
		}
		shown := map[string]bool{}
		for _, a := range listed {
			shown[a.Sha] = true
		}
		return keepByKey("sha", shown)
	case args[0] == "show":
		type nodes struct {
			Nodes []struct {
				ID string `json:"id"`
			} `json:"nodes"`
		}
		var all, mine nodes
		if err := d.h.rpc(ctx, c.ID, map[string]any{"cmd": "snapshot"}, &all); err != nil {
			return nil, canvasAgentError(err)
		}
		if err := d.h.rpc(ctx, c.ID, map[string]any{"cmd": "viewer_snapshot", "viewer": viewer}, &mine); err != nil {
			return nil, canvasAgentError(err)
		}
		hidden := map[string]bool{}
		for _, n := range all.Nodes {
			hidden[n.ID] = true
		}
		for _, n := range mine.Nodes {
			delete(hidden, n.ID)
		}
		if len(hidden) == 0 {
			return raw, nil
		}
		var answer any
		if err := json.Unmarshal(raw, &answer); err != nil {
			return nil, errCanvasDoorFailed
		}
		return json.Marshal(withoutCanvasNodes(answer, hidden))
	}
	return raw, nil
}

// canvasUnreadTurn takes canvas id's hand-over turn and answers what gives it
// back. ONE HAND-OVER AT A TIME ON A CANVAS: `marks --unread` reads what is
// unread, has canvas-core or the server hand it over, and records it, in
// several steps. Two doors doing that at once could each be handed the same
// comment: the server's taker read it as unread, the other door had
// canvas-core hand it over and found no record of it yet, and the first then
// recorded it and answered it too. The turn is held from before the first
// read until the record is written, so the second door reads what the first
// left. A read that hands nothing over takes no turn.
func (h *Handler) canvasUnreadTurn(id string) (done func()) {
	turn, _ := h.canvasUnreadTurns.LoadOrStore(id, &sync.Mutex{})
	mu := turn.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// canvasUnreadOnce makes `marks --unread` hand each comment over once on a
// canvas where canvas-core could not be asked to: raw is the unread comments
// the person is shown.
//
// UNREAD IS COUNTED AND CLEARED OVER WHAT THE PERSON IS SHOWN, NEVER MORE.
// byServer says the command ran without the flag because some comment is
// hidden from the person, so canvas-core marked nothing read. Answering its
// unread comments as they stand handed the same ones over on every call: an
// agent that answers what it is handed replied to one comment turn after
// turn, until the author of the hidden comment happened to take theirs. The
// server now records what it hands over and answers only what it had not, so
// the person's own comments are cleared for them and the hidden ones are left
// unread for whoever is shown them.
//
// Where nothing is hidden canvas-core handed the comments over itself and
// holds them read from here on. One the server had already handed to somebody
// is left out of that answer, so no comment is handed over twice, and the
// server's record of it is dropped: canvas-core's is now the same.
func (d *agentDoor) canvasUnreadOnce(c factory.OrgCanvas, raw json.RawMessage, byServer bool) (json.RawMessage, error) {
	var rows []map[string]any
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, errCanvasDoorFailed
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		if id, _ := row["id"].(string); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return raw, nil
	}
	st := d.h.config.Store
	var handedBefore map[string]bool
	if byServer {
		fresh, err := st.TakeCanvasMarks(c.ID, ids)
		if err != nil {
			return nil, canvasDoorFailed(err)
		}
		handedBefore = map[string]bool{}
		for _, id := range ids {
			handedBefore[id] = !slices.Contains(fresh, id)
		}
	} else {
		handed, err := st.ForgetCanvasMarks(c.ID, ids)
		if err != nil {
			return nil, canvasDoorFailed(err)
		}
		handedBefore = map[string]bool{}
		for _, id := range handed {
			handedBefore[id] = true
		}
	}
	rows = slices.DeleteFunc(rows, func(row map[string]any) bool {
		id, _ := row["id"].(string)
		return handedBefore[id]
	})
	return json.Marshal(nonNil(rows))
}

// canvasMarksShown is the ids of the marks on c that the person being
// answered is shown (canvas-core's viewer_marks), and how many marks c holds
// in all.
func (d *agentDoor) canvasMarksShown(ctx context.Context, c factory.OrgCanvas) (shown map[string]bool, all int, err error) {
	var seen, every struct {
		Marks []canvasMark `json:"marks"`
	}
	if err := d.h.rpc(ctx, c.ID, map[string]any{"cmd": "viewer_marks", "viewer": canvasActor(d.viewer())}, &seen); err != nil {
		return nil, 0, canvasAgentError(err)
	}
	if err := d.h.rpc(ctx, c.ID, map[string]any{"cmd": "marks"}, &every); err != nil {
		return nil, 0, canvasAgentError(err)
	}
	shown = map[string]bool{}
	for _, m := range seen.Marks {
		shown[m.ID] = true
	}
	return shown, len(every.Marks), nil
}

// canvasMarksHidden says some mark on c is not the person's to see.
func (d *agentDoor) canvasMarksHidden(ctx context.Context, c factory.OrgCanvas) (bool, error) {
	shown, all, err := d.canvasMarksShown(ctx, c)
	return len(shown) < all, err
}

// withoutCanvasNodes is a command's answer without the nodes in hidden: an
// object that is one of them (its "id", or the "node" it is about), a map
// entry keyed by one, and a bare id in a list are all taken out, at any depth.
// The answer's own top level is never dropped.
func withoutCanvasNodes(v any, hidden map[string]bool) any {
	names := func(x any) bool {
		switch t := x.(type) {
		case string:
			return hidden[t]
		case map[string]any:
			id, _ := t["id"].(string)
			node, _ := t["node"].(string)
			return hidden[id] || hidden[node]
		}
		return false
	}
	switch t := v.(type) {
	case map[string]any:
		for key, value := range t {
			if hidden[key] || names(value) {
				delete(t, key)
				continue
			}
			t[key] = withoutCanvasNodes(value, hidden)
		}
		return t
	case []any:
		kept := make([]any, 0, len(t))
		for _, value := range t {
			if !names(value) {
				kept = append(kept, withoutCanvasNodes(value, hidden))
			}
		}
		return kept
	}
	return v
}

// agentCanvas is canvas id when it is one of this workstream's that the
// person may view, and holds need on (view to read, comment to answer a
// comment, edit to change it).
func (d *agentDoor) agentCanvas(id string, need string) (factory.OrgCanvas, factory.OrgWorkstream, error) {
	ws, err := d.Workstream(context.Background())
	if err != nil {
		return factory.OrgCanvas{}, ws, err
	}
	if !canvasIDShape.MatchString(id) {
		return factory.OrgCanvas{}, ws, errCanvasNotHere
	}
	c, found, err := d.h.config.Store.Canvas(id)
	if err != nil {
		return c, ws, err
	}
	v := d.viewer()
	if !found || c.Workstream != d.id || !can(v, d.h.canvasItem(c), factory.RoleView) {
		return c, ws, errCanvasNotHere
	}
	if !d.canReadCanvas(ws, id) {
		return c, ws, errProjectSourceRead
	}
	switch need {
	case factory.RoleComment:
		if !can(v, d.h.canvasItem(c), factory.RoleComment) {
			return c, ws, errAgentNoComment
		}
	case factory.RoleEdit:
		if !can(v, d.h.canvasItem(c), factory.RoleEdit) {
			return c, ws, errAgentNoWrite
		}
		if ws.ArchivedAt != nil {
			return c, ws, errWorkstreamArchived
		}
	}
	return c, ws, nil
}

// joinCanvas seats the agent on canvas id as its manager, the way the
// desktop app seats a canvas's manager: the canvas's own working folder is a
// member with edit, and the agent, run inside that folder (canvasCallDir),
// joins through it on its first write. The manager is the one agent that
// sets a canvas's tokens, which the guide's whole look is built on; an agent
// added by name instead was refused every `token set`.
func (d *agentDoor) joinCanvas(ctx context.Context, id string) error {
	if _, done := d.canvasJoined.Load(id); done {
		return nil
	}
	work := canvasWorkDir(d.h.config.Canvas.Root, id)
	if err := os.MkdirAll(work, 0o700); err != nil {
		return canvasDoorFailed(err)
	}
	_, err := d.h.config.Canvas.Command(ctx, id, []string{"members", "add", id, "cwd:" + work, "--role", "edit", "--kind", "agent", "--name", "Afi"}, work, nil)
	if err == nil {
		d.canvasJoined.Store(id, true)
	}
	return canvasAgentError(err)
}

// canvasWorkDir is canvas id's working folder, canvas-core's WORK_DIR.
func canvasWorkDir(root, id string) string {
	return filepath.Join(root, id, "work")
}

// canvasNew makes a canvas in the workstream: `new --title T`.
func (d *agentDoor) canvasNew(ctx context.Context, args []string) (string, error) {
	title := ""
	for i := 1; i < len(args); i++ {
		switch {
		case args[i] == "--title" && i+1 < len(args):
			title = args[i+1]
			i++
		default:
			return "", errors.New("make a canvas with `new --title \"A short name\"`")
		}
	}
	title, err := agentWords(title, "title", workstreamNameMost)
	if err != nil {
		return "", err
	}
	raw, err := d.call(ctx, d.h.createCanvas, http.MethodPost, "/v1/canvases", nil, api.CanvasNew{Title: title, Workstream: d.id}, -1)
	if err != nil {
		return "", err
	}
	var made struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &made); err != nil || made.ID == "" {
		return "", errors.New("the canvas was not made; try again")
	}
	// Name it in Files as Afi's, for the person, from this run's task.
	fileRaw, err := d.call(ctx, d.h.createWorkstreamFile, http.MethodPost, "/v1/workstreams/"+d.id+"/files", nil,
		api.FileNew{Kind: factory.FileCanvas, CanvasID: made.ID, Name: title, FromTask: d.runTask, MadeBy: &factory.FileMaker{Kind: factory.MakerAfi, Name: "Afi"}}, -1)
	if err != nil {
		return "", err
	}
	var file factory.WorkstreamFile
	_ = json.Unmarshal(fileRaw, &file)
	d.wrote.note(file.ID)
	if err := d.joinCanvas(ctx, made.ID); err != nil {
		return "", err
	}
	out := map[string]any{"id": made.ID, "title": title}
	if file.ID != "" {
		out["file"] = file.ID
	}
	b, _ := json.Marshal(out)
	return string(b), nil
}

// canvasList is this workstream's canvases the person can see, by title.
func (d *agentDoor) canvasList(ctx context.Context) (string, error) {
	ws, err := d.Workstream(ctx)
	if err != nil {
		return "", err
	}
	all, err := d.h.config.Store.Canvases()
	if err != nil {
		return "", err
	}
	v := d.viewer()
	type row struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	var mine []factory.OrgCanvas
	for _, c := range all {
		if c.Workstream == ws.ID && can(v, d.h.canvasItem(c), factory.RoleView) && d.canReadCanvas(ws, c.ID) {
			mine = append(mine, c)
		}
	}
	slices.SortFunc(mine, func(a, b factory.OrgCanvas) int { return a.CreatedAt.Compare(b.CreatedAt) })
	rows := make([]row, 0, len(mine))
	for _, c := range mine {
		rows = append(rows, row{ID: c.ID, Title: d.h.canvasTitle(c.ID)})
	}
	b, err := json.Marshal(rows)
	return string(b), err
}

// canvasFileOf is the file in ws's Files that canvas id is.
func (d *agentDoor) canvasFileOf(ws factory.OrgWorkstream, id string) (factory.WorkstreamFile, bool) {
	files, err := d.h.foldFiles(ws)
	if err != nil {
		return factory.WorkstreamFile{}, false
	}
	for _, f := range files {
		if f.CanvasID == id && f.DeletedAt == nil {
			return f, true
		}
	}
	return factory.WorkstreamFile{}, false
}

// canvasAgentFiles refuses a command that reads a file the call did not
// carry: --html, --csv and `asset add`'s FILE name one of call's files (or
// stdin, for --html).
func canvasAgentFiles(args []string, files map[string]string) error {
	for name := range files {
		// A file is written under its last name in a folder of its own, so a
		// name with no last part (empty, a dot, a slash) names no file.
		if base := filepath.Base(name); strings.TrimSpace(name) == "" || base == "." || base == ".." || base == string(filepath.Separator) {
			return errors.New("each of the call's files needs a plain name, such as page.html")
		}
	}
	named := func(name string, stdinOK bool) error {
		if stdinOK && name == "-" {
			return nil
		}
		if _, ok := files[name]; !ok {
			return errors.New("the command reads " + name + ", which this call did not carry: put it in files under that plain name")
		}
		return nil
	}
	for i, a := range args {
		if i+1 >= len(args) {
			break
		}
		switch a {
		case "--html":
			if err := named(args[i+1], true); err != nil {
				return err
			}
		case "--csv":
			if err := named(args[i+1], false); err != nil {
				return err
			}
		}
	}
	if len(args) >= 4 && args[0] == "asset" && args[1] == "add" {
		return named(args[3], false)
	}
	return nil
}

// canvasCallDir writes a call's files into a folder of its own inside
// canvas id's working folder, where the command runs: the agent is then the
// canvas's manager (joinCanvas), and the files it names are beside it.
func (d *agentDoor) canvasCallDir(id string, files map[string]string) (string, func(), error) {
	base := filepath.Join(canvasWorkDir(d.h.config.Canvas.Root, id), ".calls")
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", nil, canvasDoorFailed(err)
	}
	dir, err := os.MkdirTemp(base, "agent-*")
	if err != nil {
		return "", nil, canvasDoorFailed(err)
	}
	done := func() { _ = os.RemoveAll(dir) }
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(name)), []byte(text), 0o600); err != nil {
			done()
			return "", nil, canvasDoorFailed(err)
		}
	}
	return dir, done, nil
}

// errCanvasDoorFailed is all that is said of a failure that is the server's
// own: the system's words for it name the server's folders, and those are
// nobody's to read through this door.
var errCanvasDoorFailed = errors.New("the canvas command could not be run on the organization's server; try again")

// canvasDoorFailed keeps err for the operator's log and answers the one sentence.
func canvasDoorFailed(err error) error {
	slog.Error("a canvas command failed on the server", "error", err)
	return errCanvasDoorFailed
}

// canvasAgentError is canvas-core's refusal in its own words, which say what
// to fix. Anything else (the program missing, killed or out of time, an
// answer that is not JSON) is the server's own failure and is said in the one
// fixed sentence.
func canvasAgentError(err error) error {
	if err == nil {
		return nil
	}
	var refused *canvasrpc.Error
	if errors.As(err, &refused) {
		return errors.New(refused.Message)
	}
	if errors.Is(err, errCanvasDoorFailed) {
		return err
	}
	return canvasDoorFailed(err)
}

// canvasAgentAnswer is the command's answer without what only a laptop can
// use: the workaf:// link, and a file's path on the server's disk.
func canvasAgentAnswer(raw json.RawMessage) json.RawMessage {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return raw
	}
	var strip func(any)
	strip = func(x any) {
		switch t := x.(type) {
		case map[string]any:
			delete(t, "link")
			delete(t, "path")
			delete(t, "root")
			for _, y := range t {
				strip(y)
			}
		case []any:
			for _, y := range t {
				strip(y)
			}
		}
	}
	strip(v)
	out, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return out
}
