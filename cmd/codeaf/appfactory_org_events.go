package main

// ── AN ORGANIZATION'S CHANGES, RELAYED TO THE DESK ─────────────────────────
//
// An organization's server publishes every change to a team or a workstream
// on its event stream (GET /v1/events) as {"kind","id"}, already filtered to
// what the caller may see. This half follows that stream for a connection
// once the connection has answered an organization method, and relays those
// kinds, a canvas's, and a change of access (resource.changed for a chat, a
// file or an agent, org.policy_changed for the organization's policy) as
// factory.org_changed, tagged with the connection and the person who made the
// change, so a window showing that organization reads again instead of
// polling, and retires what it kept of something it may no longer see. Who is on an item now (`presence`) is relayed the
// same way as factory.org_presence.
//
// THE FOLLOWER SPEAKS ONLY WITH THE SIGN-IN IT WAS STARTED WITH. A sign-in
// that changes, ends or is refused ends it before anything more is relayed,
// and the next organization method starts it again with the new one. It also
// ends when the connection is detached or the engine stops. A dropped stream
// is reopened with Last-Event-ID, so the server replays what was missed; when
// it cannot (the id has left its window) it says "changed *", which is relayed
// as each kind with an empty id: read the whole list again.
//
// ONLY THAT GAP IS A RESYNC. The same stream carries the job floor's ticks as
// "changed <job>", and "changed *" whenever more than one job file moved in one
// debounce window (serve/watch.go changedData), which on a busy factory is
// nearly every window. Those say nothing about teams, workstreams or canvases.
// Relayed as resyncs, every open organization window re-read all its lists up
// to ten times a second while jobs ran. The server writes the gap right after
// the replay of a reopened stream, before any tick or keepalive, so only the
// first "changed" of a reopened stream can be one.

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/guard"
)

// appOrgRetryMost is the longest wait between reopening a dropped stream.
const appOrgRetryMost = 30 * time.Second

// appOrgLineMost bounds one line of the stream; the org events are tiny, and
// a line past this is a server this follower stops listening to.
const appOrgLineMost = 1 << 20

// appOrgFollow is one connection's follower and the sign-in it speaks with.
type appOrgFollow struct {
	cancel context.CancelFunc
	token  string
}

// followOrg starts following id's event stream with token unless it is
// already followed with that same sign-in. Nothing starts when the hub has
// nowhere to relay to (a test hub) or is closing.
func (h *appFactoryHub) followOrg(id, token string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || h.orgChanged == nil {
		return
	}
	if f, ok := h.orgFollow[id]; ok {
		if f.token == token {
			return
		}
		f.cancel()
	}
	if h.orgFollow == nil {
		h.orgFollow = map[string]*appOrgFollow{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	f := &appOrgFollow{cancel: cancel, token: token}
	h.orgFollow[id] = f
	guard.Go("app/factory org events", func() { h.followOrgStream(ctx, id, f) })
}

// stopOrgFollowLocked ends id's follower, if any.
func (h *appFactoryHub) stopOrgFollowLocked(id string) {
	// The connection's documents end with it (appfactory_org_docs.go).
	h.stopConnDocsLocked(id)
	if f, ok := h.orgFollow[id]; ok {
		f.cancel()
		delete(h.orgFollow, id)
	}
}

// stopAllOrgFollowLocked ends every follower.
func (h *appFactoryHub) stopAllOrgFollowLocked() {
	for id := range h.orgFollow {
		h.stopOrgFollowLocked(id)
	}
	for key := range h.docFollow {
		h.stopDocFollowLocked(key)
	}
}

// endOrgFollow removes f when it is still id's follower.
func (h *appFactoryHub) endOrgFollow(id string, f *appOrgFollow) {
	h.mu.Lock()
	defer h.mu.Unlock()
	f.cancel()
	if h.orgFollow[id] == f {
		delete(h.orgFollow, id)
	}
}

// stillFollowing is whether f may still relay: its sign-in is still the one
// held for id. A sign-out or a new person's sign-in ends it.
func (h *appFactoryHub) stillFollowing(id string, f *appOrgFollow) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return !h.closed && h.orgFollow[id] == f && h.tokenLocked(id) == f.token
}

func (h *appFactoryHub) followOrgStream(ctx context.Context, id string, f *appOrgFollow) {
	defer h.endOrgFollow(id, f)
	first := h.orgRetry
	if first <= 0 {
		first = time.Second
	}
	wait, last := first, ""
	for ctx.Err() == nil && h.stillFollowing(id, f) {
		row, _, err := h.lookup(id)
		if err != nil {
			return
		}
		opened, refused, next := h.orgStream(ctx, row.URL, id, f, last)
		last = next
		if refused || ctx.Err() != nil {
			return
		}
		if opened {
			wait = first
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		wait = min(wait*2, appOrgRetryMost)
	}
}

// orgStream reads one opening of the stream until it drops. opened is whether
// the server answered 200; refused is an answer short of a server failure,
// which following again would only repeat. next is the last event id seen.
func (h *appFactoryHub) orgStream(ctx context.Context, origin, id string, f *appOrgFollow, last string) (opened, refused bool, next string) {
	next = last
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/v1/events", nil)
	if err != nil {
		return false, true, next
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("User-Agent", "codeaf-app")
	if f.token != "" {
		req.Header.Set("Authorization", "Bearer "+f.token)
	}
	if last != "" {
		req.Header.Set("Last-Event-ID", last)
	}
	// The hub's client gives every request a deadline; a stream has none.
	client := *h.client
	client.Timeout = 0
	resp, err := client.Do(req)
	if err != nil {
		return false, false, next
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, resp.StatusCode < 500, next
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 4096), appOrgLineMost)
	// gap is whether the next "changed" can still be the server saying it could
	// not replay from last; see the note at the top of this file.
	gap := last != ""
	var eventID, kind, data string
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if line != "" {
			if strings.HasPrefix(line, ":") {
				gap = false
				continue
			}
			field, value, _ := strings.Cut(line, ":")
			value = strings.TrimPrefix(value, " ")
			switch field {
			case "id":
				eventID = value
			case "event":
				kind = value
			case "data":
				data = value
			}
			continue
		}
		if eventID != "" {
			next = eventID
		}
		switch {
		case kind == "changed":
			if !gap {
				kind = "" // a job tick: nothing an organization's lists hold
			}
			gap = false
		case kind != "" && eventID != "":
			// A replayed event: the server could replay from last, so no gap
			// follows. (A reopen with nothing to replay still reads its first
			// tick as the gap: one extra resync per reconnect, never a loop.)
			gap = false
		}
		if !h.relayOrg(id, f, kind, data) {
			return true, true, next
		}
		eventID, kind, data = "", "", ""
	}
	return true, false, next
}

// relayOrg emits one frame when it is an organization event, or a resync
// after a gap the server could not replay. It is false when f may no longer
// relay, which ends the follower.
func (h *appFactoryHub) relayOrg(id string, f *appOrgFollow, kind, data string) bool {
	var out []appwire.FactoryOrgChanged
	switch kind {
	case api.EventPresence:
		return h.relayPresence(id, f, data)
	case api.EventAgentEntry, api.EventAgentState:
		return h.relayAgent(id, f, data)
	case api.EventTaskWork:
		return h.relayTaskWork(id, f, data)
	case api.TeamChangedKind, api.EventWorkstreamChanged, api.EventWorkstreamRemoved:
		var body api.WorkstreamEvent
		if json.Unmarshal([]byte(data), &body) != nil || body.ID == "" {
			return true
		}
		out = append(out, appwire.FactoryOrgChanged{Connection: id, Kind: kind, ID: body.ID,
			Part: body.Part, PartID: body.PartID, By: body.By, Rev: body.Rev, Deleted: body.Deleted, Flagged: body.Flagged})
	case api.EventCanvasChanged, api.EventCanvasRemoved:
		var body api.CanvasEvent
		if json.Unmarshal([]byte(data), &body) != nil || body.ID == "" {
			return true
		}
		out = append(out, appwire.FactoryOrgChanged{Connection: id, Kind: kind, ID: body.ID, Seq: body.Seq, By: body.By})
	case api.EventResourceChanged:
		var body api.ResourceChanged
		if json.Unmarshal([]byte(data), &body) != nil || body.ID == "" {
			return true
		}
		out = append(out, appwire.FactoryOrgChanged{Connection: id, Kind: kind, ID: body.ID, Part: body.Kind})
	case api.EventOrgPolicyChanged:
		var body api.OrgPolicyChanged
		if json.Unmarshal([]byte(data), &body) != nil {
			return true
		}
		// Never an empty id: that is a resync, and every open canvas and
		// document would read again for a policy change.
		out = append(out, appwire.FactoryOrgChanged{Connection: id, Kind: kind, ID: appwire.OrgPolicyID, Rev: body.Rev, By: body.By})
	case "changed":
		if data != "*" {
			return true
		}
		out = append(out,
			appwire.FactoryOrgChanged{Connection: id, Kind: api.TeamChangedKind},
			appwire.FactoryOrgChanged{Connection: id, Kind: api.EventWorkstreamChanged},
			appwire.FactoryOrgChanged{Connection: id, Kind: api.EventCanvasChanged})
	default:
		return true
	}
	if !h.stillFollowing(id, f) {
		return false
	}
	for _, e := range out {
		h.orgChanged(e)
	}
	return true
}

// relayPresence emits who is on one organization item now, exactly as the
// server sent it to this sign-in. It is false when f may no longer relay.
func (h *appFactoryHub) relayPresence(id string, f *appOrgFollow, data string) bool {
	var body api.Presence
	if json.Unmarshal([]byte(data), &body) != nil || body.Item.Kind == "" || body.Item.ID == "" {
		return true
	}
	if !h.stillFollowing(id, f) {
		return false
	}
	if h.orgPresence == nil {
		return true
	}
	here := make([]appwire.OrgPresenceHere, 0, len(body.Here))
	for _, p := range body.Here {
		here = append(here, appwire.OrgPresenceHere{Handle: p.Handle, Part: p.Part, Editing: p.Editing})
	}
	h.orgPresence(appwire.FactoryOrgPresence{Connection: id,
		Item: appwire.OrgPresenceItem{Kind: body.Item.Kind, ID: body.Item.ID}, Here: here})
	return true
}

// relayAgent emits one line of a workstream's server agent, or what it is
// doing now, exactly as the server sent it to this sign-in. It is false when f
// may no longer relay.
func (h *appFactoryHub) relayAgent(id string, f *appOrgFollow, data string) bool {
	var body api.AgentEvent
	if json.Unmarshal([]byte(data), &body) != nil || body.ID == "" || (body.Entry == nil && body.AgentState == nil) {
		return true
	}
	if !h.stillFollowing(id, f) {
		return false
	}
	if h.orgAgent == nil {
		return true
	}
	out := appwire.FactoryOrgWorkstreamAgent{Connection: id, ID: body.ID, Chat: body.Chat}
	if e := body.Entry; e != nil {
		out.Entry = orgAgentEntryOf(*e)
	}
	if s := body.AgentState; s != nil {
		out.State = &appwire.OrgAgentState{State: s.State, Turn: s.Turn, For: s.For, Since: s.Since}
	}
	h.orgAgent(out)
	return true
}

// relayTaskWork emits one line of a task's Working conversation, or whether
// its run goes, exactly as the server sent it to this sign-in. It is false
// when f may no longer relay.
func (h *appFactoryHub) relayTaskWork(id string, f *appOrgFollow, data string) bool {
	var body api.TaskWorkEvent
	if json.Unmarshal([]byte(data), &body) != nil || body.ID == "" || body.Task == "" || (body.Entry == nil && body.AgentState == nil) {
		return true
	}
	if !h.stillFollowing(id, f) {
		return false
	}
	if h.orgTaskWork == nil {
		return true
	}
	out := appwire.FactoryOrgTaskWork{Connection: id, ID: body.ID, Task: body.Task}
	if e := body.Entry; e != nil {
		out.Entry = orgAgentEntryOf(*e)
	}
	if s := body.AgentState; s != nil {
		out.State = &appwire.OrgAgentState{State: s.State, Turn: s.Turn, For: s.For, Since: s.Since}
	}
	h.orgTaskWork(out)
	return true
}

// orgAgentEntryOf is one server line as the desk reads it, cards and all.
func orgAgentEntryOf(e api.AgentEntry) *appwire.OrgAgentEntry {
	out := &appwire.OrgAgentEntry{Seq: e.Seq, At: e.At, Kind: e.Kind, By: e.By, Text: e.Text, Tool: e.Tool, Failed: e.Failed, Turn: e.Turn, Took: e.Took, Tasks: e.Tasks, References: e.References, Read: e.Read, AgentStepMeaning: e.AgentStepMeaning}
	if e.Cards != nil {
		out.Cards = &appwire.OrgAgentCards{Group: e.Cards.Group, Tasks: make([]appwire.OrgAgentCard, len(e.Cards.Tasks))}
		for i, c := range e.Cards.Tasks {
			out.Cards.Tasks[i] = appwire.OrgAgentCard(c)
		}
	}
	return out
}
