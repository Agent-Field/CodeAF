package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestProjectFollowRequiresVisibilityAndCurrentRevision(t *testing.T) {
	o, path := taskOrg(t, "edit")
	var project api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &project)
	url := path + "/follows/project/" + project.ID
	on := map[string]bool{"on": true}
	o.do(t, "mia", "PUT", url, project.Rev, on, 404, nil)
	o.do(t, "abir", "PUT", url, project.Rev+1, on, 412, nil)
	o.do(t, "abir", "PUT", url, project.Rev, on, 200, nil)
	o.do(t, "santosh", "PATCH", path, project.Rev, map[string]string{"name": "Updated project"}, 200, nil)
	var changes api.FollowObjectChanges
	o.do(t, "abir", "GET", url+"/changes", -1, nil, 200, &changes)
	if len(changes.Changes) != 1 || changes.Changes[0].Rev <= project.Rev {
		t.Fatalf("changes = %+v", changes)
	}
	o.do(t, "abir", "PUT", url, changes.Rev, map[string]bool{"on": true, "seen": true}, 200, nil)
	o.do(t, "abir", "GET", url+"/changes", -1, nil, 200, &changes)
	if len(changes.Changes) != 0 {
		t.Fatalf("seen changes returned: %+v", changes)
	}
	var rows api.Follows
	o.do(t, "abir", "GET", path+"/follows", -1, nil, 200, &rows)
	if len(rows.Follows) != 1 || rows.Follows[0].Kind != "project" {
		t.Fatalf("follows = %+v", rows)
	}
}
