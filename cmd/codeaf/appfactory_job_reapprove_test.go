package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// The app's re-approve is one typed POST to the factory's reapprove route,
// with the step and the version read, then the receipt read.
func TestAppFactoryReapproveSpeaksOnlyTheTypedRoute(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	stub := startStub(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		b, _ := json.Marshal(body)
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.EscapedPath()+" "+string(b))
		mu.Unlock()
		if r.Method == http.MethodGet {
			w.Write([]byte(`{"document_id":4,"version":8,"state":"landed"}`))
			return
		}
		w.Write([]byte(`{"factory":{"name":"Stub"}}`))
	})
	b, conn := attachStub(t, testFactoryHub(t), stub, actionTestCredential)
	out, err := b.FactoryJobReapprove(context.Background(), appwire.FactoryJobReapproveParams{Factory: conn.ID, Job: 4, Step: "proof", Expect: &api.Expect{Version: ptr(7)}})
	if err != nil || out.Action != appwire.JobActReapprove || out.Current == nil || out.Current.Version != 8 {
		t.Fatalf("%+v %v", out, err)
	}
	mu.Lock()
	defer mu.Unlock()
	var calls []string
	for _, s := range seen {
		if !strings.HasPrefix(s, "GET /v1/me ") {
			calls = append(calls, s)
		}
	}
	want := `POST /v1/jobs/4/reapprove {"expect":{"version":7},"step":"proof"}`
	if len(calls) != 2 || calls[0] != want || calls[1] != "GET /v1/jobs/4 null" {
		t.Fatalf("requests = %q: want the one typed write, then the receipt read", calls)
	}
}
