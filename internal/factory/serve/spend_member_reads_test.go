package serve

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A MEMBER'S SPENDING READ IS THE POLICY, NOT WHAT EVERYONE SPENT. A capped
// repository's spend today counts every payer's jobs, so it is the
// organization's spend readers' (spend_readers.go), like the week's spend and
// the report by repository a member is refused. The cap itself stays readable.
func TestAMembersSpendingReadHoldsNoOneElsesSpendToday(t *testing.T) {
	o := newWSOrg(t)
	if _, err := o.st.SetPersonRole("abir", roleAdmin, "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	job, err := o.st.Create(factory.Item{Repo: "acme/api", Title: "someone else's job"})
	if err != nil {
		t.Fatal(err)
	}
	if err := o.st.Update(job.ID, func(it *factory.Item) error {
		it.SpentBefore, it.Created = .4, o.now.UTC()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := o.st.ChangeSpending(func(policy *factory.Spending) error {
		policy.RepoDailyCapsUSD = map[string]float64{"acme/api": 5}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var admin api.SpendingRead
	o.do(t, "abir", http.MethodGet, "/v1/spending", -1, nil, http.StatusOK, &admin)
	if got := admin.RepoDailySpentUSD["acme/api"]; got != .4 {
		t.Fatalf("an administrator's spend today on acme/api = %v (%v), want 0.4", got, admin.RepoDailySpentUSD)
	}
	w := o.raw(t, "mia", http.MethodGet, "/v1/spending", nil)
	var member api.SpendingRead
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &member) != nil {
		t.Fatalf("a member's spending read = %d %s", w.Code, w.Body)
	}
	if member.RepoDailyCapsUSD["acme/api"] != 5 {
		t.Fatalf("a member's read lost the cap they may see: %s", w.Body)
	}
	if member.RepoDailySpentUSD != nil || member.AlertsToday != nil || member.WeekSpentUSD != nil {
		t.Fatalf("a member read what the organization spent: %s", w.Body)
	}
}

// A JOB'S SPEND PAGE GIVES A MEMBER THE CALLS MADE ON THEIR OWN STARTS. A job
// started again by someone else holds both people's calls: the first starter
// read every call on it, and the second was told the job had no spend.
func TestAJobStartedAgainBySomeoneElseShowsEachMemberOnlyTheirOwnCalls(t *testing.T) {
	rg := newFactoryRig(t)
	for _, start := range []struct {
		by    string
		calls int
	}{{"mia", 1}, {"santosh", 2}} {
		access := rg.grant(t, api.FactoryModelGrant{Job: 7, Repo: "acme/web", StartedBy: start.by})
		for range start.calls {
			if w := rg.call(access.Token, 100); w.Code != http.StatusOK {
				t.Fatalf("%s's call = %d %s", start.by, w.Code, w.Body)
			}
		}
	}
	read := func(who string) api.FactoryJobSpend {
		t.Helper()
		var page api.FactoryJobSpend
		w := rg.send(rg.tokens[who], http.MethodGet, api.FactorySpendPath+"/jobs/7", nil)
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil {
			t.Fatalf("%s reading job 7 = %d %s", who, w.Code, w.Body)
		}
		return page
	}
	if page := read("owner"); len(page.Calls) != 3 {
		t.Fatalf("the operator's page holds %d calls, want all 3", len(page.Calls))
	}
	for who, calls := range map[string]int{"mia": 1, "santosh": 2} {
		page := read(who)
		if len(page.Calls) != calls || page.StartedBy != who {
			t.Fatalf("%s's page of job 7 = %d calls started by %q, want their own %d", who, len(page.Calls), page.StartedBy, calls)
		}
	}
}
