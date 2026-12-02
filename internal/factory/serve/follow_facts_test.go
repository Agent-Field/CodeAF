package serve

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// "Following since 12 Nov" and "since you looked": a follow says when the
// viewer started it, and a page version the viewer has not seen names who
// saved it.
func TestAFollowSaysWhenItBeganAndWhoSavedEachUnseenVersion(t *testing.T) {
	o, path := taskOrg(t, "edit")
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Review the plan", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	var task1 api.Follow
	o.do(t, "abir", "PUT", path+"/follows/task/"+task.ID, task.Rev, map[string]bool{"on": true}, 200, &task1)
	if _, err := time.Parse(time.RFC3339Nano, task1.FollowedAt); err != nil {
		t.Fatalf("task follow has no start time: %+v", task1)
	}

	var file factory.WorkstreamFile
	o.do(t, "santosh", "POST", path+"/files", -1, api.FileNew{Kind: "document", Name: "Release", BodyMD: "Old checklist."}, 201, &file)
	byFile := path + "/follows/document/" + file.ID
	var doc api.Follow
	o.do(t, "abir", "PUT", byFile, file.Rev, map[string]bool{"on": true}, 200, &doc)
	if _, err := time.Parse(time.RFC3339Nano, doc.FollowedAt); err != nil {
		t.Fatalf("document follow has no start time: %+v", doc)
	}
	// Marking it seen later keeps the original start.
	o.do(t, "abir", "PUT", byFile, file.Rev, map[string]bool{"on": true}, 200, nil)

	o.do(t, "santosh", "POST", path+"/pages/"+file.PageID+"/versions", -1,
		api.PageVersionNew{BodyMD: "New checklist.", Reason: "manual"}, 201, nil)
	var changes api.FollowObjectChanges
	o.do(t, "abir", "GET", byFile+"/changes", -1, nil, 200, &changes)
	found := false
	for _, change := range changes.Changes {
		if change.Kind == "version" {
			found = true
			if change.By != "santosh" {
				t.Fatalf("an unseen version does not name who saved it: %+v", change)
			}
		}
	}
	if !found || changes.FollowedAt != doc.FollowedAt {
		t.Fatalf("changes = %+v, first follow at %q", changes, doc.FollowedAt)
	}

	var rows api.Follows
	o.do(t, "abir", "GET", path+"/follows", -1, nil, 200, &rows)
	for _, row := range rows.Follows {
		if row.FollowedAt == "" {
			t.Fatalf("listed follow has no start time: %+v", row)
		}
	}
}
