package serve

import (
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// accessBatchMost is the most entries one batch may carry in each of its
// lists. A People edit or its Undo names a handful.
const accessBatchMost = 100

// writeAccessBatch writes grant adds and removals, and on a workstream or a
// canvas the legacy shares of the subjects it names, in ONE transaction, and
// only while each expectation still holds (api.FeatureOrgAccessBatch). An
// expectation that no longer holds, or a grant to remove that is gone, is
// answered 412 and nothing is written: the caller reads the item again.
//
// Each write is allowed as its own route allows it: an add as add does
// (acl.MayGrant), a removal as remove does (the person who made the grant, or
// someone who may share), a share as the item's shares route does (on a
// workstream who governs it; on a canvas who holds Share, and under "only
// owners share" the owner). The events, records and hand-ons are those
// routes' too.
func (h *Handler) writeAccessBatch(w http.ResponseWriter, r *http.Request) {
	res, v, ok := h.findAccessResourceToManage(w, r)
	if !ok {
		return
	}
	var body api.GrantBatch
	if !h.decode(w, r, &body, false) {
		return
	}
	if len(body.Expect) > accessBatchMost || len(body.Add) > accessBatchMost || len(body.Remove) > accessBatchMost || len(body.Shares) > accessBatchMost {
		h.fail(w, http.StatusUnprocessableEntity, "a batch names at most 100 of each")
		return
	}
	if v.Handle == "" {
		h.fail(w, http.StatusForbidden, "sign in to share this item")
		return
	}
	raw := v.acc.tuplesFor(res.item)
	before := v.acc.policyItem(res.item, raw)
	p, now := v.acc.rules(), v.acc.time()
	workstream, canvas := res.item.Kind == ItemWorkstream, res.item.Kind == ItemCanvas
	shareExpected := slices.ContainsFunc(body.Expect, func(e api.GrantExpect) bool { return e.Share != nil })
	sharesNamed := len(body.Shares) > 0 || shareExpected
	// Only a workstream and a canvas keep legacy shares.
	if sharesNamed && !workstream && !canvas {
		h.fail(w, http.StatusUnprocessableEntity, "a legacy share is changed with this item's own shares route")
		return
	}
	// A canvas's shares as setCanvasShares allows them: Share on the canvas,
	// and under "only owners share" its owner. (Who is signed in is checked
	// above.) The audience before is what the change is announced to.
	var canvasWas factory.OrgCanvas
	var canvasBefore itemAudience
	if canvas && len(body.Shares) > 0 {
		c, found, err := h.config.Store.Canvas(res.item.ID)
		if h.failed(w, err) {
			return
		}
		if !found {
			h.fail(w, http.StatusPreconditionFailed, store.ErrAccessChanged.Error())
			return
		}
		it := h.canvasItem(c)
		if !can(v, it, acl.VerbShare) {
			h.refuse(w, http.StatusForbidden, canvasRefusal(acl.VerbShare), "role", "", nil, "")
			return
		}
		if p.Sharing.Who == acl.OwnerOnly && !v.owns(it) && !v.Solo {
			h.fail(w, http.StatusForbidden, "only the owner can share this canvas")
			return
		}
		canvasWas, canvasBefore = c, v.acc.audienceOf(it)
	}

	adds := make([]acl.Grant, 0, len(body.Add))
	for _, ask := range body.Add {
		g, ok := h.askedGrant(w, v, res, before, ask, store.ErrGrantExpiry.Error())
		if !ok || h.sourceClosedRefusesGrant(w, v, res, raw, g) {
			return
		}
		adds = append(adds, g)
	}
	gone := make([]acl.Grant, 0, len(body.Remove))
	for _, id := range body.Remove {
		if strings.HasPrefix(id, "share:") {
			h.fail(w, http.StatusUnprocessableEntity, "take a legacy share out with shares, not remove")
			return
		}
		at := slices.IndexFunc(raw.Grants, func(g acl.Grant) bool {
			return g.ID == id && g.Resource.Kind == res.item.Kind && g.Resource.ID == res.item.ID && g.Live(now)
		})
		if at < 0 {
			h.fail(w, http.StatusPreconditionFailed, store.ErrAccessChanged.Error())
			return
		}
		if raw.Grants[at].GrantedBy != accessPrincipal(v) && !p.MayShare(v.caller(), before, now) {
			h.fail(w, http.StatusForbidden, "only someone who can share this item or the person who made the grant may remove it")
			return
		}
		gone = append(gone, raw.Grants[at])
	}
	present := []string{}
	exactly := []store.GrantsExactly{}
	canvasShares := []store.ShareExpect{}
	for _, e := range body.Expect {
		subject := accessSubject(e.Subject.Kind, strings.TrimSpace(e.Subject.ID))
		if e.Exact {
			exactly = append(exactly, store.GrantsExactly{Subject: subject, Grants: e.Grants})
		} else {
			present = append(present, e.Grants...)
		}
		if e.Share != nil && !workstream {
			canvasShares = append(canvasShares, store.ShareExpect{Subject: subject, Role: *e.Share})
		}
	}
	sets := make([]api.ShareSet, 0, len(body.Shares))
	for _, s := range body.Shares {
		s.ID = strings.TrimSpace(s.ID)
		switch s.Kind {
		case factory.ShareToPerson:
			s.ID = factory.NormalizeHandle(s.ID)
			if !personHandle.MatchString(s.ID) {
				h.fail(w, http.StatusUnprocessableEntity, "a person is shared with by their handle")
				return
			}
		case factory.ShareToTeam:
			if s.Role != "" && !h.teamKnown(s.ID) {
				h.fail(w, http.StatusUnprocessableEntity, "choose a team in this organization")
				return
			}
		default:
			h.fail(w, http.StatusUnprocessableEntity, `a share's kind must be "person" or "team"`)
			return
		}
		if s.Role != "" && factory.RoleRank(s.Role) == 0 {
			h.fail(w, http.StatusUnprocessableEntity, "a share's role must be one of "+strings.Join(factory.Roles, ", "))
			return
		}
		sets = append(sets, s)
	}

	var parent *Ref
	if res.item.registered {
		parent = &res.item.Parent
	}
	batch := store.AccessBatch{Resource: res.ref, Parent: parent, PolicyRev: p.Rev, Now: h.clock, Present: present, Exactly: exactly, CanvasShares: canvasShares, Add: adds}
	if canvas {
		for _, s := range sets {
			batch.CanvasSets = append(batch.CanvasSets, factory.Share{Kind: s.Kind, ID: s.ID, Role: s.Role})
		}
		batch.CanvasBy = v.Handle
	}
	for _, g := range gone {
		batch.Remove = append(batch.Remove, g.ID)
	}
	var edit func(all factory.OrgWorkstreams) ([]string, error)
	var was factory.OrgWorkstream
	changedShares := false
	if workstream && sharesNamed {
		id := res.item.ID
		edit = func(all factory.OrgWorkstreams) ([]string, error) {
			cur, ok := all[id]
			if !ok {
				return nil, errWorkstreamGone
			}
			for _, e := range body.Expect {
				if e.Share != nil && shareRoleOf(cur.Shares, accessSubject(e.Subject.Kind, e.Subject.ID)) != *e.Share {
					return nil, store.ErrAccessChanged
				}
			}
			if len(sets) == 0 {
				return nil, nil
			}
			if !v.canGovern(cur) {
				return nil, errWorkstreamNoGovern
			}
			if cur.Parent != "" {
				return nil, errChildPeople
			}
			// A share would open a private workstream: it was not private when
			// the batch was worked out.
			if cur.Private {
				return nil, store.ErrAccessChanged
			}
			next := cur
			shares := slices.Clone(cur.Shares)
			for _, s := range sets {
				shares = slices.DeleteFunc(shares, func(x factory.Share) bool { return x.Kind == s.Kind && x.ID == s.ID })
				if s.Role != "" {
					shares = append(shares, factory.Share{Kind: s.Kind, ID: s.ID, Role: s.Role})
				}
			}
			slices.SortFunc(shares, func(a, b factory.Share) int {
				if a.Kind != b.Kind {
					return strings.Compare(b.Kind, a.Kind) // "team" before "person", as the shares route keeps them
				}
				return strings.Compare(a.ID, b.ID)
			})
			next.Shares = withoutOwnerShare(shares, next.Owner)
			if slices.Equal(next.Shares, cur.Shares) {
				return nil, nil
			}
			was, changedShares = cur, true
			next.UpdatedAt = now
			stampPeopleAdded(&next, cur, now, factory.NormalizeHandle(h.orgActor(r)))
			all[id] = next
			return []string{id}, nil
		}
	}
	added, saved, err := h.config.Store.WriteAccessBatch(batch, edit)
	switch {
	case errors.Is(err, store.ErrAccessChanged):
		h.fail(w, http.StatusPreconditionFailed, err.Error())
		return
	case h.workstreamRefused(w, errOnlyWorkstream(err)):
		return
	case h.accessFailed(w, err):
		return
	}
	clearPhase(w)

	if len(added) > 0 || len(gone) > 0 {
		next := slices.Clone(raw.Grants)
		next = slices.DeleteFunc(next, func(g acl.Grant) bool {
			return slices.ContainsFunc(gone, func(x acl.Grant) bool { return x.ID == g.ID })
		})
		raw.Grants = append(next, added...)
		after := v.acc.policyItem(res.item, raw)
		// The record's own verbs: what the batch gave, else what it took away.
		verb := "removed access"
		if len(added) > 0 {
			verb = "shared"
		}
		h.grantChanged(r, res, v, before, after, verb)
		rearm := false
		for _, g := range added {
			h.keepShareActivity(res, v, g, before, after)
			rearm = rearm || g.ExpiresAt != nil
		}
		for _, g := range gone {
			rearm = rearm || g.ExpiresAt != nil
		}
		if err := h.handTasksOnGrantsGone(h.access(), gone, h.orgActor(r)); err != nil {
			slog.Error("could not hand on the open tasks of people a removed grant reached", "error", err)
		}
		if rearm {
			h.scheduleGrantSweep()
		}
	}
	if changedShares {
		id := res.item.ID
		h.recordWorkstream(r, id, "changed sharing", sharesWords(saved[id]))
		audience := acl.Union(v.acc.audienceOf(workstreamItem(was)), h.audienceOf(workstreamItem(saved[id])))
		h.publishWorkstreamAudience(api.EventWorkstreamChanged, h.orgActor(r), id, audience)
		h.publishChildren(r, saved, id)
		h.peopleChanged(r, was, saved[id], saved)
	}
	if canvas && len(sets) > 0 {
		if c, found, err := h.config.Store.Canvas(res.item.ID); err == nil && found && !slices.Equal(c.Shares, canvasWas.Shares) {
			audience := acl.Union(canvasBefore, h.audienceOf(h.canvasItem(c)))
			h.publishCanvasAudience(r.Context(), api.EventCanvasChanged, c.ID, v.Handle, audience)
		}
	}
	out := api.GrantBatchDone{Added: added, Removed: []string{}}
	for _, g := range gone {
		out.Removed = append(out.Removed, g.ID)
	}
	h.write(w, http.StatusOK, out)
}

// errOnlyWorkstream passes on the workstream save's own refusals and nothing
// else, so the access errors are answered by accessFailed.
func errOnlyWorkstream(err error) error {
	switch {
	case errors.Is(err, errWorkstreamGone), errors.Is(err, errWorkstreamNoGovern), errors.Is(err, errChildPeople):
		return err
	}
	return nil
}

// shareRoleOf is subject's legacy share role in shares, "" for none.
func shareRoleOf(shares []factory.Share, subject acl.Subject) string {
	for _, s := range shares {
		if sub := accessSubject(s.Kind, s.ID); sub == subject {
			return s.Role
		}
	}
	return ""
}
