package serve

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// The operator's Slack member list suggests real people to invite: bots,
// apps, deactivated accounts and people without an email are left out.
func TestSlackPeopleSuggestsOnlyRealActivePeople(t *testing.T) {
	o, _ := taskOrg(t, "edit")
	o.h.config.AfiSources = AfiSourceConfig{
		Key: strings.Repeat("ab", 32), SlackID: "example", SlackSecret: "fixture-app",
		HTTPClient: &http.Client{Transport: githubTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host != "slack.com" || r.URL.Path != "/api/users.list" || r.Header.Get("Authorization") != "Bearer fixture-private" {
				t.Fatal("wrong Slack read")
			}
			text := `{"ok":true,"members":[
{"id":"U1","profile":{"real_name":"Ana Ruiz","email":"Ana@Example.com","title":"Design"}},
{"id":"U2","is_bot":true,"profile":{"real_name":"Deploy bot","email":"bot@example.com"}},
{"id":"U3","deleted":true,"profile":{"real_name":"Gone","email":"gone@example.com"}},
{"id":"U4","profile":{"real_name":"No Mail"}},
{"id":"USLACKBOT","profile":{"real_name":"Slackbot","email":"x@slack.com"}}]}`
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(text))}, nil
		})},
	}
	cfg, ok := o.h.afiOAuthConfig(orgSlackPeopleSource)
	if !ok || len(cfg.Scopes) != 2 || cfg.Scopes[0] != "users:read" {
		t.Fatalf("slack_people scopes = %v %v", cfg.Scopes, ok)
	}
	if _, err := o.h.saveAfiGrant("santosh", orgSlackPeopleSource, "", 0, &store.AfiSourceToken{Access: "fixture-private"}, cfg.Scopes); err != nil {
		t.Fatal(err)
	}
	people, err := o.h.slackPeople(context.Background(), "fixture-private")
	if err != nil || len(people) != 1 || people[0].Email != "ana@example.com" || people[0].Title != "Design" {
		t.Fatalf("people = %+v %v", people, err)
	}
}
