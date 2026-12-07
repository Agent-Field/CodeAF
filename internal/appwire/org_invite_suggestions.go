package appwire

import (
	"encoding/json"
	"net/http"
)

// FeatureOrgInviteSuggestions names an engine that serves
// org.invites.suggestions: people from the operator's own Slack member list
// (Afi source "slack_people", read only) who hold no open invite. Operator
// only; nothing is sent until the operator invites.
const FeatureOrgInviteSuggestions = "org.invites.suggestions"

func init() {
	methods[FeatureOrgInviteSuggestions] = orgMethod[OrgConn, json.RawMessage](FeatureOrgInviteSuggestions, func(OrgConn) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodGet, Path: "/v1/invites/suggestions"}, nil
	})
}
