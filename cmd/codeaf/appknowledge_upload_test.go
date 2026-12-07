package main

import (
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/knowledge"
)

// A file from disk is the person's own source, named and keyed by its words,
// and never carries a path.
func TestUploadSourceIsTheirsAndPathless(t *testing.T) {
	s, err := uploadSource(appwire.KnowledgeUpload{Name: "refunds.md"}, "Refund within 30 days.", time.Unix(0, 0))
	if err != nil || s.Role != "user" || s.Kind != knowledge.KindUpload || !knowledge.DeliberateSource(s.ID) || !strings.HasPrefix(s.Text, "refunds.md") {
		t.Fatalf("source = %+v (%v)", s, err)
	}
	if _, err := uploadSource(appwire.KnowledgeUpload{Name: "/etc/passwd"}, "x", time.Unix(0, 0)); err == nil {
		t.Fatal("a path was taken as a name")
	}
}
