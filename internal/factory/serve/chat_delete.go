package serve

import (
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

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
		// Remove from enumeration before removing grants. Restore on commit
		// failure. The folder is held under its own id, so a start after a
		// crash puts back a chat still registered and removes one that is
		// not (sweepChatDeletions).
		staging, err := os.MkdirTemp(filepath.Dir(dir), chatDeletingPrefix)
		if err != nil {
			return err
		}
		defer os.Remove(staging)
		held := filepath.Join(staging, chat)
		if err := os.Rename(dir, held); err != nil {
			return err
		}
		if err := move.DeleteChat(chat); err != nil {
			return errors.Join(err, os.Rename(held, dir))
		}
		delete(h.agentDesk.agents, seat)
		// THE CHAT IS DELETED ONCE ITS REGISTRATION IS: a folder left behind
		// is out of every listing and is removed at the next start, so it
		// never turns a done deletion into an error the person retries.
		if err := removeChatFolder(held); err != nil {
			slog.Warn("a deleted chat's folder is removed at the next start", "chat", chat, "error", err)
		}
		return nil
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

// chatDeletingPrefix names the folder a chat is held in while it is deleted.
const chatDeletingPrefix = ".deleting-"

// removeChatFolder removes a deleted chat's held folder; a test swaps it.
var removeChatFolder = os.RemoveAll

// sweepChatDeletions settles the deletions a stop cut short. A chat held for
// deletion whose registration was never removed goes back to its folder, so
// it is listed and reachable again; one whose registration was removed is
// removed. Anything else in a holding folder is left where it is.
func (h *Handler) sweepChatDeletions() {
	st := h.config.Store
	if st == nil {
		return
	}
	root := filepath.Join(st.Root(), agentDirName)
	folders, err := os.ReadDir(root)
	if err != nil {
		if !os.IsNotExist(err) {
			slog.Error("could not read chat folders to settle deletions", "error", err)
		}
		return
	}
	for _, ws := range folders {
		if !ws.IsDir() || !safeWorkstreamFolder(ws.Name()) {
			continue
		}
		people, err := os.ReadDir(filepath.Join(root, ws.Name(), "people"))
		if err != nil {
			continue
		}
		for _, person := range people {
			if !person.IsDir() {
				continue
			}
			chats := h.chatsDir(ws.Name(), person.Name())
			entries, err := os.ReadDir(chats)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.IsDir() && strings.HasPrefix(e.Name(), chatDeletingPrefix) {
					h.settleChatDeletion(chats, filepath.Join(chats, e.Name()))
				}
			}
		}
	}
}

// settleChatDeletion settles one holding folder in chats, under the same
// writer lock a deletion holds.
func (h *Handler) settleChatDeletion(chats, staging string) {
	err := h.config.Store.WithResourceMove(func(store.ResourceMove) error {
		held, err := os.ReadDir(staging)
		if err != nil {
			return err
		}
		for _, e := range held {
			id := e.Name()
			if !e.IsDir() || !chatIDPattern.MatchString(id) {
				slog.Warn("left an unknown folder where a chat was being deleted", "folder", filepath.Join(staging, id))
				continue
			}
			_, registered, err := h.config.Store.Resource(chatKind, id)
			if err != nil {
				return err
			}
			from, to := filepath.Join(staging, id), filepath.Join(chats, id)
			switch _, statErr := os.Stat(to); {
			case !registered:
				if err := removeChatFolder(from); err != nil {
					return err
				}
				slog.Info("finished deleting a chat", "chat", id)
			case os.IsNotExist(statErr):
				if err := os.Rename(from, to); err != nil {
					return err
				}
				slog.Warn("put back a chat whose deletion was cut short", "chat", id)
			default:
				slog.Warn("left a chat held for deletion: its folder is back already", "chat", id)
			}
		}
		_ = os.Remove(staging)
		return nil
	})
	if err != nil {
		slog.Error("could not settle a chat deletion", "folder", staging, "error", err)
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
