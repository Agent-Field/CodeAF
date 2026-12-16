package serve

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── ASKING FOR ACCESS FROM A SEALED REFERENCE (factory/access_ask.go) ──
//
// A person holding a reference they may not read can ask for access. THE
// ASKER LEARNS NOTHING: every ask is answered 202 {sent: true}, whether the
// item exists, is already theirs to read, or is sealed. The ask is kept for a
// sealed item, a missing id and another person's space alike, so the asker's
// own list (mine) cannot tell them apart; only a real sealed item that is not
// a person's space reaches anyone. Whoever may share that item reads the ask,
// with the item's title, and grants through the grants route. Asking never
// grants anything.

var errAskGone = errors.New("that ask is not open")

func (h *Handler) accessAskRoutes() {
	h.route("/v1/access/asks", map[string]http.HandlerFunc{http.MethodGet: h.listAccessAsks, http.MethodPost: h.addAccessAsk})
	h.route("/v1/access/asks/{ask}", map[string]http.HandlerFunc{http.MethodDelete: h.closeAccessAsk})
}

func (h *Handler) addAccessAsk(w http.ResponseWriter, r *http.Request) {
	v, ok := h.accessViewer(w, r)
	if !ok {
		return
	}
	var body api.AccessAskNew
	if !h.decode(w, r, &body, false) {
		return
	}
	body.Note = strings.TrimSpace(body.Note)
	if body.Kind == "" || body.ID == "" || len(body.Kind) > 64 || len(body.ID) > 256 || utf8.RuneCountInString(body.Note) > api.AccessAskNoteMost {
		h.fail(w, http.StatusUnprocessableEntity, "name the item by kind and id, with a note of at most 500 characters")
		return
	}
	sent := api.AccessAskSent{Sent: true}
	if body.Kind == "space" || v.Handle == "" {
		h.write(w, http.StatusAccepted, sent)
		return
	}
	res, found, err := h.lookupAccessResource(body.Kind, body.ID)
	if h.failed(w, err) {
		return
	}
	if found && !res.space && can(v, res.item, acl.VerbView) {
		h.write(w, http.StatusAccepted, sent)
		return
	}
	now := h.clock().UTC()
	id, err := cell.NewID(now)
	if h.failed(w, err) {
		return
	}
	err = h.config.Store.EditAccessAsks(func(all factory.AccessAsks) error {
		mine := 0
		for key, a := range all {
			if a.By != v.Handle {
				continue
			}
			if a.Kind == body.Kind && a.Resource == body.ID {
				a.Note, a.At = body.Note, now
				all[key] = a
				return nil
			}
			mine++
		}
		if mine >= api.AccessAsksPerPerson {
			return nil
		}
		all["aa_"+id] = factory.AccessAsk{ID: "aa_" + id, Kind: body.Kind, Resource: body.ID, By: v.Handle, Note: body.Note, At: now}
		return nil
	})
	if h.failed(w, err) {
		return
	}
	h.write(w, http.StatusAccepted, sent)
}

// listAccessAsks answers the asks the caller may decide and their own. Their
// own list names only what they sent (kind and id), for a real, missing or
// space id alike, and drops an ask once they can read its item. An ask whose
// item left, is a person's space, or whose asker can now read it reaches no one.
func (h *Handler) listAccessAsks(w http.ResponseWriter, r *http.Request) {
	v, ok := h.accessViewer(w, r)
	if !ok {
		return
	}
	all, err := h.config.Store.AccessAsks()
	if h.failed(w, err) {
		return
	}
	asks := make([]factory.AccessAsk, 0, len(all))
	for _, a := range all {
		asks = append(asks, a)
	}
	slices.SortFunc(asks, func(a, b factory.AccessAsk) int { return b.At.Compare(a.At) })
	nameOf := h.personNames()
	out := api.AccessAskList{ForYou: []api.AccessAskRow{}, Mine: []api.AccessAskMine{}}
	for _, a := range asks {
		res, found, err := h.lookupAccessResource(a.Kind, a.Resource)
		if a.By == v.Handle {
			if err == nil && found && !res.space && can(v, res.item, acl.VerbView) {
				continue
			}
			out.Mine = append(out.Mine, api.AccessAskMine{ID: a.ID, Kind: a.Kind, Resource: a.Resource, At: a.At.UTC().Format(time.RFC3339Nano)})
			continue
		}
		if err != nil || !found || res.space || !can(v, res.item, acl.VerbShare) {
			continue
		}
		if can(h.viewerWith(a.By, v.acc), res.item, acl.VerbView) {
			continue
		}
		at := a.At.UTC().Format(time.RFC3339Nano)
		row := api.AccessAskRow{ID: a.ID, Kind: a.Kind, Resource: a.Resource, Title: res.label, By: a.By, Note: a.Note, At: at}
		if name := nameOf(a.By); name != a.By {
			row.ByName = name
		}
		out.ForYou = append(out.ForYou, row)
	}
	h.write(w, http.StatusOK, out)
}

// closeAccessAsk lets the asker withdraw an ask, and anyone who may share its
// item close it (declined, or granted through the grants route). To anyone
// else the ask does not exist.
func (h *Handler) closeAccessAsk(w http.ResponseWriter, r *http.Request) {
	v, ok := h.accessViewer(w, r)
	if !ok {
		return
	}
	id := r.PathValue("ask")
	err := h.config.Store.EditAccessAsks(func(all factory.AccessAsks) error {
		a, found := all[id]
		if !found {
			return errAskGone
		}
		if a.By != v.Handle {
			res, ok, err := h.lookupAccessResource(a.Kind, a.Resource)
			if err != nil {
				return err
			}
			if !ok || res.space || !can(v, res.item, acl.VerbShare) {
				return errAskGone
			}
		}
		delete(all, id)
		return nil
	})
	if errors.Is(err, errAskGone) {
		h.fail(w, http.StatusNotFound, errAskGone.Error())
		return
	}
	if h.failed(w, err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
