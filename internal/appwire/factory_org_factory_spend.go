package appwire

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── THE ORGANIZATION'S FACTORY LEDGER ─────────────────────────────────────
//
//	factory.org_factory_spend      {connection, by?, window?} -> FactorySpend     GET /v1/factory/spend?by=&window=
//	factory.org_factory_spend_job  {connection, job}          -> FactoryJobSpend  GET /v1/factory/spend/jobs/{job}
//	factory.org_factory_spend_top  {connection, window?}      -> FactoryTopSpend  GET /v1/factory/spend/top?window=
//
// Factory model spend, kept apart from chat and My space spend
// (docs/design/factory-metering-wire.md). The reads go with the signed-in
// person's own organization access, so who sees what stays the server's rule:
// the operator and administrators read every job (scope "all"), anyone else
// only the jobs they started (scope "mine"). Someone else's job answers the
// server's 404 "That job has no Factory spend.", the same as a job with none.

// FeatureOrgFactorySpend is the hello word for the three ledger reads. An
// organization's server says the same word in GET /v1/features where its
// Factory model door is on (api/org_features.go), so a window offers the
// ledger on a connection only when both say it: a server without the door
// answers these routes 404.
const FeatureOrgFactorySpend = api.FeatureOrgFactorySpend

type orgFactorySpendParams struct {
	OrgConn
	By     string `json:"by,omitempty"`
	Window string `json:"window,omitempty"`
}

type orgFactorySpendJobParams struct {
	OrgConn
	Job int `json:"job"`
}

type orgFactorySpendTopParams struct {
	OrgConn
	Window string `json:"window,omitempty"`
}

func factorySpendWindow(w string) (string, error) {
	switch w {
	case "":
		return api.FactoryWindowMonth, nil
	case api.FactoryWindowMonth, api.FactoryWindow30d:
		return w, nil
	}
	return "", Errorf(CodeBadParams, "window is month or 30d")
}

// withFactoryOrgSpendFeature asks the question factoryOrgOf answers (an
// engine that is both an organization door and a Factory) without building its
// refusal: the hello is made for every connection, and an engine that is not
// an organization's would pay two allocations for an error it throws away,
// which is what the hello allocation law counts.
func withFactoryOrgSpendFeature(hello Hello, e Engine) Hello {
	_, org := e.(FactoryOrg)
	_, factory := e.(Factory)
	if org && factory {
		hello = withFeature(hello, FeatureOrgFactorySpend)
	}
	return hello
}

func init() {
	methods["factory.org_factory_spend"] = filled(orgMethod[orgFactorySpendParams, api.FactorySpend]("factory.org_factory_spend",
		func(p orgFactorySpendParams) (OrgRequest, error) {
			by := p.By
			switch by {
			case "":
				by = "job"
			case "job", "repo", "person", "team":
			default:
				return OrgRequest{}, Errorf(CodeBadParams, "by is job, repo, person or team")
			}
			window, err := factorySpendWindow(p.Window)
			if err != nil {
				return OrgRequest{}, err
			}
			q := url.Values{"by": {by}, "window": {window}}
			return OrgRequest{Method: http.MethodGet, Path: api.FactorySpendPath + "?" + q.Encode()}, nil
		}), func(s *api.FactorySpend) { s.Rows = nonNil(s.Rows) })
	methods["factory.org_factory_spend_job"] = filled(orgMethod[orgFactorySpendJobParams, api.FactoryJobSpend]("factory.org_factory_spend_job",
		func(p orgFactorySpendJobParams) (OrgRequest, error) {
			if p.Job <= 0 {
				return OrgRequest{}, Errorf(CodeBadParams, "job is a job number")
			}
			return OrgRequest{Method: http.MethodGet, Path: api.FactorySpendPath + "/jobs/" + strconv.Itoa(p.Job)}, nil
		}), func(j *api.FactoryJobSpend) { j.Calls = nonNil(j.Calls) })
	methods["factory.org_factory_spend_top"] = filled(orgMethod[orgFactorySpendTopParams, api.FactoryTopSpend]("factory.org_factory_spend_top",
		func(p orgFactorySpendTopParams) (OrgRequest, error) {
			window, err := factorySpendWindow(p.Window)
			if err != nil {
				return OrgRequest{}, err
			}
			return OrgRequest{Method: http.MethodGet, Path: api.FactorySpendPath + "/top?window=" + window}, nil
		}), func(t *api.FactoryTopSpend) {
		t.Jobs, t.Repos, t.People, t.Teams = nonNil(t.Jobs), nonNil(t.Repos), nonNil(t.People), nonNil(t.Teams)
	})
}
