package appwire

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const localWireChat = "ch_01M4NDBP10PKPYCZ4R6N636YJY"

// localChatEngine is an organization engine whose server answers one runner
// chat and its pane, and which records the turn it was asked to run.
type localChatEngine struct {
	factoryEngine
	runOn, model, cannot string
	local                *string
	runner               string
	turn                 *OrgChatLocalTurn
	task                 string
	agent                *api.AgentRef
	agents               []api.OrgAgent
	features             []string
	pages                []api.TaskContextPage
	contextErr           error
	callerChanged        bool
	switchWhileReading   bool
}

func (e *localChatEngine) FactoryOrgReadScope(ctx context.Context, _ string) (context.Context, func() error, error) {
	return ctx, func() error {
		if e.callerChanged {
			return Errorf(CodeConflict, "the sign-in changed")
		}
		return ctx.Err()
	}, nil
}

func (e *localChatEngine) FactoryOrgCall(_ context.Context, _ string, req OrgRequest, out any) error {
	switch {
	case req.Path == "/v1/me":
		return json.Unmarshal([]byte(`{"handle":"test-signer"}`), out)
	case strings.HasSuffix(req.Path, "/chats"):
		row, _ := json.Marshal(map[string]any{"chats": []map[string]any{{"id": localWireChat, "run_on": e.runOn, "model": e.model, "task": e.task, "agent": e.agent}}})
		return json.Unmarshal(row, out)
	case strings.Contains(req.Path, "/agent?chat="+localWireChat):
		row, _ := json.Marshal(map[string]any{"id": "ws_a", "chat": localWireChat, "cannot": e.cannot, "local_cannot": e.local})
		return json.Unmarshal(row, out)
	case req.Path == "/v1/agents":
		*out.(*api.OrgAgentList) = api.OrgAgentList{Agents: e.agents}
		return nil
	case req.Path == "/v1/features":
		*out.(*api.Features) = api.Features{Features: e.features}
		return nil
	case strings.HasSuffix(req.Path, "/task-context"):
		*out.(*api.ProjectTaskContext) = api.ProjectTaskContext{Pages: e.pages}
		if e.switchWhileReading {
			e.callerChanged = true
		}
		return e.contextErr
	}
	return Errorf(CodeNotFound, "no")
}

func (e *localChatEngine) OrgRunnerID() string { return e.runner }

func (e *localChatEngine) RunOrgChatLocal(t OrgChatLocalTurn) (OrgChatLocalResult, error) {
	e.turn = &t
	if t.Approval == "" {
		return OrgChatLocalResult{Estimate: &ChatStartEstimate{USD: 0.01, Approval: "tok"}}, nil
	}
	return OrgChatLocalResult{Agent: "a1"}, nil
}

func fenced(local string) *localChatEngine {
	return &localChatEngine{runOn: "runner:mbp", model: "deepseek/deepseek-v4.1-flash", cannot: OrgChatRunsElsewhereWords, local: &local, runner: "mbp"}
}

// factory.org_chat_local_send runs a runner chat's turn on this engine only
// while the chat's run_on names this computer, the pane's cannot is exactly
// the runs-on-your-computer sentence and nothing in local_cannot stops it; it
// runs on the chat's own model, and the engine quotes before it spends.
func TestOrgChatLocalSendRunsOnlyInsideTheFence(t *testing.T) {
	send := func(e Engine, approval string) error {
		raw, _ := json.Marshal(map[string]string{"connection": "c1", "id": "ws_a", "chat": localWireChat, "text": "Hello", "approval": approval})
		_, err := methods["factory.org_chat_local_send"].call(e, raw)
		return err
	}
	e := fenced("")
	if err := send(e, ""); err != nil || e.turn == nil || e.turn.Model != "deepseek/deepseek-v4.1-flash" || e.turn.Text != "Hello" || e.turn.Chat != localWireChat {
		t.Fatalf("quote: %v %+v", err, e.turn)
	}
	if err := send(e, "tok"); err != nil || e.turn.Approval != "tok" {
		t.Fatalf("run: %v %+v", err, e.turn)
	}

	refused := map[string]*localChatEngine{}
	refused["another computer"] = fenced("")
	refused["another computer"].runOn = "runner:desk"
	refused["a server chat"] = fenced("")
	refused["a server chat"].runOn = ""
	refused["a read scope"] = fenced("")
	refused["a read scope"].cannot = "Project agent read scopes require server-run agents."
	refused["no caps read"] = fenced("")
	refused["no caps read"].local = nil
	refused["a budget spent"] = fenced("This workstream has spent its budget.")
	refused["no runner here"] = fenced("")
	refused["no runner here"].runner = ""
	for why, e := range refused {
		if err := send(e, ""); err == nil || e.turn != nil {
			t.Fatalf("%s: ran %+v (%v)", why, e.turn, err)
		}
	}
	if err := send(refused["a budget spent"], ""); err == nil || !strings.Contains(err.Error(), "spent its budget") {
		t.Fatalf("budget refusal = %v", err)
	}
}

// An organization engine that runs runner chats' turns says so, and says
// that a new chat names its own folder (review of PR 3170: a desk that sent
// none was refused on every new chat, and nothing said so).
func TestHelloSaysLocalTurnsRun(t *testing.T) {
	got := withBigWork3Features(Hello{}, fenced(""))
	for _, want := range []string{FeatureOrgChatLocalTurns, FeatureOrgChatLocalWorkspace} {
		if !slices.Contains(got.Features, want) {
			t.Fatalf("hello lacks %s", want)
		}
	}
}

func TestOrgTaskChatLoadsCurrentContextBeforeRun(t *testing.T) {
	e := fenced("")
	e.task = "task_a"
	e.features = []string{api.FeatureOrgPageTaskRead}
	e.pages = []api.TaskContextPage{{ID: "overview", Title: "Overview", Markdown: "No installations."}}
	send := func(approval string) error {
		raw, _ := json.Marshal(map[string]string{"connection": "c1", "id": "ws_a", "chat": localWireChat, "text": "My draft", "approval": approval})
		_, err := methods["factory.org_chat_local_send"].call(e, raw)
		return err
	}
	if err := send(""); err != nil || e.turn == nil || e.turn.Text != "My draft" || len(e.turn.TaskPages) != 1 {
		t.Fatalf("quote did not keep project context separate from the message: %+v (%v)", e.turn, err)
	}
	quoted := e.turn
	e.pages = nil
	if pages, err := quoted.ReadTaskPages(context.Background()); len(pages) != 0 || err != nil {
		t.Fatalf("in-turn read kept revoked pages: %+v (%v)", pages, err)
	}
	e.callerChanged = true
	if _, err := quoted.ReadTaskPages(context.Background()); err == nil {
		t.Fatal("in-turn read accepted a changed sign-in")
	}
	e.callerChanged = false
	if err := send("tok"); err != nil || e.turn == nil || e.turn.Approval != "tok" || len(e.turn.TaskPages) != 0 {
		t.Fatalf("run kept a revoked document: %+v (%v)", e.turn, err)
	}
	e.turn = nil
	e.contextErr = Errorf(CodeForbidden, "no project access")
	if err := send("tok"); err == nil || e.turn != nil {
		t.Fatalf("run ignored the supported server's context denial: %+v (%v)", e.turn, err)
	}
	e.contextErr = nil
	e.switchWhileReading = true
	if err := send(""); err == nil || e.turn != nil {
		t.Fatalf("quote combined two sign-ins: %+v (%v)", e.turn, err)
	}
	e.switchWhileReading, e.callerChanged = false, false
	e.features = nil
	if err := send(""); err != nil || e.turn == nil || len(e.turn.TaskPages) != 0 {
		t.Fatalf("legacy server did not start without document context: %+v (%v)", e.turn, err)
	}
}

func TestOrgChatLocalUsesTheSelectedAgent(t *testing.T) {
	e := fenced("")
	e.agent = &api.AgentRef{ID: "chosen", Name: "Old name"}
	e.agents = []api.OrgAgent{{ID: "other", Name: "Other", Mine: true, Instructions: "Unrelated"}, {ID: "chosen", Name: "Tester", Mine: true, Instructions: "Check the release."}}
	send := func() error {
		raw, _ := json.Marshal(map[string]string{"connection": "c1", "id": "ws_a", "chat": localWireChat, "text": "Hi"})
		_, err := methods["factory.org_chat_local_send"].call(e, raw)
		return err
	}
	if err := send(); err != nil || e.turn == nil || !strings.Contains(e.turn.Persona, "Tester") || !strings.Contains(e.turn.Persona, "Check the release.") || strings.Contains(e.turn.Persona, "Unrelated") || e.turn.Text != "Hi" {
		t.Fatalf("named turn: %v %+v", err, e.turn)
	}
	e.turn = nil
	e.agents = e.agents[:1]
	if err := send(); err == nil || e.turn != nil {
		t.Fatal("a missing agent must not turn into a generic chat")
	}
}

// AN AGENT WHOSE INSTRUCTIONS THE SERVER SENDS RUNS HERE, AND ONLY THAT ONE
// (review of PR 3170): the engine second-guessed who may read an agent's
// instructions (only its own and the organization's list), and refused one
// the server had sent in full with words that said nothing. Now the server's
// disclosure decides; an agent shared into the project, whose instructions
// stay with its person, is refused in words that say why.
func TestOrgChatLocalUsesAnyAgentWhoseInstructionsItMayRead(t *testing.T) {
	e := fenced("")
	e.agent = &api.AgentRef{ID: "asked", Name: "Reviewer"}
	e.agents = []api.OrgAgent{{ID: "asked", Name: "Reviewer", Roster: "asked", Owner: "lena", Instructions: "Review the draft."}}
	send := func() error {
		raw, _ := json.Marshal(map[string]string{"connection": "c1", "id": "ws_a", "chat": localWireChat, "text": "Hi"})
		_, err := methods["factory.org_chat_local_send"].call(e, raw)
		return err
	}
	if err := send(); err != nil || e.turn == nil || !strings.Contains(e.turn.Persona, "Review the draft.") {
		t.Fatalf("an agent whose instructions were sent: %v %+v", err, e.turn)
	}
	e.turn = nil
	e.agent = &api.AgentRef{ID: "shared", Name: "Copywriter"}
	e.agents = []api.OrgAgent{{ID: "shared", Name: "Copywriter", Owner: "abir"}}
	if err := send(); err == nil || e.turn != nil || !strings.Contains(err.Error(), "someone else") {
		t.Fatalf("an agent whose instructions stay on the server: %v %+v", err, e.turn)
	}
}

// A CHAT WHOSE OWN AGENT WAS DELETED IS TOLD SO, and what to do: it used to be
// told its agent was someone else's, which sent the person looking for an owner
// that does not exist.
func TestOrgChatLocalSaysAChatsAgentWasDeleted(t *testing.T) {
	e := fenced("")
	e.agent = &api.AgentRef{ID: "gone", Name: api.DeletedAgentName}
	send := func() error {
		raw, _ := json.Marshal(map[string]string{"connection": "c1", "id": "ws_a", "chat": localWireChat, "text": "Hi"})
		_, err := methods["factory.org_chat_local_send"].call(e, raw)
		return err
	}
	err := send()
	var wire *Error
	if err == nil || e.turn != nil || !errors.As(err, &wire) || wire.Code != CodeConflict || wire.Message != api.ChatAgentDeletedWords {
		t.Fatalf("a chat whose agent was deleted: %v %+v", err, e.turn)
	}
	// An agent that merely carries that name and a handle is not taken for a
	// deleted one.
	e.agent = &api.AgentRef{ID: "named", Name: api.DeletedAgentName, Handle: "named-agent"}
	if err := send(); err == nil || !strings.Contains(err.Error(), "someone else") {
		t.Fatalf("an unlisted agent named like a deleted one: %v", err)
	}
}
