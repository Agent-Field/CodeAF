package serve

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestAfiSourcesConnectionStartsOnlyWithARegisteredApp(t *testing.T) {
	o, _ := taskOrg(t, "edit")
	body := map[string]string{"space": "org", "source": "mail"}
	o.do(t, "santosh", "POST", "/v1/afi/sources/connect", 0, body, 409, nil)
	o.do(t, "santosh", "DELETE", "/v1/afi/sources/connection", 0, body, 404, nil)
}

func TestAfiSourceGrantRejectsAnotherViewerAndRevokedConnections(t *testing.T) {
	o, _ := taskOrg(t, "edit")
	o.h.config.AfiSources = AfiSourceConfig{
		Key: strings.Repeat("af", 32), GoogleID: "example", GoogleSecret: "fixture-app",
		HTTPClient: &http.Client{Transport: githubTransport(func(r *http.Request) (*http.Response, error) {
			text := ""
			switch r.URL.Host {
			case "oauth2.googleapis.com":
				if r.Method != "POST" || r.ParseForm() != nil || r.Form.Get("code_verifier") == "" {
					t.Fatal("Google exchange lacked PKCE")
				}
				text = `{"access_token":"fixture-private", "refresh_token":"fixture-refresh", "expires_in":3600,"scope":"https://www.googleapis.com/auth/gmail.metadata"}`
			case "gmail.googleapis.com":
				if r.Header.Get("Authorization") != "Bearer fixture-private" {
					t.Fatal("mail request used the wrong viewer grant")
				}
				text = `{"messagesTotal":17,"messagesUnread":4}`
			default:
				t.Fatal("unexpected source host")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(text))}, nil
		})},
	}
	req := map[string]string{"space": "org", "source": "mail"}
	const prefix = "/v1/afi/sources"
	var start factory.AfiConnectStart
	o.do(t, "santosh", "POST", prefix+"/connect", 0, req, 200, &start)
	link, err := url.Parse(start.URL)
	if err != nil || link.Query().Get("code_challenge") == "" {
		t.Fatal("missing OAuth PKCE challenge")
	}
	callback := httptest.NewRecorder()
	o.h.ServeHTTP(callback, httptest.NewRequest("GET", afiOAuthCallbackPath+"?code=fixture-callback&state="+url.QueryEscape(link.Query().Get("state")), nil))
	fields := strings.Fields(callback.Body.String())
	if callback.Code != 200 || len(fields) == 0 {
		t.Fatalf("callback status=%d", callback.Code)
	}
	req["receipt"] = fields[len(fields)-1]
	o.do(t, "abir", "POST", prefix+"/connect/finish", 0, req, 404, nil)
	var conn factory.AfiConnection
	o.do(t, "santosh", "POST", prefix+"/connect/finish", 0, req, 200, &conn)
	delete(req, "receipt")
	req["connection_id"] = conn.ID
	o.do(t, "abir", "DELETE", prefix+"/connection", 0, req, 404, nil)
	o.do(t, "santosh", "DELETE", prefix+"/connection", 0, req, 412, nil)
	watch := map[string]any{"space": "org", "source": "mail", "connection_id": conn.ID, "watch": true}
	o.do(t, "abir", "PUT", prefix+"/configure", 0, watch, 404, nil)
	o.do(t, "santosh", "PUT", prefix+"/configure", 0, watch, 200, nil)
	var snapshot struct {
		Sources []factory.AfiSource `json:"sources"`
	}
	o.do(t, "santosh", "GET", prefix+"/snapshot?space=org", -1, nil, 200, &snapshot)
	if mail := snapshot.Sources[1].Mail; mail == nil || mail.Total != 17 || mail.Unread != 4 {
		t.Fatal("missing mail counts")
	}
	disk, err := os.ReadFile(filepath.Join(o.st.Root(), "afi.json"))
	if err != nil || strings.Contains(string(disk), "fixture-private") || strings.Contains(string(disk), "fixture-refresh") {
		t.Fatal("credential was not sealed")
	}
	o.do(t, "santosh", "DELETE", prefix+"/connection", 1, req, 200, nil)
	o.do(t, "santosh", "PUT", prefix+"/configure", 2, watch, 404, nil)
	o.do(t, "santosh", "DELETE", prefix+"/connection", 2, req, 404, nil)
}

func TestAfiSlackAndCalendarSnapshotsProjectOnlyFilteredFacts(t *testing.T) {
	o, _ := taskOrg(t, "edit")
	o.h.config.AfiSources = AfiSourceConfig{
		Key: strings.Repeat("ab", 32), GoogleID: "example", GoogleSecret: "fixture-app",
		SlackID: "example", SlackSecret: "fixture-app",
		HTTPClient: &http.Client{Transport: githubTransport(func(r *http.Request) (*http.Response, error) {
			text := ""
			if r.Header.Get("Authorization") != "Bearer fixture-private" {
				t.Fatal("wrong source grant")
			}
			switch r.URL.Host {
			case "slack.com":
				if r.URL.Path != "/api/search.messages" || r.URL.Query().Get("query") != "design handoff" {
					t.Fatal("incorrect Slack filter")
				}
				text = `{"ok":true,"messages":{"matches":[{"channel":{"id":"C1"},"ts":"1.0","text":"private text"},{"channel":{"id":"C1"},"ts":"1.0"}]}}`
			case "www.googleapis.com":
				local, err := time.LoadLocation("America/Toronto")
				if err != nil {
					t.Fatal(err)
				}
				day := o.now.In(local).Format(time.DateOnly)
				if !strings.HasPrefix(r.URL.Query().Get("timeMin"), day+"T00:00:00") {
					t.Fatal("incorrect calendar window")
				}
				start := o.now.UTC().Format(time.RFC3339)
				end := o.now.Add(time.Hour).UTC().Format(time.RFC3339)
				tomorrow := o.now.In(local).AddDate(0, 0, 1).Format(time.DateOnly)
				dayAfter := o.now.In(local).AddDate(0, 0, 2).Format(time.DateOnly)
				responseZone := "Asia/Tokyo"
				if override := r.URL.Query().Get("timeZone"); override != "" {
					responseZone = override
				}
				text = fmt.Sprintf(`{"timeZone":%q,"items":[{"id":"event-1","start":{"dateTime":%q},"end":{"dateTime":%q},"summary":"private event"},{"id":"all-day","start":{"date":%q},"end":{"date":%q}}]}`, responseZone, start, end, tomorrow, dayAfter)
			default:
				t.Fatal("unexpected source host")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(text))}, nil
		})},
	}
	var snapshot struct {
		Sources []factory.AfiSource `json:"sources"`
	}
	for _, source := range []string{"slack", "calendar"} {
		cfg, _ := o.h.afiOAuthConfig(source)
		conn, err := o.h.saveAfiGrant("santosh", source, "", 0, &store.AfiSourceToken{Access: "fixture-private"}, cfg.Scopes)
		if err != nil {
			t.Fatal(err)
		}
		settings := factory.AfiSourceSettings{Space: "org", Source: source, ConnectionID: conn.ID, Watch: true}
		if source == "slack" {
			settings.SlackFilters = []string{"design handoff"}
		} else {
			settings.Timezone = "America/Toronto"
		}
		o.do(t, "santosh", "PUT", "/v1/afi/sources/configure", 0, settings, 200, nil)
	}
	o.do(t, "santosh", "GET", "/v1/afi/sources/snapshot?space=org", -1, nil, 200, &snapshot)
	slack, calendar := snapshot.Sources[2], snapshot.Sources[3]
	if len(slack.Slack) != 1 || slack.Slack[0].Channel != "C1" || len(calendar.Calendar) != 2 ||
		calendar.Calendar[0].ID != "event-1" || calendar.Calendar[0].Timezone != "America/Toronto" ||
		calendar.Calendar[0].End.Sub(calendar.Calendar[0].Start) != time.Hour ||
		!calendar.Calendar[1].AllDay || calendar.Calendar[1].Start.Hour() != 11 {
		t.Fatalf("unexpected snapshot: slack=%+v calendar=%+v", slack.Slack, calendar.Calendar)
	}
}
