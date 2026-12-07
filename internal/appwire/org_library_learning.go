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

// FeatureOrgLibraryLearningRun names an engine that serves
// org.library.learning.quote and org.library.learning.run: the operator
// prices one learning pass over the admitted inputs, then approves it with a
// dollar cap. Every page the run writes waits for org.library.review.
const FeatureOrgLibraryLearningRun = "org.library.learning.run"

type orgLibraryLearningRun struct {
	OrgConn
	api.OrgLearningRunStart
}

func init() {
	const quote = "org.library.learning.quote"
	methods[quote] = orgMethod[OrgConn, api.OrgLearningQuote](quote, func(OrgConn) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodPost, Path: orgLibraryLearningPath + "/quote", Body: struct{}{}}, nil
	})
	methods[FeatureOrgLibraryLearningRun] = orgMethod[orgLibraryLearningRun, api.OrgLearningRun](FeatureOrgLibraryLearningRun, func(p orgLibraryLearningRun) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodPost, Path: orgLibraryLearningPath + "/run", Body: p.OrgLearningRunStart}, nil
	})
}
