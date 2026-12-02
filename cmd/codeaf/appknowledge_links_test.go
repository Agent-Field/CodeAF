package main

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/Agent-Field/codeaf/internal/knowledge"
	"github.com/Agent-Field/codeaf/internal/knowledgefixture"
)

// A PERSONAL PAGE HEAD SAYS HOW MANY PAGES IT LINKS TO. The Pages list draws
// "Links · state" from the head alone, so the count is the engine's: each other
// page linked once, however many ways it is linked.
func TestAPersonalPageHeadCountsThePagesItLinksTo(t *testing.T) {
	profile := t.TempDir()
	v := knowledge.Open(profile)
	fixture := `{"relations":[],"sources":{"s":{"id":"s","session":"chat","text":"Use port 8443","role":"user","ts":"2026-11-01T12:00:00Z"}},"claims":[{"id":"claim","text":"Use port 8443","scope":"codeaf","kind":"fact","status":"active","evidence":[{"source":"s","quote":"Use port 8443"}]}],"notes":[` +
		`{"id":"relay","title":"Relay","kind":"subject","scope":"codeaf","folder":["codeaf"],"claims":["claim"],"sections":[{"heading":"Ports","paragraphs":[{"text":"Use port 8443","claims":["claim"],"evidence":[{"source":"s","quote":"Use port 8443"}],"inline_links":[]}]}],"links":[{"id":"ports","kind":"related","reason":"r"},{"id":"ports","kind":"mention","reason":"m"},{"id":"tls","kind":"related","reason":"r"}]},` +
		`{"id":"ports","title":"Ports","kind":"subject","scope":"codeaf","folder":["codeaf"],"claims":["claim"],"sections":[{"heading":"Ports","paragraphs":[{"text":"Use port 8443","claims":["claim"],"evidence":[{"source":"s","quote":"Use port 8443"}],"inline_links":[]}]}],"links":[]},` +
		`{"id":"tls","title":"TLS","kind":"subject","scope":"codeaf","folder":["codeaf"],"claims":["claim"],"sections":[{"heading":"TLS","paragraphs":[{"text":"Use port 8443","claims":["claim"],"evidence":[{"source":"s","quote":"Use port 8443"}],"inline_links":[]}]}],"links":[]}]}`
	if e := knowledgefixture.Write(filepath.Join(v.Directory(), "knowledge.sqlite"), []byte(fixture), 0600); e != nil {
		t.Fatal(e)
	}
	snapshot, e := (&appBackend{profileDir: profile}).KnowledgeSnapshot()
	if e != nil {
		t.Fatal(e)
	}
	links := map[string]int{}
	for _, p := range snapshot.Pages {
		links[p.ID] = p.Links
	}
	if links["relay"] != 2 || links["ports"] != 0 || links["tls"] != 0 {
		t.Fatalf("links = %v", links)
	}
	// The count is said even when it is none, so the desk never guesses.
	raw, _ := json.Marshal(snapshot.Pages)
	var heads []map[string]any
	_ = json.Unmarshal(raw, &heads)
	for _, h := range heads {
		if _, ok := h["links"]; !ok {
			t.Fatalf("a head without links: %v", h)
		}
	}
}
