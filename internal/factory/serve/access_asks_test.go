package serve

import (
	"net/http"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A SEALED REFERENCE CAN ASK FOR ACCESS WITHOUT LEARNING ANYTHING. The asker
// gets the same answer whether the item exists, is theirs already or is
// sealed; only someone who may share the item reads the ask, with its title;
// the asker's own list names only what they already held, the kind and id.
func TestAccessAskRevealsNothingAndReachesWhoMayShare(t *testing.T) {
	o := newWSOrg(t)
	diary := o.create(t, "santosh", api.WorkstreamNew{Name: "Diary", Private: true})
	for _, ask := range []api.AccessAskNew{{Kind: "workstream", ID: diary.ID, Note: "for the launch"}, {Kind: "workstream", ID: "ws_nothere"}, {Kind: "space", ID: diary.ID}} {
		var sent api.AccessAskSent
		o.do(t, "abir", "POST", "/v1/access/asks", -1, ask, http.StatusAccepted, &sent)
		if !sent.Sent {
			t.Fatalf("ask %+v answered %+v", ask, sent)
		}
	}
	var santosh api.AccessAskList
	o.do(t, "santosh", "GET", "/v1/access/asks", -1, nil, http.StatusOK, &santosh)
	if len(santosh.ForYou) != 1 || santosh.ForYou[0].Title != "Diary" || santosh.ForYou[0].By != "abir" || santosh.ForYou[0].Note != "for the launch" {
		t.Fatalf("santosh reads %+v", santosh)
	}
	var abir api.AccessAskList
	o.do(t, "abir", "GET", "/v1/access/asks", -1, nil, http.StatusOK, &abir)
	if len(abir.ForYou) != 0 || len(abir.Mine) != 1 || abir.Mine[0].Resource != diary.ID {
		t.Fatalf("abir reads %+v", abir)
	}
	var mia api.AccessAskList
	o.do(t, "mia", "GET", "/v1/access/asks", -1, nil, http.StatusOK, &mia)
	if len(mia.ForYou) != 0 || len(mia.Mine) != 0 {
		t.Fatalf("mia reads %+v", mia)
	}
	o.do(t, "mia", "DELETE", "/v1/access/asks/"+santosh.ForYou[0].ID, -1, nil, http.StatusNotFound, nil)
	o.do(t, "santosh", "DELETE", "/v1/access/asks/"+santosh.ForYou[0].ID, -1, nil, http.StatusNoContent, nil)
	o.do(t, "abir", "GET", "/v1/access/asks", -1, nil, http.StatusOK, &abir)
	if len(abir.Mine) != 0 {
		t.Fatalf("a declined ask stays: %+v", abir)
	}
}
