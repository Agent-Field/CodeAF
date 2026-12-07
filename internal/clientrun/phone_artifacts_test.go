package clientrun

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientproto"
)

type artifactPhoneEngine struct{ *scriptedEngine }

func (artifactPhoneEngine) ListDeliverables(q appwire.DeliverablesQuery) (appwire.DeliverablesPage, error) {
	if q.Scope != "agent" || q.Agent != chat {
		panic("deliverables query is outside the held chat")
	}
	return appwire.DeliverablesPage{Deliverables: []appwire.Deliverable{
		{ID: "doc", Agent: chat, Title: "Read me", Path: "/host/private", Live: "available", LiveVersion: "file:version"},
		{ID: "other", Agent: "unheld", Title: "Other chat"},
	}}, nil
}

func (artifactPhoneEngine) ReadPhoneArtifact(agent, id, version string, offset int64) (PhoneArtifactChunk, error) {
	if agent != chat || id != "doc" || version != "file:version" || offset != 0 {
		return PhoneArtifactChunk{}, appwire.Errorf(appwire.CodeConflict, "changed")
	}
	return PhoneArtifactChunk{Bytes: []byte("hello"), Total: 5, Version: version}, nil
}

func TestPhoneArtifactsRequireReadGrantAndHeldChat(t *testing.T) {
	g := newRig(t)
	g.r.cfg.Engine = artifactPhoneEngine{newScriptedEngine(g.e)}
	g.r.cfg.LocalChats = func() ([]string, bool) { return []string{chat}, true }
	grant := g.enroll(t, []string{"phone.artifacts", "agents.entries"}, clientproto.MethodWork)
	c := Client{ID: grant.Device, Ver: grant.Ver, Reads: grant.Reads, Methods: grant.Methods}
	listing, err := g.dir.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	read := func(params string) clientproto.LiveReply {
		return g.r.liveRead(c, listing, clientproto.LiveRequest{Method: "phone.artifacts", Params: json.RawMessage(params)})
	}
	got := read(`{"chat":"` + chat + `"}`)
	if got.Error != "" || !strings.Contains(string(got.Result), `"id":"doc"`) || strings.Contains(string(got.Result), "Other chat") || strings.Contains(string(got.Result), "/host/private") {
		t.Errorf("scoped artifact listing: %+v %s", got, got.Result)
	}
	got = read(`{"chat":"` + chat + `","id":"doc","version":"file:version"}`)
	if got.Error != "" || !strings.Contains(string(got.Result), `"bytes":"aGVsbG8="`) {
		t.Errorf("artifact bytes: %+v %s", got, got.Result)
	}
	for _, tc := range []struct{ req, reason string }{
		{`{"chat":"unheld"}`, "not_holder"},
		{`{"chat":"` + chat + `","path":"/host/private"}`, "bad_call"},
		{`{"chat":"` + chat + `","id":"doc","version":"stale"}`, "cursor_reset"},
	} {
		if got := read(tc.req); got.Error != tc.reason {
			t.Errorf("%s: %+v", tc.req, got)
		}
	}
	c.Reads = []string{"agents.entries"}
	if got := read(`{"chat":"` + chat + `"}`); got.Error != "method_denied" {
		t.Fatalf("read outside grant: %+v", got)
	}
}
