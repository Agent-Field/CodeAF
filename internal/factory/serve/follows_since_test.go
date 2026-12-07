package serve

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// Each follow says when it started and who started it, for "Following since
// 12 Nov". Marking a follow seen does not move when it started.
func TestFollowsSayWhenAndByWhomTheyStarted(t *testing.T) {
	o, path := taskOrg(t, "edit")
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Review the plan", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	o.do(t, "abir", "PUT", path+"/follows/task/"+task.ID, task.Rev, map[string]bool{"on": true}, 200, nil)
	var project api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &project)
	projectURL := path + "/follows/project/" + project.ID
	o.do(t, "abir", "PUT", projectURL, project.Rev, map[string]bool{"on": true}, 200, nil)

	read := func() map[string]api.Follow {
		var rows api.Follows
		o.do(t, "abir", "GET", path+"/follows", -1, nil, 200, &rows)
		out := map[string]api.Follow{}
		for _, f := range rows.Follows {
			out[f.Kind] = f
		}
		return out
	}
	first := read()
	for _, kind := range []string{"task", "project"} {
		f, ok := first[kind]
		if !ok {
			t.Fatalf("no %s follow in %+v", kind, first)
		}
		if f.FollowedBy != "abir" {
			t.Fatalf("%s followed_by = %q, want abir", kind, f.FollowedBy)
		}
		if _, err := time.Parse(time.RFC3339Nano, f.FollowedAt); err != nil {
			t.Fatalf("%s followed_at = %q: %v", kind, f.FollowedAt, err)
		}
	}

	o.do(t, "abir", "PUT", projectURL, project.Rev, map[string]bool{"on": true, "seen": true}, 200, nil)
	if again := read()["project"]; again.FollowedAt != first["project"].FollowedAt {
		t.Fatalf("seen moved followed_at from %q to %q", first["project"].FollowedAt, again.FollowedAt)
	}
}
