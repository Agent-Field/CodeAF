package serve

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// refusalOf reads a refusal's words and reason.
func refusalOf(t *testing.T, body []byte) (words, reason string) {
	t.Helper()
	var r struct {
		Error  string `json:"error"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		t.Fatalf("refusal %s: %v", body, err)
	}
	return r.Error, r.Reason
}

// A GRANT THAT IS GONE AND AN ITEM OUT OF REACH ARE TWO ANSWERS (review round
// 6, D4). Abir and Santosh both mean to take Mia's grant away; Santosh's
// removal lands first, so Abir's finds no grant on an item he still reaches:
// 404 with reason grant_gone, the one answer a client may count as the
// removal done. Then Santosh takes away Abir's own access, and Abir's next
// removal answers the resource's own 404, with no such reason, and the grant
// he meant to remove is still there.
func TestARemovalTellsAGoneGrantFromAnItemOutOfReach(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	grants := accessWorkstreamPath(ws.ID) + "/grants"
	var abirFull, mia, again acl.Grant
	o.do(t, "santosh", "POST", grants, -1, personGrant("abir", "full"), 201, &abirFull)
	o.do(t, "santosh", "POST", grants, -1, personGrant("mia", "view"), 201, &mia)

	// Another removal took the grant first.
	o.do(t, "santosh", "DELETE", grants+"/"+mia.ID, -1, nil, 204, nil)
	w := o.raw(t, "abir", "DELETE", grants+"/"+mia.ID, nil)
	if words, reason := refusalOf(t, w.Body.Bytes()); w.Code != http.StatusNotFound || reason != api.ReasonGrantGone || words != "grant not found on this item" {
		t.Fatalf("a removal of a grant already gone: %d %s, want 404 with reason %s", w.Code, w.Body, api.ReasonGrantGone)
	}

	// Abir loses the item, then tries to remove a grant that is still there.
	o.do(t, "santosh", "POST", grants, -1, personGrant("mia", "view"), 201, &again)
	o.do(t, "santosh", "DELETE", grants+"/"+abirFull.ID, -1, nil, 204, nil)
	w = o.raw(t, "abir", "DELETE", grants+"/"+again.ID, nil)
	words, reason := refusalOf(t, w.Body.Bytes())
	if w.Code != http.StatusNotFound || reason == api.ReasonGrantGone || words != "resource not found" {
		t.Fatalf("a removal by someone who lost the item: %d %s, want the resource's own 404", w.Code, w.Body)
	}
	if got, err := o.st.GrantsOn(ItemWorkstream, ws.ID); err != nil || len(got) != 1 || got[0].ID != again.ID {
		t.Fatalf("the grant a refused removal named is %+v %v, want it still there", got, err)
	}
}
