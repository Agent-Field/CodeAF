package serve

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	gh "github.com/Agent-Field/codeaf/internal/factory/github"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/factory/tokens"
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
		case "/apps/field":
			t.Fatal("migration contacted GitHub")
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
	f.now = f.now.Add(time.Minute)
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
	ctx := gh.WithMember(context.Background(), "member", func() (string, error) { return f.h.memberGitHub("member") })
	if tok, _, err := gh.Member(ctx); err != nil || tok != "github-access-secret" {
		t.Fatal("missing job access")
	}
	f.now = f.now.Add(9 * time.Hour)
	if tok, _, err := gh.Member(ctx); err != nil || tok != "github-new-secret" {
		t.Fatal("stale job access", err)
	}
}

func TestSharedRefreshStorage(t *testing.T) {
	f, g := sharedFixture(t, `{"installations":[]}`)
	signInHandle(t, f.h, g, &f.now, "owner", f.cfg.AccessToken)
	f.now = f.now.Add(9 * time.Hour)
	path := gh.GrantPath(f.cfg.TokensPath)
	transport := f.h.config.GitHubHTTPClient.Transport
	f.h.config.GitHubHTTPClient.Transport = githubTransport(func(r *http.Request) (*http.Response, error) {
		if err := os.Rename(path, path+".old"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		return transport.RoundTrip(r)
	})
	if grant, err := f.h.currentGrant(t.Context()); err == nil || grant.Token != "" {
		t.Fatal("served unsaved rotation")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".old", path); err != nil {
		t.Fatal(err)
	}
	f.h.config.GitHubHTTPClient.Transport = transport
	if grant, err := f.h.currentGrant(t.Context()); err != nil || grant.Token != "github-new-secret" || g.refreshes != 1 {
		t.Fatal("rotation lost", err, g.refreshes)
	}
	if grant, err := gh.LoadReadGrant(path); err != nil || grant.Refresh != "github-new-refresh" {
		t.Fatal("replacement missing")
	}
}
func TestSharedRefreshOutage(t *testing.T) {
	f, g := sharedFixture(t, `{"installations":[]}`)
	signInHandle(t, f.h, g, &f.now, "owner", f.cfg.AccessToken)
	f.now = f.now.Add(8*time.Hour - time.Second)
	g.refreshStatus = 503
	transport := f.h.config.GitHubHTTPClient.Transport
	f.h.config.GitHubHTTPClient.Transport = githubTransport(func(r *http.Request) (*http.Response, error) {
		f.now = f.now.Add(2 * time.Second)
		resp, err := transport.RoundTrip(r)
		resp.Header.Set("Retry-After", "90")
		return resp, err
	})
	if grant, err := f.h.currentGrant(t.Context()); err == nil || grant.Token != "" {
		t.Error("expired fallback")
	}
	f.h.config.GitHubHTTPClient.Transport = transport
	f.now = f.now.Add(time.Minute)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := f.h.currentGrant(t.Context()); err == nil {
				t.Error("missing outage")
			}
		})
	}
	wg.Wait()
	var state setupState
	state.View.State = "done"
	f.h.reconnectSetupIfNeeded(t.Context(), &state)
	if state.View.State != "done" || g.refreshes != 1 {
		t.Error("outage reset setup or repeated exchange", state.View.State, g.refreshes)
	}
	f.now = f.now.Add(time.Minute)
	g.refreshStatus = 400
	g.refresh = `{"error":"invalid_grant"}`
	f.h.reconnectSetupIfNeeded(t.Context(), &state)
	if state.View.State != "github" || g.refreshes != 2 {
		t.Error("refusal did not reopen setup")
	}
}
func TestSharedRefreshPassive(t *testing.T) {
	f, g := sharedFixture(t, `{"installations":[]}`)
	owner := signInHandle(t, f.h, g, &f.now, "owner", f.cfg.AccessToken)
	f.now = f.now.Add(9 * time.Hour)
	if _, err := f.h.currentGrant(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.request(t, "GET", "/v1/setup/readiness", owner, nil, 200, nil)
	if g.refreshes != 1 {
		t.Fatal("passive request renewed access")
	}
}

func TestSharedAppSuspension(t *testing.T) {
	for _, more := range []string{"", `,{"id":8,"account":{"login":"healthy"}}`} {
		f, g := sharedFixture(t, `{"installations":[{"id":7,"suspended_at":"2026-01-01T00:00:00Z","account":{"login":"paused"}}`+more+`]}`)
		owner := signInHandle(t, f.h, g, &f.now, "owner", f.cfg.AccessToken)
		raw := f.request(t, "GET", "/v1/github", owner, nil, 200, nil)
		if more == "" && !strings.Contains(raw, "unsuspend") || more != "" && (!strings.Contains(raw, "healthy") || strings.Contains(raw, "paused")) {
			t.Fatal("wrong suspension status")
		}
	}
}

func TestSharedReSignInRefusal(t *testing.T) {
	f, g := sharedFixture(t, `{"installations":[]}`)
	signed := signInHandle(t, f.h, g, &f.now, "owner", f.cfg.AccessToken)
	f.now = f.now.Add(9 * time.Hour)
	g.refreshStatus = 400
	g.refresh = `{"error":"bad_refresh_token"}`
	f.request(t, "GET", "/v1/me", signed, nil, 401, nil)
	g.login = "other"
	device := startIdentity(t, f.h, signed, nil)
	f.now = f.now.Add(5 * time.Second)
	if w := pollIdentity(f.h, device, signed, nil); w.Code != 403 {
		t.Fatal("different account accepted", w.Code)
	}
	f.request(t, "GET", "/v1/me", signed, nil, 401, nil)
	recovered := signInHandle(t, f.h, g, &f.now, "owner", signed)
	var me api.Me
	f.request(t, "GET", "/v1/me", recovered, nil, 200, &me)
	if !me.Operator || !me.GitHubSignedIn {
		t.Fatal("operator access lost")
	}
}

func TestSharedAppMigrationOAuth(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		f, g := sharedFixture(t, `{"installations":[]}`)
		t.Setenv("CODEAF_GITHUB_APP_SLUG", "")
		g.exchange = ""
		signed := signInHandle(t, f.h, g, &f.now, "member", f.cfg.AccessToken)
		hash := sessionHash(signed)
		s := f.h.sessions.ids[hash]
		s.githubClientID = ""
		f.h.sessions.ids[hash] = s
		if err := f.h.saveSessions(); err != nil {
			t.Fatal(err)
		}
		if mixed {
			gh.UseApp(&gh.App{})
			t.Cleanup(func() { gh.UseApp(nil) })
		}
		f.h = restartIdentity(t, f.h)
		f.request(t, "GET", "/v1/me", signed, nil, 200, nil)
	}
}
func TestSharedAppMigrationBeforeOperator(t *testing.T) {
	f, g := sharedFixture(t, `{"installations":[]}`)
	t.Setenv("CODEAF_GITHUB_APP_SLUG", "")
	exchange := g.exchange
	g.exchange = ""
	signed := signInHandle(t, f.h, g, &f.now, "old", f.cfg.AccessToken)
	hash := sessionHash(signed)
	s := f.h.sessions.ids[hash]
	s.githubClientID = ""
	f.h.sessions.ids[hash] = s
	if err := f.h.saveSessions(); err != nil {
		t.Fatal(err)
	}
	g.exchange = exchange
	signInHandle(t, f.h, g, &f.now, "member", f.cfg.AccessToken)
	f.h = restartIdentity(t, f.h)
	f.request(t, "GET", "/v1/me", signed, nil, 401, nil)
}
func TestSharedAppClaimRetry(t *testing.T) {
	for _, failure := range []string{"grant", "event", "explicit"} {
		event := failure != "grant"
		f, g := sharedFixture(t, `{"installations":[]}`)
		if err := os.Remove(f.st.Root() + "/operator.json"); err != nil {
			t.Fatal(err)
		}
		link, err := f.h.NewOperatorLink(t.Context(), false)
		if err != nil {
			t.Fatal(err)
		}
		path := gh.GrantPath(f.cfg.TokensPath)
		// Verification now precedes the claim. Fail the grant event only
		// after the claim event has been saved.
		if event {
			path = f.st.Root() + "/events.jsonl"
			failed := false
			f.h.config.Record, err = record.Open(f.st, record.Options{Now: func() time.Time {
				if _, err := os.Stat(path); err == nil && !failed {
					failed = true
					if err := os.Rename(path, path+".saved"); err != nil {
						t.Fatal(err)
					}
					if err := os.Mkdir(path, 0700); err != nil {
						t.Fatal(err)
					}
				}
				return f.now
			}})
			if err != nil {
				t.Fatal(err)
			}
		} else if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		signed := signInHandle(t, f.h, g, &f.now, "owner", operatorSecret(t, link))
		var me api.Me
		f.request(t, "GET", "/v1/me", signed, nil, 200, &me)
		if !me.Operator {
			t.Fatal("operator lost")
		}
		raw := f.request(t, "GET", "/v1/github", signed, nil, 200, nil)
		if !strings.Contains(raw, "could not") || strings.Contains(raw, "secret") {
			t.Fatal("missing reader warning")
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if event {
			if err := os.Rename(path+".saved", path); err != nil {
				t.Fatal(err)
			}
		}
		f.h = restartIdentity(t, f.h)
		if failure == "explicit" {
			f.request(t, "PUT", "/v1/github/grant", signed, map[string]string{"token": "github-access-secret"}, 200, nil)
			f.h = restartIdentity(t, f.h)
			raw = f.request(t, "GET", "/v1/github", signed, nil, 200, nil)
			if !strings.Contains(raw, `"via":"grant"`) || strings.Contains(raw, "secret") {
				t.Fatal("explicit reader missing from status")
			}
			grant, err := gh.LoadReadGrant(gh.GrantPath(f.cfg.TokensPath))
			if err != nil || grant.ClientID != "" || grant.SessionID != "" || grant.Login != "owner" {
				t.Fatal("reader retry replaced explicit grant")
			}
			continue
		}
		raw = f.request(t, "GET", "/v1/github", signed, nil, 200, nil)
		if !strings.Contains(raw, `"granted_by":"owner"`) || strings.Contains(raw, "could not") {
			t.Fatal("reader did not recover")
		}
		events, err := f.cfg.Record.Since(t.Context(), time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, e := range events {
			if e.Kind == "github_granted" {
				count++
			}
		}
		if count != 1 {
			t.Fatal("grant events", count)
		}
	}
}

func TestSharedReSignInAfterPassiveRefusal(t *testing.T) {
	f, g := sharedFixture(t, `{"installations":[]}`)
	signed := signInHandle(t, f.h, g, &f.now, "owner", f.cfg.AccessToken)
	f.now = f.now.Add(9 * time.Hour)
	g.refreshStatus = 400
	g.refresh = `{"error":"invalid_grant"}`
	if _, err := f.h.currentGrant(t.Context()); err != gh.ErrGrantExpired {
		t.Fatal("missing refusal")
	}
	f.request(t, "GET", "/v1/setup/readiness", signed, nil, 401, nil)
	if recovered := signInHandle(t, f.h, g, &f.now, "owner", signed); recovered != signed {
		t.Fatal("lost connection")
	}
}

func TestSharedAppUnreadable(t *testing.T) {
	f, g := sharedFixture(t, `{"installations":[{"id":7,"account":{"login":"blocked"}}]}`)
	owner := signInHandle(t, f.h, g, &f.now, "owner", f.cfg.AccessToken)
	transport := f.h.config.GitHubHTTPClient.Transport
	f.h.config.GitHubHTTPClient.Transport = githubTransport(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/repositories") {
			return &http.Response{StatusCode: 404, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("secret"))}, nil
		}
		return transport.RoundTrip(r)
	})
	raw := f.request(t, "GET", "/v1/github", owner, nil, 200, nil)
	if !strings.Contains(raw, `"problem"`) || !strings.Contains(raw, "blocked") || !strings.Contains(raw, "choose") || strings.Contains(raw, "secret") {
		t.Fatal("missing safe installation remedy")
	}
}

func TestSharedAppVerificationRetry(t *testing.T) {
	for _, recovery := range []bool{false, true} {
		f, g := sharedFixture(t, `{"installations":[]}`)
		var credential string
		if recovery {
			credential = signInHandle(t, f.h, g, &f.now, "owner", f.cfg.AccessToken)
			f.now = f.now.Add(9 * time.Hour)
			g.refreshStatus = 400
			g.refresh = `{"error":"bad_refresh_token"}`
			f.request(t, "GET", "/v1/me", credential, nil, 401, nil)
		} else {
			if err := os.Remove(f.st.Root() + "/operator.json"); err != nil {
				t.Fatal(err)
			}
			link, err := f.h.NewOperatorLink(t.Context(), false)
			if err != nil {
				t.Fatal(err)
			}
			credential = operatorSecret(t, link)
		}
		transport := f.h.config.GitHubHTTPClient.Transport
		down := true
		f.h.config.GitHubHTTPClient.Transport = githubTransport(func(r *http.Request) (*http.Response, error) {
			if down && r.URL.Path == "/user/installations" {
				return &http.Response{StatusCode: 503, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("secret"))}, nil
			}
			return transport.RoundTrip(r)
		})
		signed := signInHandle(t, f.h, g, &f.now, "owner", credential)
		raw := f.request(t, "GET", "/v1/github", signed, nil, 200, nil)
		if !strings.Contains(raw, "temporar") || strings.Contains(raw, "secret") {
			t.Error("missing temporary verification warning")
		}
		if grant, err := gh.LoadReadGrant(gh.GrantPath(f.cfg.TokensPath)); err != nil || grant.Token != "" {
			t.Fatal("installed unverified reader")
		}
		f.h = restartIdentity(t, f.h)
		down = false
		f.request(t, "GET", "/v1/github", signed, nil, 200, nil)
		if grant, err := gh.LoadReadGrant(gh.GrantPath(f.cfg.TokensPath)); err != nil || grant.SessionID != f.h.sessions.ids[sessionHash(signed)].id || grant.Token == "" {
			t.Error("Sources did not recover reader")
		}
	}
}

func TestSharedAppReplacementRetry(t *testing.T) {
	for _, newer := range []bool{false, true} {
		f, g := sharedFixture(t, `{"installations":[]}`)
		signed := signInHandle(t, f.h, g, &f.now, "owner", f.cfg.AccessToken)
		f.now = f.now.Add(9 * time.Hour)
		g.refreshStatus = 400
		g.refresh = `{"error":"bad_refresh_token"}`
		f.request(t, "GET", "/v1/me", signed, nil, 401, nil)
		path := gh.GrantPath(f.cfg.TokensPath)
		old, err := gh.LoadReadGrant(path)
		if err != nil || !old.Expired {
			t.Fatal("expected expired predecessor")
		}
		transport := f.h.config.GitHubHTTPClient.Transport
		once := sync.OnceFunc(func() {
			if err := os.Rename(path, path+".saved"); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
		})
		f.h.config.GitHubHTTPClient.Transport = githubTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/user/installations" {
				once()
			}
			return transport.RoundTrip(r)
		})
		signed = signInHandle(t, f.h, g, &f.now, "owner", signed)
		want := f.h.sessions.ids[sessionHash(signed)].id
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".saved", path); err != nil {
			t.Fatal(err)
		}
		if newer {
			want = "newer"
			old.SessionID, old.Token, old.Refresh, old.Expired, old.Expires = want, "another", "other", false, f.now.Add(time.Hour)
			if err := gh.SaveReadGrant(path, old); err != nil {
				t.Fatal(err)
			}
		}
		f.h = restartIdentity(t, f.h)
		f.request(t, "GET", "/v1/github", signed, nil, 200, nil)
		if got, err := gh.LoadReadGrant(path); err != nil || got.Expired || got.SessionID != want {
			t.Error("wrong reader after restart", newer)
		}
	}
}

func TestSharedRefusalStorage(t *testing.T) {
	f, g := sharedFixture(t, `{"installations":[]}`)
	signInHandle(t, f.h, g, &f.now, "owner", f.cfg.AccessToken)
	f.now = f.now.Add(9 * time.Hour)
	g.refreshStatus = 400
	g.refresh = `{"error":"invalid_grant"}`
	path := gh.GrantPath(f.cfg.TokensPath)
	transport := f.h.config.GitHubHTTPClient.Transport
	f.h.config.GitHubHTTPClient.Transport = githubTransport(func(r *http.Request) (*http.Response, error) {
		if err := os.Rename(path, path+".old"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		return transport.RoundTrip(r)
	})
	if tok, err := f.h.memberGitHub("owner"); tok != "" || !errors.Is(err, gh.ErrGrantStorage) || !errors.Is(err, errGitHubExpired) {
		t.Fatal("lost refusal or storage failure")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := f.h.currentGrant(t.Context()); !errors.Is(err, gh.ErrGrantExpired) || g.refreshes != 1 {
		t.Fatal("lost pending refusal")
	}
}

func TestDisplacedReaderKeepsRotation(t *testing.T) {
	for _, path := range []string{"sign-in", "retry", "explicit during exchange"} {
		t.Run(path, func(t *testing.T) {
			f, g := sharedFixture(t, `{"installations":[]}`)
			signed := signInHandle(t, f.h, g, &f.now, "owner", f.cfg.AccessToken)
			f.now = f.now.Add(8 * time.Hour)
			expires := f.now.Add(8 * time.Hour)
			var wantID string
			transport := f.h.config.GitHubHTTPClient.Transport
			if path == "explicit during exchange" {
				entered, release := make(chan struct{}), make(chan struct{})
				f.h.config.GitHubHTTPClient.Transport = githubTransport(func(r *http.Request) (*http.Response, error) {
					resp, err := transport.RoundTrip(r)
					if r.URL.Path == "/login/oauth/access_token" {
						close(entered)
						<-release
					}
					return resp, err
				})
				rotated := make(chan error, 1)
				go func() { _, err := f.h.currentGrant(t.Context()); rotated <- err }()
				select {
				case <-entered:
				case <-time.After(5 * time.Second):
					close(release)
					t.Fatal("no background renewal")
				}
				saved := make(chan error, 1)
				go func() {
					saved <- f.h.keepReadGrant(httptest.NewRequest("PUT", "/v1/github/grant", nil), gh.ReadGrant{Login: "owner", Token: "explicit", GrantedAt: f.now})
				}()
				select {
				case <-saved:
					close(release)
					<-rotated
					t.Fatal("replacement overtook the exchange")
				case <-time.After(100 * time.Millisecond):
				}
				close(release)
				if err := <-rotated; err != nil {
					t.Fatal(err)
				}
				if err := <-saved; err != nil {
					t.Fatal(err)
				}
			} else {
				if _, err := f.h.currentGrant(t.Context()); err != nil {
					t.Fatal(err)
				}
				if path == "retry" {
					f.h.config.GitHubHTTPClient.Transport = githubTransport(func(r *http.Request) (*http.Response, error) {
						if r.URL.Path == "/user/installations" {
							return nil, io.ErrUnexpectedEOF
						}
						return transport.RoundTrip(r)
					})
				}
				next := signInHandle(t, f.h, g, &f.now, "owner", f.cfg.AccessToken)
				wantID = f.h.sessions.ids[sessionHash(next)].id
				if path == "retry" {
					f.h.config.GitHubHTTPClient.Transport = transport
					f.request(t, "GET", "/v1/github", next, nil, 200, nil)
				}
			}
			f.h = restartIdentity(t, f.h)
			s := f.h.sessions.ids[sessionHash(signed)]
			if s.githubToken != "github-new-secret" || s.githubRefresh != "github-new-refresh" || !s.githubExpires.Equal(expires) || g.refreshes != 1 {
				t.Fatal("displaced session lost rotation")
			}
			if grant, err := gh.LoadReadGrant(gh.GrantPath(f.cfg.TokensPath)); err != nil || grant.SessionID != wantID || wantID == "" && grant.Token != "explicit" {
				t.Fatal("replacement lost")
			}
		})
	}
}

func TestTemporaryRefreshRefusal(t *testing.T) {
	for _, login := range []string{"owner", "member"} {
		f, g := sharedFixture(t, `{"installations":[]}`)
		signed := signInHandle(t, f.h, g, &f.now, login, f.cfg.AccessToken)
		f.now = f.now.Add(9 * time.Hour)
		g.refreshStatus = 403
		for _, body := range []string{`{}`, `{"error":"access_denied"}`, `{"error":"invalid_refresh_token"}`, `{"error":"revoked_token"}`} {
			g.refresh = body
			f.request(t, "GET", "/v1/me", signed, nil, 502, nil)
			f.now = f.now.Add(time.Minute)
		}
		g.refreshStatus = 200
		g.refresh = `{"access_token":"github-new-secret","refresh_token":"github-new-refresh","expires_in":28800}`
		f.request(t, "GET", "/v1/me", signed, nil, 200, nil)
		if g.refreshes != 5 {
			t.Fatal("renewal did not retry")
		}
	}
}

func TestSharedAppVerificationDoesNotBlockJoin(t *testing.T) {
	for _, renew := range []bool{false, true} {
		f, g := sharedFixture(t, `{"installations":[]}`)
		gate := f.cfg.AccessToken
		if renew {
			gate = signInHandle(t, f.h, g, &f.now, "owner", gate)
			f.now = f.now.Add(9 * time.Hour)
			g.refreshStatus, g.refresh = 400, `{"error":"bad_refresh_token"}`
			f.request(t, "GET", "/v1/me", gate, nil, 401, nil)
		}
		base := f.h.config.GitHubHTTPClient.Transport
		entered, release := make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		f.h.config.GitHubHTTPClient.Transport = githubTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/user/installations" {
				close(entered)
				<-release
			}
			return base.RoundTrip(r)
		})
		g.login = "owner"
		first := startIdentity(t, f.h, gate, nil)
		second := startIdentity(t, f.h, f.cfg.AccessToken, nil)
		f.now = f.now.Add(5 * time.Second)
		done := make(chan int, 2)
		go func() { done <- pollIdentity(f.h, first, gate, nil).Code }()
		select {
		case <-entered:
		case <-time.After(3 * time.Second):
			t.Fatal("verification never started")
		}
		g.login, g.exchange = "member", ""
		go func() { done <- pollIdentity(f.h, second, f.cfg.AccessToken, nil).Code }()
		select {
		case code := <-done:
			if code != 200 {
				t.Error("concurrent join", code)
			}
		case <-time.After(time.Second):
			t.Errorf("verification blocked another join (renew=%v)", renew)
			unblock()
			<-done
		}
		unblock()
		if code := <-done; code != 200 {
			t.Error("first join", code)
		}
	}
}

func TestSharedAppPartialDiscovery(t *testing.T) {
	f, g := sharedFixture(t, `{"installations":[{"id":7,"account":{"login":"healthy"}},{"id":8,"account":{"login":"blocked"}}]}`)
	owner := signInHandle(t, f.h, g, &f.now, "owner", f.cfg.AccessToken)
	transport := f.h.config.GitHubHTTPClient.Transport
	f.h.config.GitHubHTTPClient.Transport = githubTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/user/installations/8/repositories" {
			return &http.Response{StatusCode: 404, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("secret"))}, nil
		}
		return transport.RoundTrip(r)
	})
	var setup setupState
	if err := f.h.discoverSetup(t.Context(), &setup); err != nil || len(setup.View.Repos) != 1 || setup.View.Repos[0].ID != "z/y" {
		t.Fatal("healthy repositories lost", err)
	}
	f.h.config.GitHubHTTPClient.Transport = transport
	var status struct{ App githubAppView }
	f.request(t, "GET", "/v1/github", owner, nil, 200, &status)
	if !strings.Contains(status.App.Problem, "blocked") || !strings.Contains(status.App.Problem, "incomplete") || strings.Contains(status.App.Problem, "secret") {
		t.Fatal("missing incomplete-list warning for failed account")
	}
	if err := f.h.discoverSetup(t.Context(), &setup); err != nil {
		t.Fatal(err)
	}
	status.App = githubAppView{}
	f.request(t, "GET", "/v1/github", owner, nil, 200, &status)
	if status.App.Problem != "" {
		t.Fatal("warning survived complete discovery")
	}
}

func TestHostedCopyAcrossVerification(t *testing.T) {
	defer gh.UseApp(gh.ServerApp())
	gh.UseApp(&gh.App{})
	f, g := sharedFixture(t, `{"installations":[]}`)
	t.Setenv("CODEAF_GITHUB_APP_SLUG", "")
	hs := &hostedState{}
	f.h.config.Hosted = &HostedConfig{state: hs}
	f.h.hostedOpenKeys(hs, rigServerKey)
	if err := hs.keys.Put("previous", "github", "previous-copy", store.PersonKeySignIn, f.now); err != nil {
		t.Fatal(err)
	}
	signInHandle(t, f.h, g, &f.now, "member", f.cfg.AccessToken)
	if key, ok, err := f.h.hostedKeyFor("previous", "github"); err != nil || !ok || key != "previous-copy" {
		t.Error("verification lost an existing hosted copy")
	}
	row, err := tokens.Mint()
	if err != nil {
		t.Fatal(err)
	}
	row.Profile = &tokens.Profile{Handle: "member"}
	row.Expires = f.now.Add(time.Hour)
	if err := tokens.Save(f.cfg.TokensPath, []tokens.Token{row}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/v1/hosted/sessions", nil)
	r.Header.Set("Authorization", "Bearer "+row.Token)
	if session, ok := f.h.credential(r); !ok || session.githubToken == "" {
		t.Fatal("invite was not linked")
	}
	f.h.keepSignInGitHub(r, "member")
	if key, ok, expiry, err := hs.keys.GetWithSignIn("member", "github"); err != nil || !ok || key != "github-access-secret" || expiry == nil || expiry.IsZero() {
		t.Error("missing invite-linked copy")
	}
}

func TestOwnAppRenewalIgnoresMalformedGrant(t *testing.T) {
	defer gh.UseApp(gh.ServerApp())
	gh.UseApp(&gh.App{})
	f, g := sharedFixture(t, `{"installations":[]}`)
	owner := signInHandle(t, f.h, g, &f.now, "owner", f.cfg.AccessToken)
	if err := os.WriteFile(gh.GrantPath(f.cfg.TokensPath), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(8*time.Hour - time.Minute)
	f.request(t, "GET", "/v1/setup/readiness", owner, nil, 200, nil)
	f.now = f.now.Add(time.Hour)
	if tok, err := f.h.memberGitHub("owner"); err != nil || tok != "github-new-secret" {
		t.Fatal("operator renewal failed", err)
	}
}

func TestReaderDisconnectIsSeparateAndDurable(t *testing.T) {
	f, g := sharedFixture(t, `{"installations":[]}`)
	owner := signInHandle(t, f.h, g, &f.now, "owner", f.cfg.AccessToken)
	path := gh.GrantPath(f.cfg.TokensPath)
	set := func(enabled bool) {
		f.request(t, "PUT", "/v1/github/reader", owner, map[string]any{"enabled": enabled}, 200, nil)
	}
	checkCapability := func() {
		t.Helper()
		var view struct {
			CanChange bool `json:"can_change_reader"`
		}
		f.request(t, "GET", "/v1/github", owner, nil, 200, &view)
		if !view.CanChange {
			t.Fatal("verified App operator cannot change the organization reader")
		}
	}
	checkCapability()
	set(false)
	// Signing in again may refresh the member identity, but only an
	// explicit Connect can re-enable the shared reader.
	owner = signInHandle(t, f.h, g, &f.now, "owner", f.cfg.AccessToken)
	for range 2 {
		checkCapability()
		grant, err := gh.LoadReadGrant(path)
		if err != nil || !grant.Disconnected || grant.Token != "" || grant.Refresh != "" {
			t.Fatal("reader restored or retained a token", err)
		}
	}
	set(true)
	grant, err := gh.LoadReadGrant(path)
	if err != nil || grant.Login != "owner" || grant.Token == "" || grant.Disconnected {
		t.Fatal("explicit reconnect did not restore verified reader", err)
	}
}

func TestReaderChangesRequireReversibleOperatorSession(t *testing.T) {
	f, g := sharedFixture(t, `{"installations":[]}`)
	owner := signInHandle(t, f.h, g, &f.now, "owner", f.cfg.AccessToken)
	path := gh.GrantPath(f.cfg.TokensPath)
	check := func() {
		t.Helper()
		before, err := gh.LoadReadGrant(path)
		if err != nil {
			t.Fatal(err)
		}
		var view struct {
			CanChange bool `json:"can_change_reader"`
		}
		f.request(t, "GET", "/v1/github", owner, nil, 200, &view)
		if view.CanChange {
			t.Fatal("offered irreversible change")
		}
		for _, enabled := range []bool{false, true} {
			f.request(t, "PUT", "/v1/github/reader", owner, map[string]any{"enabled": enabled}, 409, nil)
		}
		if after, err := gh.LoadReadGrant(path); err != nil || after != before {
			t.Fatal("refusal changed reader", err)
		}
	}
	t.Setenv("GH_TOKEN", "managed")
	check()
	t.Setenv("GH_TOKEN", "")
	f.h.config.GitHubClientID = ""
	check()
	f.h.config.GitHubClientID = "client"
	if err := gh.SaveReadGrant(path, gh.ReadGrant{Login: "owner", Token: "explicit", GrantedAt: f.now}); err != nil {
		t.Fatal(err)
	}
	check()
}

func TestServerPublishingBelongsToSignedInMember(t *testing.T) {
	o := newServerRunnerOrg(t)
	calls := 0
	old := memberGitHubHook
	t.Cleanup(func() { memberGitHubHook = old })
	memberGitHubHook = func(handle string) (string, error) {
		calls++
		switch handle {
		case "abir":
			return "private-member-key", nil
		case "santosh":
			return "", errGitHubExpired
		case "owner":
			return "", errors.New("private-member-error")
		default:
			return "", nil
		}
	}
	check := func(who, want string) {
		t.Helper()
		var view struct {
			ServerPublishing string `json:"server_publishing"`
			CanChange        bool   `json:"can_change_reader"`
		}
		raw := o.request(t, "GET", "/v1/github", o.tokens[who], nil, 200, &view)
		if view.ServerPublishing != want || view.CanChange || strings.Contains(raw, "private-member") {
			t.Fatalf("%s got %q, want %q, unexpected access or disclosed private details", who, view.ServerPublishing, want)
		}
	}
	key := sessionHash(o.tokens["abir"])
	before := o.h.sessions.ids[key]
	o.now = o.now.Add(2 * time.Minute)
	check("abir", "")
	if calls != 0 {
		t.Fatal("looked up a member credential without a service runner")
	}
	o.attachServerRunner(t, testRunnerToken, 201)
	check("abir", "available")
	if after := o.h.sessions.ids[key]; !after.lastSeen.Equal(before.lastSeen) || !after.expires.Equal(before.expires) {
		t.Fatal("background GitHub check extended a visit")
	}
	check("mia", "missing")
	check("santosh", "expired")
	check("owner", "unavailable")
	o.request(t, "PUT", "/v1/github/reader", o.tokens["mia"], map[string]any{"enabled": false}, 403, nil)
}
