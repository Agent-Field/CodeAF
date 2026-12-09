package serve

import (
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── A PAGE'S FORMAT ────────────────────────────────────────────────────────
//
// An older build's editor deletes the blocks and marks its schema does not
// know (a table, a callout, bold) the moment it opens a page that holds them,
// and its Yjs binding sends that deletion to everyone. So every organization
// page carries a format (api.FeatureOrgPageFormat), the newest editor schema
// its live document may hold:
//
//   - IT ONLY RISES. Every page starts at factory.PageFormatFirst; a client
//     whose editor is about to write what an older one cannot read raises it
//     first (POST .../pages/{pid}/format, edit). A format at or below the
//     page's changes nothing, and one this server does not know is refused.
//     A patch of the workstream's pages never moves it.
//   - A WRITER SAYS WHAT IT KNOWS. Each update and snapshot of the page's
//     document, and each save and restore of a version, declares the format
//     the writer's editor knows (absent is the first). Below the page's, the
//     write is refused 403 with reason page_format, so nothing an older
//     editor stripped ever reaches anyone. A read declared below it answers
//     can_edit false, which an older desk already obeys by staying
//     read-only. Reading and following are never refused for it.
//
// The check rides in the document store's transaction (docSendUpdate), and a
// raise commits before the raiser writes anything rich, so an update made
// after an older editor saw the rich content always meets the new format.

// errPageFormat is a write declared below the page's format.
var errPageFormat = errors.New(api.PageFormatRefusal)

// refusePageFormat writes the refusal of a write below the page's format.
func (h *Handler) refusePageFormat(w http.ResponseWriter) {
	h.refuse(w, http.StatusForbidden, api.PageFormatRefusal, api.DocReasonPageFormat, "", nil, "")
}

// belowPageFormat writes the refusal and is true when declared (0 is the
// first) is older than page's format, or not a format at all.
func (h *Handler) belowPageFormat(w http.ResponseWriter, page factory.WorkstreamPage, declared int) bool {
	if declared < 0 {
		h.fail(w, http.StatusUnprocessableEntity, "format is the page format your editor knows, a whole number from 1")
		return true
	}
	if factory.DeclaredPageFormat(declared) < factory.PageFormatOf(page) {
		h.refusePageFormat(w)
		return true
	}
	return false
}

// pagesWire is pages as a reader gets them: each with its format, never 0.
func pagesWire(pages []factory.WorkstreamPage) []factory.WorkstreamPage {
	out := slices.Clone(nonNil(pages))
	for i := range out {
		out[i].Format = factory.PageFormatOf(out[i])
	}
	return out
}

// pageDocFormat is the format of the page a ws document is; the first when
// the page cannot be found (the access check answers that).
func (h *Handler) pageDocFormat(d docRef) (int, error) {
	ws, ok, err := h.config.Store.Workstream(d.parent)
	if err != nil || !ok {
		return factory.PageFormatFirst, err
	}
	if at := slices.IndexFunc(ws.Pages, func(p factory.WorkstreamPage) bool { return p.ID == d.child }); at >= 0 {
		return factory.PageFormatOf(ws.Pages[at]), nil
	}
	return factory.PageFormatFirst, nil
}

// raisePageFormat raises one page's format and answers it as it is after the
// call.
func (h *Handler) raisePageFormat(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.writablePart(w, r)
	if !ok {
		return
	}
	page, ok := h.pageIn(w, r, ws)
	if !ok {
		return
	}
	var body api.PageFormatSet
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.Format < factory.PageFormatFirst || body.Format > factory.PageFormatNewest {
		h.fail(w, http.StatusUnprocessableEntity, "format is "+strconv.Itoa(factory.PageFormatFirst)+" to "+strconv.Itoa(factory.PageFormatNewest)+": this server knows no other page format")
		return
	}
	now := h.clock().UTC()
	after, raised := factory.PageFormatOf(page), false
	_, saved, err := h.editPart(ws.ID, v, func(cur *factory.OrgWorkstream, _ factory.OrgWorkstreams) (bool, error) {
		at := slices.IndexFunc(cur.Pages, func(p factory.WorkstreamPage) bool { return p.ID == page.ID })
		if at < 0 {
			return false, errPageGone
		}
		after = factory.PageFormatOf(cur.Pages[at])
		if body.Format <= after {
			return false, nil
		}
		cur.Pages[at].Format, after, raised = body.Format, body.Format, true
		cur.UpdatedAt = now
		return true, nil
	})
	if h.partRefused(w, err) {
		return
	}
	if raised {
		h.recordWorkstream(r, ws.ID, "raised page format", page.ID+" to "+strconv.Itoa(after))
		h.publishWorkstreamPart(saved, api.PartPage, page.ID, h.orgActor(r), page.Rev, false)
	}
	h.write(w, http.StatusOK, api.PageFormat{WorkstreamID: ws.ID, PageID: page.ID, Format: after})
}
