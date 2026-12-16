package run

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/publish"
)

// ── A JOB THAT WILL PUBLISH BY ITSELF IS TOLD AT ITS START IF IT CANNOT ──
//
// On 2026-12-15 two playground jobs ran all six steps, then their publish was
// refused because the computer that ran them had no GitHub connected; they
// waited an hour unnoticed and were dropped (jobs 34 and 35). The connection
// was read only at publish ([Runner.publish]). So each drive asks for the
// publish target first ([Options.Publisher]): a computer with no GitHub
// connection, or one connected as someone other than the job's person, puts
// the publish's own sentence on the job before its first round, while the
// person can still connect it, and the job works on. Its publish then goes
// ahead, or waits for the person as before.
//
// IT WARNS AND NEVER STOPS. A stop here would itself be a new wait before any
// work, on every computer that runs Auto jobs it will not publish from.
//
// ONLY THOSE TWO ANSWERS ARE SAID. GitHub being slow or down, or a job that
// publishes nowhere, is publishing's to say in its own time.
//
// ONLY A JOB THAT WILL PUBLISH BY ITSELF IS CHECKED: one in Auto with a write
// step (jobs 34 and 35 were both). In Manual the person approves the publish
// and meets the same sentence there, and a job that changes nothing has
// nothing to publish.

// githubReadyWait bounds the check: it reads the connection and asks GitHub
// once who it speaks for.
const githubReadyWait = 20 * time.Second

// githubReady answers the refusal that would stop this job's publish for its
// GitHub connection, nil when there is none or it cannot be known now.
func (r *Runner) githubReady(ctx context.Context, it factory.Item) error {
	if r.opts.Publisher == nil || factory.IsFolderRepo(it.Repo) || factory.AgentFieldPipeline(it) || !factory.Automatic(it) || !writes(it) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, githubReadyWait)
	defer cancel()
	_, err := r.opts.Publisher(ctx, it)
	var coded *publish.Error
	if errors.As(err, &coded) && (coded.Code == factory.PublishGitHubNotConnected || coded.Code == factory.PublishGitHubOtherAccount) {
		return err
	}
	return nil
}

// githubWarning opens the publish's refusal for a job that will be refused.
const githubWarning = "This job will not be able to publish from this computer: "

// warnGitHub puts the publish's refusal on the job, before its first round,
// when its publish would be refused for its GitHub connection.
func (lp *floorLoop) warnGitHub(c *loopCtl) {
	it, err := lp.r.opts.Store.Get(c.id)
	if err != nil {
		return
	}
	if refusal := lp.r.githubReady(c.ctx, it); refusal != nil {
		line := githubWarning + strings.TrimSpace(refusal.Error())
		lp.say(c, "said", line)
		lp.tell(c.id, line)
	}
}

// writes says the job's run has a write step that is on.
func writes(it factory.Item) bool {
	for _, st := range it.Stages {
		if st.On && strings.EqualFold(stageLabel(st), writeStep) {
			return true
		}
	}
	return false
}
