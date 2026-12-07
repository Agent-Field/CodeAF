package serve

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestTaskRetryOnFilesFiresOnceAndCanBeCancelled(t *testing.T) {
	o, path := taskOrg(t, "edit")
	runs := make(chan AgentTurn, 3)
	o.serverMode(t, func(_ context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		runs <- turn
		return AgentTurnEnd{}, errors.New("fixture failure")
	})
	o.h.config.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) { return .05, nil }
	arm := func(title string, files ...string) (string, int) {
		t.Helper()
		task := o.task(t, "santosh", path, api.TaskCreate{Title: title, DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
		url := path + "/tasks/" + task.ID
		var failed api.WorkstreamTask
		o.do(t, "santosh", "PATCH", url, task.Rev, map[string]string{"state": "failed"}, 200, &failed)
		body := map[string]any{"model": "test/retry", "cap_usd": .1, "scope": "project", "file_requirements": files}
		var quote api.TaskRetryEstimate
		o.do(t, "santosh", "POST", url+"/retry/estimate", failed.Rev, body, 200, &quote)
		body["action"], body["quote_id"] = "arm", quote.QuoteID
		var got struct {
			Rev   int
			State string
		}
		o.do(t, "abir", "POST", url+"/retry_on_files", failed.Rev, body, 403, nil)
		o.do(t, "santosh", "POST", url+"/retry_on_files", failed.Rev, body, 200, &got)
		if got.State != "armed" || got.Rev != failed.Rev+1 {
			t.Fatalf("arming = %+v", got)
		}
		return url, got.Rev
	}
	fire, _ := arm("Prepare the report", "Field notes", "Fresh notes")
	cancel, rev := arm("Prepare the other report", "Survey")
	o.do(t, "santosh", "POST", cancel+"/retry_on_files", rev-1, map[string]string{"action": "cancel"}, 412, nil)
	o.do(t, "santosh", "POST", cancel+"/retry_on_files", rev, map[string]string{"action": "cancel"}, 200, nil)
	o.h.sweepTaskRuns()
	select {
	case <-runs:
		t.Fatal("trigger fired before files arrived")
	default:
	}
	cfg := o.h.config
	o.h.Close()
	o.h = New(o.seam, cfg)
	t.Cleanup(o.h.Close)
	var project api.Workstream
	o.do(t, "santosh", "POST", path+"/pages", -1, api.PageNew{Title: "Draft notes"}, 201, &project)
	page := project.Pages[len(project.Pages)-1]
	o.do(t, "santosh", "GET", path+"/files", -1, nil, 200, nil)
	name := "Field notes"
	o.do(t, "santosh", "PATCH", path+"/pages/"+page.ID, page.Rev, api.PagePatch{Title: &name}, 200, nil)
	o.do(t, "santosh", "POST", path+"/files", -1, api.FileNew{Kind: "document", Name: "Survey"}, 201, nil)
	o.do(t, "santosh", "POST", path+"/pages", -1, api.PageNew{Title: "Fresh notes"}, 201, nil)
	o.h.sweepTaskRuns()
	o.settle()
	o.h.sweepTaskRuns()
	o.settle()
	if len(runs) != 1 {
		t.Fatalf("ran %d times, want exactly one", len(runs))
	}
	if turn := <-runs; turn.Model != "test/retry" || turn.SpendCapUSD != .1 ||
		!strings.Contains(turn.Text, "Field notes") || !strings.Contains(turn.Text, "Fresh notes") {
		t.Fatalf("run lost approved model, cap or files: %q %g %q", turn.Model, turn.SpendCapUSD, turn.Text)
	}
	var task api.WorkstreamTask
	o.do(t, "santosh", "GET", fire, -1, nil, 200, &task)
	if len(task.RetryAttempts) != 1 {
		t.Fatalf("trigger attempt missing: %+v", task)
	}
}

func TestTaskRetryOnFilesRequiresTheQuotedInheritedScope(t *testing.T) {
	o, parentPath := taskOrg(t, "edit")
	o.serverMode(t, spaceRunner(0, nil))
	o.h.config.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) {
		return 0.05, nil
	}
	var parent api.Workstream
	o.do(t, "santosh", "GET", parentPath, -1, nil, 200, &parent)
	child := o.create(t, "santosh", api.WorkstreamNew{Name: "Child project", Parent: parent.ID})
	path := "/v1/workstreams/" + child.ID
	setScope := func(files []string) {
		t.Helper()
		o.do(t, "santosh", "GET", parentPath, -1, nil, 200, &parent)
		o.do(t, "santosh", "PUT", parentPath+"/agent-read-scope", parent.Rev, map[string]any{"scope": map[string]any{
			"file_ids": files, "repository_ids": []string{}, "collection_ids": []string{},
		}}, 200, nil)
	}
	setScope([]string{})
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Build report", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/tasks/" + task.ID
	var failed api.WorkstreamTask
	o.do(t, "santosh", "PATCH", url, task.Rev, map[string]string{"state": "failed"}, 200, &failed)

	body := map[string]any{"model": "test/retry", "cap_usd": .1, "scope": "project", "file_requirements": []string{"Field notes"}}
	var quote api.TaskRetryEstimate
	o.do(t, "santosh", "POST", url+"/retry/estimate", failed.Rev, body, 200, &quote)
	setScope([]string{"file_other"})
	body["action"], body["quote_id"] = "arm", quote.QuoteID
	o.do(t, "santosh", "POST", url+"/retry_on_files", failed.Rev, body, 409, nil)
	delete(body, "action")
	delete(body, "quote_id")
	o.do(t, "santosh", "POST", url+"/retry/estimate", failed.Rev, body, 200, &quote)
	body["action"], body["quote_id"] = "arm", quote.QuoteID
	o.do(t, "santosh", "POST", url+"/retry_on_files", failed.Rev, body, 200, nil)
}
