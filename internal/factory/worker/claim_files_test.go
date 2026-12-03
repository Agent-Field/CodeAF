package worker_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/run"
)

// A PROOF STEP'S SCREENSHOT REACHES THE FACTORY WITH ITS CLAIM, over the same
// road a runner on another machine takes: the step names the file, its door
// keeps the bytes on the runner's machine, the worker hands them to the
// factory before the report that names them, and the factory's job holds the
// claim with the file and the file's bytes.
func TestAProofScreenshotReachesTheFactoryWithItsClaim(t *testing.T) {
	shot := []byte("\x89PNG\r\n\x1a\n a screenshot's bytes")
	want := factory.DescribeClaimFile("proof-live.png", shot)
	maker := &run.FakeMaker{Script: func(ctx context.Context, c *run.FakeConversation) {
		if err := os.WriteFile(filepath.Join(c.Spec.Dir, "proof-live.png"), shot, 0o600); err != nil {
			t.Error(err)
			return
		}
		claim := factory.Claim{Text: "the slider bounces", OK: true, Evidence: "proof-live.png shows it", Medium: "screenshot",
			Files: []factory.ClaimFile{{Source: "proof-live.png"}}}
		if err := c.Spec.Stage.Report(ctx, factory.StageResult{Done: true, Claims: []factory.Claim{claim}}); err != nil {
			t.Errorf("report refused: %v", err)
		}
	}}
	g := newRigWith(t, nil, func(o *run.Options) { o.Exec[factory.StageChat] = run.NewChatExecutor(maker) })
	id := g.add(t, factory.Stage{Name: "proof", Kind: factory.StageChat, Ask: "show the slider bounces", On: true, Until: factory.UntilDone})
	if err := g.floor.Launch(id); err != nil {
		t.Fatal(err)
	}
	it := g.waitFor(t, id, factory.StateShipped)
	if len(it.Proof) != 1 || len(it.Proof[0].Files) != 1 || it.Proof[0].Files[0] != want {
		t.Fatalf("proof on the factory = %+v, want the screenshot %+v", it.Proof, want)
	}
	data, found, err := g.st.ClaimFileData(id, want.ID)
	if err != nil || !found || !bytes.Equal(data, shot) {
		t.Fatalf("the factory keeps %q found=%v err=%v", data, found, err)
	}
}
