package serve

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// The mail row names the Gmail account it reads, as Google's own profile for
// the viewer's grant says it, and keeps naming it on the list after the read.
func TestAfiMailRowNamesTheConnectedAccount(t *testing.T) {
	o, _ := taskOrg(t, "edit")
	o.h.config.AfiSources = AfiSourceConfig{
		Key: strings.Repeat("af", 32), GoogleID: "example", GoogleSecret: "fixture-app",
		HTTPClient: &http.Client{Transport: githubTransport(func(r *http.Request) (*http.Response, error) {
			text := ""
			switch {
			case r.URL.Host == "oauth2.googleapis.com":
				text = `{"access_token":"fixture-private","refresh_token":"fixture-refresh","expires_in":3600,"scope":"https://www.googleapis.com/auth/gmail.metadata"}`
			case r.URL.Host == "gmail.googleapis.com" && strings.HasSuffix(r.URL.Path, "/users/me/profile"):
				text = `{"emailAddress":"santosh@acme.example"}`
			case r.URL.Host == "gmail.googleapis.com":
				text = `{"messagesTotal":17,"messagesUnread":4}`
			default:
				t.Fatalf("unexpected source request %s", r.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(text))}, nil
		})},
	}
	const prefix = "/v1/afi/sources"
	req := map[string]string{"space": "org", "source": "mail"}
	var start factory.AfiConnectStart
	o.do(t, "santosh", "POST", prefix+"/connect", 0, req, 200, &start)
	link, _ := url.Parse(start.URL)
	callback := httptest.NewRecorder()
	o.h.ServeHTTP(callback, httptest.NewRequest("GET", afiOAuthCallbackPath+"?code=fixture-callback&state="+url.QueryEscape(link.Query().Get("state")), nil))
	fields := strings.Fields(callback.Body.String())
	req["receipt"] = fields[len(fields)-1]
	var conn factory.AfiConnection
	o.do(t, "santosh", "POST", prefix+"/connect/finish", 0, req, 200, &conn)
	if conn.Account != "" {
		t.Fatalf("an account was named before Google said it: %q", conn.Account)
	}
	watch := map[string]any{"space": "org", "source": "mail", "connection_id": conn.ID, "watch": true}
	o.do(t, "santosh", "PUT", prefix+"/configure", 0, watch, 200, nil)
	var rows struct {
		Sources []factory.AfiSource `json:"sources"`
	}
	o.do(t, "santosh", "GET", prefix+"/snapshot?space=org", -1, nil, 200, &rows)
	if mail := rows.Sources[1]; mail.Connection == nil || mail.Connection.Account != "santosh@acme.example" {
		t.Fatalf("snapshot mail connection = %+v", mail.Connection)
	}
	o.do(t, "santosh", "GET", prefix+"?space=org", -1, nil, 200, &rows)
	if mail := rows.Sources[1]; mail.Connection == nil || mail.Connection.Account != "santosh@acme.example" {
		t.Fatalf("listed mail connection = %+v", mail.Connection)
	}
}
