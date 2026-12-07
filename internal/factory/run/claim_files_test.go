package run

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// keptFiles is a job's keeper that remembers what it was handed.
type keptFiles struct {
	mu   sync.Mutex
	kept map[string][]byte
}

func (k *keptFiles) keep(id string, data []byte) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.kept == nil {
		k.kept = map[string][]byte{}
	}
	k.kept[id] = append([]byte(nil), data...)
	return nil
}

func screenshot(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 1280, 800))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// A proof claim that names its screenshot is held with the file described,
// and the file's bytes are kept with the job under its id.
func TestAClaimsScreenshotIsKeptWithTheJob(t *testing.T) {
	job := reviewJob()
	job.Dir = t.TempDir()
	keeper := &keptFiles{}
	job.KeepClaimFile = keeper.keep
	data := screenshot(t)
	if err := os.WriteFile(filepath.Join(job.Dir, "proof-live.png"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	maker := &FakeMaker{Script: func(ctx context.Context, c *FakeConversation) {
		claim := factory.Claim{Text: "the slider bounces", OK: true, Evidence: "proof-live.png", Medium: "screenshot",
			Files: []factory.ClaimFile{{Source: "proof-live.png"}}}
		if err := c.Spec.Stage.Report(ctx, factory.StageResult{Done: true, Claims: []factory.Claim{claim}}); err != nil {
			t.Errorf("report refused: %v", err)
		}
	}}
	res, err := NewChatExecutor(maker).Run(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Claims) != 1 || len(res.Claims[0].Files) != 1 {
		t.Fatalf("claims = %+v", res.Claims)
	}
	file := res.Claims[0].Files[0]
	if file.Name != "proof-live.png" || file.Media != "image/png" || file.Width != 1280 || file.Height != 800 || file.Source != "" {
		t.Fatalf("file = %+v", file)
	}
	if !bytes.Equal(keeper.kept[file.ID], data) {
		t.Fatal("the screenshot's bytes were not kept under its id")
	}
}

// A file the step may not hand over, or too many of them, is refused at the
// door, so the model reads `not reported: …` and can put it right.
func TestAClaimsFilesAreRefusedAtTheDoor(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	seven := make([]factory.ClaimFile, factory.ClaimFilesMost+1)
	for i := range seven {
		seven[i].Source = "a.log"
	}
	for _, c := range []struct {
		files []factory.ClaimFile
		says  string
	}{
		{[]factory.ClaimFile{{Source: outside}}, "outside"},
		{[]factory.ClaimFile{{Source: "gone.png"}}, "no file"},
		{seven, "at most 6 files"},
	} {
		job := reviewJob()
		job.Dir = t.TempDir()
		_ = os.WriteFile(filepath.Join(job.Dir, "a.log"), []byte("ok"), 0o600)
		keeper := &keptFiles{}
		job.KeepClaimFile = keeper.keep
		var refused error
		maker := &FakeMaker{Script: func(ctx context.Context, conv *FakeConversation) {
			claim := factory.Claim{Text: "it works", OK: true, Evidence: "see the file", Medium: "transcript", Files: c.files}
			refused = conv.Spec.Stage.Report(ctx, factory.StageResult{Done: true, Claims: []factory.Claim{claim}})
		}}
		res, err := NewChatExecutor(maker).Run(context.Background(), job)
		if err != nil {
			t.Fatal(err)
		}
		if refused == nil || !strings.Contains(refused.Error(), c.says) {
			t.Errorf("files %+v: refusal %v, want one saying %q", c.files, refused, c.says)
		}
		if len(res.Claims) != 0 || len(keeper.kept) != 0 {
			t.Errorf("a refused report was held: %+v, kept %d", res.Claims, len(keeper.kept))
		}
	}
}

// The proof step is told that a claim shown by a screenshot lists the file,
// so the person sees the screenshot rather than a paragraph about it.
func TestTheProofBriefAsksForTheScreenshotFile(t *testing.T) {
	job := reviewJob()
	job.Stage = factory.DefaultRecipe().Stages[factory.StageIndex(factory.DefaultRecipe().Stages, "proof")]
	want := "A claim shown by a screenshot, log or recording lists that file in its files."
	if !strings.Contains(stageBrief(job), want) {
		t.Fatalf("the proof brief does not ask for the files:\n%s", stageBrief(job))
	}
}
