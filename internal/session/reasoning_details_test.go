package session

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/provider"
)

func reasoningDetailsForTest(t *testing.T, raw json.RawMessage) []map[string]any {
	t.Helper()
	var details []map[string]any
	if err := json.Unmarshal(raw, &details); err != nil {
		t.Fatal(err)
	}
	return details
}

func TestToolLoopReplaysAssembledReasoningBlocks(t *testing.T) {
	client := &scriptedCompleter{steps: []step{
		func(ctx context.Context, _ []ai.Message) (*ai.Response, error) {
			for _, fragment := range []string{"Let", " me", " inspect"} {
				detail, _ := json.Marshal([]map[string]any{{"type": "reasoning.text", "text": fragment, "format": "unknown", "index": 0}})
				provider.EmitReasoning(ctx, "reasoning", fragment, detail)
			}
			return toolResponse("list", "ls", `{}`), nil
		},
		func(ctx context.Context, _ []ai.Message) (*ai.Response, error) {
			for _, carried := range provider.MessageReasoningFrom(ctx) {
				if carried.Text != "Let me inspect" {
					continue
				}
				details := reasoningDetailsForTest(t, carried.Details)
				if carried.Field != "reasoning" || len(details) != 1 || details[0]["text"] != carried.Text {
					t.Fatalf("streamed reasoning was not one complete block: %#v", carried)
				}
				return textResponse("The directory is empty."), nil
			}
			t.Fatal("the next tool-loop request lost its reasoning")
			return nil, nil
		},
	}}
	agent, _ := newTestAgent(t, client, nil)
	collect(t, mustSubmit(t, agent, "inspect the directory"))
}

func TestPrivateProjectEvidenceReasoningIsNeitherRecordedNorReplayed(t *testing.T) {
	const document = "The project has a private timing constraint."
	const opaque = "private-continuation"
	const reply = "The directory is empty."
	path := filepath.Join(t.TempDir(), "session.jsonl")
	client := &scriptedCompleter{steps: []step{
		func(ctx context.Context, _ []ai.Message) (*ai.Response, error) {
			details := json.RawMessage(`[{"type":"reasoning.encrypted","data":"` + opaque + `"}]`)
			provider.EmitReasoning(ctx, "reasoning", document, details)
			return toolResponse("list", "ls", `{}`), nil
		},
		func(ctx context.Context, _ []ai.Message) (*ai.Response, error) {
			for _, reason := range provider.MessageReasoningFrom(ctx) {
				if reason.Text != "" || len(reason.Details) != 0 {
					t.Errorf("the next request replayed private reasoning: %+v", reason)
				}
			}
			return textResponse(reply), nil
		},
	}}
	agent, _ := newTestAgent(t, client, func(config *Config) { config.SessionFile = path })
	reads := 0
	ctx := WithPrivateProjectTaskContext(watchedContext(agent), func(context.Context) string {
		reads++
		if reads == 1 {
			return document
		}
		return ""
	})
	events, err := agent.Submit(ctx, "Inspect the directory.")
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range collect(t, events) {
		if event.Kind == EventReasoning && strings.Contains(event.Text, document) {
			t.Fatal("private reasoning was published to the stream")
		}
	}
	sent := false
	for _, message := range client.request(0) {
		sent = sent || strings.Contains(messageContentText(message), document)
	}
	if !sent || reads != 2 {
		t.Fatalf("the first request must carry evidence and the second must recheck it: sent=%t reads=%d", sent, reads)
	}
	journal, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if text := string(journal); strings.Contains(text, document) || strings.Contains(text, opaque) || !strings.Contains(text, reply) {
		t.Fatal("the journal should retain the reply without its private reasoning or continuation")
	}
}

func TestSharedTaskEvidenceReasoningStaysInItsToolTurn(t *testing.T) {
	const document = "Reviewers use the checklist."
	const signature = "opaque-tool-signature"
	path := filepath.Join(t.TempDir(), "session.jsonl")
	client := &scriptedCompleter{steps: []step{
		func(ctx context.Context, _ []ai.Message) (*ai.Response, error) {
			details := json.RawMessage(`[{"type":"reasoning.encrypted","data":"` + signature + `"}]`)
			provider.EmitReasoning(ctx, "reasoning", document, details)
			return toolResponse("list", "ls", `{}`), nil
		},
		func(ctx context.Context, _ []ai.Message) (*ai.Response, error) {
			var continued bool
			for _, reason := range provider.MessageReasoningFrom(ctx) {
				continued = continued || reason.Text == document && strings.Contains(string(reason.Details), signature)
			}
			if !continued {
				t.Error("the next tool step lost the continuation")
			}
			return textResponse("The directory is empty."), nil
		},
		func(ctx context.Context, _ []ai.Message) (*ai.Response, error) {
			for _, reason := range provider.MessageReasoningFrom(ctx) {
				if reason.Text != "" || len(reason.Details) != 0 {
					t.Error("a new turn replayed the earlier continuation")
				}
			}
			return textResponse("The status is the same."), nil
		},
	}}
	agent, _ := newTestAgent(t, client, func(config *Config) { config.SessionFile = path })
	ctx := WithProjectTaskContext(watchedContext(agent), document)
	events, err := agent.Submit(ctx, "Inspect the directory.")
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range collect(t, events) {
		if event.Kind == EventReasoning && strings.Contains(event.Text, document) {
			t.Error("hidden task evidence was published in the reasoning stream")
		}
	}
	events, err = agent.Submit(ctx, "Confirm the status.")
	if err != nil {
		t.Fatal(err)
	}
	collect(t, events)
	journal, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(journal), document) || strings.Contains(string(journal), signature) {
		t.Fatal("the journal retained hidden task evidence")
	}
}

func TestReasoningAssemblyPreservesBlockBoundariesAndOpaqueData(t *testing.T) {
	const opaque = `{"type":"reasoning.encrypted", "data":"opaque==", "id":"encrypted", "index":2, "extra":{"scale":1e3}}`
	chunks := []string{
		`[{"type":"reasoning.text","text":"first","index":0,"id":"a","format":"unknown","extra":{"scale":1e3}}]`,
		`[{"type":"reasoning.text","text":" block","index":0,"id":"a"}]`,
		`[{"type":"reasoning.text","text":"second","index":1,"id":"b","signature":null}]`,
		`[{"type":"reasoning.text","signature":"signed","index":1,"id":"b"}]`,
		`[` + opaque + `]`,
		`[{"type":"reasoning.summary","summary":"Con","index":3,"id":"s"}]`,
		`[{"type":"reasoning.summary","summary":"clusion","index":3,"id":"s"}]`,
		`[{"type":"reasoning.text","text":"last","index":0,"id":"a"}]`,
	}
	var buffer reasoningBuffer
	buffer.begin("test/model")
	for _, chunk := range chunks {
		buffer.write(provider.StreamEvent{Kind: provider.StreamReasoning, ReasoningDetails: json.RawMessage(chunk)})
	}
	got := buffer.snapshot()
	details := reasoningDetailsForTest(t, got.Details)
	if len(details) != 5 {
		t.Fatalf("got %d details, want five logical blocks: %s", len(details), got.Details)
	}
	if details[0]["text"] != "first block" || details[1]["text"] != "second" || details[1]["signature"] != "signed" || details[3]["summary"] != "Conclusion" || details[4]["text"] != "last" {
		t.Fatalf("block text, signature, or order changed: %s", got.Details)
	}
	if !strings.Contains(string(got.Details), opaque) || !strings.Contains(string(got.Details), `"scale":1e3`) {
		t.Fatalf("opaque content or unknown numeric metadata changed: %s", got.Details)
	}
	buffer.begin("test/next")
	if reset := buffer.snapshot(); len(reset.Details) != 0 || reset.Text != "" {
		t.Fatalf("a new attempt retained prior reasoning: %#v", reset)
	}
	if len(reasoningDetailsForTest(t, got.Details)) != 5 {
		t.Fatal("reset changed a previously captured snapshot")
	}
}

func TestReasoningAssemblyKeepsConflictingIdentityAndUnknownKinds(t *testing.T) {
	chunks := []string{
		`[{"type":"reasoning.text","text":"a","index":0,"id":"first"}]`,
		`[{"type":"reasoning.text","text":"b","index":0,"id":"second"}]`,
		`[{"type":"reasoning.text","text":"c","index":1,"id":"second"}]`,
		`[{"type":"reasoning.future","data":"one","index":2}]`,
		`[{"type":"reasoning.future","data":"two","index":2}]`,
	}
	var got json.RawMessage
	for _, chunk := range chunks {
		got = joinReasoningDetails(got, json.RawMessage(chunk))
	}
	got = assembledReasoningDetails(got)
	if n := len(reasoningDetailsForTest(t, got)); n != len(chunks) {
		t.Fatalf("distinct blocks collapsed into %d: %s", n, got)
	}
}

func TestReasoningAssemblyJoinsAThousandFragmentsOnceAtSnapshot(t *testing.T) {
	var buffer reasoningBuffer
	buffer.begin("test/model")
	for range 1000 {
		buffer.write(provider.StreamEvent{Kind: provider.StreamReasoning, ReasoningField: "reasoning", Delta: "word ", ReasoningDetails: json.RawMessage(`[{"type":"reasoning.text","text":"word ","format":"unknown","index":0}]`)})
	}
	got := buffer.snapshot()
	details := reasoningDetailsForTest(t, got.Details)
	if len(details) != 1 || details[0]["text"] != strings.Repeat("word ", 1000) || details[0]["text"] != got.Text {
		t.Fatalf("fragmented replay or lost text: %d blocks", len(details))
	}
	// Snapshot assembly must not replace the stream's lossless source or mutate
	// a previously captured value when a later attempt resets its buffer.
	if len(reasoningDetailsForTest(t, buffer.reasoning.Details)) != 1000 {
		t.Fatal("snapshot rewrote the captured source fragments")
	}
}
