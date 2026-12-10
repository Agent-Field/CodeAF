package provider

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"
)

func TestBackoffCapsWhatARetryAfterMayAskFor(t *testing.T) {
	plain := backoffFor(1, 0)
	if plain < baseBackoff || plain > baseBackoff+baseBackoff/2 {
		t.Fatalf("plain backoff = %s, want jitter inside [%s, %s]", plain, baseBackoff, baseBackoff+baseBackoff/2)
	}
	if got := backoffFor(1, 5*time.Second); got != 5*time.Second {
		t.Fatalf("a provider asking for 5s should get 5s, got %s", got)
	}
	// The header may be an HTTP date, and "come back tomorrow" is a wait no
	// interactive run can honour.
	if got := backoffFor(1, 24*time.Hour); got != maxProviderWait {
		t.Fatalf("a day-long Retry-After = %s, want the cap %s", got, maxProviderWait)
	}
	if got := backoffFor(5, 0); got <= backoffFor(1, 0) {
		t.Fatalf("backoff should grow with attempts: %s", got)
	}
}

// A Retry-After describes one moment to come back at. It used to be latched:
// set once on the first 429 and then applied as the floor for every later
// attempt of the same call, whatever those attempts failed on.
func TestRetryAfterIsSpentOnTheAttemptItWasIssuedFor(t *testing.T) {
	var responses sync.Mutex
	served := 0
	handler := http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		responses.Lock()
		served++
		first := served == 1
		responses.Unlock()
		if first {
			writer.Header().Set("Retry-After", "30")
			writer.WriteHeader(http.StatusTooManyRequests)
			_, _ = writer.Write([]byte(`{"error":{"message":"slow down"}}`))
			return
		}
		writer.WriteHeader(http.StatusInternalServerError)
		_, _ = writer.Write([]byte(`{"error":{"message":"broken"}}`))
	})

	client, err := NewClient(Config{APIKey: "k", BaseURL: "http://provider.test", Model: "sim/model",
		HTTPClient: handlerClient(handler)})
	if err != nil {
		t.Fatal(err)
	}
	var waits []time.Duration
	client.wait = func(_ context.Context, delay time.Duration) error {
		waits = append(waits, delay)
		return nil
	}

	if _, err := client.CompleteWithMessages(context.Background(), userMessages("a")); err == nil {
		t.Fatal("every attempt failed; the call should have")
	}
	if len(waits) < 2 {
		t.Fatalf("expected several retries, waited %v", waits)
	}
	if waits[0] != 30*time.Second {
		t.Fatalf("the 429's own Retry-After should govern the next attempt, got %s", waits[0])
	}
	// AND THE VERY NEXT WAIT IS THE ORDINARY DOUBLING. It is the second wait
	// that proves the header was spent — the attempt it was issued for has
	// happened, and what governs the one after it is the schedule and nothing
	// else. The waits BEYOND it are not evidence either way: the doubling climbs
	// to [maxProviderWait] on its own, and under one deadline a fault storm gets
	// as many of them as ninety seconds will buy rather than the three a private
	// budget used to allow.
	if waits[1] >= 30*time.Second {
		t.Fatalf("wait 1 = %s: a spent Retry-After is still setting the floor", waits[1])
	}
	for index, delay := range waits {
		if delay > maxProviderWait {
			t.Fatalf("wait %d = %s, longer than the one-minute cap on any single wait", index, delay)
		}
	}
}

func TestRequestAttemptScopeIsRecheckedAfterProviderWait(t *testing.T) {
	served := 0
	handler := http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		served++
		writer.Header().Set("Retry-After", "1")
		writer.WriteHeader(http.StatusTooManyRequests)
		_, _ = writer.Write([]byte(`{"error":{"message":"slow down"}}`))
	})
	client, err := NewClient(Config{APIKey: "k", BaseURL: "http://provider.test", Model: "sim/model",
		HTTPClient: handlerClient(handler)})
	if err != nil {
		t.Fatal(err)
	}
	shared := true
	client.wait = func(context.Context, time.Duration) error {
		shared = false
		return nil
	}
	ctx := WithRequestAttemptCheck(WithTransientMessages(t.Context()), func(context.Context) error {
		if !shared {
			return ErrRequestEvidenceChanged
		}
		return nil
	})

	_, err = client.CompleteWithMessages(ctx, userMessages("held evidence"))
	if served != 1 || !errors.Is(err, ErrRequestEvidenceChanged) {
		t.Fatalf("served = %d, error = %v", served, err)
	}
	if got := SafeModelError(ctx, err); got != ErrRequestEvidenceChanged {
		t.Fatalf("the safe error should say how to recover: %v", got)
	}
}

func TestRequestsWithAnAttemptScopeDoNotFollowRedirects(t *testing.T) {
	landed := false
	handler := http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/elsewhere" {
			landed = true
			writer.WriteHeader(http.StatusInternalServerError)
			return
		}
		http.Redirect(writer, request, "/elsewhere", http.StatusTemporaryRedirect)
	})
	client, err := NewClient(Config{APIKey: "k", BaseURL: "http://provider.test", Model: "sim/model",
		HTTPClient: handlerClient(handler)})
	if err != nil {
		t.Fatal(err)
	}
	client.wait = func(context.Context, time.Duration) error { return nil }
	ctx := WithRequestAttemptCheck(t.Context(), func(context.Context) error { return nil })
	if _, err := client.CompleteWithMessages(ctx, userMessages("held evidence")); err == nil || landed {
		t.Fatalf("a guarded request followed the redirect: landed = %v, error = %v", landed, err)
	}
}
