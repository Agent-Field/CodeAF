package worker_test

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/run"
)

func TestPublishCheckOutageDoesNotSpendARound(t *testing.T) {
	for _, scenario := range []string{"slow", "timeout", "503", "round_timeout"} {
		t.Run(scenario, func(t *testing.T) {
			var checks, executions atomic.Int32
			g := newRigWithDelivery(t, nil, func(o *run.Options) {
				o.Exec[factory.StageAgentField] = run.ExecutorFunc(func(context.Context, run.Job) (factory.StageResult, error) {
					executions.Add(1)
					return factory.StageResult{Done: true, Output: "done"}, nil
				})
			}, 20*time.Millisecond, func(w http.ResponseWriter, r *http.Request) bool {
				if !strings.HasSuffix(r.URL.Path, "/publish-check") {
					return false
				}
				n := checks.Add(1)
				if scenario == "503" && n <= 4 {
					http.Error(w, "authority unavailable", http.StatusServiceUnavailable)
					return true
				}
				slowAt := int32(1)
				if scenario == "round_timeout" {
					// The job setup rechecks after its round has been admitted.
					slowAt = 3
				}
				if n == slowAt && scenario != "503" {
					delay := 3 * time.Second
					if scenario == "timeout" || scenario == "round_timeout" {
						delay = 6 * time.Second
					}
					select {
					case <-time.After(delay):
					case <-r.Context().Done():
						return true
					}
				}
				return false
			}, nil, 1)
			id := g.add(t, factory.Stage{Name: "build", Kind: factory.StageAgentField, On: true})
			if err := g.floor.Launch(id); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(12 * time.Second)
			for time.Now().Before(deadline) {
				it, err := g.st.Get(id)
				if err != nil {
					t.Fatal(err)
				}
				if it.Failure != nil || it.Recovery != nil || it.State == factory.StateNew || it.State == factory.StateNeedsYou {
					t.Fatalf("boundary outage changed job: state=%s failure=%+v recovery=%+v stream=%+v", it.State, it.Failure, it.Recovery, it.Stream)
				}
				if it.State == factory.StateShipped {
					if executions.Load() != 1 || it.Stream.Phases[0].Round != 1 || it.Stream.Phases[0].Failure != nil {
						t.Fatalf("boundary spent a round: executions=%d phase=%+v", executions.Load(), it.Stream.Phases[0])
					}
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Fatal("held boundary did not resume after authority recovered")
		})
	}
}

func TestPublishCheckOutageKeepsHeartbeatAndStopWorking(t *testing.T) {
	var checks, beats, executions atomic.Int32
	g := newRigWithDelivery(t, nil, func(o *run.Options) {
		o.Exec[factory.StageAgentField] = run.ExecutorFunc(func(context.Context, run.Job) (factory.StageResult, error) {
			executions.Add(1)
			return factory.StageResult{Done: true}, nil
		})
	}, 20*time.Millisecond, func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/publish-check") {
			checks.Add(1)
			http.Error(w, "authority unavailable", http.StatusServiceUnavailable)
			return true
		}
		if strings.HasSuffix(r.URL.Path, "/heartbeat") {
			beats.Add(1)
		}
		return false
	}, nil, 1)
	id := g.add(t, factory.Stage{Name: "build", Kind: factory.StageAgentField, On: true})
	if err := g.floor.Launch(id); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		it, err := g.st.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if it.Failure != nil {
			t.Fatalf("held boundary failed: %+v", it.Failure)
		}
		words := ""
		if it.Stream != nil {
			for _, line := range it.Stream.Log {
				words += line.Text
			}
		}
		if strings.Contains(words, "could not confirm Stop before publishing; work held, retrying") && beats.Load() >= 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("hold not visible or heartbeat blocked: checks=%d beats=%d stream=%+v", checks.Load(), beats.Load(), it.Stream)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := g.floor.Stop(id); err != nil {
		t.Fatal(err)
	}
	for g.run.Running(id) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	it, err := g.st.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if g.run.Running(id) || !factory.StoppedByPerson(it) || executions.Load() != 0 || it.Stream.Phases[0].Round != 0 {
		t.Fatalf("Stop crossed held boundary: running=%v executions=%d item=%+v", g.run.Running(id), executions.Load(), it)
	}
}
