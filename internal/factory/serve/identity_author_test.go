package serve

import (
	"context"
	"strconv"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/inbox"
)

// A JOB FROM SLACK NAMES ITS MEMBER ONLY WHILE THEIR LINK IS CONFIRMED: the
// handle is read from the links each time, so a revoked link stops naming
// them at once, and the Slack author stays as Slack said it.
func TestSlackJobCarriesTheAuthorHandleOfAConfirmedLinkOnly(t *testing.T) {
	o := newWSOrg(t)
	res, err := inbox.Add(context.Background(), o.st, inbox.Entry{Source: "agentfield:slack", ExternalID: "C1:1.2",
		Repo: "acme/api", Title: "Fix the ledger total", Author: "U1", AuthorAccount: "slack:T1:U1", Trust: factory.TierCollab}, o.h.now())
	if err != nil {
		t.Fatal(err)
	}
	route := "/v1/jobs/" + strconv.Itoa(res.ID)
	type read struct {
		AuthorHandle string `json:"author_handle"`
		Desk         struct {
			Author string `json:"author"`
		} `json:"desk"`
	}
	var job read
	o.do(t, "owner", "GET", route, -1, nil, 200, &job)
	if job.AuthorHandle != "" || job.Desk.Author != "U1" {
		t.Fatalf("before any link: %+v", job)
	}

	var started factory.IdentityLinkStarted
	o.do(t, "santosh", "POST", "/v1/people/santosh/identity-links", -1, map[string]string{"provider": "slack"}, 201, &started)
	if ok, err := o.st.ProveIdentityLink("slack", "T1:U1", started.Code, o.h.now()); err != nil || !ok {
		t.Fatalf("prove = %v %v", ok, err)
	}
	job = read{}
	o.do(t, "owner", "GET", route, -1, nil, 200, &job)
	if job.AuthorHandle != "" {
		t.Fatalf("a proven link nobody confirmed named its member: %+v", job)
	}
	o.do(t, "santosh", "POST", "/v1/people/santosh/identity-links/"+started.Link.ID+"/confirm", -1, nil, 200, nil)
	job = read{}
	o.do(t, "owner", "GET", route, -1, nil, 200, &job)
	if job.AuthorHandle != "santosh" || job.Desk.Author != "U1" {
		t.Fatalf("after the link: %+v", job)
	}

	o.do(t, "santosh", "DELETE", "/v1/people/santosh/identity-links/"+started.Link.ID, -1, nil, 204, nil)
	job = read{}
	o.do(t, "owner", "GET", route, -1, nil, 200, &job)
	if job.AuthorHandle != "" {
		t.Fatalf("a revoked link still names its member: %+v", job)
	}
}
