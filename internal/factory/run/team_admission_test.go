package run_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	legacy "github.com/Agent-Field/codeaf/internal/factory/legacy/run"
	"github.com/Agent-Field/codeaf/internal/factory/run"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestBenchRechecksTeamPolicyWhenQueueDrains(t *testing.T) {
	// bench is a runner as this test drives it: it launches jobs and says
	// which it still holds.
	type bench interface {
		Launch(int) error
		Running(int) bool
	}
	type execute func(context.Context, int) (factory.StageResult, error)
	runners := map[string]func(*store.Store, execute) bench{
		"current": func(st *store.Store, exec execute) bench {
			return run.New(run.Options{Store: st, Benches: 1, Exec: map[factory.StageKind]run.Executor{
				factory.StageChat: run.ExecutorFunc(func(ctx context.Context, job run.Job) (factory.StageResult, error) {
					return exec(ctx, job.Item.ID)
				}),
			}})
		},
		"legacy": func(st *store.Store, exec execute) bench {
			return legacy.New(legacy.Options{Store: st, Benches: 1, Exec: map[factory.StageKind]legacy.Executor{
				factory.StageChat: legacy.ExecutorFunc(func(ctx context.Context, job legacy.Job) (factory.StageResult, error) {
					return exec(ctx, job.Item.ID)
				}),
			}})
		},
	}
	for name, runner := range runners {
		t.Run(name, func(t *testing.T) {
			st, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			jobs := make([]int, 3)
			for i := range jobs {
				it, err := st.Create(factory.Item{Title: "Work", Repo: "acme/api", SelectedPipeline: "checks",
					Stages: []factory.Stage{{Name: "check", On: true, Kind: factory.StageChat, Until: "done"}}})
				if err != nil {
					t.Fatal(err)
				}
				jobs[i] = it.ID
			}
			if _, err := st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
				all["ws_team"] = factory.OrgWorkstream{Name: "Team", Owner: factory.WorkstreamOwner{Kind: "team", ID: "tm_test"}, Jobs: []int{jobs[1]}}
				return []string{"ws_team"}, nil
			}); err != nil {
				t.Fatal(err)
			}
			policy, err := st.PatchOrgTeamResourcePolicy("tm_test", 0, map[string][]string{"pipelines": {"acme/api:checks"}})
			if err != nil {
				t.Fatal(err)
			}
			calls := make(chan int, 10)
			unblock := make(chan struct{})
			defer func() {
				select {
				case <-unblock:
				default:
					close(unblock)
				}
			}()
			r := runner(st, func(ctx context.Context, id int) (factory.StageResult, error) {
				calls <- id
				if id == jobs[0] {
					<-unblock
				}
				return factory.StageResult{Done: true}, nil
			})
			// THE TEST ENDS WITH ITS BENCH. Job 2 is still on it, and job 0 still
			// saving its end, when job 2 reaches the executor; the store is in
			// this test's folder, so every job is waited out before it goes.
			t.Cleanup(func() {
				for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
					if !slices.ContainsFunc(jobs, r.Running) {
						return
					}
				}
				t.Error("a job was still running when the test ended")
			})
			next := func() int {
				t.Helper()
				select {
				case id := <-calls:
					return id
				case <-time.After(10 * time.Second):
					t.Fatal("bench did not reach the executor")
					return 0
				}
			}
			for i, id := range jobs {
				if err := r.Launch(id); err != nil {
					t.Fatal(err)
				}
				if i == 0 && next() != id {
					t.Fatal("first job did not occupy the bench")
				}
			}
			if _, err := st.PatchOrgTeamResourcePolicy("tm_test", policy.Revision, map[string][]string{"pipelines": {}}); err != nil {
				t.Fatal(err)
			}
			close(unblock)
			if got := next(); got != jobs[2] {
				t.Fatalf("job %d reached the executor after the policy changed; want job %d", got, jobs[2])
			}
		})
	}
}
