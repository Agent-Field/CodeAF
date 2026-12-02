package api_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A finished round's step conversation reaches a factory that admits it in a
// worker's report (step_conversations), crosses back to the factory's words,
// and is left off for a factory too old to read it, which would refuse the
// whole report. A job's read never carries it.
func TestStepConversationsTravelOnlyToAFactoryThatAdmitsThem(t *testing.T) {
	c := factory.StepConversation{Step: "build", Round: 1, Entries: []factory.StepEntry{{Role: "user", Text: "fix the loader"}, {Role: "agent", Text: "Fixed."}}}
	r := factory.RunReport{Conversations: []factory.StepConversation{c}}
	admitted := api.FromRunReport(r, api.ReportAdmits{StepConversations: true})
	if len(admitted.StepConversations) != 1 || admitted.StepConversations[0].Step != "build" {
		t.Fatalf("admitted report = %+v", admitted.StepConversations)
	}
	raw, err := json.Marshal(admitted)
	if err != nil || !strings.Contains(string(raw), `"step_conversations"`) {
		t.Fatalf("wire body %s err=%v", raw, err)
	}
	back := api.ToWorkerReport(admitted)
	if len(back.Conversations) != 1 || len(back.Conversations[0].Entries) != 2 || back.Conversations[0].Entries[1].Role != "agent" {
		t.Fatalf("read back = %+v", back.Conversations)
	}
	if older := api.FromRunReport(r, api.ReportAdmits{}); older.StepConversations != nil {
		t.Fatalf("an older factory was sent step conversations: %+v", older.StepConversations)
	}
	if !api.WorkerJob(factory.Item{}).StepConversations {
		t.Fatal("a worker's job does not admit step conversations")
	}
	if api.FromItem(factory.Item{}).StepConversations {
		t.Fatal("a reader's job advertises a worker admission")
	}
}
