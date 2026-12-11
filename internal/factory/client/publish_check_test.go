package client_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/client"
)

func TestPublishCheckBoundedFailure(t *testing.T) {
	for _, status := range []int{http.StatusServiceUnavailable, http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusConflict, http.StatusForbidden} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); http.Error(w, "refused", status) }))
			defer server.Close()
			err := client.Open(server.URL, "").Worker("credential").CheckPublish(context.Background(), "lease")
			if err == nil {
				t.Fatal("unconfirmed publication authorized")
			}
			// A 408 or a 429 is the factory busy, as a 5xx is: held and asked again, never a refusal.
			if status == http.StatusServiceUnavailable || status == http.StatusRequestTimeout || status == http.StatusTooManyRequests {
				if calls.Load() != 3 || !errors.Is(err, client.ErrPublishCheckUnavailable) || !strings.Contains(err.Error(), "work held, retrying") {
					t.Fatalf("calls=%d error=%v; want three attempts and a retryable boundary error", calls.Load(), err)
				}
			} else if calls.Load() != 1 || errors.Is(err, client.ErrPublishCheckUnavailable) {
				t.Fatalf("refusal retried or marked transient: calls=%d error=%v", calls.Load(), err)
			}
		})
	}
}

func TestPublishCheckUsesCallersBudget(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			select {
			case <-time.After(3 * time.Second):
			case <-r.Context().Done():
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Open(server.URL, "").Worker("credential").CheckPublish(ctx, "lease"); err != nil {
		t.Fatalf("slow authority within caller budget refused healthy work: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("slow successful request retried: %d", calls.Load())
	}
}

func TestStopChoiceReadSupportsOlderFactoryRoutes(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusMethodNotAllowed} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "old route", status) }))
			defer srv.Close()
			on, err := client.Open(srv.URL, "").Worker("credential").StopAfterStep(context.Background(), "lease")
			if on || err != nil {
				t.Fatalf("old factory stopped healthy work: on=%v err=%v", on, err)
			}
		})
	}
}
