package appwire

import (
	"encoding/json"
	"slices"
	"testing"
)

type projectTaskSendEngine struct {
	sendEngine
	message AgentMessage
}

func (*projectTaskSendEngine) SupportsProjectTaskContext() bool { return true }

type signedProjectTaskSendEngine struct{ projectTaskSendEngine }

func (*signedProjectTaskSendEngine) SupportsSignedProjectTaskContext() bool { return true }

func (e *projectTaskSendEngine) SendMessage(_ string, message AgentMessage) (uint64, error) {
	e.message = message
	return 5, nil
}

func TestAgentsSendAcceptsOnlyAProjectTaskContextReference(t *testing.T) {
	e := &projectTaskSendEngine{}
	send := methods["agents.send"]
	raw := json.RawMessage(`{"id":"afi","text":"Help me","project_task_context":{"connection":"org_fixture","workstream_id":"ws_fixture","markdown":"Caller-supplied text"}}`)
	got, err := send.call(e, raw)
	if err != nil || got.(*TurnResult).Turn != 5 {
		t.Fatalf("send = %v (%v)", got, err)
	}
	want := ProjectTaskContextRef{Connection: "org_fixture", WorkstreamID: "ws_fixture"}
	if e.message.Text != "Help me" || e.message.ProjectTaskContext == nil || *e.message.ProjectTaskContext != want {
		t.Fatalf("message = %+v", e.message)
	}
	if !slices.Contains(withMessageReadsFeature(Hello{}, e).Features, FeatureAgentsSendProjectTaskContext) {
		t.Fatal("engine with the read door did not advertise the feature")
	}
	plain := &sendEngine{}
	got, err = send.call(plain, raw)
	if err != nil || got.(*TurnResult).Turn != 7 {
		t.Fatalf("plain engine refused the ordinary words: %v (%v)", got, err)
	}
	if slices.Contains(withMessageReadsFeature(Hello{}, plain).Features, FeatureAgentsSendProjectTaskContext) {
		t.Fatal("plain engine advertised the feature")
	}
	_, err = send.call(e, json.RawMessage(`{"id":"afi","text":"Help me","project_task_context":{"connection":"org_fixture","workstream_id":"../private"}}`))
	if code := codeOf(err); code != CodeBadParams {
		t.Fatalf("a path rather than a project id got %v", err)
	}
}

func TestAgentsSendRequiresExplicitSupportForExpectedProjectSigner(t *testing.T) {
	raw := json.RawMessage(`{"id":"afi","text":"Follow up","project_task_context":{"connection":"org_fixture","workstream_id":"ws_fixture","expected_signer":"first-signer"}}`)
	send := methods["agents.send"]
	legacy := &projectTaskSendEngine{}
	if _, err := send.call(legacy, raw); codeOf(err) != CodeUnknownMethod || legacy.message.Text != "" {
		t.Fatalf("legacy engine accepted the signed send: %v", err)
	}
	signed := &signedProjectTaskSendEngine{}
	if !slices.Contains(withMessageReadsFeature(Hello{}, signed).Features, FeatureAgentsSendSignedProjectTaskContext) {
		t.Fatal("the engine did not advertise signed project support")
	}
	if _, err := send.call(signed, raw); err != nil || signed.message.ProjectTaskContext == nil ||
		signed.message.ProjectTaskContext.ExpectedSigner != "first-signer" {
		t.Fatalf("signed reference was not passed to the engine: %v", err)
	}
}
