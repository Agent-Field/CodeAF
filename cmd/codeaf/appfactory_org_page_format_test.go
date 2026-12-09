package main

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

// A PAGE'S FORMAT GATE THROUGH A REAL SERVER (api.FeatureOrgPageFormat):
// hello says org_page_format; once alice raises the page, bob's editor that
// declares nothing reads it read-only and his writes come back forbidden
// with detail.reason page_format, while declaring the page's format writes
// as before.
func TestAPageFormatGatesOlderEditorsThroughARealServer(t *testing.T) {
	f := startAdminFactory(t)
	alice := f.signIn(t, 1, "alice")
	if !strings.Contains(alice.w.hello, `"org_page_format"`) {
		t.Fatalf("hello lacks org_page_format: %s", alice.w.hello)
	}
	var ws appwire.OrgWorkstream
	alice.w.must("factory.org_workstream_create", map[string]any{"connection": alice.conn.ID, "name": "Launch", "pages": []map[string]any{{"title": "Plan"}}}, &ws)
	if ws.Pages[0].Format != 1 {
		t.Fatalf("a new page reads %+v", ws.Pages[0])
	}
	page := ws.Pages[0].ID
	doc := "ws/" + ws.ID + "/page/" + page
	c := func(m map[string]any) map[string]any { m["connection"] = alice.conn.ID; return m }
	alice.w.must("factory.org_doc_send", c(map[string]any{"doc": doc, "update": b64s("seed"), "seed": true}), nil)

	var raised appwire.OrgPageFormat
	alice.w.must("factory.org_workstream_page_format", c(map[string]any{"workstream_id": ws.ID, "page_id": page, "format": 2}), &raised)
	if raised.Format != 2 || raised.PageID != page || raised.WorkstreamID != ws.ID {
		t.Fatalf("raised %+v", raised)
	}
	alice.w.must("factory.org_workstream_page_format", c(map[string]any{"workstream_id": ws.ID, "page_id": page, "format": 1}), &raised)
	if raised.Format != 2 {
		t.Fatalf("lowering answered %+v", raised)
	}
	alice.w.mustFail("factory.org_workstream_page_format", c(map[string]any{"workstream_id": ws.ID, "page_id": page, "format": 3}), appwire.CodeBadParams)

	var st appwire.OrgDocState
	alice.w.must("factory.org_doc_read", c(map[string]any{"doc": doc}), &st)
	if st.CanEdit || st.Format != 2 || st.Seq != 1 {
		t.Fatalf("an older reader reads %+v", st)
	}
	for _, write := range []struct {
		method string
		params map[string]any
	}{
		{"factory.org_doc_send", map[string]any{"doc": doc, "base_seq": 1, "update": b64s("strip")}},
		{"factory.org_doc_snapshot", map[string]any{"doc": doc, "seq": 1, "state": b64s("S")}},
		{"factory.org_workstream_page_snapshot", map[string]any{"id": ws.ID, "page": page, "body_md": "Plan", "reason": "manual"}},
	} {
		msg := alice.w.mustFail(write.method, c(write.params), appwire.CodeForbidden)
		if line := alice.w.lastLine(); msg != "Update WorkAF to edit this page." || !strings.Contains(line, `"reason":"page_format"`) {
			t.Fatalf("%s refused with %q: %s", write.method, msg, line)
		}
	}

	alice.w.must("factory.org_doc_read", c(map[string]any{"doc": doc, "format": 2}), &st)
	if !st.CanEdit || st.Format != 2 {
		t.Fatalf("a format 2 reader reads %+v", st)
	}
	var up appwire.OrgDocUpdated
	alice.w.must("factory.org_doc_send", c(map[string]any{"doc": doc, "base_seq": 1, "update": b64s("table"), "format": 2}), &up)
	if up.Seq != 2 {
		t.Fatalf("stamped %+v", up)
	}
	var v appwire.OrgPageVersion
	alice.w.must("factory.org_workstream_page_snapshot", c(map[string]any{"id": ws.ID, "page": page, "body_md": "Plan", "reason": "manual", "format": 2}), &v)
	if v.Format != 2 || v.Version != 1 {
		t.Fatalf("saved %+v", v)
	}
	alice.w.must("factory.org_workstream_page_restore", c(map[string]any{"id": ws.ID, "page": page, "version": 1, "format": 2}), &v)
	if v.Format != 2 {
		t.Fatalf("restored %+v", v)
	}
	var got appwire.OrgWorkstream
	alice.w.must("factory.org_workstream", c(map[string]any{"id": ws.ID}), &got)
	if got.Pages[0].Format != 2 {
		t.Fatalf("the page reads %+v", got.Pages[0])
	}
}
