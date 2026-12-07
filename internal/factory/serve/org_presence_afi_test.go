package serve

import (
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// SANTOSH'S AFI DRAFTS ON A FRAME AND ABIR SEES IT ON HIS FACE: the beat
// carries afi {state: "drafting", frame}, the list and the event return it,
// and the next beat without it (or with null) clears it. Only the state and
// the frame travel, never the ask.
func TestPresenceCarriesAPersonsAfiDrafting(t *testing.T) {
	o := newWSOrg(t)
	webhook, _, _, _ := o.orgScene(t)
	drafting := page(webhook.ID, "workstream", "pg_retry", true)
	drafting["afi"] = map[string]any{"state": "drafting", "frame": "pg_retry"}
	o.beat(t, "santosh", drafting, 200)
	got := o.beat(t, "abir", page(webhook.ID, "workstream", "", false), 200)
	want := []api.PresenceHere{{Handle: "abir"}, {Handle: "santosh", Part: "pg_retry", Editing: true, Afi: api.PresenceAfi{State: api.PresenceAfiDrafting, Frame: "pg_retry"}}}
	if !slices.Equal(got.Here, want) {
		t.Fatalf("abir's beat answered %+v", got.Here)
	}
	if seen := o.presenceSeen(t, "abir"); !slices.Equal(seen[len(seen)-1].Here, want) {
		t.Fatalf("abir heard %+v", seen)
	}

	cleared := page(webhook.ID, "workstream", "pg_retry", true)
	cleared["afi"] = nil
	got = o.beat(t, "santosh", cleared, 200)
	if got.Here[1].Afi != (api.PresenceAfi{}) {
		t.Fatalf("a beat with afi null kept it: %+v", got.Here)
	}
	if seen := o.presenceSeen(t, "abir"); seen[len(seen)-1].Here[1].Afi != (api.PresenceAfi{}) {
		t.Fatalf("the clearing was not published: %+v", seen[len(seen)-1])
	}

	for _, bad := range []map[string]any{{"state": "asking", "frame": "f"}, {"state": "drafting", "frame": strings.Repeat("f", 201)}} {
		b := page(webhook.ID, "workstream", "pg_retry", true)
		b["afi"] = bad
		o.beat(t, "santosh", b, 422)
	}
	whole := page(webhook.ID, "workstream", "", false)
	whole["afi"] = map[string]any{"state": "drafting", "frame": ""}
	got = o.beat(t, "santosh", whole, 200)
	if got.Here[1].Afi != (api.PresenceAfi{State: api.PresenceAfiDrafting}) {
		t.Fatalf("Afi drafting on the whole item: %+v", got.Here)
	}
}

// A DESK THAT SENDS NO AFI IS ANSWERED WITH NONE: the field is absent from
// the list and the event, so an older desk reads exactly what it read before.
func TestPresenceWithoutAfiStaysWithoutIt(t *testing.T) {
	o := newWSOrg(t)
	webhook, _, _, _ := o.orgScene(t)
	o.beat(t, "santosh", page(webhook.ID, "workstream", "pg_retry", true), 200)
	_, raw := o.spaceCallBody(t, "abir", "POST", "/v1/presence", `{"item":{"kind":"workstream","id":"`+webhook.ID+`"}}`)
	if strings.Contains(raw, "afi") {
		t.Fatalf("an answer with nobody drafting names afi: %s", raw)
	}
}

func (o *wsOrg) spaceCallBody(t *testing.T, who, method, path, body string) (int, string) {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = "192.0.2.1:1234"
	r.Header.Set("Authorization", "Bearer "+o.tokens[who])
	w := httptest.NewRecorder()
	o.h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}
