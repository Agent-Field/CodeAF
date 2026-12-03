package appwire

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const FeatureTaskFollows = "task_follows"
const FeatureFollowSummary = "follow_summary"
const FeatureFollowSummaryDraft = "follow_summary_draft"

// FeatureFollowFacts says follows carry followed_at and that a followed page
// or document's unseen versions name who saved them (by).
const FeatureFollowFacts = "follow_facts"

// FeatureFollowChangeActor advertises by/subject/reason on page-version
// follow changes and activity[] on a followed project's changes.
const FeatureFollowChangeActor = "follow_change_actor"

type followsListParams struct {
	OrgConn
	WS string `json:"ws"`
}

type followObjectParams struct {
	followsListParams
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

func (p followObjectParams) path() (string, error) {
	base, err := orgWorkstreamPath(p.WS)
	if err != nil {
		return "", err
	}
	switch p.Kind {
	case "task", "project", "page", "document":
	default:
		return "", Errorf(CodeBadParams, "kind must be task, project, page or document")
	}
	id, err := orgSegment("id", p.ID)
	return base + "/follows/" + p.Kind + "/" + url.PathEscape(id), err
}

func init() {
	const list = "follows.list"
	methods[list] = orgMethod[followsListParams, api.Follows](list, func(p followsListParams) (OrgRequest, error) {
		base, err := orgWorkstreamPath(p.WS)
		return OrgRequest{Method: http.MethodGet, Path: base + "/follows"}, err
	})
	const set = "follows.set"
	type setParams struct {
		followObjectParams
		api.ObjectFollowSet
		Rev *int `json:"rev"`
	}
	methods[set] = orgMethod[setParams, api.Follow](set, func(p setParams) (OrgRequest, error) {
		path, err := p.path()
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Rev == nil || p.On == nil {
			return OrgRequest{}, Errorf(CodeBadParams, "rev and on are required")
		}
		rev, err := orgRev(*p.Rev, true)
		var body any = p.ObjectFollowSet
		if p.Kind == "task" {
			if p.Seen || p.SeenPosition != nil {
				return OrgRequest{}, Errorf(CodeBadParams, "open the task thread to mark its changes seen")
			}
			body = p.TaskFollow
		}
		return OrgRequest{Method: http.MethodPut, Path: path, Body: body, IfMatch: rev}, err
	})
	const changes = "follows.changes"
	methods[changes] = orgMethod[followObjectParams, json.RawMessage](changes, func(p followObjectParams) (OrgRequest, error) {
		path, err := p.path()
		return OrgRequest{Method: http.MethodGet, Path: path + "/changes"}, err
	})
	type summaryParams struct {
		followObjectParams
		Rev     *int `json:"rev"`
		Version int  `json:"version"`
	}
	request := func(p summaryParams, draft api.FollowSummaryDraft, suffix string, body any) (OrgRequest, error) {
		path, err := p.path()
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Rev == nil {
			return OrgRequest{}, Errorf(CodeBadParams, "rev is required")
		}
		path += suffix
		if p.Kind == "page" || p.Kind == "document" {
			if draft.DraftRevision == nil {
				if p.Version <= 0 {
					return OrgRequest{}, Errorf(CodeBadParams, "version or draft_revision is required for a page or document summary")
				}
				path += "?" + url.Values{"version": {strconv.Itoa(p.Version)}}.Encode()
			} else if p.Version != 0 {
				return OrgRequest{}, Errorf(CodeBadParams, "choose a saved version or a live draft")
			}
		}
		rev, err := orgRev(*p.Rev, true)
		return OrgRequest{Method: http.MethodPost, Path: path, Body: body, IfMatch: rev}, err
	}
	type quoteParams struct {
		summaryParams
		api.FollowSummaryQuoteRequest
	}
	const quote = "follows.summary.quote"
	methods[quote] = orgMethod[quoteParams, api.FollowSummaryQuote](quote, func(p quoteParams) (OrgRequest, error) {
		return request(p.summaryParams, p.FollowSummaryDraft, "/summary/quote", p.FollowSummaryQuoteRequest)
	})
	type getParams struct {
		summaryParams
		api.FollowSummaryGet
	}
	const get = "follows.summary.get"
	methods[get] = orgMethod[getParams, api.FollowSummaryResult](get, func(p getParams) (OrgRequest, error) {
		return request(p.summaryParams, p.FollowSummaryDraft, "/summary", p.FollowSummaryGet)
	})
}
