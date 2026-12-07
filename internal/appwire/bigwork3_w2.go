package appwire

import (
	"encoding/json"
	"net/http"
	"strconv"
)

// FeatureOrgTeamOrderRuns advertises factory.team_order_runs.
const FeatureOrgTeamOrderRuns = "org_team_order_runs"

// OrgTeamOrderRunsParams names a team and how many runs to read (1 to 100,
// 20 when absent).
type OrgTeamOrderRunsParams struct {
	OrgConn
	Team  string `json:"team"`
	Limit int    `json:"limit,omitempty"`
}

// OrgTeamOrderRuns is the server's api.TeamOrderRuns, passed through.
type OrgTeamOrderRuns = json.RawMessage

func init() {
	// factory.team_order_runs  GET /v1/teams/{id}/order-runs?limit=N
	methods["factory.team_order_runs"] = orgMethod[OrgTeamOrderRunsParams, OrgTeamOrderRuns]("factory.team_order_runs", func(p OrgTeamOrderRunsParams) (OrgRequest, error) {
		path, err := orgTeamPath(p.Team)
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Limit < 0 || p.Limit > 100 {
			return OrgRequest{}, Errorf(CodeBadParams, "limit is 1 to 100")
		}
		path += "/order-runs"
		if p.Limit > 0 {
			path += "?limit=" + strconv.Itoa(p.Limit)
		}
		return OrgRequest{Method: http.MethodGet, Path: path}, nil
	})
}

// Hello words of big-work3 lane w2. Add a line to the hook below for each
// new word, keyed on the interface the engine must implement.
func init() {
	bigWork3Hooks = append(bigWork3Hooks, func(hello Hello, e Engine) Hello {
		if _, ok := e.(FactoryOrg); ok {
			// A standing order's run in a team project reads the team's
			// projects the maker may see (serve/team_work.go).
			hello = withFeature(hello, "order_team_work")
			// A planning quote in a chat made on a model prices and runs
			// on that model (serve/afi_planning.go afiPlanningModel).
			hello = withFeature(hello, "afi_planning_chat_model")
			// The team's standing orders and their newest runs, for its
			// members and the operator (serve/team_order_runs.go).
			hello = withFeature(hello, FeatureOrgTeamOrderRuns)
		}
		if _, ok := e.(Crewer); ok {
			// A crew read says where its closing report goes
			// (crews[].report_to, cmd/codeaf/appcrews.go crewView).
			hello = withFeature(hello, "crew_report_to")
		}
		return hello
	})
}
