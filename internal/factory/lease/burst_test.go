package lease_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// BenchmarkDeskBurst measures the publish boundary among competing renewals,
// claim attempts and reports. Fixture creation and its writes are not timed.
func BenchmarkDeskBurst(b *testing.B) {
	st, err := store.Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	now := time.Now()
	desk, err := lease.Open(st, lease.Options{Now: func() time.Time { return now }})
	if err != nil {
		b.Fatal(err)
	}
	var held []lease.Lease
	for i := range 150 {
		it, err := st.Create(factory.Item{Title: "burst", Repo: "acme/api", State: factory.StateRunning, Assignee: "sam", Created: now})
		if err != nil {
			b.Fatal(err)
		}
		held = append(held, lease.Lease{ID: fmt.Sprint(i + 1), Job: it.ID, Worker: fmt.Sprint("worker-", i), Handle: "sam", Since: now, HeartbeatAt: now.Add(-lease.RenewalSettles), ExpiresAt: now.Add(lease.DefaultTTL)})
	}
	data, err := json.Marshal(struct {
		Schema int           `json:"schema"`
		Leases []lease.Lease `json:"leases"`
	}{1, held})
	if err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(desk.Path(), data, 0600); err != nil {
		b.Fatal(err)
	}
	var mu sync.Mutex
	var latencies []time.Duration
	b.ResetTimer()
	started := time.Now()
	var group sync.WaitGroup
	for g := range 100 {
		group.Go(func() {
			var samples []time.Duration
			l := held[g]
			for n := g; n < b.N; n += 100 {
				var err error
				switch (n/100 + g) % 4 {
				case 0:
					start := time.Now()
					err = desk.CheckPublish(l.ID, l.Worker)
					samples = append(samples, time.Since(start))
				case 1:
					_, err = desk.Renew(l.ID, l.Worker)
				case 2:
					_, err = desk.Pull(lease.Worker{ID: l.Worker, Handle: l.Handle})
					if errors.Is(err, lease.ErrWorkerBusy) {
						err = nil
					}
				case 3:
					err = desk.Apply(l.ID, l.Worker, false, false, func(*factory.Item) error { return nil })
				}
				if err != nil {
					b.Error(err)
					return
				}
			}
			mu.Lock()
			latencies = append(latencies, samples...)
			mu.Unlock()
		})
	}
	group.Wait()
	elapsed := time.Since(started)
	b.StopTimer()
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	if len(latencies) > 0 {
		b.ReportMetric(float64(latencies[len(latencies)/2].Microseconds())/1000, "publish-p50-ms")
		b.ReportMetric(float64(latencies[(len(latencies)-1)*99/100].Microseconds())/1000, "publish-p99-ms")
	}
	b.ReportMetric(float64(b.N)/elapsed.Seconds(), "calls/s")
}
