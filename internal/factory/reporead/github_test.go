package reporead

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

type stubGitHubEntry struct {
	mode string
	kind string
	body string
}

type stubGitHub struct {
	mu           sync.Mutex
	commit       string
	files        map[string]stubGitHubEntry
	searchPaths  []string
	searchStatus int
	tokens       []string
	paths        []string
	blobFetches  map[string]int
}

func newStubGitHub(t *testing.T, commit string, files map[string]stubGitHubEntry) (*stubGitHub, *httptest.Server) {
	t.Helper()
	st := &stubGitHub{
		commit:      commit,
		files:       files,
		blobFetches: map[string]int{},
	}
	blobs := map[string]string{}
	type treeRow struct {
		Path string `json:"path"`
		Mode string `json:"mode"`
		Type string `json:"type"`
		SHA  string `json:"sha"`
		Size int    `json:"size"`
	}
	var tree []treeRow
	dirs := map[string]bool{}
	idx := 0
	for p, f := range files {
		idx++
		sha := fmt.Sprintf("%040x", idx)
		mode, kind := f.mode, f.kind
		if mode == "" {
			mode = "100644"
		}
		if kind == "" {
			kind = "blob"
		}
		if kind == "blob" {
			blobs[sha] = f.body
		}
		parts := strings.Split(p, "/")
		for j := 1; j < len(parts); j++ {
			d := strings.Join(parts[:j], "/")
			if !dirs[d] {
				dirs[d] = true
				tree = append(tree, treeRow{Path: d, Mode: "040000", Type: "tree", SHA: fmt.Sprintf("d%039x", len(dirs))})
			}
		}
		tree = append(tree, treeRow{Path: p, Mode: mode, Type: kind, SHA: sha, Size: len(f.body)})
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		st.tokens = append(st.tokens, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		st.paths = append(st.paths, r.URL.Path)
		searchPaths := st.searchPaths
		searchStatus := st.searchStatus
		st.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/repos/acme/api":
			_ = json.NewEncoder(w).Encode(map[string]any{"default_branch": "main"})
		case "/repos/acme/api/git/ref/heads/main":
			_ = json.NewEncoder(w).Encode(map[string]any{"object": map[string]any{"sha": st.commit}})
		case "/repos/acme/api/git/trees/" + st.commit:
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": st.commit, "truncated": false, "tree": tree})
		case "/search/code":
			if searchStatus != 0 {
				w.WriteHeader(searchStatus)
				_ = json.NewEncoder(w).Encode(map[string]any{"message": "rate limited"})
				return
			}
			items := make([]map[string]string, 0, len(searchPaths))
			for _, p := range searchPaths {
				items = append(items, map[string]string{"path": p})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"total_count": len(items), "items": items})
		default:
			if sha, ok := strings.CutPrefix(r.URL.Path, "/repos/acme/api/git/blobs/"); ok {
				if body, ok := blobs[sha]; ok {
					st.mu.Lock()
					st.blobFetches[sha]++
					st.mu.Unlock()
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
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "Not Found"})
		}
	}))
	t.Cleanup(srv.Close)
	return st, srv
}

func TestGitHubReaderTreeReadGrepAndBounds(t *testing.T) {
	commit := strings.Repeat("c", 40)
	st, srv := newStubGitHub(t, commit, map[string]stubGitHubEntry{
		"README.md":       {body: "# api\nretry delivery\n"},
		"src/delivery.go": {body: "package src\n\nfunc Retry() {}\n// retry twice\n"},
		"assets/logo.bin": {body: "png\x00\x01\x02"},
		"escape":          {mode: "120000", kind: "blob", body: "/etc/passwd"},
		".env":            {body: "TOKEN=retry-secret\n"},
		"keys/server.pem": {body: "retry-secret\n"},
	})
	reader, err := NewGitHubReader("acme/api", GitHubOptions{Token: "gh-caller", BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	gotHead, err := reader.Head(context.Background())
	if err != nil || gotHead != commit {
		t.Fatalf("Head = %q, %v", gotHead, err)
	}
	// Tree hides denied paths and classifies entries.
	root, err := reader.Read(context.Background(), Request{Op: OpTree})
	if err != nil || root.Commit != commit || root.Ref != "main" || !root.Untrusted {
		t.Fatalf("root tree = %+v, %v", root, err)
	}
	for _, e := range root.Entries {
		if e.Path == ".env" || e.Path == "keys/server.pem" {
			t.Fatalf("denied path leaked in tree: %+v", root.Entries)
		}
	}
	// Read returns bounded lines and caches the blob for a second read.
	got, err := reader.Read(context.Background(), Request{Op: OpRead, Path: "src/delivery.go", From: 2, To: 3})
	if err != nil || got.From != 2 || got.To != 3 || !strings.Contains(got.Text, "func Retry()") {
		t.Fatalf("read = %+v, %v", got, err)
	}
	beforeCache := len(st.paths)
	if _, err := reader.Read(context.Background(), Request{Op: OpRead, Path: "src/delivery.go", From: 1, To: 1}); err != nil {
		t.Fatal(err)
	}
	if len(st.paths) != beforeCache {
		t.Fatalf("second read of cached blob made extra HTTP calls: %v", st.paths[beforeCache:])
	}
	// Binary, symlink, directory and denied paths are refused identically to local checkout.
	if _, err := reader.Read(context.Background(), Request{Op: OpRead, Path: "assets/logo.bin"}); !errors.Is(err, ErrBinary) {
		t.Fatalf("binary = %v", err)
	}
	if _, err := reader.Read(context.Background(), Request{Op: OpRead, Path: "escape"}); !errors.As(err, new(BadInput)) {
		t.Fatalf("symlink = %v", err)
	}
	if _, err := reader.Read(context.Background(), Request{Op: OpRead, Path: "src"}); !errors.As(err, new(BadInput)) {
		t.Fatalf("dir read = %v", err)
	}
	beforeDenied := len(st.paths)
	if _, err := reader.Read(context.Background(), Request{Op: OpRead, Path: ".env"}); !errors.Is(err, ErrDenied) {
		t.Fatalf("denied = %v", err)
	}
	if len(st.paths) != beforeDenied {
		t.Fatalf("denied read made HTTP calls: %v", st.paths[beforeDenied:])
	}
	// Grep matches RE2, skips binary and denied files.
	found, err := reader.Read(context.Background(), Request{Op: OpGrep, Pattern: "retry"})
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Hits) != 2 {
		t.Fatalf("grep hits = %+v", found.Hits)
	}
	for _, h := range found.Hits {
		if Denied(h.Path) || h.Path == "assets/logo.bin" {
			t.Fatalf("unexpected hit in %s", h.Path)
		}
	}
	// Missing job head commit returns NotFound.
	if _, err := reader.Read(context.Background(), Request{Op: OpTree, Head: strings.Repeat("f", 40)}); !errors.As(err, new(NotFound)) {
		t.Fatalf("missing head = %v", err)
	}
	// Every call used the caller's token.
	for _, tok := range st.tokens {
		if tok != "gh-caller" {
			t.Fatalf("unexpected token %q", tok)
		}
	}
}

func TestGitHubReaderEmptyTokenRefusedAndLargeGrepBounded(t *testing.T) {
	if _, err := NewGitHubReader("acme/api", GitHubOptions{}); !errors.As(err, new(factory.NeedsGitHubAccess)) {
		t.Fatalf("empty token = %v", err)
	}
	commit := strings.Repeat("d", 40)
	files := map[string]stubGitHubEntry{}
	for i := 0; i < githubGrepMaxFiles+10; i++ {
		files[fmt.Sprintf("pkg/f%02d.go", i)] = stubGitHubEntry{body: "package pkg\n// needle here\n"}
	}
	st, srv := newStubGitHub(t, commit, files)
	st.searchPaths = []string{"pkg/f35.go"}
	reader, err := NewGitHubReader("acme/api", GitHubOptions{Token: "gh-caller", BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	// Large repo narrows through /search/code to avoid scanning every blob.
	found, err := reader.Read(context.Background(), Request{Op: OpGrep, Pattern: "needle"})
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Hits) != 1 || found.Hits[0].Path != "pkg/f35.go" {
		t.Fatalf("narrowed grep = %+v", found.Hits)
	}
	// When /search/code fails, grep still returns bounded truncated hits instead of failing.
	st.mu.Lock()
	st.searchStatus = http.StatusForbidden
	st.mu.Unlock()
	fallback, err := reader.Read(context.Background(), Request{Op: OpGrep, Pattern: "needle"})
	if err != nil {
		t.Fatal(err)
	}
	if !fallback.Truncated || len(fallback.Hits) == 0 || len(fallback.Hits) > githubGrepMaxFiles {
		t.Fatalf("fallback grep = truncated %v hits %d", fallback.Truncated, len(fallback.Hits))
	}
}
