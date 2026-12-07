package serve

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// A NOTICE WHOSE SOURCE IS GONE SAYS NOTHING OF IT, ID AND CURSOR INCLUDED.
// mia was told of a canvas's comments and a hosted chat shared with her; both
// are then taken from her. Her history blanks those notices, and neither a
// row's id nor the cursor to the next page names the canvas, a comment on
// it, the chat or its grant. A first page of nothing but such rows still
// leads to the page after it, where the notices she may still open are,
// under the ids they always had, and a read mark by a blanked row's id lands.
func TestARedactedNoticeNamesNothingInItsIDOrCursor(t *testing.T) {
	rig := newHostedRig(t)
	const canvas = "cv_0123456789abcdef01234567"
	keep := func(shares ...factory.Share) {
		t.Helper()
		keepCanvasRecord(t, rig, factory.OrgCanvas{ID: canvas, Owner: factory.WorkstreamOwner{Kind: "person", ID: "abir"}, Shares: shares, CreatedBy: "abir", CreatedAt: rig.h.clock()})
	}
	keep(factory.Share{Kind: "person", ID: "mia", Role: "view"})
	project := rig.wsOrg.create(t, "abir", api.WorkstreamNew{Name: "Checkout"})
	shares := []factory.Share{{Kind: "person", ID: "mia", Role: "view"}}
	rig.do(t, "abir", http.MethodPut, "/v1/workstreams/"+project.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, http.StatusOK, nil)
	chat := rig.create(t, "abir")
	grant := hostedGrant(t, rig, "abir", chat, "mia", "view")

	// Under the chat's own share notice: a page and more of canvas comments
	// and chat notices, and under those two notices of the project she keeps.
	base := rig.h.clock().Add(-time.Hour)
	var seeded []factory.ActivityNotice
	for i := range store.ActivityPageSize + 1 {
		at := base.Add(-time.Duration(i) * time.Second).UnixMilli()
		mark := "mk_secret" + strconv.Itoa(i)
		n := factory.ActivityNotice{ID: "canvas/" + canvas + "/" + mark, At: at, Title: "New Canvas comment", Preview: "about " + mark,
			Target: factory.ActivityTarget{Kind: "canvas", Object: canvas, Sub: mark}}
		if i%2 == 1 {
			n = factory.ActivityNotice{ID: "share/chat/" + chat + "/" + grant.ID + strconv.Itoa(i), At: at, Title: "Hosted chat shared with you",
				Target: factory.ActivityTarget{Kind: "chat", Object: chat}}
		}
		seeded = append(seeded, n)
	}
	for i, title := range []string{"Kept one", "Kept two"} {
		seeded = append(seeded, factory.ActivityNotice{ID: "project/" + strconv.Itoa(i), At: base.Add(-time.Hour - time.Duration(i)*time.Second).UnixMilli(), Title: title,
			Target: factory.ActivityTarget{Kind: "workstream", WS: project.ID, Object: project.ID}})
	}
	if err := rig.st.ActivityUpdate("mia", factory.ActivityUpdate{Notices: seeded}); err != nil {
		t.Fatal(err)
	}
	page := func(query string) (factory.ActivityFeed, string) {
		t.Helper()
		w := rig.send("mia", http.MethodGet, "/v1/profile/activity"+query, nil, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("mia reading her history%s: %d %s", query, w.Code, w.Body)
		}
		var feed factory.ActivityFeed
		if err := json.Unmarshal(w.Body.Bytes(), &feed); err != nil {
			t.Fatal(err)
		}
		return feed, w.Body.String()
	}
	if feed, _ := page(""); feed.Notices[0].Target.Kind != "chat" || feed.Notices[1].Target.Kind != "canvas" {
		t.Fatalf("before anything was taken from her, mia's history opens: %+v", feed.Notices[:2])
	}

	keep()
	rig.do(t, "abir", http.MethodDelete, "/v1/resources/session/"+chat+"/grants/"+grant.ID, -1, nil, http.StatusNoContent, nil)
	says := func(what, text string) {
		t.Helper()
		for _, secret := range []string{canvas, chat, grant.ID, "mk_secret", "canvas/", "share/"} {
			if strings.Contains(text, secret) {
				t.Fatalf("%s names %q: %s", what, secret, text)
			}
		}
	}
	first, body := page("")
	says("the first page", body)
	if !first.More || len(first.Notices) != store.ActivityPageSize {
		t.Fatalf("the first page holds %d notices, more %v", len(first.Notices), first.More)
	}
	for _, n := range first.Notices {
		if n.Title != "Source unavailable" || n.Target != (factory.ActivityTarget{}) || n.Preview != "" || n.Source != "" {
			t.Fatalf("a notice whose source is gone reads %+v", n)
		}
	}
	last := first.Notices[len(first.Notices)-1]
	cursor := url.Values{"before": {strconv.FormatInt(last.At, 10)}, "before_id": {last.ID}}.Encode()
	says("the cursor", cursor)
	second, body := page("?" + cursor)
	says("the second page", body)
	// The rest of the blanked notices (a page and one more under the chat's
	// own share), then the two she may open, each under the id it was kept by.
	if second.More || len(second.Notices) != 4 || second.Notices[1].Title != "Source unavailable" ||
		second.Notices[2].Title != "Kept one" || second.Notices[2].ID != "project/0" || second.Notices[3].ID != "project/1" || second.Notices[3].Target.WS != project.ID {
		t.Fatalf("the page after a page of blanked notices: %+v", second)
	}
	rig.do(t, "mia", http.MethodPost, "/v1/profile/activity", -1, factory.ActivityUpdate{Read: last.ID}, http.StatusNoContent, nil)
	again, _ := page("")
	if n := again.Notices[len(again.Notices)-1]; n.ID != last.ID || !n.Read {
		t.Fatalf("a read mark by a blanked notice's id: %+v", n)
	}
}
