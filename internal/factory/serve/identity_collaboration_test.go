package serve

import (
	"context"
	"strconv"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/inbox"
)

func (o *wsOrg) linkSlack(t *testing.T, who, account string) {
	t.Helper()
	var started factory.IdentityLinkStarted
	o.do(t, who, "POST", "/v1/people/"+who+"/identity-links", -1, map[string]string{"provider": "slack"}, 201, &started)
	if ok, err := o.st.ProveIdentityLink("slack", account, started.Code, o.h.now()); err != nil || !ok {
		t.Fatalf("prove %s = %v %v", who, ok, err)
	}
	o.do(t, who, "POST", "/v1/people/"+who+"/identity-links/"+started.Link.ID+"/confirm", -1, nil, 200, nil)
}

// COLLABORATION IS COUNTED ONLY OVER JOBS THE CALLER MAY READ: the operator,
// who reads the floor, sees santosh and abir share a Slack thread and a
// ticket; once those jobs sit in santosh's private project, mia, who cannot
// read them, is told nothing about them.
func TestCollaborationCountsOnlyJobsTheCallerMayRead(t *testing.T) {
	o := newWSOrg(t)
	o.linkSlack(t, "santosh", "T1:U1")
	o.linkSlack(t, "abir", "T1:U2")
	var ids []int
	for _, e := range []inbox.Entry{
		{ExternalID: "C1:100.0", Title: "Ledger total is off", Author: "U1", AuthorAccount: "slack:T1:U1", SourceThread: "slack:T1:C1:100.0"},
		{ExternalID: "C1:101.0", Title: "Ledger total off by a cent", Author: "U2", AuthorAccount: "slack:T1:U2", SourceThread: "slack:T1:C1:100.0"},
		{ExternalID: "C1:200.0", Title: "Export the ledger", Author: "U1", AuthorAccount: "slack:T1:U1", SourceThread: "slack:T1:C1:200.0"},
	} {
		e.Source, e.Trust, e.Repo = "agentfield:slack", factory.TierCollab, "acme/api"
		res, err := inbox.Add(context.Background(), o.st, e, o.h.now())
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, res.ID)
	}
	if err := o.st.Update(ids[2], func(it *factory.Item) error { it.Taker = "abir"; return nil }); err != nil {
		t.Fatal(err)
	}
	const route = "/v1/collaboration?people=santosh&people=abir&people=mia"
	var got factory.Collaborations
	o.do(t, "owner", "GET", route, -1, nil, 200, &got)
	if len(got.Pairs) != 1 || got.Pairs[0].SharedThreads != 1 || got.Pairs[0].SharedTickets != 1 || got.Pairs[0].People[0] != "abir" || got.Pairs[0].People[1] != "santosh" {
		t.Fatalf("operator's collaboration = %+v", got)
	}

	private := o.create(t, "santosh", api.WorkstreamNew{Name: "Ledger"})
	if _, err := o.st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
		w := all[private.ID]
		w.Jobs = append(w.Jobs, ids...)
		all[private.ID] = w
		return []string{private.ID}, nil
	}); err != nil {
		t.Fatal(err)
	}
	got = factory.Collaborations{}
	o.do(t, "mia", "GET", route, -1, nil, 200, &got)
	if len(got.Pairs) != 0 {
		t.Fatalf("mia was told about jobs mia cannot read: %+v", got)
	}
	got = factory.Collaborations{}
	o.do(t, "mia", "GET", "/v1/searchref/collaboration?with_me=1&people=santosh", -1, nil, 200, &got)
	if got.Me != "mia" || len(got.Pairs) != 0 {
		t.Fatalf("mia's own pairs = %+v", got)
	}
	many := "/v1/collaboration?people=p0"
	for i := 1; i <= factory.CollaborationMaxPeople; i++ {
		many += "&people=p" + strconv.Itoa(i)
	}
	o.do(t, "mia", "GET", many, -1, nil, 422, nil)
}
