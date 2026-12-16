package serve

import (
	"net/http"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A SEALED REFERENCE CAN ASK FOR ACCESS WITHOUT LEARNING ANYTHING. The asker
// gets the same answer whether the item exists, is theirs already or is
// sealed; only someone who may share the item reads the ask, with its title;
// the asker's own list names only what they sent, the kind and id.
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
	if len(abir.ForYou) != 0 || len(abir.Mine) != 2 || abir.Mine[0].Kind != "workstream" || abir.Mine[1].Kind != "workstream" {
		t.Fatalf("abir reads %+v (a real and a missing id alike, never the space ask)", abir)
	}
	var mia api.AccessAskList
	o.do(t, "mia", "GET", "/v1/access/asks", -1, nil, http.StatusOK, &mia)
	if len(mia.ForYou) != 0 || len(mia.Mine) != 0 {
		t.Fatalf("mia reads %+v", mia)
	}
	o.do(t, "mia", "DELETE", "/v1/access/asks/"+santosh.ForYou[0].ID, -1, nil, http.StatusNotFound, nil)
	o.do(t, "santosh", "DELETE", "/v1/access/asks/"+santosh.ForYou[0].ID, -1, nil, http.StatusNoContent, nil)
	o.do(t, "santosh", "GET", "/v1/access/asks", -1, nil, http.StatusOK, &santosh)
	if len(santosh.ForYou) != 0 {
		t.Fatalf("a declined ask stays: %+v", santosh)
	}
	o.do(t, "abir", "GET", "/v1/access/asks", -1, nil, http.StatusOK, &abir)
	if len(abir.Mine) != 1 || abir.Mine[0].Resource != "ws_nothere" {
		t.Fatalf("a declined ask stays with its asker: %+v", abir)
	}
	o.do(t, "abir", "DELETE", "/v1/access/asks/"+abir.Mine[0].ID, -1, nil, http.StatusNoContent, nil)
	o.do(t, "abir", "GET", "/v1/access/asks", -1, nil, http.StatusOK, &abir)
	if len(abir.Mine) != 0 {
		t.Fatalf("a withdrawn ask stays: %+v", abir)
	}
}

// ASKING FOR ACCESS REVEALS NEITHER EXISTENCE NOR ANOTHER PERSON'S MY SPACE:
// GET /v1/access/asks lists a real private workstream, a nonexistent id and
// another person's My space alike in the asker's mine, and a My space id sent
// as kind "workstream" never reaches its owner as an ask.
func TestAccessAskHidesPrivateExistenceAndRejectsMySpace(t *testing.T) {
	o := newWSOrg(t)
	diary := o.create(t, "santosh", api.WorkstreamNew{Name: "Diary", Private: true})
	var mySpace api.MySpace
	o.do(t, "santosh", "GET", "/v1/myspace", -1, nil, http.StatusOK, &mySpace)

	for _, ask := range []api.AccessAskNew{
		{Kind: "workstream", ID: diary.ID, Note: "please"},
		{Kind: "workstream", ID: "ws_nonexistent_000000"},
		{Kind: "workstream", ID: mySpace.Workstream.ID, Note: "space probe"},
	} {
		var sent api.AccessAskSent
		o.do(t, "abir", "POST", "/v1/access/asks", -1, ask, http.StatusAccepted, &sent)
		if !sent.Sent {
			t.Fatalf("ask %+v answered %+v", ask, sent)
		}
	}

	var abir api.AccessAskList
	o.do(t, "abir", "GET", "/v1/access/asks", -1, nil, http.StatusOK, &abir)
	asked := map[string]bool{}
	for _, m := range abir.Mine {
		asked[m.Resource] = true
	}
	if len(abir.Mine) != 3 || !asked[diary.ID] || !asked["ws_nonexistent_000000"] || !asked[mySpace.Workstream.ID] {
		t.Fatalf("mine tells the three apart: %+v", abir.Mine)
	}

	var santosh api.AccessAskList
	o.do(t, "santosh", "GET", "/v1/access/asks", -1, nil, http.StatusOK, &santosh)
	if len(santosh.ForYou) != 1 || santosh.ForYou[0].Resource != diary.ID {
		t.Fatalf("owner for_you = %+v; want only private workstream %s", santosh.ForYou, diary.ID)
	}
}
