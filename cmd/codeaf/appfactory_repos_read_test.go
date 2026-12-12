package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	factorygithub "github.com/Agent-Field/codeaf/internal/factory/github"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestFactoryReposCarriesAvailableReadAt(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	err = st.SetAvailableRepos(store.AvailableRepos{Identity: "alice", Credential: fmt.Sprintf("%x", sha256.Sum256([]byte("repo-token"))), ReadAt: at, Repos: []factory.RepoInfo{{Full: "acme/api", Name: "api", Owner: "acme"}}})
	if err != nil {
		t.Fatal(err)
	}
	h := serve.New(factory.Seam{GitHub: func(context.Context) (factory.GitHubLink, error) {
		return factory.GitHubLink{Login: "alice", Via: factory.ViaToken}, nil
	}, Repos: func(context.Context) ([]string, []factory.RepoInfo, error) {
		t.Error("unexpected discovery")
		return nil, nil, nil
	}}, serve.Config{Store: st, Mode: api.FactorySolo, AccessToken: testHostToken, GitHubToken: func(context.Context) string { return "repo-token" }})
	srv := httptest.NewServer(h)
	t.Cleanup(func() { srv.Close(); h.Close() })
	w := newFactoryWire(t, testFactoryHub(t))
	var conn appwire.FactoryConnection
	w.must("factory.attach", map[string]any{"url": srv.URL, "token": testHostToken}, &conn)
	var got struct {
		AvailableReadAt time.Time `json:"available_read_at"`
	}
	w.must("factory.repos", map[string]any{"factory": conn.ID}, &got)
	if !got.AvailableReadAt.Equal(at) {
		t.Fatalf("available_read_at=%s, want %s", got.AvailableReadAt, at)
	}
}

func TestFactoryReposExpiredReadGrantKeepsFailing(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tokensPath := filepath.Join(t.TempDir(), "tokens.json")
	token := "expired-" + t.Name()
	err = factorygithub.SaveReadGrant(factorygithub.GrantPath(tokensPath), factorygithub.ReadGrant{Token: token, Login: "alice", GrantedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	err = st.SetAvailableRepos(store.AvailableRepos{Identity: "alice", Credential: fmt.Sprintf("%x", sha256.Sum256([]byte(token))), ReadAt: time.Now(), Repos: []factory.RepoInfo{{Full: "acme/private"}}})
	if err != nil {
		t.Fatal(err)
	}
	original := http.DefaultTransport
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 401, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = original })
	h := serve.New(factoryServerSeam(st, tokensPath, &githubLimit{}), serve.Config{Store: st, Mode: api.FactoryTeam, AccessToken: testHostToken, TokensPath: tokensPath})
	defer h.Close()
	for range 2 {
		req := httptest.NewRequest("GET", "/v1/repos", nil)
		req.Header.Set("Authorization", "Bearer "+testHostToken)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 500 || strings.Contains(w.Body.String(), "acme/private") {
			t.Fatalf("expired grant: %d %s", w.Code, w.Body)
		}
	}
}

func TestFactoryReposSharedAppRotation(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tokensPath := filepath.Join(t.TempDir(), "tokens.json")
	path := factorygithub.GrantPath(tokensPath)
	grant := factorygithub.ReadGrant{ClientID: "app", SessionID: "signed", Login: "owner", GrantedAt: time.Now(), Token: "initial", Refresh: "refresh", Expires: time.Now().Add(time.Hour)}
	if err := factorygithub.SaveReadGrant(path, grant); err != nil {
		t.Fatal(err)
	}
	original := http.DefaultTransport
	walks := 0
	blocked := false
	paged, failPage := false, true
	secondPages := 0
	now := time.Now()
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body := "{}"
		switch r.URL.Path {
		case "/user":
			body = `{"login":"owner"}`
		case "/user/installations":
			walks++
			body = `{"installations":[{"id":17}]}`
		case "/user/installations/17/repositories":
			if paged {
				if r.URL.Query().Get("page") == "2" {
					secondPages++
					if failPage {
						return &http.Response{StatusCode: 500, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("secret"))}, nil
					}
					body = `{"repositories":[{"full_name":"acme/second"}]}`
				} else {
					body = `{"total_count":2,"repositories":[{"full_name":"acme/first"}]}`
				}
				break
			}
			if blocked {
				return &http.Response{StatusCode: 403, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}"))}, nil
			}
			body = `{"repositories":[{"full_name":"acme/selected"}]}`
		case "/graphql":
		case "/login/oauth/access_token":
			body = `{"access_token":"renewed","refresh_token":"next","expires_in":28800}`
		default:
			t.Error("unexpected path", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = original })
	open := func() *serve.Handler {
		h := serve.New(factoryServerSeam(st, tokensPath, &githubLimit{}), serve.Config{Now: func() time.Time { return now }, Store: st, Mode: api.FactoryTeam, AccessToken: testHostToken, TokensPath: tokensPath, GitHubClientID: "app"})
		t.Cleanup(h.Close)
		return h
	}
	h := open()
	for i := range 2 {
		if i == 1 {
			grant.Expires = time.Now()
			if err := factorygithub.SaveReadGrant(path, grant); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest("GET", "/v1/repos", nil)
		req.Header.Set("Authorization", "Bearer "+testHostToken)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "acme/selected") {
			t.Fatal("missing installation repository", w.Code)
		}
	}
	if saved, err := factorygithub.LoadReadGrant(path); err != nil || saved.Refresh != "next" {
		t.Fatal("picker did not rotate access")
	}
	if walks != 1 {
		t.Fatal("rediscovered after rotation", walks)
	}
	blocked = true
	now = now.Add(time.Minute)
	req := httptest.NewRequest("GET", "/v1/repos?refresh=1", nil)
	req.Header.Set("Authorization", "Bearer "+testHostToken)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if walks <= 1 || w.Code != 200 || !strings.Contains(w.Body.String(), "acme/selected") {
		t.Fatal("unreadable installation lost previous list", walks, w.Code)
	}

	paged = true
	get := func(path string) string {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer "+testHostToken)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatal("status", w.Code)
		}
		return w.Body.String()
	}
	now = now.Add(time.Minute)
	if raw := get("/v1/repos?refresh=1"); !strings.Contains(raw, "acme/selected") || strings.Contains(raw, "acme/first") {
		t.Fatal("partial walk replaced picker")
	}
	h = open()
	before := secondPages
	for range 2 {
		if raw := get("/v1/github"); !strings.Contains(raw, `"problem"`) || !strings.Contains(raw, "try again") || strings.Contains(raw, "secret") {
			t.Error("missing safe discovery remedy")
		}
	}
	if before == 0 || secondPages != before {
		t.Fatal("unexpected page two count", before, secondPages)
	}
	failPage = false
	now = now.Add(time.Minute)
	if !strings.Contains(get("/v1/repos?refresh=1"), "acme/second") || strings.Contains(get("/v1/github"), `"problem"`) {
		t.Fatal("complete discovery did not clear warning")
	}
}
