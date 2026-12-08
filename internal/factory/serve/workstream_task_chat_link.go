package serve

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── A TASK A PERSON'S CONVERSATION TOOK UP ITSELF ──────────────────────────
//
// A task's run usually starts from Start, in the task's own seat
// (workstream_agent_task.go), and its lines are the task's shared Working
// conversation (workstream_task_work.go). A person's chat, or their Afi
// conversation, may also take a task up itself: working through its own plan,
// it marks the task running from one of its turns. Before, the task then said
// running with nothing behind it: its Working read was empty, a steer from the
// task was refused as if nothing were working, and Start began a second run
// beside the chat's turn.
//
//   - THE TASK IS TIED TO THE TURN. The conversation that marks the task
//     running, and the turns of that same conversation that change it while
//     it runs, are kept on the task: whose conversation, which chat, which
//     turn. The tie outlives the turn, so the task reads its history after.
//     While the turn works, the task's run says live, and Start leaves it be.
//
//   - THE CONVERSATION'S OWN SHARING DECIDES WHO READS IT. Its person reads
//     the tied turns' lines from the task and hears them live. Whoever the
//     chat is shared with reads what was said in them (person and agent
//     lines, as chat search shows them), never the steps. Everyone else who
//     can see the task reads only that it is worked in a private chat
//     (api.TaskWorkPrivateChat): never its words, its title, its turn or
//     whether it is working. An Afi conversation is never shared.
//
//   - ONLY THE CONVERSATION'S PERSON STEERS ITS TURN FROM THE TASK. A share
//     to read a chat is never a share to write in it, and a turn acts with
//     its person's rights, so nobody else's words reach it. Their words reach
//     the turn at its next step, as a steer reaches a task's own run, and are
//     a line of the conversation.

// taskChatTurnsKept is how many of a conversation's turns one task keeps.
const taskChatTurnsKept = 20

// errChatPrivate refuses a steer from someone the conversation working the
// task is not shared with; errChatNotSteerer one from someone it is shared
// with, who reads it but never writes in it.
var (
	errChatPrivate    = errors.New("this task is being worked in a private chat; leave a comment instead")
	errChatNotSteerer = errors.New("only the person whose chat is working this task can steer it; leave a comment instead")
)

// taskChatLink is the conversation that took a task up, kept beside the
// task's run folder.
type taskChatLink struct {
	Person string   `json:"person"`
	Chat   string   `json:"chat,omitempty"`
	Agent  string   `json:"agent,omitempty"`
	Turn   string   `json:"turn"`
	Turns  []string `json:"turns"`
	Since  string   `json:"since"`
}

func (l *taskChatLink) seat(ws string) agentSeat { return agentSeat{ws, l.Person, l.Chat} }

// working is whether a, l's conversation, is going in l's turn.
func (l *taskChatLink) working(a *wsAgent) bool {
	return a.state.State == api.AgentWorking && a.state.Turn == l.Turn
}

// taskChatLinkFile keeps key's tie to a conversation.
func (h *Handler) taskChatLinkFile(key taskRunKey) string {
	return filepath.Join(h.taskRunDir(key.ws, key.task), "chat-link.json")
}

func (h *Handler) readTaskChatLink(key taskRunKey) *taskChatLink {
	if !filepath.IsLocal(key.task) || filepath.Base(key.task) != key.task {
		return nil
	}
	raw, err := os.ReadFile(h.taskChatLinkFile(key))
	if err != nil {
		return nil
	}
	var l taskChatLink
	if json.Unmarshal(raw, &l) != nil || l.Person == "" || l.Turn == "" {
		return nil
	}
	return &l
}

// taskChatLinkOf is a copy of key's tie to a conversation; nil with none.
func (h *Handler) taskChatLinkOf(key taskRunKey) *taskChatLink {
	h.agentDesk.mu.Lock()
	defer h.agentDesk.mu.Unlock()
	w := h.taskWorkOfLocked(key)
	if w.chat == nil {
		return nil
	}
	l := *w.chat
	l.Turns = slices.Clone(l.Turns)
	return &l
}

// chatTurnWorking is whether a conversation tied to the task is working it
// now. It is the task's fact, not the conversation's: whoever sees the task
// may learn that something is behind it.
func (h *Handler) chatTurnWorking(ws, task string) bool {
	link := h.taskChatLinkOf(taskRunKey{ws, task})
	if link == nil {
		return false
	}
	h.agentDesk.mu.Lock()
	defer h.agentDesk.mu.Unlock()
	return link.working(h.agentOfLocked(link.seat(ws)))
}

// tieTaskToTurn ties task to the conversation call came from, at its turn:
// a conversation that marked the task running, or the same conversation
// changing it again while it runs. A task whose own run is going, a task
// run's own writes and a bot's are never tied.
func (h *Handler) tieTaskToTurn(ws factory.OrgWorkstream, task string, call agentCall, started bool) {
	if call.turn == "" || call.handle == "" || call.bot != "" || h.taskTurnRunning(ws.ID, task) {
		return
	}
	key := taskRunKey{ws.ID, task}
	seat := agentSeat{ws.ID, call.handle, call.chat}
	d := &h.agentDesk
	d.mu.Lock()
	w := h.taskWorkOfLocked(key)
	same := w.chat != nil && w.chat.seat(ws.ID) == seat
	if !started && !same {
		d.mu.Unlock()
		return
	}
	link := taskChatLink{Person: seat.person, Chat: seat.chat, Since: h.clock().UTC().Format(time.RFC3339Nano)}
	if call.agent != (&agentDoor{}).agentID() {
		link.Agent = call.agent
	}
	if same {
		link = *w.chat
		link.Turns = slices.Clone(link.Turns)
	}
	if link.Turn != call.turn {
		link.Turn = call.turn
		link.Turns = append(link.Turns, call.turn)
		if len(link.Turns) > taskChatTurnsKept {
			link.Turns = link.Turns[len(link.Turns)-taskChatTurnsKept:]
		}
	}
	w.chat = &link
	// Written under the lock so two turns' ties land in the order they came.
	if raw, err := json.Marshal(link); err == nil && os.MkdirAll(filepath.Dir(h.taskChatLinkFile(key)), 0o700) == nil {
		_ = writeFileAtomic(h.taskChatLinkFile(key), raw)
	}
	if d.chatTasks == nil {
		d.chatTasks = map[agentSeat][]taskRunKey{}
	}
	if !slices.Contains(d.chatTasks[seat], key) {
		d.chatTasks[seat] = append(d.chatTasks[seat], key)
	}
	working := link.working(h.agentOfLocked(seat))
	d.mu.Unlock()
	h.publishTaskWork(key, api.TaskWorkEvent{Chat: chatLinkHead(&link, working)})
}

// chatLinkHead is link as an event says it: who, which chat and turn, and
// whether it is working; never its lines.
func chatLinkHead(link *taskChatLink, working bool) *api.TaskWorkChat {
	return &api.TaskWorkChat{Person: link.Person, Chat: link.Chat, Agent: link.Agent, Turn: link.Turn, Since: link.Since, Working: working}
}

// chatReaderOf is how v may read the conversation person keeps as chat:
// chatOwner (it is theirs), chatSharee (a chat shared with them) or
// chatNoReader.
func (h *Handler) chatReaderOf(ws factory.OrgWorkstream, v wsViewer, person, chat string) chatReader {
	me := factory.NormalizeHandle(v.Handle)
	switch {
	case me == "" || !v.canSee(ws):
		return chatNoReader
	case me == person:
		return chatOwner
	case chat != "" && !ws.Space && h.chatSharedWith(ws, v, person, chat):
		return chatSharee
	}
	return chatNoReader
}

type chatReader int

const (
	chatNoReader chatReader = iota
	chatSharee
	chatOwner
)

// shows is whether this reader reads line e: the owner every line, a sharee
// what was said (as chat search shows a shared chat), nobody else anything.
func (r chatReader) shows(e api.AgentEntry) bool {
	return r == chatOwner || r == chatSharee && (e.Kind == api.AgentEntryPerson || e.Kind == api.AgentEntryAgent)
}

// taskChatWire is key's tie to a conversation as v reads it, after since (the
// conversation's seq), and whether v may steer its turn now; nil with no tie.
func (h *Handler) taskChatWire(ws factory.OrgWorkstream, v wsViewer, key taskRunKey, since int) (*api.TaskWorkChat, bool) {
	link := h.taskChatLinkOf(key)
	if link == nil {
		return nil, false
	}
	reader := h.chatReaderOf(ws, v, link.Person, link.Chat)
	if reader == chatNoReader {
		return &api.TaskWorkChat{Private: api.TaskWorkPrivateChat}, false
	}
	seat := link.seat(ws.ID)
	var prefs afiPreferenceState
	if seat.chat == "" {
		prefs, _ = h.readAfiPreferenceState(ws.ID, seat.person)
	}
	d := &h.agentDesk
	d.mu.Lock()
	defer d.mu.Unlock()
	a := h.agentOfLocked(seat)
	entries := a.entries
	if seat.chat == "" {
		entries = h.retainedAfiEntriesLocked(seat, a, prefs, h.clock())
	}
	working := link.working(a)
	out := chatLinkHead(link, working)
	out.Seq = a.seq
	for _, e := range agentEntriesSince(entries, since) {
		if slices.Contains(link.Turns, e.Turn) && reader.shows(e) {
			out.Entries = append(out.Entries, e)
		}
	}
	return out, reader == chatOwner && working && a.steers != nil
}

// chatLinkedTasksLocked are the tasks seat's turn works (any of its turns,
// with turn empty), for its lines and state to reach them; it drops the
// tasks tied to another conversation since. The desk's lock is held.
func (h *Handler) chatLinkedTasksLocked(seat agentSeat, turn string) []taskRunKey {
	d := &h.agentDesk
	var out []taskRunKey
	kept := d.chatTasks[seat][:0]
	for _, key := range d.chatTasks[seat] {
		w := d.work[key]
		if w == nil || w.chat == nil || w.chat.seat(seat.ws) != seat {
			continue
		}
		kept = append(kept, key)
		if turn == "" || slices.Contains(w.chat.Turns, turn) {
			out = append(out, key)
		}
	}
	if len(kept) == 0 {
		delete(d.chatTasks, seat)
	} else {
		d.chatTasks[seat] = kept
	}
	return out
}

// publishChatEntry hands one line of seat's conversation to the tasks its
// turn works, for those who may read it (chatWorkForViewer).
func (h *Handler) publishChatEntry(seat agentSeat, e api.AgentEntry) {
	if e.Turn == "" {
		return
	}
	h.agentDesk.mu.Lock()
	keys := h.chatLinkedTasksLocked(seat, e.Turn)
	h.agentDesk.mu.Unlock()
	for _, key := range keys {
		entry := e
		h.publishTaskWork(key, api.TaskWorkEvent{Chat: &api.TaskWorkChat{Person: seat.person, Chat: seat.chat}, ChatEntry: &entry})
	}
}

// chatTurnEnded says to the tasks seat's turn worked that it ended, and says
// of any steer that arrived too late that it was not read.
func (h *Handler) chatTurnEnded(seat agentSeat, turn string, steers chan string) {
	late := 0
	for drained := steers == nil; !drained; {
		select {
		case <-steers:
			late++
		default:
			drained = true
		}
	}
	d := &h.agentDesk
	d.mu.Lock()
	var heads []*api.TaskWorkChat
	var keys []taskRunKey
	for _, key := range h.chatLinkedTasksLocked(seat, turn) {
		if link := d.work[key].chat; link.Turn == turn {
			keys, heads = append(keys, key), append(heads, chatLinkHead(link, false))
		}
	}
	d.mu.Unlock()
	if late > 0 && len(keys) > 0 {
		h.addAgentEntry(seat, api.AgentEntry{Kind: api.AgentEntryNote, Text: "The turn ended before the last message from the task was read; send it again.", Turn: turn})
	}
	for i, key := range keys {
		h.publishTaskWork(key, api.TaskWorkEvent{Chat: heads[i]})
	}
}

// steerChatTurn hands words from the task t, by v, to the conversation turn
// working it. It answers whether a turn took them; an error refuses. Someone
// the conversation is not shared with is told it is private whether or not
// it is working, so the refusal says nothing of it.
func (h *Handler) steerChatTurn(ws factory.OrgWorkstream, v wsViewer, t factory.WorkstreamTask, text string) (bool, error) {
	link := h.taskChatLinkOf(taskRunKey{ws.ID, t.ID})
	if link == nil {
		return false, nil
	}
	switch h.chatReaderOf(ws, v, link.Person, link.Chat) {
	case chatNoReader:
		return false, errChatPrivate
	case chatSharee:
		return false, errChatNotSteerer
	}
	if !v.canWrite(ws) {
		return false, errNotSteerer
	}
	seat := link.seat(ws.ID)
	d := &h.agentDesk
	d.mu.Lock()
	a := h.agentOfLocked(seat)
	going := link.working(a) && a.steers != nil
	d.mu.Unlock()
	if !going {
		return false, nil
	}
	me := factory.NormalizeHandle(v.Handle)
	h.addAgentEntry(seat, api.AgentEntry{Kind: api.AgentEntryPerson, By: me, Text: text, Turn: link.Turn})
	words := "About the task “" + strings.TrimSpace(t.Title) + "”: " + text
	d.mu.Lock()
	sent := false
	if a := h.agentOfLocked(seat); link.working(a) && a.steers != nil {
		select {
		case a.steers <- words:
			sent = true
		default:
		}
	}
	d.mu.Unlock()
	if !sent {
		h.addAgentEntry(seat, api.AgentEntry{Kind: api.AgentEntryNote, Text: "The turn did not read that message: it ended, or too many were waiting.", Turn: link.Turn})
	}
	return true, nil
}

// chatWorkForViewer lets a task.work event about a conversation through to
// those who may read it, and a line only to those who read that line.
func (h *Handler) chatWorkForViewer(r *http.Request, body api.TaskWorkEvent) bool {
	ws, found, err := h.config.Store.Workstream(body.ID)
	if err != nil || !found {
		return false
	}
	v, err := h.wsViewer(r)
	if err != nil {
		return false
	}
	reader := h.chatReaderOf(ws, v, body.Chat.Person, body.Chat.Chat)
	if body.ChatEntry != nil {
		return reader.shows(*body.ChatEntry)
	}
	return reader != chatNoReader
}
