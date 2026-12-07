package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

func TestApprovalBatchReceiptOnTheWire(t *testing.T) {
	root := resolvedTempDir(t)
	_, workspace := wakeEnvironment(t, root)
	state := filepath.Join(root, "state")
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "config.json"), []byte(`{"tools.approvalMode":"prompt","tools.approval":"bash:prompt"}`), 0600); err != nil {
		t.Fatal(err)
	}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Stream   bool `json:"stream"`
			Messages []struct {
				Role string `json:"role"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if !request.Stream {
			_, _ = io.WriteString(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":"done"},"finish_reason":"stop"}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		frame := `{"id":"done","choices":[{"index":0,"delta":{"role":"assistant","content":"done"},"finish_reason":"stop"}]}`
		if len(request.Messages) != 0 && request.Messages[len(request.Messages)-1].Role != "tool" {
			frame = `{"id":"batch","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"first","type":"function","function":{"name":"bash","arguments":"{\"command\":\"echo first\"}"}},{"index":1,"id":"second","type":"function","function":{"name":"bash","arguments":"{\"command\":\"echo second\"}"}}]},"finish_reason":"tool_calls"}]}`
		}
		_, _ = io.WriteString(w, "data: "+frame+"\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(model.Close)
	t.Setenv("CODEAF_BASE_URL", model.URL)
	b, w, rec := newScopeWire(t)
	agent, err := mustCreate(t, b, appwire.CreateAsk{Workspace: workspace})
	if err != nil {
		t.Fatal(err)
	}
	if _, e := w.call("agents.send", map[string]any{"id": agent.ID, "text": "run the probe"}); e != nil {
		t.Fatal(e)
	}
	i := rec.waitFor(t, 30*time.Second, func(_ string, data any) bool {
		event, ok := data.(appwire.AskOpened)
		return ok && len(event.Ask.Batch) == 2
	})
	rec.mu.Lock()
	ask := rec.data[i].(appwire.AskOpened).Ask
	rec.mu.Unlock()

	rows := []map[string]string{
		{"batch_item": ask.Batch[0].ID, "option": "allow_once"},
		{"batch_item": ask.Batch[1].ID, "option": "deny"},
	}
	p := map[string]any{"agent": agent.ID, "id": ask.ID, "client_id": "test-approval", "rows": rows[1:], "rev": ask.BatchRev}
	if _, e := w.call("asks.answer_batch", p); e == nil || e.Code != appwire.CodeConflict {
		t.Fatalf("incomplete batch should be stale, got %v", e)
	}
	p["rows"] = rows
	p["rev"] = "previous-hold"
	if _, e := w.call("asks.answer_batch", p); e == nil || e.Code != appwire.CodeConflict {
		t.Fatalf("stale revision should be refused, got %v", e)
	}
	p["rev"] = ask.BatchRev
	raw, e := w.call("asks.answer_batch", p)
	if e != nil {
		t.Fatal(e)
	}
	var result struct {
		EntryID string `json:"entry_id"`
		Receipt struct {
			Ask  string `json:"ask"`
			Turn uint64 `json:"turn"`
			Rows []struct {
				BatchItem string `json:"batch_item"`
				State     string `json:"state"`
			} `json:"rows"`
		} `json:"receipt"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if result.EntryID == "" || result.Receipt.Ask != ask.ID || result.Receipt.Turn == 0 || len(result.Receipt.Rows) != 2 ||
		result.Receipt.Rows[0].BatchItem != ask.Batch[0].ID || result.Receipt.Rows[0].State != "allowed" ||
		result.Receipt.Rows[1].BatchItem != ask.Batch[1].ID || result.Receipt.Rows[1].State != "denied" {
		t.Fatalf("batch result = %s", raw)
	}
	rec.waitFor(t, 30*time.Second, appTurnDone)
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}

	_, reopened, _ := newScopeWire(t)
	replay, e := reopened.call("asks.answer_batch", p)
	if e != nil || !reflect.DeepEqual(raw, replay) {
		t.Fatalf("replay = %s, %v, want %s", replay, e, raw)
	}
	p["why"] = "a different reason"
	if _, e := reopened.call("asks.answer_batch", p); e == nil || e.Code != appwire.CodeConflict {
		t.Fatalf("conflicting retry = %v", e)
	}
	history, e := reopened.call("agents.entries", map[string]any{"id": agent.ID})
	if e != nil {
		t.Fatal(e)
	}
	var page struct {
		Entries []struct {
			ID    string          `json:"id"`
			Kind  string          `json:"kind"`
			Batch json.RawMessage `json:"permission_batch"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(history, &page); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, entry := range page.Entries {
		if entry.Kind != "receipt" {
			continue
		}
		count++
		if entry.ID != result.EntryID || len(entry.Batch) == 0 {
			t.Fatalf("unexpected receipt = %+v", entry)
		}
	}
	if count != 1 {
		t.Fatalf("expected one receipt, history = %s", history)
	}
}
