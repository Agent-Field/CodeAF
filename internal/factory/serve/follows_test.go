package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestFollowsReuseTaskSubscriptionsAndReadPosition(t *testing.T) {
	o, path := taskOrg(t, "view")
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Review the plan", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	taskURL := path + "/tasks/" + task.ID
	url := path + "/follows/task/" + task.ID
	o.do(t, "mia", "GET", url+"/changes", -1, nil, 404, nil)
	o.do(t, "abir", "PUT", url, task.Rev+1, map[string]bool{"on": true}, 412, nil)
	o.do(t, "abir", "PUT", url, task.Rev, map[string]bool{"on": true}, 200, nil)
	var old struct{ Following bool }
	o.do(t, "abir", "GET", taskURL, -1, nil, 200, &old)
	if !old.Following {
		t.Fatal("existing task view cannot see follow")
	}
	var other struct{ Follows []any }
	o.do(t, "santosh", "GET", path+"/follows", -1, nil, 200, &other)
	if len(other.Follows) != 0 {
		t.Fatalf("another viewer can see follows: %+v", other)
	}
	o.do(t, "santosh", "POST", taskURL+"/comment", -1, map[string]string{"text": "After follow"}, 201, nil)
	var changes struct{ Changes []any }
	o.do(t, "abir", "GET", url+"/changes", -1, nil, 200, &changes)
	if len(changes.Changes) != 1 {
		t.Fatalf("changes = %+v", changes)
	}
	o.do(t, "abir", "GET", taskURL+"/events?seen=1", -1, nil, 200, nil)
	o.do(t, "abir", "GET", url+"/changes", -1, nil, 200, &changes)
	if len(changes.Changes) != 0 {
		t.Fatalf("read changes returned: %+v", changes)
	}
}
