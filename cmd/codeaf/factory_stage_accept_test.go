package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	factoryrun "github.com/Agent-Field/codeaf/internal/factory/run"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/factory/verification"
)

func unresolvedIn(notes []string) []string {
	var out []string
	for _, n := range notes {
		if rest, ok := strings.CutPrefix(n, verification.FailurePrefix); ok {
			out = append(out, strings.TrimSpace(rest))
		}
	}
	return out
}

// What the owner accepted on an earlier step is not held against a later one:
// the same check failing in the same words. Any other failure still is.
func TestAnAcceptedFailureDoesNotBlockALaterStep(t *testing.T) {
	root, file, run := repairCheckFixture(t)
	door := &receiptStageDoor{requireFresh: true}
	c := stageConversation{file: file, dir: root, verification: door}
	run("CHECK_EXIT=1 cargo test --test cli regression")
	notes, _, key := c.VerificationEvidence()
	blocked := unresolvedIn(notes)
	if len(blocked) != 1 || key == "" {
		t.Fatalf("fixture: unresolved %q, key %q", blocked, key)
	}

	door.accepted = blocked
	notes, _, key = c.VerificationEvidence()
	if left := unresolvedIn(notes); len(left) != 0 || key != "" {
		t.Fatalf("the accepted failure still blocks: %q, key %q", left, key)
	}
	if !strings.Contains(strings.Join(notes, "\n"), `"accepted":true`) {
		t.Fatalf("the receipt does not say accepted:\n%s", strings.Join(notes, "\n"))
	}

	// A different failing check is new, and blocks.
	run("CHECK_EXIT=1 cargo test --test cli other")
	notes, _, key = c.VerificationEvidence()
	if left := unresolvedIn(notes); len(left) != 1 || left[0] == blocked[0] || key == "" {
		t.Fatalf("a new failure was waived with the accepted one: %q", left)
	}
}

// The factory's own comparison clears a failing Go test the base already
// fails, and the step's report says so; a measurement of another checkout
// clears nothing.
func TestAFailureTheFactoryFoundOnTheBaseDoesNotBlock(t *testing.T) {
	root, file, run := repairCheckFixture(t)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte("#!/bin/sh\necho 'FAIL example.com/p'\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	base := strings.TrimSpace(gitT(t, root, "rev-parse", "HEAD"))
	if err := os.WriteFile(filepath.Join(root, "code.txt"), []byte("the change"), 0600); err != nil {
		t.Fatal(err)
	}
	run("export PATH=" + repairShellQuote(bin) + ":\"$PATH\"; go test ./... -count=1")
	c := stageConversation{file: file, dir: root, verification: &receiptStageDoor{requireFresh: true, baselineCommit: base}}
	notes, _, _ := c.VerificationEvidence()
	if left := unresolvedIn(notes); len(left) == 0 {
		t.Fatalf("fixture: the failing go test does not block:\n%s", strings.Join(notes, "\n"))
	}

	state, err := verification.SnapshotAt(root)
	if err != nil {
		t.Fatal(err)
	}
	checks, err := verification.ReadIn(file, root)
	if err != nil {
		t.Fatal(err)
	}
	latest, _ := verification.RequiredChecks(checks, state, true)
	stream := func(action, test, output string) string {
		raw, _ := json.Marshal(struct{ Action, Package, Test, Output string }{action, "example.com/p", test, output})
		return string(raw)
	}
	failing := strings.Join([]string{
		stream("start", "", ""), stream("run", "TestOld", ""), stream("output", "TestOld", "    p_test.go:3: wrong\n"),
		stream("fail", "TestOld", ""), stream("output", "", "FAIL\n"), stream("fail", "", ""),
	}, "\n")
	fake := func(context.Context, string, []string, []string) (string, int, error) { return failing, 1, nil }
	if n, err := verification.MeasureBase(context.Background(), file, root, latest, state, base, fake); err != nil || n != 1 {
		t.Fatalf("cleared %d: %v", n, err)
	}
	notes, _, key := c.VerificationEvidence()
	if left := unresolvedIn(notes); len(left) != 0 || key != "" {
		t.Fatalf("a failure found on the base still blocks: %q", left)
	}
	if !strings.Contains(strings.Join(notes, "\n"), verification.BaselineNotePrefix+base) {
		t.Fatalf("the report does not say the failure is on the base:\n%s", strings.Join(notes, "\n"))
	}

	// The change moves on: that measurement is of another checkout.
	if err := os.WriteFile(filepath.Join(root, "code.txt"), []byte("a later change"), 0600); err != nil {
		t.Fatal(err)
	}
	notes, _, _ = c.VerificationEvidence()
	if left := unresolvedIn(notes); len(left) == 0 {
		t.Fatal("a measurement of an earlier checkout cleared this one")
	}
}

type owedAskConversation struct {
	*stageConversation
	done   chan struct{}
	cancel context.CancelFunc
	once   sync.Once
}

func (c *owedAskConversation) Send(context.Context, string) error { return nil }
func (c *owedAskConversation) Note(context.Context, string) error { return nil }
func (c *owedAskConversation) Spent() float64                     { return 0 }
func (c *owedAskConversation) Model() string                      { return "" }
func (c *owedAskConversation) LastModel() string                  { return "" }
func (c *owedAskConversation) Captions(context.Context) <-chan string {
	return nil
}
func (c *owedAskConversation) Wait(ctx context.Context) error {
	select {
	case <-c.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (c *owedAskConversation) Close() {
	c.once.Do(func() {
		if c.verification != nil {
			c.verification.closeVerification()
		}
		if c.cancel != nil {
			c.cancel()
		}
	})
}

type owedAskMaker struct {
	open func(ctx context.Context, spec factoryrun.ConversationSpec) (factoryrun.Conversation, error)
}

func (m owedAskMaker) Open(ctx context.Context, spec factoryrun.ConversationSpec) (factoryrun.Conversation, error) {
	return m.open(ctx, spec)
}

func TestStepWithOwedCheckCannotAskPersonToWaiveAndGetsEngineDecisionCard(t *testing.T) {
	root, file, run := repairCheckFixture(t)
	bin := t.TempDir()
	// A build/vet error (not a failing named Go test): MeasureBase cannot clear
	// it automatically, so a person must decide.
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte("#!/bin/sh\necho '# examples/go_agent_nodes'\necho 'missing go.sum entry for module'\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	base := strings.TrimSpace(gitT(t, root, "rev-parse", "HEAD"))
	if err := os.WriteFile(filepath.Join(root, "code.txt"), []byte("change"), 0600); err != nil {
		t.Fatal(err)
	}

	var askMu sync.Mutex
	var askReply string
	var askErr error
	var brief string

	maker := owedAskMaker{open: func(ctx context.Context, spec factoryrun.ConversationSpec) (factoryrun.Conversation, error) {
		askMu.Lock()
		brief = spec.Brief
		askMu.Unlock()
		door := &receiptStageDoor{
			StageDoor:      spec.Stage,
			file:           file,
			dir:            root,
			repair:         spec.VerifyRepair,
			requireFresh:   spec.VerifyChecks,
			baselineCommit: spec.BaselineCommit,
			accepted:       spec.AcceptedFailures,
		}
		turnCtx, cancel := context.WithCancel(ctx)
		conv := &owedAskConversation{
			stageConversation: &stageConversation{file: file, dir: root, verification: door},
			done:              make(chan struct{}),
			cancel:            cancel,
		}
		go func() {
			defer close(conv.done)
			run("export PATH=" + repairShellQuote(bin) + ":\"$PATH\"; go test ./...")
			if err := door.Report(turnCtx, factory.StageResult{Done: true, Output: "own tests pass"}); err == nil {
				t.Errorf("guard accepted done:true despite owed go test failure")
				return
			}
			said, err := door.Ask(turnCtx, factory.Asked{
				Question: "Is the pre-existing go_agent_nodes go test ./... failure accepted as out of scope so the test step can go green?",
				Options:  []string{"Accept as out of scope (recommended)", "Allow go.sum repair in the PR", "Leave test step blocked"},
				Pick:     "Accept as out of scope (recommended)",
				Person:   true,
			})
			askMu.Lock()
			askReply, askErr = said, err
			askMu.Unlock()
		}()
		return conv, nil
	}}

	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runner := factoryrun.New(factoryrun.Options{
		Store:   st,
		Workdir: func(factory.Item) (string, error) { return root, nil },
		Exec:    map[factory.StageKind]factoryrun.Executor{factory.StageChat: factoryrun.NewChatExecutor(maker)},
	})

	stage := factory.Stage{Name: "test", Kind: factory.StageChat, Until: factory.UntilNoNewFailures, Max: 3, On: true, Ask: "run tests"}
	id, err := st.Add(context.Background(), factory.Item{
		Kind:       factory.KindIssue,
		Num:        1181,
		Title:      "fix example check",
		Repo:       "Agent-Field/agentfield",
		Assignee:   "abirabbas",
		Tier:       factory.TierOwner,
		Autonomy:   factory.AutonomyAuto,
		ChangeBase: base,
		Stages:     []factory.Stage{stage},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Stop(id) })
	if err := runner.Launch(id); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(10 * time.Second)
	var held factory.Item
	for time.Now().Before(deadline) {
		it, err := st.Get(id)
		if err == nil && (it.State == factory.StateNeedsYou || it.State == factory.StateLanded) {
			held = it
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if held.State != factory.StateNeedsYou {
		t.Fatalf("job state = %q, want %q (question=%q qkind=%q)", held.State, factory.StateNeedsYou, held.Question, held.QKind)
	}
	if held.QKind != factory.QKindOutOfAttempts {
		t.Fatalf("qkind = %q, want %q (step question was offered instead of engine decision card: question=%q asking=%+v)", held.QKind, factory.QKindOutOfAttempts, held.Question, held.Asking)
	}
	if held.Asking != nil {
		t.Fatalf("step question was kept on item: %+v", held.Asking)
	}
	if !factory.OffersAccept(held) {
		t.Fatalf("engine decision card does not offer Accept as is: question=%q phase=%+v", held.Question, held.Stream.Phases[0])
	}
	if held.Stream.Phases[0].Round != 1 {
		t.Fatalf("round = %d, want 1 (engine card should appear at once)", held.Stream.Phases[0].Round)
	}
	askMu.Lock()
	gotReply, gotErr, gotBrief := askReply, askErr, brief
	askMu.Unlock()
	if gotErr != nil || !strings.HasPrefix(gotReply, "nothing was asked and the person saw no question:") {
		t.Fatalf("ask reply = %q err = %v; want refusal", gotReply, gotErr)
	}
	if !strings.Contains(gotBrief, "Never ask to waive a failing check") {
		t.Fatalf("test brief does not warn against calling ask to waive failing checks:\n%s", gotBrief)
	}

	if err := runner.Answer(id, true, factory.ChoiceAccept); err != nil {
		t.Fatalf("accept failed: %v", err)
	}
	var landed factory.Item
	for time.Now().Before(deadline) {
		it, err := st.Get(id)
		if err == nil && it.State == factory.StateLanded {
			landed = it
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if landed.State != factory.StateLanded {
		t.Fatalf("after Accept as is: state = %q, want %q", landed.State, factory.StateLanded)
	}
	ph := landed.Stream.Phases[0]
	if ph.Accepted == nil || ph.Accepted.By != factory.AcceptedByOwner || ph.Accepted.Handle != "abirabbas" || len(ph.Accepted.Checks) != 1 {
		t.Fatalf("recorded acceptance = %+v, want owner acceptance bound to 1 check", ph.Accepted)
	}
	if got := factory.AcceptedFailures(landed); len(got) != 1 || !strings.Contains(got[0], "go") {
		t.Fatalf("AcceptedFailures = %q, want 1 accepted go test failure", got)
	}
	if val := factory.AcceptedValidation(landed); !strings.Contains(val, "accepted by the owner as it stands") || !strings.Contains(val, "go test ./...") {
		t.Fatalf("AcceptedValidation = %q, want owner acceptance listing go test ./...", val)
	}
}

func TestVerificationStepWithoutOwedChecksCanStillAsk(t *testing.T) {
	root, file, run := repairCheckFixture(t)
	parent := &repairReportDoor{}
	door := &receiptStageDoor{StageDoor: parent, file: file, dir: root, requireFresh: true}

	// Before any check fails, Ask forwards normally.
	if got, err := door.Ask(t.Context(), factory.Asked{Question: "Which fixture?"}); err != nil || got != "manager answered" {
		t.Fatalf("ask before failing check = %q %v, want manager answered", got, err)
	}

	// Passing check: Ask still forwards normally.
	run("cargo test --test cli ok")
	if got, err := door.Ask(t.Context(), factory.Asked{Question: "Which fixture?"}); err != nil || got != "manager answered" {
		t.Fatalf("ask after passing check = %q %v, want manager answered", got, err)
	}

	// Failing check already accepted by the owner on an earlier step: Ask still forwards.
	run("CHECK_EXIT=1 cargo test --test cli known")
	notes, _, _ := (&stageConversation{file: file, dir: root, verification: door}).VerificationEvidence()
	door.accepted = unresolvedIn(notes)
	if len(door.accepted) != 1 {
		t.Fatalf("fixture: unresolved %q", door.accepted)
	}
	if got, err := door.Ask(t.Context(), factory.Asked{Question: "Which fixture?"}); err != nil || got != "manager answered" {
		t.Fatalf("ask after accepted check = %q %v, want manager answered", got, err)
	}
}
