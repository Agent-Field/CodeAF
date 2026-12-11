package provider

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	lanes "github.com/Agent-Field/codeaf/internal/lane"
	"github.com/Agent-Field/codeaf/internal/lane/control"
)

// pacedClientWith is pacedClient with the config the case needs. The base is
// the plain address of a single provider, which is the connection these tests
// are about: nothing behind it names a second machine.
func pacedClientWith(t *testing.T, handler http.Handler, shape func(*Config)) *Client {
	t.Helper()
	config := Config{APIKey: "k", BaseURL: "http://provider.test", Model: "sim/model",
		HTTPClient: handlerClient(handler)}
	if shape != nil {
		shape(&config)
	}
	client, err := NewClient(config)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// slowDown answers 429 to the first `paced` requests, with a Retry-After when
// one is given, and a completion after that. The count it keeps is the number of
// requests that reached the provider.
func slowDown(paced int, retryAfter string, served *int, mu *sync.Mutex) http.HandlerFunc {
	return func(writer http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		*served++
		again := *served <= paced
		mu.Unlock()
		if again {
			if retryAfter != "" {
				writer.Header().Set("Retry-After", retryAfter)
			}
			writer.WriteHeader(http.StatusTooManyRequests)
			_, _ = writer.Write([]byte(`{"error":{"message":"Rate limit reached for requests"}}`))
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"model":"sim/model","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}]}`))
	}
}

// recordWaits replaces the client's wait with one that takes no time and keeps
// what was asked for. The dispatcher charges itself for every wait it asked for
// whether or not the clock moved, so the deadline is still reached.
func recordWaits(client *Client) *[]time.Duration {
	waits := new([]time.Duration)
	client.wait = func(_ context.Context, delay time.Duration) error {
		*waits = append(*waits, delay)
		return nil
	}
	return waits
}

func sumOfWaits(waits []time.Duration) time.Duration {
	var sum time.Duration
	for _, wait := range waits {
		sum += wait
	}
	return sum
}

// A task's call on a single provider rides out a rate limit that lasts longer
// than the role's give-up, and its waits grow to the one-minute cap.
//
// This is the measured case. On a Z.ai connection the request-rate limit
// counts every run on the account, so a call can meet fourteen 429s in a row.
// The call used to end at its fourth and a half minute, on the eleventh
// attempt, and take the run with it.
func TestAPatientCallWithNowhereElseToGoOutlastsTheTaskDeadline(t *testing.T) {
	var mu sync.Mutex
	served := 0
	const paced = 14
	client := pacedClientWith(t, slowDown(paced, "", &served, &mu), nil)
	waits := recordWaits(client)

	ctx := WithPatientRateLimits(context.Background())
	if _, err := client.CompleteWithMessages(ctx, userMessages("a")); err != nil {
		t.Fatalf("a call that was only paced should have landed once the limit lifted: %v", err)
	}
	mu.Lock()
	attempts := served
	mu.Unlock()
	if attempts != paced+1 {
		t.Fatalf("the call made %d attempts, want %d (every 429 asked again, then the answer)", attempts, paced+1)
	}
	if len(*waits) != paced {
		t.Fatalf("the call waited %d times, want %d: %v", len(*waits), paced, *waits)
	}

	// It waited longer than the deadline it used to end at, and inside the bound.
	spent := sumOfWaits(*waits)
	if spent <= lanes.RoleUnknown.GiveUp() {
		t.Fatalf("the call waited %s in all, which is not past its old %s deadline: %v",
			spent, lanes.RoleUnknown.GiveUp(), *waits)
	}
	if spent >= soleRoadPacingPatience {
		t.Fatalf("the call waited %s, which is past the %s bound: %v", spent, soleRoadPacingPatience, *waits)
	}

	// THE WAITS GROW AND THEN HOLD AT THE CAP. Each one is at least the last,
	// none is longer than a minute, and the doubling has reached the minute by
	// the end.
	for index, wait := range *waits {
		if wait <= 0 || wait > maxProviderWait {
			t.Fatalf("wait %d = %s, want a positive wait of at most %s", index, wait, maxProviderWait)
		}
		if index > 0 && wait < (*waits)[index-1] {
			t.Fatalf("wait %d (%s) is shorter than the one before it (%s): %v", index, wait, (*waits)[index-1], *waits)
		}
	}
	if (*waits)[0] >= 2*time.Second {
		t.Fatalf("the first wait was %s; the first retry should come back within a couple of seconds", (*waits)[0])
	}
	if last := (*waits)[len(*waits)-1]; last != maxProviderWait {
		t.Fatalf("the last wait was %s, want the %s cap", last, maxProviderWait)
	}
}

// The provider's own comeback time is honoured when it is longer than the
// doubling, and a figure beyond the one-minute cap is cut to it. Z.ai sends no
// header, so the unit of the first case is the header the dispatcher already
// reads; the second case is the line that keeps a date naming tomorrow from
// parking a call.
func TestASoleRoadCallHonoursRetryAfter(t *testing.T) {
	for _, row := range []struct {
		name       string
		retryAfter string
		want       time.Duration
	}{
		{"a comeback longer than the doubling", "30", 30 * time.Second},
		{"a comeback past the cap", "3600", maxProviderWait},
	} {
		t.Run(row.name, func(t *testing.T) {
			var mu sync.Mutex
			served := 0
			client := pacedClientWith(t, slowDown(3, row.retryAfter, &served, &mu), nil)
			waits := recordWaits(client)

			ctx := WithPatientRateLimits(context.Background())
			if _, err := client.CompleteWithMessages(ctx, userMessages("a")); err != nil {
				t.Fatalf("the call should have landed after three 429s: %v", err)
			}
			if len(*waits) != 3 {
				t.Fatalf("the call waited %d times, want 3: %v", len(*waits), *waits)
			}
			for index, wait := range *waits {
				if wait != row.want {
					t.Fatalf("wait %d = %s, want the provider's comeback of %s: %v", index, wait, row.want, *waits)
				}
			}
		})
	}
}

// A provider that never lets up still ends the call, at the bound and with its
// own words. The last wait is cut to what is left, so the call asks for no more
// than ten minutes of waiting.
func TestASoleRoadCallGivesUpWhenItsTenMinutesAreSpent(t *testing.T) {
	var mu sync.Mutex
	served := 0
	client := pacedClientWith(t, slowDown(1<<20, "", &served, &mu), nil)
	waits := recordWaits(client)

	ctx := WithPatientRateLimits(context.Background())
	began := time.Now()
	_, err := client.CompleteWithMessages(ctx, userMessages("a"))
	if err == nil {
		t.Fatal("a provider that never lets up should still end the call")
	}
	if took := time.Since(began); took > 20*time.Second {
		t.Fatalf("a stubbed-out wait still took %s of wall clock", took)
	}
	if !strings.Contains(err.Error(), "API error (429)") || !strings.Contains(err.Error(), "Rate limit reached for requests") {
		t.Fatalf("the spent call said %q, want the provider's own 429 through the usual path", err)
	}
	if !strings.Contains(err.Error(), "after ") || !strings.Contains(err.Error(), " attempts") {
		t.Fatalf("the spent call said %q, want it wrapped in the attempt count like every other ending", err)
	}

	spent := sumOfWaits(*waits)
	if spent > soleRoadPacingPatience {
		t.Fatalf("the call asked for %s of waiting, past the %s bound", spent, soleRoadPacingPatience)
	}
	if spent < soleRoadPacingPatience-10*time.Second {
		t.Fatalf("the call gave up after %s of waiting, well short of the %s bound", spent, soleRoadPacingPatience)
	}
	mu.Lock()
	attempts := served
	mu.Unlock()
	if attempts < 12 || attempts > 25 {
		t.Fatalf("the call made %d attempts in ten minutes of backing off to one-minute waits", attempts)
	}
}

// The caller's own context still ends a parked call at its next select. The
// wait is the real one here, a second long on its first rung, and the context
// is shorter than it.
func TestASoleRoadWaitEndsWithTheCallersDeadline(t *testing.T) {
	var mu sync.Mutex
	served := 0
	client := pacedClientWith(t, slowDown(1<<20, "", &served, &mu), nil)

	ctx, cancel := context.WithTimeout(WithPatientRateLimits(context.Background()), 300*time.Millisecond)
	defer cancel()
	began := time.Now()
	_, err := client.CompleteWithMessages(ctx, userMessages("a"))
	if err == nil {
		t.Fatal("a call under an expired deadline should have failed")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("the call ended with %q, want the caller's deadline", err)
	}
	if took := time.Since(began); took > 3*time.Second {
		t.Fatalf("the call was still waiting %s after a 300ms deadline", took)
	}
}

// What this change must not touch. A call nobody is waiting out for, a call
// with a model to hop to, and a call that can move to another machine each keep
// the role's own give-up.
func TestOnlyACallWithNowhereElseToGoGetsTheLongerPatience(t *testing.T) {
	oldGiveUp := lanes.RoleUnknown.GiveUp()
	for _, row := range []struct {
		name    string
		patient bool
		shape   func(*Config)
	}{
		{"a watched call waits no longer", false, nil},
		{"a call with a model to fall back to waits no longer", true, func(config *Config) {
			config.Fallbacks = []string{"sim/other"}
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			var mu sync.Mutex
			served := 0
			client := pacedClientWith(t, slowDown(1<<20, "", &served, &mu), row.shape)
			waits := recordWaits(client)

			ctx := context.Background()
			if row.patient {
				ctx = WithPatientRateLimits(ctx)
			}
			if _, err := client.CompleteWithMessages(ctx, userMessages("a")); err == nil {
				t.Fatal("every attempt was rate limited; the call should have failed")
			}
			// The last wait is cut to what is left, so the bound is the deadline itself.
			if spent := sumOfWaits(*waits); spent > oldGiveUp {
				t.Fatalf("the call asked for %s of waiting, past its %s deadline", spent, oldGiveUp)
			}
		})
	}
}

// nowhereElseToGo is each of its halves. A plan that names a machine is walked
// by the move generator, and a base that serves a pool of them is the router.
func TestNowhereElseToGoIsEachWayOfMovingBeingClosed(t *testing.T) {
	plain := pacedClientWith(t, http.NotFoundHandler(), nil)
	if !plain.nowhereElseToGo("sim/model", control.Plan{}) {
		t.Fatal("a single provider with an open plan and no chain has nowhere to move to")
	}
	if plain.nowhereElseToGo("sim/model", control.Plan{Lane: "Harbor"}) {
		t.Fatal("a plan that names a machine can be walked")
	}
	if plain.nowhereElseToGo("sim/model", control.Plan{Alts: []control.Alternative{{Lane: "Harbor"}}}) {
		t.Fatal("a plan with an alternative can be walked")
	}

	chained := pacedClientWith(t, http.NotFoundHandler(), func(config *Config) {
		config.Fallbacks = []string{"sim/other"}
	})
	if chained.nowhereElseToGo("sim/model", control.Plan{}) {
		t.Fatal("a call with a model to hop to has somewhere to go")
	}

	const router = "https://openrouter.ai/api/v1"
	WireLaneSheet(router, "test-key")
	t.Cleanup(func() { lanes.WireSheet("", "", nil, false) })
	routed := pacedClientWith(t, http.NotFoundHandler(), func(config *Config) {
		config.BaseURL = router
	})
	if routed.nowhereElseToGo("sim/model", control.Plan{}) {
		t.Fatal("a base that serves a pool of machines has somewhere to go")
	}
}
