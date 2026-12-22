package api

import "encoding/json"

// ── A WORKSTREAM'S PARTS ON THE WIRE ───────────────────────────────────────
//
// Each part of an organization workstream has its own route, so two people
// changing two different parts never refuse each other. A page's BODY is not
// here: it is a live document (/v1/docs/ws/<id>/page/<pid>), and these routes
// keep a page's place, title and kind, and its saved versions.
//
//	POST   /v1/workstreams/{id}/pages                    PageNew -> Workstream (201)
//	PATCH  /v1/workstreams/{id}/pages/{pid}  If-Match:page rev  PagePatch -> Workstream, 412 stale
//	DELETE /v1/workstreams/{id}/pages/{pid}              -> Workstream; its pages move up to its parent
//	GET    /v1/workstreams/{id}/pages/{pid}/versions     -> PageVersions, newest first, without words
//	POST   /v1/workstreams/{id}/pages/{pid}/versions     PageVersionNew -> PageVersion (201; 200 when unchanged)
//	GET    /v1/workstreams/{id}/pages/{pid}/versions/{v} -> PageVersion with body_md and state
//	POST   /v1/workstreams/{id}/pages/{pid}/restore      PageRestore -> PageVersion, the new version
//	POST   /v1/workstreams/{id}/pages/{pid}/format       PageFormatSet -> PageFormat; edit, never lowers
//	GET    /v1/workstreams/{id}/plan                     -> WorkstreamPlan ({"plan":null,"rev":0} when none)
//	PUT    /v1/workstreams/{id}/plan     If-Match:plan rev (0 for the first)  {"plan":{...}} -> WorkstreamPlan
//	GET    /v1/workstreams/{id}/wakes                    -> {"wakes":[...]}
//	POST   /v1/workstreams/{id}/wakes                    {...} -> the wake (201)
//	PATCH  /v1/workstreams/{id}/wakes/{wid}  If-Match:rev  {...} -> the wake; a shallow merge, null removes a key
//	GET    /v1/workstreams/{id}/suggestions[?page=pid]   -> {"suggestions":[...]}
//	POST   /v1/workstreams/{id}/suggestions              {...} -> the suggestion (201)
//	POST   /v1/workstreams/{id}/pages/{pid}/suggestions  PageSuggestionNew -> the suggestion (201); comment is enough
//	PATCH  /v1/workstreams/{id}/suggestions/{sid}  If-Match:rev  {...} -> the suggestion
//	PUT    /v1/workstreams/{id}/jobs/{job}               -> Workstream; the job leaves any other workstream
//	DELETE /v1/workstreams/{id}/jobs/{job}               -> Workstream
//	POST   /v1/workstreams/{id}/unarchive                -> Workstream
//	POST   /v1/workstreams/{id}/reopen                   -> Workstream; a done one goes back to the stage it had
//	POST   /v1/workstreams/{id}/spend  Idempotency-Key   WorkstreamSpendNew -> WorkstreamSpend
//
// A wake and a suggestion are the desk's own objects: the server keeps them as
// sent and stamps id, rev, by, at, updated_by and updated_at over whatever the
// body said. Every author is the server's: a by in a body is ignored.
//
// Every change publishes workstream.changed with part, part_id, by and rev.

// The parts a workstream.changed event names.
const (
	PartWorkstream  = "workstream"
	PartPage        = "page"
	PartVersions    = "versions"
	PartPlan        = "plan"
	PartWakes       = "wakes"
	PartSuggestions = "suggestions"
	PartJobs        = "jobs"
	PartSpend       = "spend"
)

// PageNew is a page to add. Index is its place among all the pages, the end
// when left out.
type PageNew struct {
	Title      string `json:"title"`
	Kind       string `json:"kind,omitempty"`
	Parent     string `json:"parent,omitempty"`
	Index      *int   `json:"index,omitempty"`
	ReadByJobs *bool  `json:"read_by_jobs,omitempty"`
}

// PagePatch is any subset of a page's place, name and task read setting. Parent "" is the top.
type PagePatch struct {
	Title      *string `json:"title,omitempty"`
	Kind       *string `json:"kind,omitempty"`
	Parent     *string `json:"parent,omitempty"`
	Index      *int    `json:"index,omitempty"`
	ReadByJobs *bool   `json:"read_by_jobs,omitempty"`
}

// ProjectTaskContext is the project documentation shared with tasks.
type ProjectTaskContext struct {
	Pages []TaskContextPage `json:"pages"`
}

type TaskContextPage struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Markdown string `json:"markdown"`
}

// PageVersion is one saved version of a page. BodyMD and State come only with
// one version read whole; State is the live document's encoded state.
type PageVersion struct {
	Version      int    `json:"version"`
	At           string `json:"at"`
	By           string `json:"by"`
	Title        string `json:"title"`
	Reason       string `json:"reason" jsonschema:"enum=idle,enum=manual,enum=restore,enum=agent"`
	RestoredFrom int    `json:"restored_from,omitempty"`
	// BasedOn is, on a kept version (Kept), the version of the page whose
	// words the agent read and changed. A client restoring the kept version
	// merges the change from BasedOn to it onto the live page, three ways,
	// rather than replacing the page, so nothing typed since is dropped.
	BasedOn int    `json:"based_on,omitempty"`
	Bytes   int    `json:"bytes"`
	BodyMD  string `json:"body_md,omitempty"`
	State   []byte `json:"state,omitempty"`
	// Kept is a version the page does not hold: the agent's words, kept
	// because the page had a live document to write into, and not restored
	// since. Restoring it applies them. Absent on every version the page held.
	Kept bool `json:"kept,omitempty"`
	// Format is the PAGE's format now, on the answer to a snapshot, a
	// restore and one version read whole ([FeatureOrgPageFormat]).
	Format int `json:"format,omitempty"`
}

// PageVersions is a page's versions, newest first.
//
// LiveVersion is the version the page holds now, the newest one it took
// from its live document or a restore. A client marks that one current,
// NEVER THE HIGHEST NUMBER: a kept version (Kept) can be newer than it.
// Absent when no version the page held is kept.
type PageVersions struct {
	Versions    []PageVersion `json:"versions"`
	LiveVersion int           `json:"live_version,omitempty"`
	// Format is the page's format now.
	Format int `json:"format,omitempty"`
}

// PageVersionNew is a version a client saves: the page's words as markdown,
// the live document's state, and why ("idle" after thirty seconds without a
// change, "manual" when a person asked).
type PageVersionNew struct {
	BodyMD string `json:"body_md"`
	State  []byte `json:"state,omitempty"`
	Reason string `json:"reason"`
	// Format is the page format the saver's editor knows; 0 is 1. Below the
	// page's format the save is refused 403, reason page_format.
	Format int `json:"format,omitempty"`
}

// PageRestore names the version to bring back. Format is as on a save.
type PageRestore struct {
	Version int `json:"version"`
	Format  int `json:"format,omitempty"`
}

// PageFormatSet raises a page's format ([FeatureOrgPageFormat]): it takes
// edit, never lowers it (a format at or below the page's changes nothing),
// and refuses one this server does not know (422).
type PageFormatSet struct {
	Format int `json:"format"`
}

// PageFormat is a page's format after the call.
type PageFormat struct {
	WorkstreamID string `json:"workstream_id"`
	PageID       string `json:"page_id"`
	Format       int    `json:"format"`
}

// PageSuggestionNew is a person's suggested edit on one page, the same kind
// of suggestion the workstream's agent makes with ws_file_suggest
// ([FeatureOrgPageSuggestComment]): each edit is the exact words it changes,
// as the person reads the page, the words that would replace them, and why.
// The comment verb is enough to make one, and the server keeps it with the
// caller as its author. Like a comment's anchor, the words are kept as
// posted and never checked against the page: the page is a live document the
// server never parses, and the client finds them again on every read.
type PageSuggestionNew struct {
	// Why is the note on the whole suggestion; it may be left out.
	Why string `json:"why,omitempty"`
	// BaseVersion is the document's rev the person read, when known.
	BaseVersion int                  `json:"base_version,omitempty"`
	Edits       []PageSuggestionEdit `json:"edits"`
}

// PageSuggestionEdit is one exact quote and the words that would replace it;
// Replace "" deletes the words.
type PageSuggestionEdit struct {
	Find    string `json:"find"`
	Replace string `json:"replace"`
	Why     string `json:"why,omitempty"`
}

// The bounds a person's suggestion is kept within.
const (
	PageSuggestionEditsMost   = 50
	PageSuggestionFindMost    = 4000
	PageSuggestionReplaceMost = 16384
	PageSuggestionWhyMost     = 2000
)

// WorkstreamPlan is a workstream's plan, the desk's object, with its rev.
type WorkstreamPlan struct {
	Plan      json.RawMessage `json:"plan"`
	Rev       int             `json:"rev"`
	UpdatedAt string          `json:"updated_at,omitempty"`
	UpdatedBy string          `json:"updated_by,omitempty"`
}

// WorkstreamPlanPut is PUT /v1/workstreams/{id}/plan's body.
type WorkstreamPlanPut struct {
	Plan json.RawMessage `json:"plan"`
}

// WorkstreamWakes and WorkstreamSuggestions are the lists.
type WorkstreamWakes struct {
	Wakes []json.RawMessage `json:"wakes"`
}

type WorkstreamSuggestions struct {
	Suggestions []json.RawMessage `json:"suggestions"`
}

// WorkstreamSpendNew is one spend posted against a workstream by whoever ran
// the work. The poster is the caller; Job is a factory job on this server and
// Chat the driver's own conversation id.
type WorkstreamSpendNew struct {
	USD  float64 `json:"usd"`
	Job  *int    `json:"job,omitempty"`
	Chat string  `json:"chat,omitempty"`
}

// WorkstreamSpend is what the workstream has spent and may spend.
type WorkstreamSpend struct {
	SpendUSD  float64  `json:"spend_usd"`
	BudgetUSD *float64 `json:"budget_usd"`
}
