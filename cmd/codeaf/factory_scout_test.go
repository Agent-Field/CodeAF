package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	factorygithub "github.com/Agent-Field/codeaf/internal/factory/github"
	"github.com/Agent-Field/codeaf/internal/factory/reporead"
	"github.com/Agent-Field/codeaf/internal/factory/scout"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func scoutGitHubStandIn(t *testing.T, commit string, files map[string]string) *[]string {
	t.Helper()
	// Server token in env must never be used for a member's or checkout-less scout.
	t.Setenv("GH_TOKEN", "server-token")
	var mu sync.Mutex
	seen := &[]string{}
	blobs := map[string]string{}
	type row struct {
		Path string `json:"path"`
		Mode string `json:"mode"`
		Type string `json:"type"`
		SHA  string `json:"sha"`
		Size int    `json:"size"`
	}
	var tree []row
	dirs := map[string]bool{}
	idx := 0
	for p, body := range files {
		idx++
		sha := fmt.Sprintf("%040x", idx)
		blobs[sha] = body
		parts := strings.Split(p, "/")
		for j := 1; j < len(parts); j++ {
			d := strings.Join(parts[:j], "/")
			if !dirs[d] {
				dirs[d] = true
				tree = append(tree, row{Path: d, Mode: "040000", Type: "tree", SHA: fmt.Sprintf("d%039x", len(dirs))})
			}
		}
		tree = append(tree, row{Path: p, Mode: "100644", Type: "blob", SHA: sha, Size: len(body)})
	}
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		*seen = append(*seen, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/repos/acme/api":
			_ = json.NewEncoder(w).Encode(map[string]any{"default_branch": "main"})
		case "/repos/acme/api/git/ref/heads/main":
			_ = json.NewEncoder(w).Encode(map[string]any{"object": map[string]any{"sha": commit}})
		case "/repos/acme/api/git/trees/" + commit:
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": commit, "truncated": false, "tree": tree})
		default:
			if sha, ok := strings.CutPrefix(r.URL.Path, "/repos/acme/api/git/blobs/"); ok {
				if body, ok := blobs[sha]; ok {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"sha":      sha,
						"size":     len(body),
						"encoding": "base64",
						"content":  base64.StdEncoding.EncodeToString([]byte(body)),
					})
					return
				}
			}
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(gh.Close)
	prev := factoryMemberGitHubBase
	factoryMemberGitHubBase = gh.URL
	t.Cleanup(func() { factoryMemberGitHubBase = prev })
	return seen
}

func TestFactoryScoutWithoutCheckoutUsesMembersGitHubAccess(t *testing.T) {
	commit := strings.Repeat("e", 40)
	seen := scoutGitHubStandIn(t, commit, map[string]string{
		"src/delivery.go":      "package src\n\nfunc Retry() {}\n// retry twice\n",
		"src/delivery_test.go": "package src\n\nfunc TestRetry() {}\n",
		".env":                 "TOKEN=secret\n",
	})
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	it, err := st.Create(factory.Item{Repo: "acme/api", Title: "Retry webhook deliveries", State: factory.StateNew})
	if err != nil {
		t.Fatal(err)
	}
	turns := []string{
		`{"tool": "tree", "path": ""}`,
		`{"tool": "read", "path": "src/delivery.go", "from": 1, "to": 20}`,
		`{"answer": {"files": [{"path": "src/delivery.go", "why": "Retry lives here"}], "plan": ["read", "change", "test"], "unknowns": [], "tests": ["src/delivery_test.go"]}}`,
	}
	chatCalls := 0
	door := factoryScoutDoor(st, func(_ context.Context, _ []scout.Message) (scout.Reply, error) {
		chatCalls++
		text := turns[min(chatCalls-1, len(turns)-1)]
		return scout.Reply{Text: text, USD: 0.01, Model: "test-model"}, nil
	})

	// Member without GitHub access gets NeedsGitHubAccess before GitHub or the model is called.
	noAccessCtx := factorygithub.WithMember(context.Background(), "kim", func() (string, error) { return "", nil })
	_, _, err = door.Look(noAccessCtx, it.ID, false)
	var needs factory.NeedsGitHubAccess
	if !errors.As(err, &needs) || needs.Repo != "acme/api" {
		t.Fatalf("member without access = %v", err)
	}
	if len(*seen) != 0 || chatCalls != 0 {
		t.Fatalf("member without access called GitHub %v or chat %d", *seen, chatCalls)
	}

	// Solo / background context (no member) keeps ErrNotCloned and never uses GH_TOKEN.
	if _, _, err := door.Look(context.Background(), it.ID, false); !errors.Is(err, reporead.ErrNotCloned) {
		t.Fatalf("no member context = %v; want ErrNotCloned", err)
	}
	if len(*seen) != 0 || chatCalls != 0 {
		t.Fatalf("no member context called GitHub %v or chat %d", *seen, chatCalls)
	}

	// Member with GitHub access gets a verified Look closer answer using only their token.
	abirCtx := factorygithub.WithMember(context.Background(), "abir", func() (string, error) { return "gh-abir", nil })
	got, cached, err := door.Look(abirCtx, it.ID, false)
	if err != nil {
		t.Fatalf("abir Look = %v", err)
	}
	if cached || got.Head != commit || len(got.Files) != 1 || got.Files[0].Path != "src/delivery.go" || len(got.Tests) != 1 || got.Tests[0] != "src/delivery_test.go" {
		t.Fatalf("abir scout = %+v cached=%v", got, cached)
	}
	if len(*seen) == 0 {
		t.Fatal("expected GitHub calls for abir")
	}
	for _, tok := range *seen {
		if tok != "gh-abir" {
			t.Fatalf("GitHub called with %q; want abir's own access", tok)
		}
	}

	// A server WITH a local checkout reads the checkout and never calls GitHub.
	dir := t.TempDir()
	for name, body := range map[string]string{
		"src/delivery.go":      "package src\nfunc Retry() {}\n",
		"src/delivery_test.go": "package src\nfunc TestRetry() {}\n",
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"commit", "-q", "-m", "init"}} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if err := st.SetCheckout("acme/api", dir); err != nil {
		t.Fatal(err)
	}
	beforeLocal := len(*seen)
	chatCalls = 0
	localGot, cached, err := door.Look(abirCtx, it.ID, true)
	if err != nil {
		t.Fatalf("local checkout Look = %v", err)
	}
	if cached || localGot.Head == commit || localGot.Head == "" || len(localGot.Files) != 1 {
		t.Fatalf("local checkout scout = %+v cached=%v", localGot, cached)
	}
	if len(*seen) != beforeLocal {
		t.Fatalf("local checkout scout called GitHub: %v", (*seen)[beforeLocal:])
	}
}
