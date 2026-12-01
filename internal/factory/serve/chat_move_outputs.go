package serve

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

type chatOutputMove struct {
	row      store.Resource
	from, to factory.OrgWorkstream
	seat     agentSeat
	dest     agentSeat
	viewer   Viewer
	audience itemAudience
	meta     chatMeta
}

func (h *Handler) ownChatMove(r *http.Request, id, to string) (chatOutputMove, error) {
	var out chatOutputMove
	v, err := h.itemViewer(r)
	if err != nil {
		return out, err
	}
	row, found, err := h.config.Store.Resource(chatKind, id)
	if err != nil {
		return out, err
	}
	if !found || !chatLocationValid(row) || !v.Member || v.Agent != nil || isBotCall(r) {
		return out, chatMoveRefusal{http.StatusNotFound, "chat not found"}
	}
	source, found, err := h.config.Store.Workstream(row.Parent.ID)
	if err != nil {
		return out, err
	}
	item := h.resourceItem(row, source)
	if !found || !can(v, item, acl.VerbView) {
		return out, chatMoveRefusal{http.StatusNotFound, "chat not found"}
	}
	if !mayMoveChat(v, item) || !v.canWrite(source) {
		words := chatMoveOwnerOnlyWords
		if v.acc.rules().Chats.MoveByFor() == acl.MoveByManage {
			words = chatMoveManageWords
		}
		return out, chatMoveRefusal{http.StatusForbidden, words}
	}
	dest, err := h.chatMoveDestination(v, to)
	if err != nil {
		return out, err
	}
	if dest.ID == source.ID {
		return out, chatMoveRefusal{http.StatusConflict, "it is already there"}
	}
	if source.Space || dest.Space || source.ArchivedAt != nil {
		return out, chatMoveRefusal{http.StatusConflict, "Move with Undo requires two active projects."}
	}
	return chatOutputMove{
		row: row, from: source, to: dest, viewer: v, audience: v.acc.audienceOf(item),
		seat: agentSeat{source.ID, row.Owner.ID, id}, dest: agentSeat{dest.ID, row.Owner.ID, id},
	}, nil
}

func (h *Handler) chatMoveRefused(w http.ResponseWriter, err error) bool {
	var refusal chatMoveRefusal
	if errors.As(err, &refusal) {
		h.fail(w, refusal.status, refusal.words)
		return true
	}
	if errors.Is(err, store.ErrTaskStale) || errors.Is(err, store.ErrTaskGone) ||
		errors.Is(err, store.ErrFileGone) || errors.Is(err, store.ErrFileIDTaken) || errors.Is(err, store.ErrFileNoFolder) {
		h.fail(w, http.StatusPreconditionFailed, "A moved output changed. Read the chat and its outputs again.")
		return true
	}
	return h.failed(w, err)
}

func (h *Handler) previewChatOutputs(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.accessViewer(w, r); !ok {
		return
	}
	out := api.ChatMovePreview{}
	err := h.config.Store.WithResourceMove(func(_ store.ResourceMove) error {
		m, err := h.ownChatMove(r, r.PathValue("id"), r.URL.Query().Get("to"))
		if err != nil {
			return err
		}
		_, out, err = h.planChatOutputs(&m)
		return err
	})
	if !h.chatMoveRefused(w, err) {
		h.write(w, http.StatusOK, out)
	}
}

func (h *Handler) planChatOutputs(m *chatOutputMove) (store.ChatMove, api.ChatMovePreview, error) {
	plan := store.ChatMove{Chat: m.row.ID, Actor: m.viewer.Handle, From: m.from.ID, To: m.to.ID}
	var out api.ChatMovePreview
	tasks, err := h.config.Store.WorkstreamTasks(m.from.ID)
	if err != nil {
		return plan, out, err
	}
	destTasks, err := h.config.Store.WorkstreamTasks(m.to.ID)
	if err != nil {
		return plan, out, err
	}
	files, err := h.config.Store.WorkstreamFiles(m.from.ID)
	if err != nil {
		return plan, out, err
	}
	destFiles, err := h.config.Store.WorkstreamFiles(m.to.ID)
	if err != nil {
		return plan, out, err
	}
	out.CanMoveOutputs = true
	taskIDs := map[string]bool{}
	for _, t := range tasks {
		if t.CameFrom.ChatID != m.row.ID {
			continue
		}
		taskIDs[t.ID] = true
		movable, err := h.chatTaskMovable(m.from.ID, t, m.viewer.Handle)
		if err != nil {
			return plan, out, err
		}
		if !movable || slices.ContainsFunc(destTasks, func(row factory.WorkstreamTask) bool { return row.ID == t.ID }) {
			out.CanMoveOutputs = false
			continue
		}
		plan.Tasks = append(plan.Tasks, t)
	}
	if store.CountWorkstreamTasks(destTasks)+len(plan.Tasks) > factory.TasksMost {
		out.CanMoveOutputs = false
	}
	out.CanMoveOutputs = out.CanMoveOutputs && chatMoveKeepsWaits(tasks, taskIDs)
	for _, f := range files {
		if f.DeletedAt != nil || (f.FromChat != m.row.ID && !taskIDs[f.FromTask]) {
			continue
		}
		_, taken := destFiles[f.ID]
		if taken || !chatFileMovable(m.from, m.viewer, f) {
			out.CanMoveOutputs = false
			continue
		}
		plan.Files = append(plan.Files, f)
	}
	slices.SortFunc(plan.Tasks, func(a, b factory.WorkstreamTask) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(plan.Files, func(a, b factory.WorkstreamFile) int { return strings.Compare(a.ID, b.ID) })
	h.agentDesk.mu.Lock()
	meta, found := readChatMeta(h.agentDir(m.seat))
	m.meta = meta
	busy := h.chatMoveBusyLocked(m.seat)
	h.agentDesk.mu.Unlock()
	if !found {
		return plan, out, chatMoveRefusal{http.StatusNotFound, "chat not found"}
	}
	out.CanMoveOutputs = out.CanMoveOutputs && !busy
	data, err := json.Marshal([]any{m.row, m.from.Rev, m.to.Rev, meta, plan})
	if err != nil {
		return plan, out, err
	}
	digest := sha256.Sum256(data)
	out.Rev = hex.EncodeToString(digest[:])
	out.TaskCount, out.FileCount = len(plan.Tasks), len(plan.Files)
	return plan, out, nil
}

func chatMoveKeepsWaits(tasks []factory.WorkstreamTask, moving map[string]bool) bool {
	for _, t := range tasks {
		for _, wait := range t.WaitingOn {
			if moving[t.ID] != moving[wait] {
				return false
			}
		}
	}
	return true
}

func (h *Handler) chatTaskMovable(ws string, t factory.WorkstreamTask, owner string) (bool, error) {
	_, job := factory.IsJobTask(t.ID)
	eligible := !job && t.Owner.Kind == factory.TaskOwnerPerson && t.Owner.ID == owner &&
		(t.DoneBy.Kind == factory.TaskByAfi || t.DoneBy.Kind == factory.TaskByPerson && t.DoneBy.ID == owner) &&
		t.State != factory.TaskRunning && t.Group == nil && t.Ask == nil && len(t.Asks) == 0 &&
		len(t.Results) == 0 && !h.taskTurnRunning(ws, t.ID)
	if !eligible {
		return false, nil
	}
	_, recorded, err := h.config.Store.Resource(store.SessionKind, store.TaskSessionID(ws, t.ID))
	if err != nil || recorded {
		return false, err
	}
	_, leased, err := h.config.Store.TaskRunOf(ws, t.ID)
	return err == nil && !leased, err
}

func chatFileMovable(ws factory.OrgWorkstream, viewer Viewer, file factory.WorkstreamFile) bool {
	return (file.Kind == factory.FileLink || file.Kind == factory.FileUpload) &&
		file.DeletedAt == nil && len(file.UsedBy) == 0 && (viewer.canGovern(ws) || madeBy(file, viewer.Handle))
}

// The caller holds agentDesk.mu.
func (h *Handler) chatMoveBusyLocked(seat agentSeat) bool {
	current := h.agentDesk.agents[seat]
	return current != nil && (current.state.State != api.AgentIdle || !current.runEnded())
}

func (h *Handler) applyChatOutputMove(w http.ResponseWriter, r *http.Request, id string, ask api.ResourceMove) {
	if ask.ExpectedFrom == "" || ask.Rev == "" || (ask.Include != api.MoveChatOnly && ask.Include != api.MoveChatWithOutputs) {
		h.fail(w, http.StatusUnprocessableEntity, "a chat move needs include, expected_from, and the preview rev")
		return
	}
	var m chatOutputMove
	var plan store.ChatMove
	err := h.config.Store.WithResourceMove(func(move store.ResourceMove) error {
		var err error
		m, err = h.ownChatMove(r, id, ask.To)
		if err != nil {
			return err
		}
		if m.from.ID != ask.ExpectedFrom {
			return errChatOutputMoveStale
		}
		var preview api.ChatMovePreview
		plan, preview, err = h.planChatOutputs(&m)
		if err != nil {
			return err
		}
		if preview.Rev != ask.Rev {
			return errChatOutputMoveStale
		}
		if ask.Include == api.MoveChatWithOutputs && !preview.CanMoveOutputs {
			return chatMoveRefusal{http.StatusConflict, "Some of the chat's outputs cannot move to that project."}
		}
		if ask.Include == api.MoveChatOnly {
			plan.Tasks, plan.Files = nil, nil
		}
		plan.Token = rand.Text()
		return h.commitChatOutputs(move, m, plan, false)
	})
	if h.chatMoveRefused(w, err) {
		return
	}
	h.publishChatOutputs(r, m, plan)
	h.write(w, http.StatusOK, api.ChatMoveResult{From: plan.From, To: plan.To, MovedTasks: len(plan.Tasks), MovedFiles: len(plan.Files), UndoToken: plan.Token})
}

var errChatOutputMoveStale = chatMoveRefusal{http.StatusPreconditionFailed, "The chat or its outputs changed. Preview the move again."}

func (h *Handler) commitChatOutputs(move store.ResourceMove, m chatOutputMove, plan store.ChatMove, undo bool) error {
	h.agentDesk.mu.Lock()
	defer h.agentDesk.mu.Unlock()
	if h.chatMoveBusyLocked(m.seat) {
		return chatMoveRefusal{http.StatusConflict, chatMoveBusy}
	}
	meta, found := readChatMeta(h.agentDir(m.seat))
	if !found {
		return chatMoveRefusal{http.StatusNotFound, "chat not found"}
	}
	if !undo && !reflect.DeepEqual(meta, m.meta) {
		return errChatOutputMoveStale
	}
	next := m.row
	next.Parent = workstreamResource(m.to).ref
	from, to := h.agentDir(m.seat), h.agentDir(m.dest)
	renamed := false
	err := move.SaveChatMove(next, plan, undo, h.clock().UTC(), func() error {
		err := renameChatFolder(from, to)
		renamed = err == nil
		return err
	})
	if err != nil {
		if renamed {
			return errors.Join(err, renameChatFolder(to, from))
		}
		return err
	}
	delete(h.agentDesk.agents, m.seat)
	delete(h.agentDesk.agents, m.dest)
	return nil
}

func (h *Handler) undoChatOutputs(w http.ResponseWriter, r *http.Request) {
	v, ok := h.accessViewer(w, r)
	if !ok {
		return
	}
	var ask api.ChatMoveUndo
	if !h.decode(w, r, &ask, false) {
		return
	}
	var m chatOutputMove
	var plan store.ChatMove
	err := h.config.Store.WithResourceMove(func(move store.ResourceMove) error {
		var err error
		plan, err = move.ChatMove(ask.Token)
		if err != nil {
			return err
		}
		if plan.Token == "" || plan.Actor != v.Handle {
			return chatMoveRefusal{http.StatusNotFound, "chat move not found"}
		}
		m, err = h.ownChatMove(r, plan.Chat, plan.From)
		if err != nil {
			return err
		}
		if m.from.ID != plan.To {
			return errChatOutputMoveStale
		}
		if len(plan.Tasks) > 0 {
			tasks, err := h.config.Store.WorkstreamTasks(m.from.ID)
			if err != nil {
				return err
			}
			target, err := h.config.Store.WorkstreamTasks(m.to.ID)
			if err != nil {
				return err
			}
			if store.CountWorkstreamTasks(target)+len(plan.Tasks) > factory.TasksMost {
				return errChatOutputMoveStale
			}
			moving := make(map[string]bool, len(plan.Tasks))
			for _, original := range plan.Tasks {
				moving[original.ID] = true
				current, found := findTask(tasks, original.ID)
				if !found {
					return errChatOutputMoveStale
				}
				movable, err := h.chatTaskMovable(m.from.ID, current, v.Handle)
				if err != nil {
					return err
				}
				if !movable {
					return errChatOutputMoveStale
				}
			}
			if !chatMoveKeepsWaits(tasks, moving) {
				return errChatOutputMoveStale
			}
		}
		if len(plan.Files) > 0 {
			files, err := h.config.Store.WorkstreamFiles(m.from.ID)
			if err != nil {
				return err
			}
			for _, original := range plan.Files {
				file, found := files[original.ID]
				if !found || !chatFileMovable(m.from, m.viewer, file) {
					return errChatOutputMoveStale
				}
			}
		}
		return h.commitChatOutputs(move, m, plan, true)
	})
	if h.chatMoveRefused(w, err) {
		return
	}
	h.publishChatOutputs(r, m, plan)
	h.write(w, http.StatusOK, api.ChatMoveLocations{From: m.from.ID, To: m.to.ID})
}

func (h *Handler) publishChatOutputs(r *http.Request, m chatOutputMove, plan store.ChatMove) {
	next := m.row
	next.Parent = workstreamResource(m.to).ref
	h.publishAccessEvent(next.Resource, m.viewer.Handle, acl.Union(m.audience, h.access().audienceOf(h.resourceItem(next, m.to))))
	h.publishMovedChat(m.from.ID, m.to.ID, m.row.Owner.ID, next.ID)
	h.recordOrg(r, record.ResourceAccessChanged, "moved", orgObjectResource+chatKind+"/"+next.ID, "")
	for _, ws := range []factory.OrgWorkstream{m.from, m.to} {
		if len(plan.Tasks) > 0 {
			h.publishTasks(ws, m.viewer.Handle, plan.Tasks...)
		}
		for _, file := range plan.Files {
			h.publishFileChange(ws, file, m.viewer.Handle, false, false)
		}
	}
}
