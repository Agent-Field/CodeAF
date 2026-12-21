package appwire

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── A WORKSTREAM'S PARTS ON AN ORGANIZATION'S SERVER ───────────────────────
//
// Each part of an organization workstream has its own route on its server
// (internal/factory/api/workstream_parts.go), and each route has one method
// here, built the same way as factory_org.go's: checked ids, one escaped path,
// the body the method was given and nothing more, the rev as If-Match. The
// engine keeps nothing; the server decides who may change what.
//
// A page's BODY is not one of these: it is a live document (factory.org_doc_*).
// These methods keep a page's place, title and kind, and its saved versions.
//
// An engine that serves them says "org_workstream_parts" in hello.

// FeatureOrgWorkstreamParts is the hello word for the methods below.
const FeatureOrgWorkstreamParts = "org_workstream_parts"

// FeatureOrgPageSuggestComment is the hello word for
// factory.org_workstream_page_suggest, a person's suggested edit on a page
// made with the comment verb, and for the author's withdrawal of their own
// suggestion through factory.org_workstream_suggestion_update
// (api.FeatureOrgPageSuggestComment). A client offers both only where hello
// and the server's features say this word; an older server answers the
// route 404.
const FeatureOrgPageSuggestComment = api.FeatureOrgPageSuggestComment

// FeatureOrgPageFormat is the hello word for a page's format
// (api.FeatureOrgPageFormat): factory.org_workstream_page_format raises it,
// format rides on factory.org_doc_read, _send and _snapshot and on a page's
// snapshot and restore, and pages, document reads and versions answer it. An
// engine from before it drops format on the way, and a server from before
// it refuses format on a version's save or restore, so a client sends it
// only where hello and the server's features both say this word.
const FeatureOrgPageFormat = api.FeatureOrgPageFormat

// ── answers ──

// OrgPageVersion is one saved version of a page. BodyMD and State come only
// with factory.org_workstream_page_version and the snapshot and restore
// answers; State is the live document's encoded state.
type OrgPageVersion struct {
	Version      int    `json:"version"`
	At           string `json:"at"`
	By           string `json:"by"`
	Title        string `json:"title"`
	Reason       string `json:"reason"`
	RestoredFrom int    `json:"restored_from,omitempty"`
	// BasedOn is, on a kept version, the version whose words the agent read
	// and changed: Restore merges the change from it onto the live page.
	BasedOn int    `json:"based_on,omitempty"`
	Bytes   int    `json:"bytes"`
	BodyMD  string `json:"body_md,omitempty"`
	State   []byte `json:"state,omitempty"`
	// Kept is a version the page does not hold: the agent's words, kept
	// because the page had a live document to write into, and not restored
	// since. Restoring it applies them. Absent on every version the page held.
	Kept bool `json:"kept,omitempty"`
	// Format is the PAGE's format now (FeatureOrgPageFormat), on the answer
	// to a snapshot, a restore and one version read whole.
	Format int `json:"format,omitempty"`
}

// OrgPageVersions is a page's versions, newest first.
//
// LiveVersion is the version the page holds now (api.PageVersions); a client
// marks that one current, never the highest number. Absent when unknown.
type OrgPageVersions struct {
	Versions    []OrgPageVersion `json:"versions"`
	LiveVersion int              `json:"live_version,omitempty"`
	// Format is the page's format now (FeatureOrgPageFormat).
	Format int `json:"format,omitempty"`
}

// OrgPageFormat is factory.org_workstream_page_format's answer: the page's
// format after the call.
type OrgPageFormat struct {
	WorkstreamID string `json:"workstream_id"`
	PageID       string `json:"page_id"`
	Format       int    `json:"format"`
}

// OrgWorkstreamPlan is a workstream's plan (the desk's own object, or null)
// and its rev, 0 before the first.
type OrgWorkstreamPlan struct {
	Plan      json.RawMessage `json:"plan"`
	Rev       int             `json:"rev"`
	UpdatedAt string          `json:"updated_at,omitempty"`
	UpdatedBy string          `json:"updated_by,omitempty"`
}

// OrgWorkstreamWakes and OrgWorkstreamSuggestions are the lists, each item the
// desk's own object with the server's id, rev, by, at, updated_by and
// updated_at on top.
type OrgWorkstreamWakes struct {
	Wakes []json.RawMessage `json:"wakes"`
}

type OrgWorkstreamSuggestions struct {
	Suggestions []json.RawMessage `json:"suggestions"`
}

// ── params ──

// OrgPageParams names one page of one workstream.
type OrgPageParams struct {
	OrgConn
	ID   string `json:"id"`
	Page string `json:"page"`
}

// OrgPageCreateParams adds a page. Index is its place among all the pages,
// the end when left out.
type OrgPageCreateParams struct {
	OrgConn
	ID         string `json:"id"`
	Title      string `json:"title"`
	Kind       string `json:"kind,omitempty"`
	Parent     string `json:"parent,omitempty"`
	Index      *int   `json:"index,omitempty"`
	ReadByJobs *bool  `json:"read_by_jobs,omitempty"`
}

// OrgPageUpdateParams renames, re-kinds or moves one page, guarded by the
// PAGE's rev. Parent "" moves it to the top.
type OrgPageUpdateParams struct {
	OrgConn
	ID         string  `json:"id"`
	Page       string  `json:"page"`
	Rev        int     `json:"rev"`
	Title      *string `json:"title,omitempty"`
	Kind       *string `json:"kind,omitempty"`
	Parent     *string `json:"parent,omitempty"`
	Index      *int    `json:"index,omitempty"`
	ReadByJobs *bool   `json:"read_by_jobs,omitempty"`
}

// OrgPageVersionParams names one version of one page.
type OrgPageVersionParams struct {
	OrgConn
	ID      string `json:"id"`
	Page    string `json:"page"`
	Version int    `json:"version"`
}

// OrgPageSnapshotParams saves a version of a page: its words, the live
// document's state, and why ("idle" or "manual"). Format is the page format
// the saver's editor knows (FeatureOrgPageFormat), sent only when set.
type OrgPageSnapshotParams struct {
	OrgConn
	ID     string `json:"id"`
	Page   string `json:"page"`
	BodyMD string `json:"body_md"`
	State  []byte `json:"state,omitempty"`
	Reason string `json:"reason"`
	Format int    `json:"format,omitempty"`
}

// OrgPageRestoreParams brings one version of one page back. Format is as on
// a snapshot.
type OrgPageRestoreParams struct {
	OrgPageVersionParams
	Format int `json:"format,omitempty"`
}

// OrgPageFormatParams raises one page's format; the server never lowers it
// and refuses one it does not know.
type OrgPageFormatParams struct {
	OrgConn
	WorkstreamID string `json:"workstream_id"`
	PageID       string `json:"page_id"`
	Format       int    `json:"format"`
}

// OrgPlanSetParams replaces the plan, guarded by the plan's rev (0 for the
// first one).
type OrgPlanSetParams struct {
	OrgConn
	ID   string          `json:"id"`
	Rev  int             `json:"rev"`
	Plan json.RawMessage `json:"plan"`
}

// OrgSuggestionsParams lists a workstream's suggestions, those on one page
// when Page is set.
type OrgSuggestionsParams struct {
	OrgConn
	ID   string `json:"id"`
	Page string `json:"page,omitempty"`
}

// OrgWakeAddParams and OrgSuggestionAddParams add one; the object is the
// desk's own.
type OrgWakeAddParams struct {
	OrgConn
	ID   string          `json:"id"`
	Wake json.RawMessage `json:"wake"`
}

type OrgSuggestionAddParams struct {
	OrgConn
	ID         string          `json:"id"`
	Suggestion json.RawMessage `json:"suggestion"`
}

// OrgPageSuggestEdit is one exact quote of the page's words as the person
// reads them, and the words that would replace them ("" deletes them).
type OrgPageSuggestEdit struct {
	Find    string `json:"find"`
	Replace string `json:"replace"`
	Why     string `json:"why,omitempty"`
}

// OrgPageSuggestParams is a person's suggested edit on one page: why (a note,
// may be left out), the document's rev they read when known, and 1 to 50
// edits.
type OrgPageSuggestParams struct {
	OrgConn
	ID          string               `json:"id"`
	Page        string               `json:"page"`
	Why         string               `json:"why,omitempty"`
	BaseVersion int                  `json:"base_version,omitempty"`
	Edits       []OrgPageSuggestEdit `json:"edits"`
}

// OrgWakeUpdateParams and OrgSuggestionUpdateParams merge into one, one level
// deep (a key sent replaces, null removes), guarded by its rev.
type OrgWakeUpdateParams struct {
	OrgConn
	ID     string          `json:"id"`
	WakeID string          `json:"wake_id"`
	Rev    int             `json:"rev"`
	Wake   json.RawMessage `json:"wake"`
}

type OrgSuggestionUpdateParams struct {
	OrgConn
	ID           string          `json:"id"`
	SuggestionID string          `json:"suggestion_id"`
	Rev          int             `json:"rev"`
	Suggestion   json.RawMessage `json:"suggestion"`
}

// OrgWorkstreamJobParams names one factory job (its number on that server)
// of one workstream.
type OrgWorkstreamJobParams struct {
	OrgConn
	ID  string `json:"id"`
	Job int    `json:"job"`
}

// ── checks ──

func orgPagePath(id, page string) (string, error) {
	base, err := orgWorkstreamPath(id)
	if err != nil {
		return "", err
	}
	page, err = orgSegment("page", page)
	if err != nil {
		return "", err
	}
	return base + "/pages/" + url.PathEscape(page), nil
}

// orgObject refuses anything but one JSON object.
func orgObject(field string, raw json.RawMessage) (json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil || obj == nil {
		return nil, Errorf(CodeBadParams, "%s must be one JSON object", field)
	}
	return raw, nil
}

func orgRev(rev int, first bool) (string, error) {
	if rev < 0 || rev == 0 && !first {
		return "", Errorf(CodeBadParams, "rev is required: the rev it was read at")
	}
	return strconv.Itoa(rev), nil
}

// ── the methods ──

func withFactoryOrgPartsFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryOrg); ok {
		hello = withFeature(hello, FeatureOrgWorkstreamParts)
		hello = withFeature(hello, FeatureOrgPageSuggestComment)
		hello = withFeature(hello, FeatureOrgPageFormat)
		hello = withFeature(hello, api.FeatureOrgPageTaskRead)
	}
	return hello
}

func init() {
	ws := func(w *OrgWorkstream) { w.fill() }
	raw := func(r *json.RawMessage) {}
	versions := func(v *OrgPageVersions) { v.Versions = nonNil(v.Versions) }

	// pages
	methods["factory.org_workstream_page_create"] = filled(orgMethod[OrgPageCreateParams, OrgWorkstream]("factory.org_workstream_page_create", func(p OrgPageCreateParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		if !plainText(strings.TrimSpace(p.Title), 300) && strings.TrimSpace(p.Title) != "" {
			return OrgRequest{}, Errorf(CodeBadParams, "title is one line of at most 300 characters")
		}
		body := api.PageNew{Title: strings.TrimSpace(p.Title), Kind: p.Kind, Parent: p.Parent, Index: p.Index, ReadByJobs: p.ReadByJobs}
		return OrgRequest{Method: http.MethodPost, Path: path + "/pages", Body: body}, nil
	}), ws)
	methods["factory.org_workstream_page_update"] = filled(orgMethod[OrgPageUpdateParams, OrgWorkstream]("factory.org_workstream_page_update", func(p OrgPageUpdateParams) (OrgRequest, error) {
		path, err := orgPagePath(p.ID, p.Page)
		if err != nil {
			return OrgRequest{}, err
		}
		rev, err := orgRev(p.Rev, false)
		if err != nil {
			return OrgRequest{}, err
		}
		body := api.PagePatch{Title: p.Title, Kind: p.Kind, Parent: p.Parent, Index: p.Index, ReadByJobs: p.ReadByJobs}
		return OrgRequest{Method: http.MethodPatch, Path: path, Body: body, IfMatch: rev}, nil
	}), ws)
	methods["factory.org_workstream_page_delete"] = filled(orgMethod[OrgPageParams, OrgWorkstream]("factory.org_workstream_page_delete", func(p OrgPageParams) (OrgRequest, error) {
		path, err := orgPagePath(p.ID, p.Page)
		return OrgRequest{Method: http.MethodDelete, Path: path}, err
	}), ws)

	// versions
	methods["factory.org_workstream_page_versions"] = filled(orgMethod[OrgPageParams, OrgPageVersions]("factory.org_workstream_page_versions", func(p OrgPageParams) (OrgRequest, error) {
		path, err := orgPagePath(p.ID, p.Page)
		return OrgRequest{Method: http.MethodGet, Path: path + "/versions"}, err
	}), versions)
	methods["factory.org_workstream_page_version"] = orgMethod[OrgPageVersionParams, OrgPageVersion]("factory.org_workstream_page_version", func(p OrgPageVersionParams) (OrgRequest, error) {
		path, err := orgPagePath(p.ID, p.Page)
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Version < 1 {
			return OrgRequest{}, Errorf(CodeBadParams, "version is required")
		}
		return OrgRequest{Method: http.MethodGet, Path: path + "/versions/" + strconv.Itoa(p.Version)}, nil
	})
	methods["factory.org_workstream_page_snapshot"] = orgMethod[OrgPageSnapshotParams, OrgPageVersion]("factory.org_workstream_page_snapshot", func(p OrgPageSnapshotParams) (OrgRequest, error) {
		path, err := orgPagePath(p.ID, p.Page)
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Reason != "idle" && p.Reason != "manual" {
			return OrgRequest{}, Errorf(CodeBadParams, `reason must be "idle" or "manual"`)
		}
		if err := orgDocFormat(p.Format); err != nil {
			return OrgRequest{}, err
		}
		body := struct {
			BodyMD string `json:"body_md"`
			State  []byte `json:"state,omitempty"`
			Reason string `json:"reason"`
			Format int    `json:"format,omitempty"`
		}{p.BodyMD, p.State, p.Reason, p.Format}
		return OrgRequest{Method: http.MethodPost, Path: path + "/versions", Body: body}, nil
	})
	methods["factory.org_workstream_page_restore"] = orgMethod[OrgPageRestoreParams, OrgPageVersion]("factory.org_workstream_page_restore", func(p OrgPageRestoreParams) (OrgRequest, error) {
		path, err := orgPagePath(p.ID, p.Page)
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Version < 1 {
			return OrgRequest{}, Errorf(CodeBadParams, "version is required")
		}
		if err := orgDocFormat(p.Format); err != nil {
			return OrgRequest{}, err
		}
		body := struct {
			Version int `json:"version"`
			Format  int `json:"format,omitempty"`
		}{p.Version, p.Format}
		return OrgRequest{Method: http.MethodPost, Path: path + "/restore", Body: body}, nil
	})
	methods["factory.org_workstream_page_format"] = orgMethod[OrgPageFormatParams, OrgPageFormat]("factory.org_workstream_page_format", func(p OrgPageFormatParams) (OrgRequest, error) {
		ws, err := orgSegment("workstream_id", p.WorkstreamID)
		if err != nil {
			return OrgRequest{}, err
		}
		page, err := orgSegment("page_id", p.PageID)
		if err != nil {
			return OrgRequest{}, err
		}
		path := "/v1/workstreams/" + url.PathEscape(ws) + "/pages/" + url.PathEscape(page)
		if p.Format < 1 {
			return OrgRequest{}, Errorf(CodeBadParams, "format is the page format to raise it to, 1 or more")
		}
		return OrgRequest{Method: http.MethodPost, Path: path + "/format", Body: api.PageFormatSet{Format: p.Format}}, nil
	})

	// plan
	methods["factory.org_workstream_plan_get"] = orgMethod[OrgWorkstreamParams, OrgWorkstreamPlan]("factory.org_workstream_plan_get", func(p OrgWorkstreamParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		return OrgRequest{Method: http.MethodGet, Path: path + "/plan"}, err
	})
	methods["factory.org_workstream_plan_set"] = orgMethod[OrgPlanSetParams, OrgWorkstreamPlan]("factory.org_workstream_plan_set", func(p OrgPlanSetParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		rev, err := orgRev(p.Rev, true)
		if err != nil {
			return OrgRequest{}, err
		}
		plan, err := orgObject("plan", p.Plan)
		if err != nil {
			return OrgRequest{}, err
		}
		return OrgRequest{Method: http.MethodPut, Path: path + "/plan", Body: map[string]json.RawMessage{"plan": plan}, IfMatch: rev}, nil
	})

	// wakes and suggestions
	methods["factory.org_workstream_wakes"] = filled(orgMethod[OrgWorkstreamParams, OrgWorkstreamWakes]("factory.org_workstream_wakes", func(p OrgWorkstreamParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		return OrgRequest{Method: http.MethodGet, Path: path + "/wakes"}, err
	}), func(w *OrgWorkstreamWakes) { w.Wakes = nonNil(w.Wakes) })
	methods["factory.org_workstream_wake_add"] = filled(orgMethod[OrgWakeAddParams, json.RawMessage]("factory.org_workstream_wake_add", func(p OrgWakeAddParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		wake, err := orgObject("wake", p.Wake)
		return OrgRequest{Method: http.MethodPost, Path: path + "/wakes", Body: wake}, err
	}), raw)
	methods["factory.org_workstream_wake_update"] = filled(orgMethod[OrgWakeUpdateParams, json.RawMessage]("factory.org_workstream_wake_update", func(p OrgWakeUpdateParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		id, err := orgSegment("wake_id", p.WakeID)
		if err != nil {
			return OrgRequest{}, err
		}
		rev, err := orgRev(p.Rev, false)
		if err != nil {
			return OrgRequest{}, err
		}
		wake, err := orgObject("wake", p.Wake)
		return OrgRequest{Method: http.MethodPatch, Path: path + "/wakes/" + url.PathEscape(id), Body: wake, IfMatch: rev}, err
	}), raw)
	methods["factory.org_workstream_suggestions"] = filled(orgMethod[OrgSuggestionsParams, OrgWorkstreamSuggestions]("factory.org_workstream_suggestions", func(p OrgSuggestionsParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		path += "/suggestions"
		if strings.TrimSpace(p.Page) != "" {
			page, err := orgSegment("page", p.Page)
			if err != nil {
				return OrgRequest{}, err
			}
			path += "?page=" + url.QueryEscape(page)
		}
		return OrgRequest{Method: http.MethodGet, Path: path}, nil
	}), func(s *OrgWorkstreamSuggestions) { s.Suggestions = nonNil(s.Suggestions) })
	methods["factory.org_workstream_suggestion_add"] = filled(orgMethod[OrgSuggestionAddParams, json.RawMessage]("factory.org_workstream_suggestion_add", func(p OrgSuggestionAddParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		s, err := orgObject("suggestion", p.Suggestion)
		return OrgRequest{Method: http.MethodPost, Path: path + "/suggestions", Body: s}, err
	}), raw)
	methods["factory.org_workstream_page_suggest"] = filled(orgMethod[OrgPageSuggestParams, json.RawMessage]("factory.org_workstream_page_suggest", func(p OrgPageSuggestParams) (OrgRequest, error) {
		path, err := orgPagePath(p.ID, p.Page)
		if err != nil {
			return OrgRequest{}, err
		}
		if len(p.Edits) == 0 || len(p.Edits) > api.PageSuggestionEditsMost {
			return OrgRequest{}, Errorf(CodeBadParams, "a suggestion has 1 to %d edits", api.PageSuggestionEditsMost)
		}
		if p.BaseVersion < 0 {
			return OrgRequest{}, Errorf(CodeBadParams, "base_version is the document's rev read, 0 or more")
		}
		edits := make([]api.PageSuggestionEdit, 0, len(p.Edits))
		for _, e := range p.Edits {
			switch {
			case strings.TrimSpace(e.Find) == "" || len(e.Find) > api.PageSuggestionFindMost:
				return OrgRequest{}, Errorf(CodeBadParams, "each edit quotes 1–%d bytes of the page's words in find", api.PageSuggestionFindMost)
			case len(e.Replace) > api.PageSuggestionReplaceMost:
				return OrgRequest{}, Errorf(CodeBadParams, "an edit's replace is at most %d bytes", api.PageSuggestionReplaceMost)
			case e.Find == e.Replace:
				return OrgRequest{}, Errorf(CodeBadParams, "an edit changes nothing when its replace is the same as its find")
			}
			edits = append(edits, api.PageSuggestionEdit{Find: e.Find, Replace: e.Replace, Why: strings.TrimSpace(e.Why)})
		}
		body := api.PageSuggestionNew{Why: strings.TrimSpace(p.Why), BaseVersion: p.BaseVersion, Edits: edits}
		return OrgRequest{Method: http.MethodPost, Path: path + "/suggestions", Body: body}, nil
	}), raw)
	methods["factory.org_workstream_suggestion_update"] = filled(orgMethod[OrgSuggestionUpdateParams, json.RawMessage]("factory.org_workstream_suggestion_update", func(p OrgSuggestionUpdateParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		id, err := orgSegment("suggestion_id", p.SuggestionID)
		if err != nil {
			return OrgRequest{}, err
		}
		rev, err := orgRev(p.Rev, false)
		if err != nil {
			return OrgRequest{}, err
		}
		s, err := orgObject("suggestion", p.Suggestion)
		return OrgRequest{Method: http.MethodPatch, Path: path + "/suggestions/" + url.PathEscape(id), Body: s, IfMatch: rev}, err
	}), raw)

	// jobs and unarchive
	job := func(method string) func(OrgWorkstreamJobParams) (OrgRequest, error) {
		return func(p OrgWorkstreamJobParams) (OrgRequest, error) {
			path, err := orgWorkstreamPath(p.ID)
			if err != nil {
				return OrgRequest{}, err
			}
			if p.Job < 1 {
				return OrgRequest{}, Errorf(CodeBadParams, "job is required: the job's number on that factory")
			}
			return OrgRequest{Method: method, Path: path + "/jobs/" + strconv.Itoa(p.Job)}, nil
		}
	}
	methods["factory.org_workstream_job_add"] = filled(orgMethod[OrgWorkstreamJobParams, OrgWorkstream]("factory.org_workstream_job_add", job(http.MethodPut)), ws)
	methods["factory.org_workstream_job_remove"] = filled(orgMethod[OrgWorkstreamJobParams, OrgWorkstream]("factory.org_workstream_job_remove", job(http.MethodDelete)), ws)
	methods["factory.org_workstream_unarchive"] = filled(orgMethod[OrgWorkstreamParams, OrgWorkstream]("factory.org_workstream_unarchive", func(p OrgWorkstreamParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		return OrgRequest{Method: http.MethodPost, Path: path + "/unarchive"}, err
	}), ws)
	// A project marked done goes back to the stage it had (FeatureOrgWorkstreamReopen).
	methods["factory.org_workstream_reopen"] = filled(orgMethod[OrgWorkstreamParams, OrgWorkstream]("factory.org_workstream_reopen", func(p OrgWorkstreamParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		return OrgRequest{Method: http.MethodPost, Path: path + "/reopen"}, err
	}), ws)
}
