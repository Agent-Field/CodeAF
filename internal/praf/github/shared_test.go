package github

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestSharedReposPagesAndRotation(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/graphql" {
			fmt.Fprint(w, "{}")
			return
		}
		if r.Header.Get("If-None-Match") != "" {
			hits.Add(1)
			w.WriteHeader(304)
			return
		}
		w.Header().Set("ETag", `"fresh"`)
		page := r.URL.Query().Get("page")
		switch r.URL.Path {
		case "/user/installations":
			fmt.Fprintf(w, `{"total_count":2,"installations":[{"id":%s}]}`, page)
		case "/user/installations/1/repositories":
			fmt.Fprintf(w, `{"total_count":2,"repositories":[{"full_name":"z/repo%s"}]}`, page)
		case "/user/installations/2/repositories":
			fmt.Fprint(w, `{"repositories":[{"full_name":"a/other"}]}`)
		default:
			t.Error("unexpected path", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	for _, access := range []string{"first", "second"} {
		repos, err := NewClientAt(access, srv.URL).SharedRepos(context.Background(), "verified")
		if err != nil || len(repos) != 3 || repos[0].Full != "a/other" || repos[2].Name != "repo2" {
			t.Fatal("unexpected repository list", err)
		}
	}
	if hits.Load() != 5 {
		t.Fatal("lost conditional reads after rotation")
	}
}

func TestSharedPollGetsCurrentAccess(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != fmt.Sprintf("Bearer current%d", calls.Add(1)) {
			t.Error("stale poll credential")
		}
		fmt.Fprint(w, `{"installations":[]}`)
	}))
	defer srv.Close()
	c := NewClientAt("initial", srv.URL).WithTokenSource(func(context.Context) string { return fmt.Sprintf("current%d", calls.Load()+1) })
	for range 2 {
		if _, err := c.UserInstallations(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 2 {
		t.Fatal("missing poll")
	}
}

func TestSharedReposSuspendedAndRemoved(t *testing.T) {
	var lists atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user/installations":
			if lists.Add(1) == 1 {
				fmt.Fprint(w, `{"installations":[{"id":1,"suspended_at":"2026-01-01T00:00:00Z"},{"id":2},{"id":3}]}`)
			} else {
				fmt.Fprint(w, `{"installations":[{"id":3}]}`)
			}
		case "/user/installations/2/repositories":
			w.WriteHeader(404)
		case "/user/installations/3/repositories":
			fmt.Fprint(w, `{"repositories":[{"full_name":"a/b"}]}`)
		default:
			t.Error("unexpected request", r.URL.Path)
			w.WriteHeader(403)
		}
	}))
	defer srv.Close()
	rows, err := NewClientAt("test", srv.URL).InstallationRepos(t.Context())
	if err != nil || len(rows) != 1 || rows[0].FullName != "a/b" || lists.Load() != 2 {
		t.Fatal("healthy installation lost", err)
	}
}

func TestSharedReposUnreadable(t *testing.T) {
	for _, tc := range []struct {
		second    string
		malformed bool
		count     int
		failed    bool
	}{
		{"", false, 0, true},
		{`[]`, false, 0, false},
		{`[{"full_name":"a/b"}]`, false, 1, false},
		{`[{"full_name":"a/b"}]`, true, 1, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/user/installations":
				more := ""
				if tc.second != "" {
					more = `,{"id":2}`
				}
				fmt.Fprint(w, `{"installations":[{"id":1,"account":{"login":"blocked"}}`+more+`]}`)
			case "/user/installations/2/repositories":
				fmt.Fprint(w, `{"repositories":`+tc.second+`}`)
			case "/user/installations/1/repositories":
				if tc.malformed {
					fmt.Fprint(w, "{}")
					return
				}
				w.WriteHeader(403)
			default:
				t.Error("unexpected request", r.URL.Path)
				w.WriteHeader(404)
			}
		}))
		rows, err := NewClientAt("test", srv.URL).InstallationRepos(t.Context())
		srv.Close()
		if (err != nil) != tc.failed || len(rows) != tc.count {
			t.Errorf("second=%s count=%d err=%v", tc.second, len(rows), err)
		}
	}
}
