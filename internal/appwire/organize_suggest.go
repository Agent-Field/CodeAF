package appwire

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── Afi's proposed moves (W14) ───────────────────────────────────────────
//
//	crews.organize_suggest_quote {connection, source}               -> api.OrganizeSuggestQuote  POST /v1/organize/suggest/quote
//	crews.organize_suggest       {connection, source, quote_id, approved:true} -> api.OrganizeSuggestions POST /v1/organize/suggest
//
// source is the person's own space. The quote prices one pass over its
// unfiled chats and files before anything is spent; the approved call
// answers proposals ({kind: chat|file, id, name, to, to_name, why}) and
// moves nothing. Each is applied by the chat move and file link actions.

// FeatureOrganizeSuggest is the hello word for the two methods.
const FeatureOrganizeSuggest = "organize_suggest"

type organizeSuggestParams struct {
	OrgConn
	api.OrganizeSuggestRequest
}

func init() {
	work2Features = append(work2Features, FeatureOrganizeSuggest)
	const quote, run = "crews.organize_suggest_quote", "crews.organize_suggest"
	methods[quote] = orgMethod[organizeSuggestParams, api.OrganizeSuggestQuote](quote, func(p organizeSuggestParams) (OrgRequest, error) {
		if p.Source == "" {
			return OrgRequest{}, Errorf(CodeBadParams, "source names your space")
		}
		return OrgRequest{Method: http.MethodPost, Path: "/v1/organize/suggest/quote", Body: api.OrganizeSuggestRequest{Source: p.Source}}, nil
	})
	methods[run] = orgMethod[organizeSuggestParams, api.OrganizeSuggestions](run, func(p organizeSuggestParams) (OrgRequest, error) {
		if p.Source == "" || p.QuoteID == "" || !p.Approved {
			return OrgRequest{}, Errorf(CodeBadParams, "source, quote_id and approved:true are required")
		}
		return OrgRequest{Method: http.MethodPost, Path: "/v1/organize/suggest", Body: p.OrganizeSuggestRequest}, nil
	})
}
