package serve

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// Only the owner can erase a named, idle conversation. Shared outputs,
// financial history and the agent definition have independent lifetimes.
func (h *Handler) deleteOwnChat(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	person := h.orgActor(r)
	chat, ok := h.chatOf(w, ws, person, r.PathValue("chat"))
	if !ok {
		return
	}
	if chat == "" || v.Agent != nil || isBotCall(r) || person != v.Handle {
		h.fail(w, 404, errChatNotHere.Error())
		return
	}
	var body struct {
		Confirm bool `json:"confirm"`
	}
	if !h.decode(w, r, &body, false) {
		return
	}
	if !body.Confirm {
		h.fail(w, 422, "Confirm permanent deletion of this chat.")
		return
	}
	seat := agentSeat{ws.ID, person, chat}
	err := h.config.Store.WithResourceMove(func(move store.ResourceMove) error {
		v, err := h.itemViewer(r)
		if err != nil {
			return err
		}
		row, found, err := h.config.Store.Resource(chatKind, chat)
		if err != nil {
			return err
		}
		if !found || !chatLocationValid(row) || row.Parent.ID != ws.ID || row.Owner.ID != person || v.Handle != person || v.Agent != nil {
			return chatMoveRefusal{404, errChatNotHere.Error()}
		}
		current, found, err := h.config.Store.Workstream(ws.ID)
		if err != nil {
			return err
		}
		if !found || current.ArchivedAt != nil || !v.canWrite(current) || !can(v, h.resourceItem(row, current), acl.VerbManage) {
			return chatMoveRefusal{403, "You cannot delete this chat."}
		}
		tasks, err := h.config.Store.WorkstreamTasks(ws.ID)
		if err != nil {
			return err
		}
		for _, task := range tasks {
			if task.DoneBy.ChatID == chat && taskBlocksChatDeletion(task) {
				return chatMoveRefusal{409, "Pause or reassign this chat’s tasks before deleting it."}
			}
		}
		h.agentDesk.mu.Lock()
		defer h.agentDesk.mu.Unlock()
		dir := h.agentDir(seat)
		meta, found := readChatMeta(dir)
		if !found {
			return chatMoveRefusal{404, errChatNotHere.Error()}
		}
		agents, err := h.config.Store.OrgAgents()
		if err != nil {
			return err
		}
		if _, on := alwaysOnChatAgent(agents, person, chat); on || meta.linked() {
			return chatMoveRefusal{409, "This chat is linked to a runner, task or automation. Archive it instead."}
		}
		if a := h.agentDesk.agents[seat]; a != nil && (a.state.State != api.AgentIdle || !a.runEnded()) {
			return chatMoveRefusal{409, chatMoveBusy}
		}
		// Remove from enumeration before removing grants. Restore on commit failure.
		staging, err := os.MkdirTemp(filepath.Dir(dir), ".deleting-")
		if err != nil {
			return err
		}
		defer os.Remove(staging)
		held := filepath.Join(staging, "chat")
		if err := os.Rename(dir, held); err != nil {
			return err
		}
		if err := move.DeleteChat(chat); err != nil {
			return errors.Join(err, os.Rename(held, dir))
		}
		delete(h.agentDesk.agents, seat)
		return os.RemoveAll(held)
	})
	var refusal chatMoveRefusal
	switch {
	case errors.As(err, &refusal):
		h.fail(w, refusal.status, refusal.words)
	case err != nil:
		h.fail(w, 500, "Chat deletion could not be completed. Refresh the chat list.")
	default:
		h.write(w, 200, map[string]bool{"deleted": true})
	}
}

func (m chatMeta) linked() bool {
	return m.RunOn != "" || m.Task != "" || m.Place != ""
}

func taskBlocksChatDeletion(task factory.WorkstreamTask) bool {
	return task.ArchivedAt == "" && (task.State == factory.TaskRunning || task.State == factory.TaskUpNext || task.State == "needs")
}

// Match the mutation's ownership and task checks for the entire list. A
// missing registration or unavailable permission never offers deletion.
func (h *Handler) deletableChats(ws factory.OrgWorkstream, v Viewer) map[string]bool {
	rows, err := h.config.Store.ResourcesIn(chatKind, workstreamResource(ws).ref)
	if err != nil {
		return nil
	}
	tasks, err := h.config.Store.WorkstreamTasks(ws.ID)
	if err != nil {
		return nil
	}
	var own []accessResource
	for _, row := range rows {
		if row.Owner.ID == v.Handle && chatLocationValid(row) {
			own = append(own, h.registeredResource(row, ws))
		}
	}
	v.acc.prefetchResources(own)
	allowed := make(map[string]bool, len(own))
	for _, r := range own {
		allowed[r.ref.ID] = can(v, r.item, acl.VerbManage)
	}
	for _, task := range tasks {
		if taskBlocksChatDeletion(task) {
			delete(allowed, task.DoneBy.ChatID)
		}
	}
	return allowed
}
