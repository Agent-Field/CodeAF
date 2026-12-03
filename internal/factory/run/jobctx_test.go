package run

import (
	"context"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/jobctx"
)

// Everything a job's run does is done under a context that names the job, so
// each model call it makes is booked to the job at the organization's door.
func TestAJobsStepsRunUnderAContextNamingTheJob(t *testing.T) {
	named := make(chan int, 4)
	g := newRig(t, map[factory.StageKind]Executor{
		factory.StageChat: ExecutorFunc(func(ctx context.Context, job Job) (factory.StageResult, error) {
			named <- jobctx.Of(ctx)
			return done(""), nil
		}),
	}, nil)
	id := g.add("fix", chat("write"))
	if err := g.r.Launch(id); err != nil {
		t.Fatal(err)
	}
	if got := <-named; got != id {
		t.Fatalf("the step ran under job %d, want %d", got, id)
	}
}
