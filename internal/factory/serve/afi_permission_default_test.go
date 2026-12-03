package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A person's Afi permission for every project at once is a default each
// project without its own choice follows; a project's own choice wins, and the
// default is that person's alone.
func TestAfiPermissionDefaultIsInheritedByProjectsWithoutTheirOwn(t *testing.T) {
	o := newWSOrg(t)
	ws, _, other, _ := o.orgScene(t)
	const def = "/v1/afi/permissions/task_edits"
	var saved api.AfiPermissionDefault
	o.do(t, "mia", "PUT", def, -1, map[string]string{"mode": "never"}, 428, nil)
	o.do(t, "mia", "PUT", def, 0, map[string]string{"mode": "sometimes"}, 422, nil)
	o.do(t, "mia", "PUT", def, 0, map[string]string{"mode": "never"}, 200, &saved)
	if saved.Mode != "never" || saved.Rev != 1 || saved.AuditID == "" {
		t.Fatalf("saved default = %+v", saved)
	}
	o.do(t, "mia", "PUT", def, 0, map[string]string{"mode": "ask"}, 412, nil)
	o.do(t, "mia", "GET", "/v1/afi/permissions/no_such_action", -1, nil, 404, nil)

	project := func(id string) string { return "/v1/workstreams/" + id + "/agent/permissions/task_edits" }
	var got api.AfiPermission
	o.do(t, "mia", "GET", project(ws.ID), -1, nil, 200, &got)
	if got.Mode != "never" || !got.Inherited || got.Rev != 0 || got.Effective {
		t.Fatalf("a project without its own choice = %+v", got)
	}
	// A reply leaves out what is false or empty, so each read decodes into a fresh value.
	got = api.AfiPermission{}
	o.do(t, "abir", "GET", project(ws.ID), -1, nil, 200, &got)
	if got.Mode != "do_it" || got.Inherited {
		t.Fatalf("another person followed Mia's default: %+v", got)
	}
	o.do(t, "mia", "PUT", project(other.ID), 0, map[string]string{"mode": "ask"}, 200, nil)
	got = api.AfiPermission{}
	o.do(t, "mia", "GET", project(other.ID), -1, nil, 200, &got)
	if got.Mode != "ask" || got.Inherited || got.Rev != 1 {
		t.Fatalf("a project's own choice = %+v", got)
	}
	o.do(t, "mia", "PUT", def, 1, map[string]string{"mode": "do_it"}, 200, nil)
	got = api.AfiPermission{}
	o.do(t, "mia", "GET", project(other.ID), -1, nil, 200, &got)
	if got.Mode != "ask" {
		t.Fatalf("the default overrode a project's own choice: %+v", got)
	}
}
