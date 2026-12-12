package serve

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	gh "github.com/Agent-Field/codeaf/internal/factory/github"
)

func sharedFixture(t *testing.T, installations string) (*peopleV2Fixture, *fakeGitHub) {
	t.Helper()
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("CODEAF_GITHUB_APP_SLUG", "field")
	t.Setenv("CODEAF_GITHUB_APP_NAME", "Field")
	f := peopleV2Setup(t, api.FactoryTeam)
	g := &fakeGitHub{t: t, exchange: `{"access_token":"github-access-secret","refresh_token":"github-refresh-secret","expires_in":28800}`, refresh: `{"access_token":"github-new-secret","refresh_token":"github-new-refresh","expires_in":28800}`}
	f.h.config.GitHubClientID = "client"
	f.h.config.GitHubHTTPClient = &http.Client{Transport: githubTransport(func(r *http.Request) (*http.Response, error) {
		body := installations
		code := 200
		switch r.URL.Path {
		case "/user":
			if r.Header.Get("Accept") == "application/json" {
				return g.client().Transport.RoundTrip(r)
			}
			body = `{"login":"owner"}`
		case "/user/installations":
			if body == "" {
				code = 403
			}
		case "/user/installations/7/repositories":
			body = `{"repositories":[{"full_name":"z/y","size":1024}]}`
		case "/user/installations/8/repositories":
			body = `{"repositories":[{"full_name":"a/b"}]}`
		case "/graphql":
			body = "{}"
		default:
			return g.client().Transport.RoundTrip(r)
		}
		return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	return f, g
}

func TestSharedAppReader(t *testing.T) {
	f, g := sharedFixture(t, `{"installations":[{"id":7,"account":{"login":"z","type":"Organization"},"repository_selection":"all","html_url":"https://github.com/organizations/z/settings/installations/7"},{"id":8,"account":{"login":"a"},"repository_selection":"selected"}]}`)
	owner := signInHandle(t, f.h, g, &f.now, "owner", f.cfg.AccessToken)
	raw := f.request(t, "GET", "/v1/github", owner, nil, 200, nil)
	for _, s := range []string{`"via":"shared_app"`, `"granted_by":"owner"`, `"account":"z, a"`, `"selection":"selected"`, "/settings/installations/7"} {
		if !strings.Contains(raw, s) {
			t.Errorf("missing %s", s)
		}
	}
	disk, err := os.ReadFile(gh.GrantPath(f.cfg.TokensPath))
	if err != nil || strings.Contains(string(disk), "github-access-secret") || strings.Contains(string(disk), "github-refresh-secret") {
		t.Fatal("grant missing or unencrypted")
	}
	var setup setupState
	if err := f.h.discoverSetup(context.Background(), &setup); err != nil || len(setup.View.Repos) != 2 || setup.View.Repos[0].ID != "a/b" || setup.View.Repos[1].CloneMB != 1 {
		t.Fatal("setup did not list installations", err)
	}
	key, err := f.h.reposCredential(context.Background())
	if err != nil || key == "" {
		t.Fatal("missing cache identity")
	}
	f.now = f.now.Add(8*time.Hour - 4*time.Minute)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var token string
			var err error
			if i%2 == 0 {
				token, err = f.h.memberGitHub("owner")
			} else {
				token, err = f.h.setupToken(context.Background())
			}
			if err != nil || token != "github-new-secret" {
				t.Error("stale access", err)
			}
		}()
	}
	wg.Wait()
	if g.refreshes != 1 {
		t.Fatal("refresh count", g.refreshes)
	}
	if next, err := f.h.reposCredential(context.Background()); err != nil || key != next {
		t.Fatal("lost picker cache")
	}
}

func TestSharedAppOnlyVerifiedOwner(t *testing.T) {
	for _, tc := range []struct{ login, inst string }{{"member", `{"installations":[]}`}, {"owner", ""}} {
		f, g := sharedFixture(t, tc.inst)
		signInHandle(t, f.h, g, &f.now, tc.login, f.cfg.AccessToken)
		if grant, err := gh.LoadReadGrant(gh.GrantPath(f.cfg.TokensPath)); err != nil || grant.Login != "" {
			t.Fatal("unverified grant", err)
		}
	}
}

func TestSharedAppAfterSignOut(t *testing.T) {
	f, g := sharedFixture(t, `{"installations":[]}`)
	owner := signInHandle(t, f.h, g, &f.now, "owner", f.cfg.AccessToken)
	raw := f.request(t, "GET", "/v1/github", owner, nil, 200, nil)
	if !strings.Contains(raw, "Field is not installed on any GitHub account yet; install it and choose its repositories") || !strings.Contains(raw, "https://github.com/apps/field/installations/new") || strings.Contains(raw, "secret") {
		t.Fatal("missing install instructions or unsafe status")
	}
	f.request(t, "POST", "/v1/access/revoke-sessions", f.cfg.AccessToken, nil, 200, nil)
	f.h = restartIdentity(t, f.h)
	if tok, _ := f.h.memberGitHub("owner"); tok != "" {
		t.Fatal("member access survived logout")
	}
	f.now = f.now.Add(8*time.Hour - time.Minute)
	g.refreshStatus = 503
	g.refresh = "{}"
	if tok, err := f.h.setupToken(context.Background()); err != nil || tok != "github-access-secret" {
		t.Fatal("lost unexpired access during outage")
	}
	f.now = f.now.Add(time.Minute)
	if tok, err := f.h.setupToken(context.Background()); err == nil || tok != "" {
		t.Fatal("used expired access during outage")
	}
	g.refreshStatus = 400
	g.refresh = `{"error":"bad_refresh_token","error_description":"secret"}`
	if tok, err := f.h.setupToken(context.Background()); err == nil || tok != "" {
		t.Fatal("used revoked access")
	}
	f.h = restartIdentity(t, f.h)
	raw = f.request(t, "GET", "/v1/github", f.cfg.AccessToken, nil, 200, nil)
	if !strings.Contains(raw, "owner signs in again") || strings.Contains(raw, "secret") || g.refreshes != 3 {
		t.Fatal("revocation was not durable or actionable")
	}
}

func TestSharedAppMigration(t *testing.T) {
	f, g := sharedFixture(t, `{"installations":[]}`)
	g.exchange = ""
	for _, id := range []string{"old", "", "client"} {
		signed := signInHandle(t, f.h, g, &f.now, "member", f.cfg.AccessToken)
		hash := sessionHash(signed)
		f.h.sessions.mu.Lock()
		s := f.h.sessions.ids[hash]
		s.githubClientID = id
		f.h.sessions.ids[hash] = s
		err := f.h.saveSessions()
		f.h.sessions.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		f.h = restartIdentity(t, f.h)
		s = f.h.sessions.ids[hash]
		if id == "client" {
			if s.githubExpired || s.githubToken == "" {
				t.Fatal("current app dropped")
			}
		} else {
			if !s.githubExpired || s.githubToken != "" || s.githubRefresh != "" {
				t.Fatal("old credentials remain")
			}
			raw := f.request(t, "GET", "/v1/me", signed, nil, 401, nil)
			if !strings.Contains(raw, api.ReasonGitHubExpired) {
				t.Fatal("missing sign-in prompt")
			}
		}
	}
}

func TestSharedAppRenewsAfterLogout(t *testing.T) {
	f, g := sharedFixture(t, `{"installations":[]}`)
	signInHandle(t, f.h, g, &f.now, "owner", f.cfg.AccessToken)
	f.request(t, "POST", "/v1/access/revoke-sessions", f.cfg.AccessToken, nil, 200, nil)
	f.now = f.now.Add(9 * time.Hour)
	f.h = restartIdentity(t, f.h)
	if tok, err := f.h.setupToken(context.Background()); err != nil || tok != "github-new-secret" {
		t.Fatal("renewal after logout failed", err)
	}
	grant, err := gh.LoadReadGrant(gh.GrantPath(f.cfg.TokensPath))
	if err != nil || grant.Refresh != "github-new-refresh" || !grant.Expires.Equal(f.now.Add(8*time.Hour)) {
		t.Fatal("new pair not saved")
	}
}

func TestSharedAppMemberJobRefresh(t *testing.T) {
	f, g := sharedFixture(t, `{"installations":[]}`)
	signInHandle(t, f.h, g, &f.now, "member", f.cfg.AccessToken)
	ctx := gh.WithMember(context.Background(), func() (string, error) { return f.h.memberGitHub("member") })
	if tok, _, err := gh.Member(ctx); err != nil || tok != "github-access-secret" {
		t.Fatal("missing job access")
	}
	f.now = f.now.Add(9 * time.Hour)
	if tok, _, err := gh.Member(ctx); err != nil || tok != "github-new-secret" {
		t.Fatal("stale job access", err)
	}
}
