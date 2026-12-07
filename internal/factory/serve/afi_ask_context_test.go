package serve

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/modelsource"
)

func TestAfiAskContext(t *testing.T) {
	o, path := taskOrg(t, "edit")
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "Check the proof", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}})
	var asked api.WorkstreamTask
	o.do(t, "santosh", "PATCH", path+"/tasks/"+made.ID, made.Rev, map[string]any{"ask": factory.TaskAsk{
		Title: "Publish it?", Options: []factory.TaskAskOption{{ID: "yes", Label: "Publish"}},
	}}, 200, &asked)
	if _, err := o.st.SetOrgKey(modelsource.DefaultID, "fixture", "santosh", ""); err != nil {
		t.Fatal(err)
	}
	const model = "deepseek/deepseek-v4.1-flash"
	o.h.config.AfiBriefModel = func() string { return model }
	o.h.config.AfiBriefPrice = func(context.Context, string, string) (factory.AfiPrice, error) {
		return factory.AfiPrice{Prompt: 0.1, Completion: 0.2}, nil
	}
	settings := map[string]any{"space": "org", "timezone": "UTC", "daily_cap_usd": 0.1, "morning": "08:00", "notes_per_day": 1}
	var quote factory.AfiBriefQuote
	o.do(t, "santosh", "POST", "/v1/afi/brief/quote", 0, settings, 200, &quote)
	settings["quote_id"] = quote.ID
	o.do(t, "santosh", "PUT", "/v1/afi/brief/configure", 0, settings, 200, nil)
	calls := 0
	o.h.config.AfiAskContextRun = func(_ context.Context, _, selected, _ string, _ factory.AfiPrice) (string, string, float64, error) {
		calls++
		if selected != model {
			t.Fatalf("model = %q", selected)
		}
		return `{"happened":["The proof was checked.","The task is waiting for @santosh."],"why":"Publishing needs a decision.","outcomes":[{"answer":"Publish","effects":["Records the answer."]}]}`, selected, 0.0001, nil
	}
	base := "/v1/afi/asks/" + asked.Ask.ID
	var got struct {
		AskID, Why, Model string
		Happened          []string
		Outcomes          []struct {
			Answer  string
			Effects []string
		}
		Sources     []struct{ Kind, ID, Label string }
		Since       *struct{ Messages, Files int }
		SinceKnown  *bool
		CostUSD     float64
		Cached      bool
		GeneratedAt time.Time
	}
	o.do(t, "santosh", "GET", base+"/context", -1, nil, 200, &got)
	if got.AskID != asked.Ask.ID || len(got.Happened) != 2 || got.Why == "" || len(got.Outcomes) != 1 ||
		len(got.Sources) == 0 || got.Since == nil || got.SinceKnown == nil || got.Model != model ||
		got.CostUSD != 0.0001 || got.Cached || got.GeneratedAt.IsZero() {
		t.Fatalf("context = %+v", got)
	}
	o.do(t, "santosh", "GET", base+"/context", -1, nil, 200, &got)
	if !got.Cached || got.CostUSD != 0 || calls != 1 {
		t.Fatalf("cached = %v, model calls = %d", got.Cached, calls)
	}
	o.do(t, "abir", "GET", base+"/context", -1, nil, 403, nil)
	o.do(t, "santosh", "GET", "/v1/afi/asks/does-not-exist/context", -1, nil, 404, nil)
	accessAgentRequest(t, o, "GET", base+"/context", "santosh", "fixture", nil, 403, nil)
	var thread struct{ ThreadID string }
	o.do(t, "santosh", "POST", base+"/thread", -1, nil, 201, &thread)
	if thread.ThreadID == "" || calls != 1 {
		t.Fatalf("thread = %+v, model calls = %d", thread, calls)
	}
	transcriptPath := "/v1/resources/chat/" + thread.ThreadID + "/transcript"
	var transcript api.SessionTranscript
	o.do(t, "santosh", "GET", transcriptPath, -1, nil, 200, &transcript)
	if len(transcript.Entries) != 2 || transcript.Entries[0].Text != "Publish it?" ||
		!strings.Contains(transcript.Entries[1].Text, "Publishing needs a decision.") {
		t.Fatalf("seeded transcript = %+v", transcript.Entries)
	}
	o.do(t, "abir", "GET", transcriptPath, -1, nil, 404, nil)
}
