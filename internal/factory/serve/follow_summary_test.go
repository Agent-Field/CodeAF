package serve

import (
	"context"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestFollowSummaryApprovalExpiryRevisionAndCache(t *testing.T) {
	o, path := taskOrg(t, "edit")
	now := time.Now().UTC()
	o.h.config.Now = func() time.Time { return now }
	o.do(t, "owner", "PUT", "/v1/org/keys/openrouter", -1, api.OrgKeyPut{Key: testOrgKey}, 200, nil)
	calls := 0
	o.h.config.FollowSummaryEstimate = func(context.Context, string, string, string) (float64, error) {
		return .01, nil
	}
	o.h.config.FollowSummary = func(context.Context, string, string, string, float64) (string, string, float64, error) {
		calls++
		return "Review the plan before release.", "fixture/model", .005, nil
	}
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Review the plan", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/follows/task/" + task.ID
	o.do(t, "abir", "PUT", url, task.Rev, map[string]bool{"on": true}, 200, nil)
	url += "/summary"
	var q api.FollowSummaryQuote
	o.do(t, "abir", "POST", url+"/quote", task.Rev, map[string]string{"model": "fixture/model"}, 200, &q)
	body := map[string]any{"quote_id": q.QuoteID, "approved": false}
	o.do(t, "abir", "POST", url, task.Rev, body, 409, nil)
	o.do(t, "santosh", "PUT", path+"/follows/task/"+task.ID, task.Rev, map[string]bool{"on": true}, 200, nil)
	o.do(t, "santosh", "POST", url, task.Rev, map[string]any{"quote_id": q.QuoteID, "approved": true}, 409, nil)
	body["approved"] = true
	now = now.Add(3 * time.Minute)
	o.do(t, "abir", "POST", url, task.Rev, body, 409, nil)
	o.do(t, "abir", "POST", url+"/quote", task.Rev, map[string]string{"model": "fixture/model"}, 200, &q)
	body["quote_id"] = q.QuoteID
	var out api.FollowSummaryResult
	o.do(t, "abir", "POST", url, task.Rev, body, 200, &out)
	o.do(t, "abir", "POST", url, task.Rev, body, 200, &out)
	o.do(t, "abir", "POST", url+"/quote", task.Rev, map[string]string{"model": "fixture/model"}, 200, &q)
	body["quote_id"] = q.QuoteID
	o.do(t, "abir", "POST", url, task.Rev, body, 200, &out)
	if calls != 1 || out.USD != .005 || out.Rev != task.Rev {
		t.Fatalf("summary calls = %d, result %+v", calls, out)
	}
	o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, task.Rev, map[string]string{"title": "New title"}, 200, nil)
	o.do(t, "abir", "POST", url, task.Rev, body, 412, nil)
}
