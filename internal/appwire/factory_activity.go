package appwire

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory"
)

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
