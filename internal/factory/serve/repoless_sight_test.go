package serve

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/inbox"
)

// A JOB WITH NO REPOSITORY YET (a Slack message not routed anywhere) is
// read by the person who started it, through their confirmed link, and by
// the organization's owner and administrators; every other member is told
// it does not exist, alone and on the floor.
func TestARepositorylessJobIsReadByItsAuthorAndTheAdministratorsOnly(t *testing.T) {
	o := newWSOrg(t)
	o.linkSlack(t, "santosh", "T1:U1")
	if _, err := o.st.SetPersonRole("abir", "admin", "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	res, err := inbox.Add(context.Background(), o.st, inbox.Entry{Source: "agentfield:slack", ExternalID: "C1:9.9",
		Title: "Ledger export is slow", Author: "U1", AuthorAccount: "slack:T1:U1", Trust: factory.TierCollab}, o.h.now())
	if err != nil {
		t.Fatal(err)
	}
	route := "/v1/jobs/" + strconv.Itoa(res.ID)
	for who, status := range map[string]int{"santosh": 200, "abir": 200, "owner": 200, "mia": 404} {
		t.Run(who, func(t *testing.T) {
			o.do(t, who, "GET", route, -1, nil, status, nil)
			var floor api.Queue
			o.do(t, who, "GET", "/v1/queue", -1, nil, 200, &floor)
			listed := false
			for _, j := range floor.Jobs {
				listed = listed || j.ID == res.ID
			}
			if listed != (status == 200) {
				t.Fatalf("%s: listed on the floor = %v, read = %d", who, listed, status)
			}
		})
	}
}
