package serve

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/tokens"
)

//	GET /v1/invites/suggestions   the operator: people from their Slack to invite
//
// The operator connects their own Slack member list, read only
// (POST /v1/afi/sources/connect with source "slack_people", user scopes
// users:read and users:read.email). The server reads it with that grant and
// suggests the workspace's people, minus bots, deactivated accounts and
// anyone already holding an open invite. Nothing is sent; the operator
// invites through POST /v1/invites as before.

const orgSlackPeopleSource = "slack_people"

const inviteSuggestionsMost = 200

type inviteSuggestion struct {
	SlackID string `json:"slack_id"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	Title   string `json:"title,omitempty"`
	// MemberNamed says a member already goes by this name, so the person
	// may already be here under another email.
	MemberNamed bool `json:"member_named,omitempty"`
}

type inviteSuggestions struct {
	Connected   bool               `json:"connected"`
	Suggestions []inviteSuggestion `json:"suggestions"`
}

func (h *Handler) inviteSuggestionRoutes() {
	h.read("/v1/invites/suggestions", h.inviteSuggestions)
}

func (h *Handler) inviteSuggestions(w http.ResponseWriter, r *http.Request) {
	if !h.requireOperator(w, r) || !h.requireVerb(w, h.config.TokensPath != "" && h.config.Store != nil) {
		return
	}
	v, err := h.itemViewer(r)
	if h.failed(w, err) {
		return
	}
	out := inviteSuggestions{Suggestions: []inviteSuggestion{}}
	all, err := h.config.Store.AfiViewers()
	if h.failed(w, err) {
		return
	}
	grant := all[v.Handle].Connections[orgSlackPeopleSource]
	if grant.ID == "" {
		h.write(w, http.StatusOK, out)
		return
	}
	out.Connected = true
	token, err := h.afiSourceAccess(r.Context(), v.Handle, orgSlackPeopleSource, grant)
	if err != nil {
		h.fail(w, http.StatusBadGateway, "your Slack member list could not be read; connect it again")
		return
	}
	people, err := h.slackPeople(r.Context(), token)
	if err != nil {
		h.fail(w, http.StatusBadGateway, "your Slack member list could not be read; connect it again")
		return
	}
	invited, names := map[string]bool{}, map[string]bool{}
	rows, err := tokens.Load(h.config.TokensPath)
	if h.failed(w, err) {
		return
	}
	for _, t := range rows {
		if t.Invite != nil && !t.Revoked && t.Invite.Email != "" {
			invited[strings.ToLower(t.Invite.Email)] = true
		}
	}
	if accounts, err := tokens.LoadAccounts(h.config.TokensPath); err == nil {
		for _, a := range accounts.Accounts {
			if a.Name != "" {
				names[strings.ToLower(a.Name)] = true
			}
		}
	}
	for _, p := range people {
		if invited[strings.ToLower(p.Email)] {
			continue
		}
		p.MemberNamed = names[strings.ToLower(p.Name)]
		out.Suggestions = append(out.Suggestions, p)
		if len(out.Suggestions) >= inviteSuggestionsMost {
			break
		}
	}
	slices.SortFunc(out.Suggestions, func(a, b inviteSuggestion) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	h.write(w, http.StatusOK, out)
}

// slackPeople reads the workspace's real people: active, not bots or apps,
// with an email.
func (h *Handler) slackPeople(ctx context.Context, token string) ([]inviteSuggestion, error) {
	var list struct {
		OK      bool `json:"ok"`
		Members []struct {
			ID      string `json:"id"`
			Deleted bool   `json:"deleted"`
			IsBot   bool   `json:"is_bot"`
			IsApp   bool   `json:"is_app_user"`
			Profile struct {
				RealName string `json:"real_name"`
				Email    string `json:"email"`
				Title    string `json:"title"`
			} `json:"profile"`
		} `json:"members"`
	}
	if err := h.afiSourceGET(ctx, "https://slack.com/api/users.list?limit=1000", token, &list); err != nil || !list.OK {
		return nil, errAfiSourceRead
	}
	out := []inviteSuggestion{}
	for _, m := range list.Members {
		if m.Deleted || m.IsBot || m.IsApp || m.ID == "USLACKBOT" || !strings.Contains(m.Profile.Email, "@") {
			continue
		}
		name := strings.TrimSpace(m.Profile.RealName)
		if name == "" {
			name = m.Profile.Email
		}
		out = append(out, inviteSuggestion{SlackID: m.ID, Name: name, Email: strings.ToLower(m.Profile.Email), Title: strings.TrimSpace(m.Profile.Title)})
	}
	return out, nil
}
