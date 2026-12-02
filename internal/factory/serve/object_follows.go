package serve

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

type followObject struct {
	api.Follow
	at, page string
	seenRev  int
}

func (h *Handler) readFollowObject(ws factory.OrgWorkstream, kind, id string) (followObject, error) {
	object := followObject{Follow: api.Follow{Kind: kind, ID: id, ParentID: ws.ID}}
	switch kind {
	case "project":
		if id == ws.ID {
			object.ParentID, object.Rev, object.at = ws.Parent, ws.Rev, ws.UpdatedAt.UTC().Format(time.RFC3339Nano)
			return object, nil
		}
	case "page":
		at := slices.IndexFunc(ws.Pages, func(p factory.WorkstreamPage) bool { return p.ID == id })
		if at >= 0 {
			p := ws.Pages[at]
			object.Rev, object.at, object.page = p.Rev, p.UpdatedAt, p.ID
			if p.Parent != "" {
				object.ParentID = p.Parent
			}
			return object, nil
		}
	case "document":
		files, err := h.config.Store.FollowObjectFiles(ws.ID)
		if err != nil {
			return object, err
		}
		if file, ok := files[id]; ok && file.DeletedAt == nil && file.Kind == factory.FileDocument && file.PageID != "" {
			object.Rev, object.at, object.page = file.Rev, file.ChangedAt.UTC().Format(time.RFC3339Nano), file.PageID
			if file.Folder != "" {
				object.ParentID = file.Folder
			}
			return object, nil
		}
	}
	return object, store.ErrTaskGone
}

func (h *Handler) objectFollowParts(w http.ResponseWriter, r *http.Request) (factory.OrgWorkstream, Viewer, followObject, bool) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok || !h.followViewer(w, r, v) {
		return ws, v, followObject{}, false
	}
	kind, id := r.PathValue("kind"), r.PathValue("tid")
	if kind == "document" {
		if _, err := h.foldFiles(ws); h.fileRefused(w, err) {
			return ws, v, followObject{}, false
		}
	}
	obj, err := h.readFollowObject(ws, kind, id)
	return ws, v, obj, !h.taskRefused(w, err)
}

func (h *Handler) objectFollow(w http.ResponseWriter, r *http.Request) {
	ws, v, obj, ok := h.objectFollowParts(w, r)
	if !ok {
		return
	}
	rev, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	var body api.ObjectFollowSet
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.On == nil {
		h.fail(w, http.StatusUnprocessableEntity, "on is required")
		return
	}
	err := h.config.Store.SetObjectFollow(ws.ID, v.Handle, obj.Kind, obj.ID, rev, *body.On, body.Seen, func() (int, int, error) {
		current, found, err := h.config.Store.Workstream(ws.ID)
		if err != nil {
			return 0, 0, err
		}
		if !found || !v.canSee(current) {
			return 0, 0, store.ErrTaskGone
		}
		obj, err = h.readFollowObject(current, obj.Kind, obj.ID)
		if err != nil {
			return 0, 0, err
		}
		position := obj.Rev
		if obj.page != "" {
			versions, err := h.config.Store.PageVersions(ws.ID, obj.page)
			if err != nil {
				return 0, 0, err
			}
			position = 0
			for _, version := range versions {
				position = max(position, version.Version)
			}
		}
		if body.Seen && obj.page != "" && (body.SeenPosition == nil || *body.SeenPosition != position) {
			return 0, 0, store.ErrTaskStale
		}
		return obj.Rev, position, nil
	})
	if h.taskRefused(w, err) {
		return
	}
	if *body.On {
		if h.failed(w, h.loadObjectFollow(ws.ID, v.Handle, &obj)) {
			return
		}
	}
	h.write(w, http.StatusOK, obj.Follow)
}

func applyObjectFollow(obj *followObject, followed store.ObjectFollow, who string) {
	obj.Following, obj.FollowedRev, obj.ReadPosition = true, &followed.Rev, int64(followed.Position)
	obj.FollowedAt = followed.FollowedAt
	obj.FollowedBy = who
	obj.seenRev = followed.SeenRev
}

func (h *Handler) loadObjectFollow(ws, who string, obj *followObject) error {
	rows, err := h.config.Store.ObjectFollows(ws, who)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.Kind == obj.Kind && row.ID == obj.ID {
			applyObjectFollow(obj, row, who)
			break
		}
	}
	return nil
}

func (h *Handler) objectFollowChanges(w http.ResponseWriter, r *http.Request) {
	ws, v, obj, ok := h.objectFollowParts(w, r)
	if !ok || h.failed(w, h.loadObjectFollow(ws.ID, v.Handle, &obj)) {
		return
	}
	if !obj.Following {
		h.fail(w, http.StatusNotFound, "This object is not followed")
		return
	}
	out := api.FollowObjectChanges{Follow: obj.Follow, CurrentPosition: obj.Rev, Changes: []api.FollowObjectChange{}}
	if obj.Rev > obj.seenRev {
		out.Changes = append(out.Changes, api.FollowObjectChange{Rev: obj.Rev, At: obj.at, Kind: "updated"})
	}
	if obj.page != "" {
		versions, err := h.config.Store.PageVersions(ws.ID, obj.page)
		if h.failed(w, err) {
			return
		}
		out.CurrentPosition = 0
		for _, version := range versions {
			out.CurrentPosition = max(out.CurrentPosition, version.Version)
			if int64(version.Version) > obj.ReadPosition {
				out.Changes = append(out.Changes, api.FollowObjectChange{Rev: obj.Rev, Version: version.Version, At: version.At, Kind: "version",
					By: version.By, Subject: version.Title, Reason: version.Reason})
			}
		}
	}
	if obj.Kind == "project" {
		out.Activity = h.followActivity(r, ws.ID)
	}
	h.write(w, http.StatusOK, out)
}

// followActivity is a project's recorded changes of the last 14 days, newest
// first, through the same viewer filters the activity feed uses.
func (h *Handler) followActivity(r *http.Request, ws string) []api.FollowActivity {
	if h.config.Record == nil {
		return nil
	}
	events, err := h.config.Record.Since(r.Context(), h.clock().Add(-14*24*time.Hour))
	if err != nil {
		return nil
	}
	events = h.recordsForViewer(r, h.orgRecordVisible(r, events))
	var out []api.FollowActivity
	for i := len(events) - 1; i >= 0 && len(out) < api.FollowActivityMost; i-- {
		e := events[i]
		if e.Object != orgObjectWorkstream+ws {
			continue
		}
		out = append(out, api.FollowActivity{At: e.At.UTC().Format(time.RFC3339Nano), By: e.Handle, Verb: e.Verb, Detail: e.Detail})
	}
	return out
}

func (h *Handler) visibleObjectFollows(ws factory.OrgWorkstream, who string) ([]api.Follow, error) {
	rows, err := h.config.Store.ObjectFollows(ws.ID, who)
	if err != nil {
		return nil, err
	}
	out := make([]api.Follow, 0, len(rows))
	for _, row := range rows {
		obj, err := h.readFollowObject(ws, row.Kind, row.ID)
		if errors.Is(err, store.ErrTaskGone) {
			continue
		}
		if err != nil {
			return nil, err
		}
		applyObjectFollow(&obj, row, who)
		out = append(out, obj.Follow)
	}
	return out, nil
}
