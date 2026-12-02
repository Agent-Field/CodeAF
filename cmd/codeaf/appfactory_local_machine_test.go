package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// The first-use page says "found codeaf engine 0.42" and "this machine can be
// one: 3 slots on 12 cores" from factory.local_status alone: the attachment's
// engine and version come from that factory's own public /v1/about, and the
// machine's cores and the slots its runner would ask for are this engine's.
// An attachment whose factory does not answer carries no version, never a
// guessed one.
func TestLocalStatusNamesTheAttachedEngineAndThisMachinesOffer(t *testing.T) {
	useLocalHome(t)
	t.Setenv(factoryBenchesEnv, "3")
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/about" && r.Header.Get("Authorization") == "" {
			fmt.Fprint(w, `{"contract":`+fmt.Sprint(api.Contract)+`,"name":"Team box","codeaf_version":"0.42.1","factory":{"name":"Team box"}}`)
			return
		}
		w.WriteHeader(404)
	}))
	defer remote.Close()
	hub := testFactoryHub(t)
	w := newFactoryWire(t, hub)
	offlineLocal(w.backend, &setupGitHub{}, t)
	if !strings.Contains(w.hello, appwire.FeatureFactoryLocalMachine) {
		t.Fatalf("hello does not announce %s", appwire.FeatureFactoryLocalMachine)
	}

	if err := writeFactoryAttachment(factoryAttachment{URL: remote.URL, Name: "laptop", Token: "never-sent-bearer-value-123"}); err != nil {
		t.Fatal(err)
	}
	var st appwire.FactoryLocalStatus
	w.must("factory.local_status", map[string]any{"caller": "w"}, &st)
	if st.Attachment.Engine != "codeaf" || st.Attachment.Version != "0.42.1" {
		t.Fatalf("attachment engine: %+v", st.Attachment)
	}
	if st.Machine == nil || st.Machine.Cores != runtime.NumCPU() || st.Machine.Slots != 3 {
		t.Fatalf("machine: %+v", st.Machine)
	}

	// A factory that no longer answers is named by its address only.
	remote.Close()
	st = appwire.FactoryLocalStatus{}
	w.must("factory.local_status", map[string]any{"caller": "w"}, &st)
	if st.Attachment.Engine != "" || st.Attachment.Version != "" {
		t.Fatalf("an unreachable attachment carries a version: %+v", st.Attachment)
	}
}
