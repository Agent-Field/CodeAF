package serve

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestTaskRetryRefusesAnInputThatBecameUnreadable(t *testing.T) {
	o, path := taskOrg(t, "edit")
	runs := make(chan AgentTurn, 1)
	o.serverMode(t, func(_ context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		runs <- turn
		return AgentTurnEnd{}, errors.New("fixture failure")
	})
	o.h.config.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) { return .05, nil }
	var file api.WorkstreamFile
	data := []byte("Approved upload contents")
	o.do(t, "santosh", "POST", path+"/files", -1, api.FileNew{Kind: "upload", Name: "notes.txt", Mime: "text/plain", Data: data}, 201, &file)
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Use the notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/tasks/" + task.ID
	var failed api.WorkstreamTask
	o.do(t, "santosh", "PATCH", url, task.Rev, map[string]string{"state": "failed"}, 200, &failed)
	input := api.TaskRetry{Model: "test/retry", CapUSD: .1, Scope: "project", FileIDs: []string{file.ID}}
	var quote api.TaskRetryEstimate
	o.do(t, "santosh", "POST", url+"/retry/estimate", failed.Rev, input, 200, &quote)
	sha, err := o.h.config.Store.PutBlob(data)
	if err != nil {
		t.Fatal(err)
	}
	blob, err := o.h.config.Store.BlobPath(sha)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(blob); err != nil {
		t.Fatal(err)
	}
	input.QuoteID = quote.QuoteID
	o.do(t, "santosh", "POST", url+"/retry", failed.Rev, input, 422, nil)
	o.settle()
	if len(runs) != 0 || o.one(t, path, task.ID).Rev != failed.Rev {
		t.Fatal("an unreadable input started or mutated the task")
	}
}

func TestTaskRetryUsesTheRetainedAnswerInTheQuotedPacket(t *testing.T) {
	o, path := taskOrg(t, "edit")
	runs := make(chan AgentTurn, 2)
	var count atomic.Int32
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		runs <- turn
		if count.Add(1) == 1 {
			_, err := turn.Door.(workDoor).Work(ctx, "ws_task_update", json.RawMessage(`{"task":"`+turn.Task.ID+`","ask":{"title":"Which office?","options":[{"label":"Austin"},{"label":"Denver"}]}}`))
			return AgentTurnEnd{}, err
		}
		return AgentTurnEnd{}, errors.New("fixture failure")
	})
	var priced string
	o.h.config.TaskCommentEstimate = func(_ context.Context, _, _, words string) (float64, error) {
		priced = words
		return .05, nil
	}
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Write the office report", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/tasks/" + task.ID
	var failed api.WorkstreamTask
	o.do(t, "santosh", "PATCH", url, task.Rev, map[string]string{"state": "failed"}, 200, &failed)
	retry := func(rev int) {
		t.Helper()
		input := api.TaskRetry{Model: "test/retry", CapUSD: .1, Scope: "project"}
		var quote api.TaskRetryEstimate
		o.do(t, "santosh", "POST", url+"/retry/estimate", rev, input, 200, &quote)
		input.QuoteID = quote.QuoteID
		o.do(t, "santosh", "POST", url+"/retry", rev, input, 200, nil)
		o.settle()
	}
	retry(failed.Rev)
	<-runs
	asked := o.one(t, path, task.ID)
	if asked.Ask == nil {
		t.Fatalf("first retry left no Ask: %+v", asked)
	}
	var answered api.WorkstreamTask
	o.do(t, "santosh", "POST", url+"/answer", -1, api.TaskAnswer{Text: "Portland sales office"}, 200, &answered)
	retry(answered.Rev)
	if turn := <-runs; !strings.Contains(priced, "Portland sales office") || turn.Text != priced {
		t.Fatalf("retained answer was omitted from the estimate or the approved packet changed: estimate=%q turn=%q", priced, turn.Text)
	}
}

func TestTaskRetryRequiresExactApprovalAndKeepsFailedAttempt(t *testing.T) {
	o, path := taskOrg(t, "view")
	runs := make(chan AgentTurn, 2)
	o.serverMode(t, func(_ context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		runs <- turn
		return AgentTurnEnd{}, errors.New("provider failed")
	})
	o.h.config.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) {
		return 0.05, nil
	}
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Build the report", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/tasks/" + task.ID
	o.do(t, "santosh", "PATCH", url, task.Rev, map[string]string{"state": "running"}, 200, nil)
	var failed api.WorkstreamTask
	waitFor(t, func() bool {
		o.do(t, "santosh", "GET", url, -1, nil, 200, &failed)
		return failed.State == factory.TaskFailed
	})
	first := <-runs
	o.do(t, "santosh", "PATCH", url, failed.Rev, map[string]any{
		"results": []map[string]string{{"kind": "url", "url": "https://example.com/prior", "label": "Earlier result"}},
		"check":   "Earlier check", "handoff": "Earlier handoff",
	}, 200, &failed)

	body := map[string]any{"model": "test/retry", "cap_usd": 0.10, "scope": "project"}
	var quote struct {
		QuoteID string `json:"quote_id"`
	}
	o.do(t, "abir", "POST", url+"/retry/estimate", failed.Rev, body, 403, nil)
	o.do(t, "santosh", "POST", url+"/retry/estimate", task.Rev, body, 412, nil)
	o.do(t, "santosh", "POST", url+"/retry/estimate", failed.Rev, body, 200, &quote)
	if quote.QuoteID == "" {
		t.Fatal("estimate returned no quote")
	}
	o.do(t, "santosh", "POST", url+"/retry", failed.Rev, body, 409, nil)
	body["quote_id"] = quote.QuoteID
	body["model"] = "test/changed"
	o.do(t, "santosh", "POST", url+"/retry", failed.Rev, body, 409, nil)

	body["model"] = "test/retry"
	var retry struct {
		Task api.WorkstreamTask `json:"task"`
	}
	o.do(t, "santosh", "POST", url+"/retry", failed.Rev, body, 200, &retry)
	if retry.Task.Owner != task.Owner || retry.Task.State != factory.TaskRunning || retry.Task.Rev != failed.Rev+1 {
		t.Fatalf("retry task = %+v", retry.Task)
	}
	if len(retry.Task.Results) != 0 || retry.Task.Check != "" || retry.Task.Handoff != "" {
		t.Fatalf("new attempt carried over old outcome: %+v", retry.Task)
	}
	kept := retry.Task.RetryAttempts
	if len(kept) != 1 || len(kept[0].PriorResults) != 1 || kept[0].PriorResults[0].URL != "https://example.com/prior" ||
		kept[0].PriorCheck != "Earlier check" || kept[0].PriorHandoff != "Earlier handoff" {
		t.Fatalf("earlier outcome was not retained: %+v", kept)
	}
	second := <-runs
	if second.Model != "test/retry" || second.Dir == first.Dir {
		t.Fatalf("retry model = %q, reused attempt directory = %t", second.Model, second.Dir == first.Dir)
	}
	o.do(t, "santosh", "POST", url+"/retry", failed.Rev, body, 412, nil)

	var events api.WorkstreamTaskEvents
	o.do(t, "santosh", "GET", url+"/events", -1, nil, 200, &events)
	for _, event := range events.Events {
		if event.Text == "Retrying task after failure: "+failed.StateReason {
			return
		}
	}
	t.Fatalf("prior failure missing from event thread: %+v", events.Events)
}

func TestTaskRetryRefusesExpiredAndOverBudgetQuotes(t *testing.T) {
	o, path := taskOrg(t, "edit")
	o.h.config.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) {
		return 0.05, nil
	}
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Build the report", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/tasks/" + task.ID
	var failed api.WorkstreamTask
	o.do(t, "santosh", "PATCH", url, task.Rev, map[string]string{"state": "failed"}, 200, &failed)
	input := api.TaskRetry{Model: "test/retry", CapUSD: 0.01, Scope: "project"}
	o.do(t, "santosh", "POST", url+"/retry/estimate", failed.Rev, input, 422, nil)
	input.CapUSD = 0.10
	o.do(t, "abir", "POST", url+"/retry/estimate", failed.Rev, input, 403, nil)
	input.FileIDs = []string{"file_other_project"}
	o.do(t, "santosh", "POST", url+"/retry/estimate", failed.Rev, input, 422, nil)
	input.FileIDs = nil
	var quote api.TaskRetryEstimate
	o.do(t, "santosh", "POST", url+"/retry/estimate", failed.Rev, input, 200, &quote)
	o.now = o.now.Add(2 * time.Minute)
	input.QuoteID = quote.QuoteID
	o.do(t, "santosh", "POST", url+"/retry", failed.Rev, input, 409, nil)
	var read api.WorkstreamTask
	o.do(t, "santosh", "GET", url, -1, nil, 200, &read)
	if read.Rev != failed.Rev || read.Owner != failed.Owner || len(read.RetryAttempts) != 0 {
		t.Fatalf("refused retry changed the task: %+v", read)
	}
}

func TestTaskRetryRefusesInputsRemovedFromInheritedAgentReadScope(t *testing.T) {
	o, parentPath := taskOrg(t, "edit")
	o.serverMode(t, spaceRunner(0, nil))
	o.h.config.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) {
		return 0.05, nil
	}
	var parent api.Workstream
	o.do(t, "santosh", "GET", parentPath, -1, nil, 200, &parent)
	child := o.create(t, "santosh", api.WorkstreamNew{Name: "Child project", Parent: parent.ID})
	path := "/v1/workstreams/" + child.ID
	var file api.WorkstreamFile
	o.do(t, "santosh", "POST", path+"/files", -1, api.FileNew{Kind: "document", Name: "Retry input"}, 201, &file)
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Build report", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/tasks/" + task.ID
	var failed api.WorkstreamTask
	o.do(t, "santosh", "PATCH", url, task.Rev, map[string]string{"state": "failed"}, 200, &failed)

	input := api.TaskRetry{Model: "test/retry", CapUSD: 0.10, Scope: "project", FileIDs: []string{file.ID}}
	var quote api.TaskRetryEstimate
	o.do(t, "santosh", "POST", url+"/retry/estimate", failed.Rev, input, 200, &quote)
	o.do(t, "santosh", "GET", parentPath, -1, nil, 200, &parent)
	o.do(t, "santosh", "PUT", parentPath+"/agent-read-scope", parent.Rev, map[string]any{"scope": map[string]any{
		"file_ids": []string{}, "repository_ids": []string{}, "collection_ids": []string{},
	}}, 200, nil)

	input.QuoteID = quote.QuoteID
	o.do(t, "santosh", "POST", url+"/retry", failed.Rev, input, 422, nil)
	o.do(t, "santosh", "POST", url+"/retry/estimate", failed.Rev, input, 422, nil)
	var got api.WorkstreamTask
	o.do(t, "santosh", "GET", url, -1, nil, 200, &got)
	if got.Rev != failed.Rev || got.State != factory.TaskFailed {
		t.Fatalf("refused retry changed the failed task: %+v", got)
	}
}
