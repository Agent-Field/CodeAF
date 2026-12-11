package github

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A GitHub App installation token lists exactly the repositories that
// installation was given, and has no login to ask /user for.
func TestAnInstallationTokenListsItsInstallationsRepositoriesAndHasNoLogin(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/installation/repositories":
			_, _ = w.Write([]byte(`{"total_count":2,"repositories":[` +
				`{"full_name":"Agent-Field/old","name":"old","owner":{"login":"Agent-Field"},"pushed_at":"2026-01-01T00:00:00Z"},` +
				`{"full_name":"Agent-Field/new","name":"new","owner":{"login":"Agent-Field"},"private":true,"pushed_at":"2026-10-01T00:00:00Z","open_issues_count":3}]}`))
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()
	MarkInstallationToken("ghs_installation")
	c := testClient(srv.URL, "ghs_installation")
	repos, err := c.Repos(context.Background())
	if err != nil || len(repos) != 2 || repos[0].Full != "Agent-Field/new" || !repos[0].Private || repos[0].Open != 3 {
		t.Fatalf("repos %+v, %v", repos, err)
	}
	for _, p := range paths {
		if p == "/user/repos" {
			t.Fatalf("an installation token listed a person's repositories")
		}
	}
	paths = nil
	if login, err := c.Me(context.Background()); login != "" || err != nil || len(paths) != 0 {
		t.Fatalf("Me = %q, %v after asking %v", login, err, paths)
	}
}

// A token that only looks like an installation token (a ghs_ GH_TOKEN) is a
// person's token as before: this process did not mint it.
func TestATokenThatOnlyLooksLikeAnInstallationTokenIsReadAsBefore(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/user" {
			_, _ = w.Write([]byte(`{"login":"actions-bot"}`))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	c := testClient(srv.URL, "ghs_not_minted_here")
	if login, err := c.Me(context.Background()); login != "actions-bot" || err != nil {
		t.Fatalf("Me = %q, %v", login, err)
	}
	if _, err := c.Repos(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		if p == "/installation/repositories" {
			t.Fatal("a token this process never minted was read as its installation")
		}
	}
}
