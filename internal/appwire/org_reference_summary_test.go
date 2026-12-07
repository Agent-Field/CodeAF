package appwire

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

type referenceFixture struct {
	factoryEngine
	viewer string
}

func (e *referenceFixture) FactoryOrgCall(_ context.Context, _ string, req OrgRequest, dst any) error {
	if req.Method != "GET" {
		return Errorf(CodeForbidden, "reference summaries only read")
	}
	switch req.Path {
	case "/v1/searchref/workstreams/launch/tasks/t1", "/v1/searchref/workstreams/launch/tasks/t1?ask=a1":
		return json.Unmarshal([]byte(`{"id":"t1","ws":"launch","title":"Ship docs","state":"needs","owner":{"kind":"person","id":"priya"},"done_by":{"kind":"person","id":"priya"},"due":"2026-12-20","step":"Review","ask":{"id":"a1","title":"Which date?","options":[{"id":"now","label":"Now"},{"id":"later","label":"Supply a date","words":true}]}}`), dst.(*factory.WorkstreamTask))
	case "/v1/searchref/workstreams/launch":
		return json.Unmarshal([]byte(`{"id":"launch","my_role":"edit"}`), dst.(*OrgWorkstream))
	case "/v1/searchref/workstreams/launch/chats?ref=visible", "/v1/searchref/workstreams/launch/chats?ref=private":
		return json.Unmarshal([]byte(`{"others":[{"id":"visible","title":"Launch chat","state":"working"}]}`), dst.(*api.AgentChatList))
	case "/v1/searchref/me":
		return json.Unmarshal([]byte(`{"handle":"`+e.viewer+`"}`), dst.(*api.Me))
	default:
		return Errorf(CodeNotFound, "not visible")
	}
}

func TestReferenceSummaryUsesScopedTaskAndOnlyOffersOneClickOptionsToDecider(t *testing.T) {
	e := &referenceFixture{viewer: "priya"}
	const method = "org.references.summary"
	if !slices.Contains(helloFeatures(t, e), method) {
		t.Fatal("missing summary feature")
	}
	out, err := Call(e, method, json.RawMessage(`{"connection":"c","workstream":"launch","kind":"task","id":"t1"}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(out)
	var task struct{ Title, State, Due, Step string }
	if err := json.Unmarshal(raw, &task); err != nil || task.Title != "Ship docs" || task.State != "needs" || task.Due != "2026-12-20" || task.Step != "Review" {
		t.Fatalf("task summary = %s (%v)", raw, err)
	}
	for _, viewer := range []string{"priya", "abir"} {
		e.viewer = viewer
		out, err := Call(e, method, json.RawMessage(`{"connection":"c","workstream":"launch","kind":"decision","id":"a1","task":"t1"}`))
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(out)
		var row struct {
			Title   string
			Options []factory.TaskAskOption
		}
		if err := json.Unmarshal(raw, &row); err != nil || row.Title != "Which date?" {
			t.Fatalf("ask summary = %s (%v)", raw, err)
		}
		if viewer == "priya" && (len(row.Options) != 1 || row.Options[0].ID != "now") || viewer != "priya" && len(row.Options) != 0 {
			t.Fatalf("%s sees options %v", viewer, row.Options)
		}
	}
}

func TestReferenceSummaryReadsOnlyCallerVisibleChatMetadata(t *testing.T) {
	e := &referenceFixture{viewer: "priya"}
	const method = "org.references.summary"
	out, err := Call(e, method, json.RawMessage(`{"connection":"c","workstream":"launch","kind":"chat","id":"visible"}`))
	if err != nil {
		t.Fatal(err)
	}
	if row := out.(*orgReferenceSummary); row.Title != "Launch chat" || row.State != "working" {
		t.Fatalf("visible chat = %+v", row)
	}
	if _, err := Call(e, method, json.RawMessage(`{"connection":"c","workstream":"launch","kind":"chat","id":"private"}`)); err == nil {
		t.Fatal("private chat returned a summary")
	}
}
