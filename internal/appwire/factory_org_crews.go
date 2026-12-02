package appwire

import (
	"encoding/json"
	"net/http"
	"net/url"
)

// ── AN ORGANIZATION'S CREWS (factory/serve org_crews.go) ───────────────────
//
//	factory.org_crews  OrgConn            -> {crews[], agents}  GET /v1/crews
//	factory.org_crew   OrgCrewParams      -> the crew           GET /v1/crews/{crew}
//
// A crew is {id, name, owner, owner_name?, started_by, started_at?,
// last_activity_at?, projects[{id, name}], chat? (its person only), mine?}. The organization's
// server answers only the crews the caller could already know: their own, the
// organization's list, and crews in projects they see. The crew's
// conversation is read through its chat resource with that resource's rules.
//
// An engine that serves them says "org_crews" in hello.

// FeatureOrgCrews is the hello word, exactly as the desk reads it.
const FeatureOrgCrews = "org_crews"

// OrgCrewParams names one crew.
type OrgCrewParams struct {
	OrgConn
	Crew string `json:"crew"`
}

func init() {
	methods["factory.org_crews"] = orgMethod[OrgConn, json.RawMessage]("factory.org_crews", func(OrgConn) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodGet, Path: "/v1/crews"}, nil
	})
	methods["factory.org_crew"] = orgMethod[OrgCrewParams, json.RawMessage]("factory.org_crew", func(p OrgCrewParams) (OrgRequest, error) {
		crew, err := orgSegment("crew", p.Crew)
		if err != nil {
			return OrgRequest{}, err
		}
		return OrgRequest{Method: http.MethodGet, Path: "/v1/crews/" + url.PathEscape(crew)}, nil
	})
}
