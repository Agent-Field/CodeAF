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
// running with nothing behind it: its Working read was empty, and a steer from
// the task was refused as if nothing were working (E7).
//
//   - THE TASK IS TIED TO THE TURN. The conversation that marks the task
//     running, and the turns of that same conversation that change it while
//     it runs, are kept on the task: whose conversation, which chat, which
//     turn. The tie outlives the turn, so the task reads its history after.
//
//   - THE CONVERSATION'S OWN SHARING DECIDES WHO READS IT. Its person, and
//     whoever the chat is shared with, read the turn's lines from the task
//     and hear them live. Everyone else who can see the task reads only that
//     it is worked in a private chat (api.TaskWorkPrivateChat): never its
//     words, its title, its turn or whether it is working. An Afi
//     conversation is never shared.
//
//   - A STEER FROM THE TASK REACHES THE TURN at its next step, as it reaches a
//     task's own run. Only someone who may steer the task (its owner, the
//     conversation's person, or anyone who edits an everyone's task) AND may
//     read the conversation steers it; the words are a line of the
//     conversation, by them.

// taskChatTurnsKept is how many of a conversation's turns one task keeps.
const taskChatTurnsKept = 20

// errChatPrivate refuses a steer from someone the conversation working the
// task is not shared with.
var errChatPrivate = errors.New("this task is being worked in a private chat; leave a comment instead")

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
	if call.agent != "afi" {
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
	if raw, err := json.Marshal(link); err == nil && os.MkdirAll(filepath.Dir(h.taskChatLinkFile(key)), 0o700) == nil {
		_ = writeFileAtomic(h.taskChatLinkFile(key), raw)
	}
	if d.chatTasks == nil {
		d.chatTasks = map[agentSeat][]taskRunKey{}
	}
	if !slices.Contains(d.chatTasks[seat], key) {
		d.chatTasks[seat] = append(d.chatTasks[seat], key)
	}
	a := h.agentOfLocked(seat)
	working := a.state.State == api.AgentWorking && a.state.Turn == link.Turn
	d.mu.Unlock()
	h.publishTaskWork(key, api.TaskWorkEvent{Chat: chatLinkHead(&link, working)})
}

// chatLinkHead is link as an event says it: who, which chat and turn, and
// whether it is working; never its lines.
func chatLinkHead(link *taskChatLink, working bool) *api.TaskWorkChat {
	return &api.TaskWorkChat{Person: link.Person, Chat: link.Chat, Agent: link.Agent, Turn: link.Turn, Since: link.Since, Working: working}
}

// chatReadable is whether v may read link's conversation: it is theirs, or
// a chat shared with them.
func (h *Handler) chatReadable(ws factory.OrgWorkstream, v wsViewer, person, chat string) bool {
	me := factory.NormalizeHandle(v.Handle)
	if me == "" || !v.canSee(ws) {
		return false
	}
	if me == person {
		return true
	}
	return chat != "" && !ws.Space && h.chatSharedWith(ws, v, person, chat)
}

// taskChatWire is key's tie to a conversation as v reads it, after since (the
// conversation's seq), and whether that turn is working now; nil with no tie.
func (h *Handler) taskChatWire(ws factory.OrgWorkstream, v wsViewer, key taskRunKey, since int) (*api.TaskWorkChat, bool) {
	d := &h.agentDesk
	d.mu.Lock()
	var link *taskChatLink
	if w := h.taskWorkOfLocked(key); w.chat != nil {
		l := *w.chat
		link = &l
	}
	d.mu.Unlock()
	if link == nil {
		return nil, false
	}
	if !h.chatReadable(ws, v, link.Person, link.Chat) {
		return &api.TaskWorkChat{Private: api.TaskWorkPrivateChat}, false
	}
	seat := link.seat(ws.ID)
	var prefs afiPreferenceState
	if seat.chat == "" {
		prefs, _ = h.readAfiPreferenceState(ws.ID, seat.person)
	}
	d.mu.Lock()
	a := h.agentOfLocked(seat)
	entries := a.entries
	if seat.chat == "" {
		entries = h.retainedAfiEntriesLocked(seat, a, prefs, h.clock())
	}
	working := a.state.State == api.AgentWorking && a.state.Turn == link.Turn
	out := chatLinkHead(link, working)
	out.Seq = a.seq
	for _, e := range agentEntriesSince(entries, since) {
		if slices.Contains(link.Turns, e.Turn) {
			out.Entries = append(out.Entries, e)
		}
	}
	d.mu.Unlock()
	return out, working
}

// chatLinkedTasksLocked are the tasks seat's turn works, for its lines and
// state to reach them. The desk's lock is held.
func (h *Handler) chatLinkedTasksLocked(seat agentSeat, turn string) []taskRunKey {
	var out []taskRunKey
	for _, key := range h.agentDesk.chatTasks[seat] {
		if w := h.agentDesk.work[key]; w != nil && w.chat != nil && w.chat.seat(seat.ws) == seat && (turn == "" || slices.Contains(w.chat.Turns, turn)) {
			out = append(out, key)
		}
	}
	return out
}

// publishChatEntry hands one line of seat's conversation to the tasks its
// turn works, for those who may read the conversation.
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
// working it. It answers whether a turn took them; an error refuses.
func (h *Handler) steerChatTurn(ws factory.OrgWorkstream, v wsViewer, t factory.WorkstreamTask, text string) (bool, error) {
	key := taskRunKey{ws.ID, t.ID}
	d := &h.agentDesk
	d.mu.Lock()
	var link *taskChatLink
	if w := h.taskWorkOfLocked(key); w.chat != nil {
		l := *w.chat
		link = &l
	}
	d.mu.Unlock()
	if link == nil {
		return false, nil
	}
	if !h.chatReadable(ws, v, link.Person, link.Chat) {
		return false, errChatPrivate
	}
	if !taskSteerer(ws, v, t, link.Person) {
		return false, errNotSteerer
	}
	seat := link.seat(ws.ID)
	d.mu.Lock()
	a := h.agentOfLocked(seat)
	going := a.state.State == api.AgentWorking && a.state.Turn == link.Turn && a.steers != nil
	d.mu.Unlock()
	if !going {
		return false, nil
	}
	me := factory.NormalizeHandle(v.Handle)
	h.addAgentEntry(seat, api.AgentEntry{Kind: api.AgentEntryPerson, By: me, Text: text, Turn: link.Turn})
	words := "About the task “" + strings.TrimSpace(t.Title) + "”, " + me + " says: " + text
	d.mu.Lock()
	sent := false
	if a := h.agentOfLocked(seat); a.steers != nil && a.state.Turn == link.Turn {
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
// those who may read that conversation.
func (h *Handler) chatWorkForViewer(r *http.Request, body api.TaskWorkEvent) bool {
	ws, found, err := h.config.Store.Workstream(body.ID)
	if err != nil || !found {
		return false
	}
	v, err := h.wsViewer(r)
	if err != nil {
		return false
	}
	return h.chatReadable(ws, v, body.Chat.Person, body.Chat.Chat)
}
