package appwire

import (
	"encoding/json"
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FeatureOrgLibraryReview names an engine that serves org.library.review:
// the operator's accepted / not_right decision on a page the organization's
// Library learned. Until accepted, a learned page reaches only the operator.
const FeatureOrgLibraryReview = "org.library.review"

type orgLibraryReviewParams struct {
	OrgConn
	Page string `json:"page"`
	api.OrgLibraryReview
}

func init() {
	methods[FeatureOrgLibraryReview] = orgMethod[orgLibraryReviewParams, json.RawMessage](FeatureOrgLibraryReview, func(p orgLibraryReviewParams) (OrgRequest, error) {
		path, err := orgLibraryPath(p.Page)
		if err != nil {
			return OrgRequest{}, err
		}
		return OrgRequest{Method: http.MethodPost, Path: path + "/review", Body: p.OrgLibraryReview}, nil
	})
}
