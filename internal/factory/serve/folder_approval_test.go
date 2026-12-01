package serve_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
)

// personalWithoutGitHub is a Personal factory on this computer that never
// connected GitHub: its seam has no forge, so the person has no forge handle.
func personalWithoutGitHub(t *testing.T) *v2Jobs {
	t.Helper()
	f := newV2Jobs(t)
	f.h.Close()
	f.seam.GitHub = nil
	f.cfg.Mode, f.cfg.LoopbackTrust = api.FactorySolo, nil
	f.h = serve.New(f.seam, f.cfg)
	t.Cleanup(func() { f.h.Close() })
	return f
}

func (f *v2Jobs) landedForApproval(t *testing.T, repo string) factory.Item {
	t.Helper()
	return f.create(t, factory.Item{Repo: repo, Autonomy: factory.AutonomyManual, State: factory.StateLanded, HeadCommit: approvedHead,
		Proof:  []factory.Claim{{Text: "true passes", OK: true}},
		Stream: &factory.Stream{Log: []factory.LogLine{{Text: "branch: factory/1-tidy"}}}})
}

// A MANUAL FOLDER JOB IS APPROVED FROM THIS COMPUTER WITH GITHUB DISCONNECTED
// (review of live round 4): the person on this computer has no forge handle,
// and the record refused an approval without one, so the job held at its proof
// gate forever. The approval is recorded under the reserved local name, which
// is never a forge identity, and the job finishes on its local branch. Only
// that one approval is widened to the local name: a job on a repository still
// needs a forge handle, and a caller from another machine is still refused.
func TestAManualFolderJobIsApprovedOnThisComputerWithoutGitHub(t *testing.T) {
	f := personalWithoutGitHub(t)
	dir := t.TempDir()
	it := f.landedForApproval(t, dir)
	if w := keyedRequest(f.h, fmt.Sprintf("/v1/jobs/%d/approve", it.ID), `{"commit":"`+approvedHead+`"}`, "approve-folder"); w.Code != 200 {
		t.Fatalf("approve = %d %s", w.Code, w.Body)
	}
	f.clock.Add(int64(factory.ApprovalUndo))
	checkJSON(t, verbRequest(f.h, "GET", "/v1/queue", ""), 200)
	done, err := f.st.Get(it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done.State != factory.StateShipped || done.PullRequest != nil || done.Publishing {
		t.Fatalf("approved folder job = state %q pr %+v publishing %v", done.State, done.PullRequest, done.Publishing)
	}
	trailer, err := f.rec.Trailer(context.Background(), it.ID)
	if err != nil || !strings.Contains(trailer, "@"+factory.LocalRunnerHandle) {
		t.Fatalf("approval receipt = %q, %v; want it under %q", trailer, err, factory.LocalRunnerHandle)
	}

	repoJob := f.landedForApproval(t, "acme/api")
	if w := keyedRequest(f.h, fmt.Sprintf("/v1/jobs/%d/approve", repoJob.ID), `{"commit":"`+approvedHead+`"}`, "approve-repo"); w.Code == 200 {
		t.Fatalf("a repository job was approved with no forge handle: %s", w.Body)
	}
	if got, _ := f.st.Get(repoJob.ID); got.State != factory.StateLanded {
		t.Fatalf("repository job = %q, want it still waiting", got.State)
	}

	far := f.landedForApproval(t, t.TempDir())
	r := keyedRequestFrom(f.h, "192.0.2.1:1234", fmt.Sprintf("/v1/jobs/%d/approve", far.ID), `{"commit":"`+approvedHead+`"}`, "approve-far")
	if r.Code == 200 {
		t.Fatalf("a caller on another machine approved a folder job: %s", r.Body)
	}
	if got, _ := f.st.Get(far.ID); got.State != factory.StateLanded {
		t.Fatalf("folder job approved from another machine = %q, want it still waiting", got.State)
	}
}
