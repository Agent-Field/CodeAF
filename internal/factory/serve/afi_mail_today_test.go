package serve

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// A mail source with a timezone counts the Inbox mail that arrived today,
// newest first, without searching (gmail.metadata cannot search).
func TestAfiMailSnapshotCountsTodaysMail(t *testing.T) {
	o, _ := taskOrg(t, "edit")
	o.h.config.AfiSources = AfiSourceConfig{
		Key: strings.Repeat("cd", 32), GoogleID: "example", GoogleSecret: "fixture-app",
		HTTPClient: &http.Client{Transport: githubTransport(func(r *http.Request) (*http.Response, error) {
			text := ""
			switch path := r.URL.Path; {
			case strings.HasSuffix(path, "/labels/INBOX"):
				text = `{"messagesTotal":40,"messagesUnread":9}`
			case strings.HasSuffix(path, "/profile"):
				text = `{"emailAddress":"santosh@acme.test"}`
			case strings.HasSuffix(path, "/messages"):
				if r.URL.Query().Get("q") != "" || r.URL.Query().Get("labelIds") != "INBOX" {
					t.Fatal("mail today searched or left the Inbox")
				}
				text = `{"messages":[{"id":"m1"},{"id":"m2"},{"id":"m3"}]}`
			default:
				at := o.now
				if strings.HasSuffix(path, "/m3") {
					at = o.now.AddDate(0, 0, -2)
				}
				text = fmt.Sprintf(`{"internalDate":"%d"}`, at.UnixMilli())
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(text))}, nil
		})},
	}
	cfg, _ := o.h.afiOAuthConfig("mail")
	conn, err := o.h.saveAfiGrant("santosh", "mail", "", 0, &store.AfiSourceToken{Access: "fixture-private"}, cfg.Scopes)
	if err != nil {
		t.Fatal(err)
	}
	o.do(t, "santosh", "PUT", "/v1/afi/sources/configure", 0,
		factory.AfiSourceSettings{Space: "org", Source: "mail", ConnectionID: conn.ID, Watch: true, Timezone: "Nowhere/City"}, 422, nil)
	o.do(t, "santosh", "PUT", "/v1/afi/sources/configure", 0,
		factory.AfiSourceSettings{Space: "org", Source: "mail", ConnectionID: conn.ID, Watch: true, Timezone: "UTC"}, 200, nil)
	var snapshot struct {
		Sources []factory.AfiSource `json:"sources"`
	}
	o.do(t, "santosh", "GET", "/v1/afi/sources/snapshot?space=org", -1, nil, 200, &snapshot)
	if mail := snapshot.Sources[1].Mail; mail == nil || mail.Today == nil || *mail.Today != 2 || mail.TodayCapped || mail.Unread != 9 {
		t.Fatalf("mail = %+v", mail)
	}
}
