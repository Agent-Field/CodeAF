package appwire

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── A PERSON'S ACTIVITY HISTORY ON AN ORGANIZATION'S SERVER ────────────────
//
// The server writes a notice for each thing that is news to one person (a
// task handed to them, an Ask for them, a comment, a share) and keeps whether
// they have read it, so the history and its read marks are the same on every
// computer they sign in on.
//
//	factory.org_activity         {before?, before_id?}  -> {notices, more}  GET  /v1/profile/activity
//	factory.org_activity_update  {read?, notices?}      -> {}               POST /v1/profile/activity
//
// An engine that serves them says "org_activity" in hello, and a server that
// answers the route lists the same word in GET /v1/features.

// FeatureOrgActivity is the hello word, exactly as the desk reads it.
const FeatureOrgActivity = api.FeatureOrgActivity

func withFactoryOrgActivityFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryOrg); ok {
		hello = withFeature(hello, FeatureOrgActivity)
	}
	return hello
}

type activityReadParams struct {
	OrgConn
	Before   int64  `json:"before,omitempty"`
	BeforeID string `json:"before_id,omitempty"`
}

type activityUpdateParams struct {
	OrgConn
	factory.ActivityUpdate
}

func init() {
	methods["factory.org_activity"] = orgMethod[activityReadParams, factory.ActivityFeed]("factory.org_activity", func(p activityReadParams) (OrgRequest, error) {
		path := "/v1/profile/activity"
		if p.BeforeID != "" {
			path += "?" + url.Values{"before": {strconv.FormatInt(p.Before, 10)}, "before_id": {p.BeforeID}}.Encode()
		}
		return OrgRequest{Method: http.MethodGet, Path: path, MaxAnswer: 4 << 20}, nil
	})
	methods["factory.org_activity_update"] = orgMethod[activityUpdateParams, Empty]("factory.org_activity_update", func(p activityUpdateParams) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodPost, Path: "/v1/profile/activity", Body: p.ActivityUpdate}, nil
	})
}
