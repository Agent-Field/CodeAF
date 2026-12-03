package serve

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestOrgLinkUnfurlRequiresExactSiteConsent(t *testing.T) {
	o := newWSOrg(t)
	path := "/v1/links/unfurl"
	o.do(t, "mia", "POST", path, -1, json.RawMessage(`{"url":"https://example.com/story"}`), 403, nil)
	o.do(t, "mia", "POST", path, -1, json.RawMessage(`{"url":"https://example.com/story","consent_site":"example.org"}`), 403, nil)
}

func TestOrgLinkDismissalRequiresSenderAndCurrentRevision(t *testing.T) {
	o := newWSOrg(t)
	var sent struct{ Message struct{ ID string } }
	o.do(t, "santosh", "POST", "/v1/messages/direct/mia", 0, json.RawMessage(`{"text":"https://example.com/story"}`), 201, &sent)
	mine := "/v1/messages/direct/mia/" + sent.Message.ID + "/unfurl"
	theirs := "/v1/messages/direct/santosh/" + sent.Message.ID + "/unfurl"
	o.do(t, "mia", "DELETE", theirs, 1, nil, 403, nil)
	o.do(t, "abir", "DELETE", theirs, 1, nil, 404, nil)
	o.do(t, "santosh", "DELETE", mine, -1, nil, 428, nil)
	o.do(t, "santosh", "DELETE", mine, 1, nil, 200, nil)
	o.do(t, "santosh", "DELETE", mine, 1, nil, 409, nil)
	var read struct {
		Messages []struct {
			Revision        int
			UnfurlDismissed bool `json:"unfurl_dismissed"`
		}
	}
	o.do(t, "mia", "GET", "/v1/messages/direct/santosh", -1, nil, 200, &read)
	if len(read.Messages) != 1 || !read.Messages[0].UnfurlDismissed || read.Messages[0].Revision != 2 {
		t.Fatalf("recipient read after sender dismissal: %+v", read)
	}
}

type linkPreviewTransport func(*http.Request) (*http.Response, error)

func (f linkPreviewTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestOrgLinkPreviewReturnsTextAndKeepsRedirectsWithinConsent(t *testing.T) {
	u, ok := previewURL("https://docs.example.com/start#anchor")
	if !ok {
		t.Fatal("expected a valid URL")
	}
	for _, crossSite := range []bool{false, true} {
		client := orgLinkClient("docs.example.com")
		var requests []string
		client.Transport = linkPreviewTransport(func(r *http.Request) (*http.Response, error) {
			requests = append(requests, r.URL.String())
			if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Referer") != "" {
				t.Fatal("unexpected private request headers")
			}
			if len(requests) == 1 {
				location := "/story"
				if crossSite {
					location = "https://another.example.com/story"
				}
				return &http.Response{StatusCode: 302, Header: http.Header{"Location": {location}}, Body: http.NoBody}, nil
			}
			return &http.Response{
				StatusCode: 200, Request: r, Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}},
				Body: io.NopCloser(strings.NewReader(`<head><title>Fallback</title><meta property="og:title" content=" Hello &amp; goodbye "><meta name="description" content="A short story."><meta property="og:image" content="https://another.example.com/track"></head>`)),
			}, nil
		})
		got, err := fetchOrgLink(context.Background(), client, u)
		if crossSite {
			if err == nil || len(requests) != 1 {
				t.Fatalf("cross-site redirect issued a request: %v, %v", requests, err)
			}
			continue
		}
		if err != nil || len(requests) != 2 || got.ResolvedURL != "https://docs.example.com/story" ||
			got.Title != "Hello & goodbye" || got.Description != "A short story." || got.ProviderKey != "docs.example.com" {
			t.Fatalf("metadata = %+v, requests = %v, err = %v", got, requests, err)
		}
	}
}

func TestOrgLinkDialTargetsArePublic(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "192.168.1.4", "::ffff:169.254.169.254", "100.64.0.1", "fd00::1234", "2001:db8::1"} {
		if publicOrgLinkIP(netip.MustParseAddr(raw).Unmap()) {
			t.Errorf("nonpublic address %s was allowed", raw)
		}
	}
	for _, raw := range []string{"1.1.1.1", "2606:4700:4700::1111"} {
		if !publicOrgLinkIP(netip.MustParseAddr(raw)) {
			t.Errorf("public address %s was refused", raw)
		}
	}
}

func TestOrgAgentLinkDismissalStaysWithThePrivateMessage(t *testing.T) {
	o := newWSOrg(t)
	ws, _, _, _ := o.orgScene(t)
	line := o.h.addAgentEntry(agentSeat{ws: ws.ID, person: "mia"}, api.AgentEntry{
		Kind: api.AgentEntryPerson, By: "mia", Turn: "turn_fixture", Text: "https://example.com/story",
	})
	agent := "/v1/workstreams/" + ws.ID + "/agent"
	path := agent + "/messages/" + line.Turn + "/unfurl"
	o.do(t, "santosh", "DELETE", path, 0, nil, 404, nil)
	o.do(t, "mia", "DELETE", path, 0, nil, 200, nil)
	o.do(t, "mia", "DELETE", path, 0, nil, 409, nil)
	restartAccessOrg(t, o)
	var read struct {
		Entries []struct {
			Turn            string
			UnfurlDismissed bool `json:"unfurl_dismissed"`
		}
	}
	o.do(t, "mia", "GET", agent, -1, nil, 200, &read)
	if len(read.Entries) != 1 || read.Entries[0].Turn != line.Turn || !read.Entries[0].UnfurlDismissed {
		t.Fatalf("private message preview state = %+v", read)
	}
}

func TestOrgLinkUnfurlRequiresOperatorOptIn(t *testing.T) {
	o := newWSOrg(t)
	const link = "/v1/links/unfurl"
	const settings = "/v1/settings"
	request := json.RawMessage(`{"url":"https://example.com/story","consent_site":"example.com"}`)
	enable := json.RawMessage(`{"external_link_previews":true,"external_link_previews_rev":0}`)
	var view struct {
		Enabled bool `json:"external_link_previews"`
	}

	o.do(t, "mia", "POST", link, -1, request, 403, nil)
	o.do(t, "mia", "PATCH", settings, -1, enable, 403, nil)
	o.do(t, "owner", "PATCH", settings, -1, enable, 200, &view)
	if !view.Enabled {
		t.Fatal("operator opt-in missing from the settings response")
	}
	restartAccessOrg(t, o)
	view.Enabled = false
	o.do(t, "mia", "GET", settings, -1, nil, 200, &view)
	if !view.Enabled {
		t.Fatal("operator opt-in did not survive restart")
	}
	o.do(t, "mia", "POST", link, -1, json.RawMessage(`{"url":"https://example.com/story"}`), 403, nil)
	view.Enabled = false
	o.do(t, "owner", "PATCH", settings, -1, json.RawMessage(`{"external_link_previews":false,"external_link_previews_rev":1}`), 200, &view)
	if view.Enabled {
		t.Fatal("operator opt-out missing from the settings response")
	}
	o.do(t, "mia", "POST", link, -1, request, 403, nil)
}

func TestLinkPolicyRejectsStaleEnableAfterOptOut(t *testing.T) {
	o := newWSOrg(t)
	const path = "/v1/settings"
	o.do(t, "owner", "PATCH", path, -1, json.RawMessage(`{"external_link_previews":true}`), 422, nil)
	o.do(t, "owner", "PATCH", path, -1, json.RawMessage(`{"external_link_previews":true,"external_link_previews_rev":0}`), 200, nil)
	o.do(t, "owner", "PATCH", path, -1, json.RawMessage(`{"external_link_previews":false,"external_link_previews_rev":1}`), 200, nil)
	o.do(t, "owner", "PATCH", path, -1, json.RawMessage(`{"external_link_previews":true,"external_link_previews_rev":0}`), 409, nil)
	o.do(t, "mia", "POST", "/v1/links/unfurl", -1, json.RawMessage(`{"url":"https://example.com","consent_site":"example.com"}`), 403, nil)
}
