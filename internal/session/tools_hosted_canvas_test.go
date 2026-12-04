package session

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHostedCanvasAssetSavesVerifiedBytesInWorkspace(t *testing.T) {
	const id = "cv_aaaaaaaaaaaa"
	data := "sprite file"
	sha := fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/hosted/canvases" || r.URL.Query().Get("id") != id || r.URL.Query().Get("sha") != sha ||
			r.Header.Get("Authorization") != "Bearer session-token" {
			t.Error("asset call must use the session's organization route and credential")
			http.Error(w, "bad call", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		fmt.Fprint(w, data)
	}))
	defer server.Close()
	workspace := t.TempDir()
	access := HostedCanvasAccess{URL: server.URL + "/v1/hosted/canvases", Token: "session-token"}
	tool, ok := hostedCanvasToolFor(access, workspace)
	if !ok {
		t.Fatal("the hosted engine should offer the canvas tool")
	}
	call := []byte(fmt.Sprintf(`{"action":"save_asset","canvas":"workaf://canvas/%s#f_test","sha":"%s"}`, id, sha))
	var answer string
	for range 2 {
		got, failed, err := tool.Execute(context.Background(), call)
		if failed || err != nil || !strings.Contains(got, "workaf://canvas/"+id) {
			t.Fatalf("save asset: %s, failed=%v, err=%v", got, failed, err)
		}
		answer = got
	}
	path := filepath.Join("canvas-assets", id, sha+".png")
	saved, err := os.ReadFile(filepath.Join(workspace, path))
	if err != nil || string(saved) != data || !strings.Contains(answer, filepath.ToSlash(path)) {
		t.Fatalf("asset bytes or path missing: %q %v", saved, err)
	}
	other := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(other, "canvas-assets")); err != nil {
		t.Skipf("cannot set up a symlink: %v", err)
	}
	escape, _ := hostedCanvasToolFor(access, other)
	_, failed, err := escape.Execute(context.Background(), call)
	entries, readErr := os.ReadDir(outside)
	if !failed || err != nil || readErr != nil || len(entries) != 0 {
		t.Fatal("downloading an asset must stay within the session workspace")
	}
}
