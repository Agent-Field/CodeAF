package serve

import (
	"net/http"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// THE ORGANIZATION'S LIBRARY LEARNS ONLY WHEN THE OPERATOR OPTS IN. The
// policy starts off; only the operator sets it; it never admits a private
// workstream; learned pages always wait for review; a member reads whether
// it is on but not which workstreams it reads.
func TestOrgLearningPolicyIsOperatorOptInAndFenced(t *testing.T) {
	o := newWSOrg(t)
	var start api.OrgLearning
	o.do(t, "abir", "GET", "/v1/library/learning", -1, nil, http.StatusOK, &start)
	if start.On || !start.ReviewFirst || len(start.Sources) != 0 {
		t.Fatalf("a new organization's learning = %+v", start)
	}
	open := o.create(t, "owner", api.WorkstreamNew{Name: "Billing"})
	private := o.create(t, "owner", api.WorkstreamNew{Name: "Diary", Private: true})
	o.do(t, "abir", "PUT", "/v1/library/learning", -1, api.OrgLearningSet{On: true, Sources: []string{"chats"}, Workstreams: []string{open.ID}}, http.StatusForbidden, nil)
	o.do(t, "owner", "PUT", "/v1/library/learning", -1, api.OrgLearningSet{On: true, Sources: []string{"chats"}, Workstreams: []string{private.ID}}, http.StatusUnprocessableEntity, nil)
	o.do(t, "owner", "PUT", "/v1/library/learning", -1, api.OrgLearningSet{On: true, Sources: []string{"mail"}}, http.StatusUnprocessableEntity, nil)
	var set api.OrgLearning
	o.do(t, "owner", "PUT", "/v1/library/learning", -1, api.OrgLearningSet{On: true, Sources: []string{"jobs", "chats", "chats"}, Workstreams: []string{open.ID}}, http.StatusOK, &set)
	if !set.On || len(set.Sources) != 2 || set.Sources[0] != "chats" || len(set.Workstreams) != 1 || set.SetBy != "owner" || set.SetAt == "" || !set.ReviewFirst {
		t.Fatalf("operator set = %+v", set)
	}
	var member api.OrgLearning
	o.do(t, "abir", "GET", "/v1/library/learning", -1, nil, http.StatusOK, &member)
	if !member.On || member.Workstreams != nil || member.WorkstreamCount != 1 {
		t.Fatalf("member read = %+v", member)
	}
}

// The operator reads what learning would read, by source, before turning it
// on: task working conversations and Factory jobs of the admitted
// workstreams only. A person's own chats are never counted (OWNER-DECISIONS
// §8), and no Drive is connected yet.
func TestOrgLearningInventoryCountsOnlyAdmittedSources(t *testing.T) {
	o := newWSOrg(t)
	open := o.create(t, "owner", api.WorkstreamNew{Name: "Billing"})
	o.create(t, "owner", api.WorkstreamNew{Name: "Other"})
	var set api.OrgLearning
	// Drive needs a folder the operator's connected Drive can read.
	o.do(t, "owner", "PUT", "/v1/library/learning", -1, api.OrgLearningSet{Sources: []string{"drive"}}, http.StatusUnprocessableEntity, nil)
	o.do(t, "owner", "PUT", "/v1/library/learning", -1, api.OrgLearningSet{Sources: []string{"drive"}, DriveFolder: "1AbCdEfGhIjKlMnOp"}, http.StatusUnprocessableEntity, nil)
	o.do(t, "owner", "PUT", "/v1/library/learning", -1, api.OrgLearningSet{Sources: []string{"chats", "jobs"}, Workstreams: []string{open.ID}}, http.StatusOK, &set)
	if len(set.Inputs) != 2 || set.Inputs[0].Source != "chats" || set.Inputs[0].Count != 0 || set.Inputs[1].Source != "jobs" || set.DriveConnected {
		t.Fatalf("operator inputs = %+v", set.Inputs)
	}
	var member api.OrgLearning
	o.do(t, "abir", "GET", "/v1/library/learning", -1, nil, http.StatusOK, &member)
	if member.Inputs != nil {
		t.Fatalf("a member read the inventory: %+v", member.Inputs)
	}
}
