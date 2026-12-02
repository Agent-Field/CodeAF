package appwire

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FeatureOrgLibraryLearning names an engine that serves
// org.library.learning and org.library.learning.set: whether the
// organization's Library learns, and from what. Off until the operator opts
// in; every learned page waits for review.
const FeatureOrgLibraryLearning = "org.library.learning"

type orgLibraryLearningSet struct {
	OrgConn
	api.OrgLearningSet
}

const orgLibraryLearningPath = "/v1/library/learning"

func init() {
	methods[FeatureOrgLibraryLearning] = orgMethod[OrgConn, api.OrgLearning](FeatureOrgLibraryLearning, func(OrgConn) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodGet, Path: orgLibraryLearningPath}, nil
	})
	const set = "org.library.learning.set"
	methods[set] = orgMethod[orgLibraryLearningSet, api.OrgLearning](set, func(p orgLibraryLearningSet) (OrgRequest, error) {
		if p.Sources == nil {
			p.Sources = []string{}
		}
		return OrgRequest{Method: http.MethodPut, Path: orgLibraryLearningPath, Body: p.OrgLearningSet}, nil
	})
}
