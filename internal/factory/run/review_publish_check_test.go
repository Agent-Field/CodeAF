package run

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/client"
)

func TestReviewPublishCheckNoStop(t *testing.T) {
	for _, scenario := range []string{"healthy", "old_factory_404", "transient_503"} {
		t.Run(scenario, func(t *testing.T) {
			var checks atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := checks.Add(1)
				if scenario == "old_factory_404" {
					http.NotFound(w, r)
					return
				}
				if scenario == "transient_503" && n == 1 {
					http.Error(w, "temporary outage", http.StatusServiceUnavailable)
					return
				}
				w.WriteHeader(http.StatusOK)
			}))
			defer srv.Close()
			g := newPublishRig(t, factory.Item{Num: 12, Kind: factory.KindIssue, Repo: "acme/api", Title: "Publish without Stop"})
			worker := client.Open(srv.URL, "").Worker("credential")
			g.r.SetPublishCheck(g.id, func(ctx context.Context) error { return worker.CheckPublish(ctx, "valid-lease") })
			if err := g.r.Publish(g.id, testTrailer); err != nil {
				t.Fatal(err)
			}
			it := g.settle(t)
			if it.State != factory.StateShipped || it.PullRequest == nil {
				t.Fatalf("no Stop: publish refused; state=%s status=%+v checks=%d requests=%d error=%q", it.State, it.PublishStatus, checks.Load(), len(g.src.got), it.PublishError)
			}
		})
	}
}

func TestPublishCheckOutageAllowsStopWhilePublishing(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "authority unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	g := newPublishRig(t, factory.Item{Num: 12, Kind: factory.KindIssue, Repo: "acme/api", Title: "Hold publication"})
	w := client.Open(server.URL, "").Worker("credential")
	g.r.SetPublishCheck(g.id, func(ctx context.Context) error { return w.CheckPublish(ctx, "valid-lease") })
	t.Cleanup(func() { _ = g.r.Stop(g.id) })
	if err := g.r.Publish(g.id, testTrailer); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		it, err := g.st.Get(g.id)
		if err != nil {
			t.Fatal(err)
		}
		if it.PublishError != "" {
			t.Fatalf("unavailable boundary failed publication: %s", it.PublishError)
		}
		explained := false
		for _, line := range it.Stream.Log {
			explained = explained || strings.Contains(line.Text, "could not confirm Stop before publishing; work held, retrying")
		}
		if explained {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("publication did not explain its wait")
		}
		time.Sleep(10 * time.Millisecond)
	}
	stopped := make(chan error, 1)
	go func() { stopped <- g.r.Stop(g.id) }()
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("publication retry held the row lock against Stop")
	}
	it := g.settle(t)
	if !factory.StoppedByPerson(it) || len(g.src.got) != 0 {
		t.Fatalf("held publication escaped Stop: item=%+v writes=%d", it, len(g.src.got))
	}
}

// THE HOLD HAS AN END. A factory that keeps the lease alive but never answers
// the Stop check would hold the work for good; after publishHoldLimit the
// write gives up and says nothing was written, as it did before it waited.
func TestPublishCheckOutageHoldEndsAfterItsLimit(t *testing.T) {
	was := publishHoldLimit
	publishHoldLimit = 300 * time.Millisecond
	t.Cleanup(func() { publishHoldLimit = was })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "authority unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	g := newPublishRig(t, factory.Item{Num: 13, Kind: factory.KindIssue, Repo: "acme/api", Title: "Hold publication, then give up"})
	w := client.Open(server.URL, "").Worker("credential")
	g.r.SetPublishCheck(g.id, func(ctx context.Context) error { return w.CheckPublish(ctx, "valid-lease") })
	t.Cleanup(func() { _ = g.r.Stop(g.id) })
	if err := g.r.Publish(g.id, testTrailer); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		it, err := g.st.Get(g.id)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(it.PublishError, "nothing was written") {
			if len(g.src.got) != 0 {
				t.Fatalf("a write went out without a Stop check: %d", len(g.src.got))
			}
			if strings.Contains(it.PublishError, "work held, retrying") {
				t.Fatalf("the given-up write still says it is held: %q", it.PublishError)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the hold never ended: publish error %q", it.PublishError)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
