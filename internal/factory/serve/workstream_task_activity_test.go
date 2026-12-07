package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestWorkstreamTaskListCanIncludeLatestActivity(t *testing.T) {
	o, project := taskOrg(t, "view")
	task := o.task(t, "santosh", project, api.TaskCreate{Title: "Draft launch notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	path := project + "/tasks"
	o.do(t, "santosh", "POST", path+"/"+task.ID+"/comment", -1, map[string]string{"text": "First comment"}, 201, nil)
	o.do(t, "santosh", "POST", path+"/"+task.ID+"/comment", -1, map[string]string{"text": "Second comment"}, 201, nil)
	var result struct {
		Activity map[string]struct {
			At   string              `json:"at"`
			By   factory.TaskEventBy `json:"by"`
			Kind string              `json:"kind"`
			Text *string             `json:"text"`
		} `json:"activity"`
	}
	o.do(t, "santosh", "GET", path, -1, nil, 200, &result)
	if result.Activity != nil {
		t.Fatalf("legacy response includes activity: %+v", result.Activity)
	}
	var journal api.WorkstreamTaskEvents
	o.do(t, "santosh", "GET", path+"/"+task.ID+"/events", -1, nil, 200, &journal)
	latest := journal.Events[len(journal.Events)-1]
	o.do(t, "santosh", "GET", path+"?activity=1", -1, nil, 200, &result)
	got := result.Activity[task.ID]
	if len(result.Activity) != 1 || got.At != latest.At || got.By != latest.By || got.Kind != latest.Kind || got.Text != nil {
		t.Fatalf("latest activity = %+v, latest event = %+v", got, latest)
	}
	o.do(t, "mia", "GET", path+"?activity=1", -1, nil, 404, nil)
}
