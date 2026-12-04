package serve

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// WHO PAYS FOR A CHAT IS ONE READ: the model, whose key, the monthly limit
// the chat counts against when the caller may read it, the sentence that
// stops it now, and who can raise the limit.
func TestChatPayerSaysWhoPays(t *testing.T) {
	rg := newHostedRig(t)
	var turns []AgentTurn
	rg.driverMode(t, spaceRunner(0, &turns))
	rg.h.config.WorkstreamAgentModel = func(string) string { return "test/served" }
	if _, err := rg.st.SetPersonRole("abir", roleAdmin, "owner", rg.now); err != nil {
		t.Fatal(err)
	}
	spend := func(t *testing.T, person string, usd float64) {
		t.Helper()
		space := myHostedSpace(t, rg, person)
		at := rg.h.clock().UTC().Format(time.RFC3339Nano)
		if _, err := rg.st.AddSpend(space.Workstream.ID, store.Spend{At: at, By: person, USD: usd, Chat: "agent", Key: fmt.Sprint(person, usd)}); err != nil {
			t.Fatal(err)
		}
	}
	payer := func(t *testing.T, who, query string, status int) api.ChatPayer {
		t.Helper()
		var out api.ChatPayer
		rg.do(t, who, http.MethodGet, "/v1/me/chat-payer"+query, -1, nil, status, &out)
		return out
	}
	month := rg.h.clock().UTC().Format("2006-01")

	t.Run("a member under their limit pays with the organization's key", func(t *testing.T) {
		spend(t, "santosh", 4.2)
		got := payer(t, "santosh", "", http.StatusOK)
		want := api.ChatPayerLimit{Of: api.ChatPayerOfYou, LimitUSD: api.MySpaceLimitDefaultUSD, SpentUSD: 4.2, Month: month}
		if got.Kind != api.ChatPayerProject || got.Key != api.ChatPayerKeyOrg || got.Model != "test/served" || got.Limit == nil || *got.Limit != want || got.Cannot != "" {
			t.Fatalf("payer = %+v (limit %+v)", got, got.Limit)
		}
		// Only the operator sets the monthly limit of everyone's space, so a
		// member named an administrator is not someone to ask.
		if !slices.Equal(got.Admins, []string{"owner"}) {
			t.Fatalf("who can raise a member's own limit = %v", got.Admins)
		}
		if got := payer(t, "abir", "", http.StatusOK); !slices.Equal(got.Admins, []string{"owner"}) {
			t.Fatalf("who can raise an administrator's own limit = %v", got.Admins)
		}
		if got := payer(t, "owner", "", http.StatusOK); len(got.Admins) != 0 {
			t.Fatalf("the operator is told of themself: %v", got.Admins)
		}
		coding := payer(t, "santosh", "?coding=1", http.StatusOK)
		if coding.Kind != api.ChatPayerCoding || coding.Key != api.ChatPayerKeyOrg || coding.Model != "" || coding.Limit == nil || *coding.Limit != want || coding.Cannot != "" {
			t.Fatalf("coding payer = %+v (limit %+v)", coding, coding.Limit)
		}
	})

	t.Run("at the limit the chat says why it stopped", func(t *testing.T) {
		spend(t, "santosh", 16)
		got := payer(t, "santosh", "", http.StatusOK)
		if got.Limit == nil || !got.Limit.AtLimit || got.Limit.SpentUSD != 20.2 || got.Cannot != spaceAtLimit {
			t.Fatalf("payer = %+v (limit %+v)", got, got.Limit)
		}
		coding := payer(t, "santosh", "?coding=1", http.StatusOK)
		if coding.Limit == nil || !coding.Limit.AtLimit || coding.Cannot != fmt.Sprintf(hostedMonthLimit, "$20.00") {
			t.Fatalf("coding payer = %+v", coding)
		}
	})

	t.Run("a coding chat runs on the member's own key when they stored one", func(t *testing.T) {
		broken := false
		installHostedKeyHook(t, func(person, provider string) (string, bool, error) {
			if person != "mia" || provider != "openrouter" {
				return "", false, nil
			}
			if broken {
				return "", false, errors.New("sealed")
			}
			return testHostedOwnKey, true, nil
		})
		if got := payer(t, "mia", "?coding=1", http.StatusOK); got.Key != api.ChatPayerKeyOwn || got.Cannot != "" {
			t.Fatalf("payer = %+v", got)
		}
		broken = true
		if got := payer(t, "mia", "?coding=1", http.StatusOK); got.Key != api.ChatPayerKeyOwn || got.Cannot != hostedOwnKey {
			t.Fatalf("an own key that cannot be opened = %+v", got)
		}
		// A project chat always runs on the organization's key.
		if got := payer(t, "mia", "", http.StatusOK); got.Key != api.ChatPayerKeyOrg {
			t.Fatalf("project payer = %+v", got)
		}
		chat := rg.create(t, "santosh")
		payer(t, "mia", "?coding=1&chat="+chat, http.StatusNotFound)
		if got := payer(t, "santosh", "?coding=1&chat="+chat, http.StatusOK); got.Kind != api.ChatPayerCoding || got.Key != api.ChatPayerKeyOrg {
			t.Fatalf("an existing chat's payer = %+v", got)
		}
	})

	t.Run("a project chat counts against the project's limit only when it has one", func(t *testing.T) {
		ws := rg.wsOrg.create(t, "santosh", api.WorkstreamNew{Name: "Pantry", Private: true})
		got := payer(t, "santosh", "?project="+ws.ID, http.StatusOK)
		if got.Kind != api.ChatPayerProject || got.Key != api.ChatPayerKeyOrg || got.Limit != nil || got.Cannot != "" || got.Model != "test/served" {
			t.Fatalf("payer = %+v (limit %+v)", got, got.Limit)
		}
		var limit api.ScopeLimit
		path := "/v1/workstreams/" + ws.ID + "/limits"
		rg.do(t, "santosh", http.MethodGet, path, -1, nil, http.StatusOK, &limit)
		capUSD := 50.0
		rg.do(t, "santosh", http.MethodPut, path, limit.Rev, api.ScopeLimitPut{Month: limit.Month, LimitUSD: &capUSD}, http.StatusOK, nil)
		got = payer(t, "santosh", "?project="+ws.ID, http.StatusOK)
		if got.Limit == nil || *got.Limit != (api.ChatPayerLimit{Of: api.ChatPayerOfProject, LimitUSD: 50, Month: month}) {
			t.Fatalf("payer limit = %+v", got.Limit)
		}
		// A project the caller cannot see is not there.
		payer(t, "mia", "?project="+ws.ID, http.StatusNotFound)
		// A project's limit is raised by whoever may edit the project: its
		// owner is named to someone it is shared with, an administrator who
		// holds nothing on it is not, and nobody is told of themself.
		if slices.Contains(got.Admins, "santosh") || slices.Contains(got.Admins, "abir") {
			t.Fatalf("who can raise the owner's own project limit = %v", got.Admins)
		}
		shares := []factory.Share{{Kind: "person", ID: "mia", Role: "view"}}
		rg.do(t, "santosh", http.MethodPut, "/v1/workstreams/"+ws.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, http.StatusOK, nil)
		if shared := payer(t, "mia", "?project="+ws.ID, http.StatusOK); !slices.Contains(shared.Admins, "santosh") || slices.Contains(shared.Admins, "abir") {
			t.Fatalf("who can raise a shared project's limit = %v", shared.Admins)
		}
	})
}
