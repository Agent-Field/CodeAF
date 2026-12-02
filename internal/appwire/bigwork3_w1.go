package appwire

import (
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

// FeatureOrgSetupFeed advertises factory.org_setup_feed.
const FeatureOrgSetupFeed = "org_setup_feed"

// OrgSetupFeedParams reads who set up what since a time (RFC3339; 30 days
// back when absent).
type OrgSetupFeedParams struct {
	OrgConn
	Since string `json:"since,omitempty"`
}

// OrgSetupFeed is the server's api.OrgSetupFeed, passed through.
type OrgSetupFeed = json.RawMessage

func init() {
	// factory.org_setup_feed  GET /v1/org/setup-feed?since=T
	methods["factory.org_setup_feed"] = orgMethod[OrgSetupFeedParams, OrgSetupFeed]("factory.org_setup_feed", func(p OrgSetupFeedParams) (OrgRequest, error) {
		path := "/v1/org/setup-feed"
		if p.Since != "" {
			if _, err := time.Parse(time.RFC3339Nano, p.Since); err != nil {
				return OrgRequest{}, Errorf(CodeBadParams, "since must be an RFC3339 timestamp")
			}
			path += "?since=" + url.QueryEscape(p.Since)
		}
		return OrgRequest{Method: http.MethodGet, Path: path}, nil
	})
}

// FeatureOrgChatModel says factory.org_workstream_chat_new takes model and
// the chat answers on it.
const FeatureOrgChatModel = "org_chat_model"

// FeatureFactoryRulesAtBudgetLeased says the factory's rule at_budget stop
// also stops jobs on leased runners, not only on the factory's own runner.
const FeatureFactoryRulesAtBudgetLeased = "factory.rules_at_budget_leased"

// FeatureFactoryJobTeamRequest says a job a routing rule sent to a team
// carries team_request {team, ws, task, at}: where the request went.
const FeatureFactoryJobTeamRequest = "factory.job_team_request"

// FeatureFactoryJobTeamRequestName says team_request on queue rows and job
// reads also carries team_name, the team's display name (absent when the team
// is gone).
const FeatureFactoryJobTeamRequestName = "factory.job_team_request_name"

// FeatureOrgSetupFeedOrganization says factory.org_setup_feed answers
// kind organization lines (set up, named, described) and the organization's
// monthly cap as a rule line, and that those changes now reach the record.
const FeatureOrgSetupFeedOrganization = "org_setup_feed_organization"

// Hello words of big-work3 lane w1. Add a line to the hook below for each
// new word, keyed on the interface the engine must implement.
func init() {
	bigWork3Hooks = append(bigWork3Hooks, func(hello Hello, e Engine) Hello {
		if _, ok := e.(FactoryOrg); ok {
			hello = withFeature(hello, FeatureOrgChatModel)
			// Who set up what in the organization (serve/org_setup_feed.go).
			hello = withFeature(hello, FeatureOrgSetupFeed)
			hello = withFeature(hello, FeatureOrgSetupFeedOrganization)
		}
		if _, ok := e.(FactoryRulesKeeper); ok {
			hello = withFeature(hello, FeatureFactoryRulesAtBudgetLeased)
		}
		if _, ok := e.(Factory); ok {
			if _, keeps := e.(FactoryRoutesKeeper); keeps {
				hello = withFeature(hello, FeatureFactoryJobTeamRequest)
				hello = withFeature(hello, FeatureFactoryJobTeamRequestName)
			}
		}
		return hello
	})
}
