package serve

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

// A runner says the operating system and core count its worker reported at
// attach ("Linux · 16 cores"); an older worker that reports neither reads
// with both absent.
func TestARunnerSaysItsOSAndCores(t *testing.T) {
	f := peopleV2Setup(t, api.FactorySolo)
	call := func(method, path, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr, r.Host = "127.0.0.1:1234", "localhost"
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		return w
	}
	attach := func(a api.WorkerAttach) {
		t.Helper()
		a.TakesUnassigned = map[string]bool{lease.EveryRepo: true}
		body, _ := json.Marshal(a)
		if w := call("POST", "/v1/workers/attach", f.cfg.AccessToken, string(body)); w.Code != http.StatusCreated {
			t.Fatalf("attach: HTTP %d %s", w.Code, w.Body)
		}
	}
	attach(api.WorkerAttach{Name: "build-01", Machine: "build-01", Kind: api.RunnerCI, OS: "linux", Cores: 16})
	attach(api.WorkerAttach{Name: "old-01", Machine: "old-01", Kind: api.RunnerCI})

	w := call("GET", "/v1/runners", "", "")
	var list api.Runners
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &list) != nil {
		t.Fatalf("runners: HTTP %d %s", w.Code, w.Body)
	}
	got := map[string]api.Runner{}
	for _, r := range list.Runners {
		got[r.ID] = r
	}
	if r := got["build-01"]; r.OS != "linux" || r.Cores != 16 {
		t.Fatalf("build-01 = os %q cores %d, want linux 16", r.OS, r.Cores)
	}
	if r := got["old-01"]; r.OS != "" || r.Cores != 0 {
		t.Fatalf("old-01 = os %q cores %d, want both absent", r.OS, r.Cores)
	}
	if strings.Contains(w.Body.String(), `"cores":0`) {
		t.Fatalf("an unreported core count is on the wire: %s", w.Body)
	}
}
