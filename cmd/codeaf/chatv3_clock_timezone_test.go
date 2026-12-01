package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func TestClockProfileTimeZoneReadsCurrentAttachment(t *testing.T) {
	t.Setenv("CODEAF_HOME", t.TempDir())
	if got, err := clockProfileTimeZone(t.Context()); err != nil || got != "" {
		t.Fatalf("unattached clock got %q, %v", got, err)
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/me/time-zone" ||
			r.Header.Get("Authorization") != "Bearer test-clock-session" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch calls.Add(1) {
		case 1:
			_ = json.NewEncoder(w).Encode(factory.PersonTimeZone{TimeZone: "Asia/Kolkata", Rev: 8})
		case 2:
			_ = json.NewEncoder(w).Encode(factory.PersonTimeZone{Rev: 3})
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer server.Close()
	if err := writeFactoryAttachment(factoryAttachment{URL: server.URL, Token: "test-clock-session"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Asia/Kolkata", ""} {
		if got, err := clockProfileTimeZone(t.Context()); err != nil || got != want {
			t.Fatalf("fresh profile zone = %q, %v, want %q", got, err, want)
		}
	}
	if got, err := clockProfileTimeZone(t.Context()); err == nil || got != "" || calls.Load() != 3 {
		t.Fatalf("failed lookup = %q, %v after %d requests", got, err, calls.Load())
	}
}
