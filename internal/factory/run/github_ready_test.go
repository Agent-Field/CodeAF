package run

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/publish"
)

// githubRig is a two-step job whose publisher answers refusal, counting the
// model calls its steps make.
func githubRig(t *testing.T, refusal error) (*rig, int, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	g := newRig(t, map[factory.StageKind]Executor{
		factory.StageChat: ExecutorFunc(func(context.Context, Job) (factory.StageResult, error) {
			calls.Add(1)
			return done("ok"), nil
		}),
	}, func(o *Options) {
		o.Publisher = func(context.Context, factory.Item) (PublishTarget, error) {
			return PublishTarget{}, refusal
		}
	})
	id := g.add("Fix the footer", chat("plan"), chat("write"))
	if err := g.st.Update(id, func(it *factory.Item) error {
		it.Repo, it.Autonomy, it.Cap = "acme/shop", factory.AutonomyAuto, 10
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return g, id, &calls
}

// waitStopped waits for the job's drive to end and answers the job.
func (g *rig) waitStopped(id int) factory.Item {
	g.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if !g.r.Running(id) {
			if it, err := g.st.Get(id); err == nil && (it.Failure != nil || it.State == factory.StateLanded) {
				return it
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	it, _ := g.st.Get(id)
	g.t.Fatalf("job %d never stopped: %s", id, it.State)
	return it
}

// Jobs 34 and 35 (2026-12-15) ran all six steps on a computer with no GitHub
// connected, and only their publish said so, an hour before they were
// dropped. The publish's own sentence is now on the job before its first
// round, and the job still works.
func TestAJobOnAComputerWithNoGitHubIsToldAtItsStart(t *testing.T) {
	const why = "Connect GitHub on this computer to publish acme/shop."
	g, id, calls := githubRig(t, &publish.Error{Code: factory.PublishGitHubNotConnected, Err: errors.New(why)})
	if err := g.r.Launch(id); err != nil {
		t.Fatal(err)
	}
	it := g.waitStopped(id)
	if n := calls.Load(); n != 2 {
		t.Fatalf("the job made %d model calls, want both steps run", n)
	}
	if it.Failure != nil {
		t.Fatalf("the warning stopped the job: %+v", it.Failure)
	}
	if said := githubSaid(it); said != githubWarning+why {
		t.Fatalf("the job says %q, want the publish's sentence", said)
	}
}

// githubSaid is the job's GitHub warning, "" when it has none.
func githubSaid(it factory.Item) string {
	if it.Stream == nil {
		return ""
	}
	for _, line := range it.Stream.Log {
		if strings.HasPrefix(line.Text, githubWarning) {
			return line.Text
		}
	}
	return ""
}

// A GitHub that is slow or down, or a different refusal, is publishing's to
// report in its own time: the work goes on.
func TestAJobWhoseGitHubCannotBeReadNowStillRuns(t *testing.T) {
	for name, refusal := range map[string]error{
		"down":  errors.New("dial tcp: i/o timeout"),
		"other": &publish.Error{Code: "rate_limited", Err: errors.New("GitHub asked us to slow down")},
	} {
		t.Run(name, func(t *testing.T) {
			g, id, calls := githubRig(t, refusal)
			if err := g.r.Launch(id); err != nil {
				t.Fatal(err)
			}
			it := g.waitState(id, factory.StateLanded)
			if n := calls.Load(); n != 2 {
				t.Fatalf("the job made %d model calls, want both steps run", n)
			}
			if said := githubSaid(it); said != "" {
				t.Fatalf("a GitHub that cannot be read now was reported as refused: %q", said)
			}
		})
	}
}

// A job a person will publish, or one that changes nothing, is not warned: the
// person meets the sentence at their publish, and there is nothing to publish.
func TestOnlyAJobThatPublishesByItselfIsCheckedForGitHub(t *testing.T) {
	refusal := &publish.Error{Code: factory.PublishGitHubNotConnected, Err: errors.New("Connect GitHub")}
	for name, tweak := range map[string]func(*factory.Item){
		"manual":   func(it *factory.Item) { it.Autonomy = factory.AutonomyManual },
		"no write": func(it *factory.Item) { it.Stages = it.Stages[:1] },
	} {
		t.Run(name, func(t *testing.T) {
			g, id, calls := githubRig(t, refusal)
			if err := g.st.Update(id, func(it *factory.Item) error { tweak(it); return nil }); err != nil {
				t.Fatal(err)
			}
			if err := g.r.Launch(id); err != nil {
				t.Fatal(err)
			}
			it := g.waitStopped(id)
			if said := githubSaid(it); said != "" || calls.Load() == 0 {
				t.Fatalf("the job was warned about GitHub (%q) after %d calls", said, calls.Load())
			}
		})
	}
}
