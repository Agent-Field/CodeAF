package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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
		case 3:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			_, _ = w.Write([]byte(`{"time_zone":"Asia/Kolkata","rev":4}` + strings.Repeat(" ", appFactorySmall)))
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
	if got, err := clockProfileTimeZone(t.Context()); err == nil || got != "" || calls.Load() != 4 {
		t.Fatalf("oversized lookup = %q, %v after %d requests", got, err, calls.Load())
	}
}

func TestClockProfileTimeZoneLeavesTimeForTheBrief(t *testing.T) {
	t.Setenv("CODEAF_HOME", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	if err := writeFactoryAttachment(factoryAttachment{URL: server.URL, Token: "test-clock-session"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	zone, err := clockProfileTimeZone(ctx)
	if zone != "" || err == nil {
		t.Fatalf("stalled lookup = %q, %v", zone, err)
	}
	if ctx.Err() != nil {
		t.Fatal("optional timezone request exhausted the entire brief deadline")
	}
}
