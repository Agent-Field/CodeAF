package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientrun"
	"github.com/Agent-Field/codeaf/internal/session"
)

func TestAppPhoneArtifactReadsVersionedBinaryChunks(t *testing.T) {
	backend, _, agent := workBackend(t, &fakeConversation{})
	index := filepath.Join(t.TempDir(), "artifacts.jsonl")
	old := appMediaIndex
	appMediaIndex = func() string { return index }
	t.Cleanup(func() { appMediaIndex = old })
	path := filepath.Join(agent.Workspace, "report.pdf")
	want := bytes.Repeat([]byte{0x25, 0x50, 0x44, 0x46, 0, 255}, 6000)
	if err := os.WriteFile(path, want, 0600); err != nil {
		t.Fatal(err)
	}
	id, _, err := backend.mediaScope(agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	fact := session.DeliverableFact{ID: session.NewDeliverableID(), At: time.Now(), Origin: session.DeliverOriginAgent, Authored: true}
	if !session.RecordArtifact(index, session.Artifact{Path: path, Session: id, Title: "Report", Kind: "file", Created: time.Now(), Deliver: &fact}) {
		t.Fatal("artifact was not recorded")
	}
	asset, err := backend.GetDeliverable(agent.ID, fact.ID)
	if err != nil {
		t.Fatal(err)
	}
	first, err := backend.ReadPhoneArtifact(agent.ID, fact.ID, asset.LiveVersion, 0)
	if err != nil || first.Total != int64(len(want)) || first.Next != clientrun.PhoneArtifactChunkBytes ||
		!bytes.Equal(first.Bytes, want[:clientrun.PhoneArtifactChunkBytes]) {
		t.Fatalf("first chunk length %d next %d total %d: %v", len(first.Bytes), first.Next, first.Total, err)
	}
	last, err := backend.ReadPhoneArtifact(agent.ID, fact.ID, asset.LiveVersion, first.Next)
	if err != nil || last.Next != 0 || !bytes.Equal(last.Bytes, want[first.Next:]) {
		t.Fatalf("last chunk length %d next %d: %v", len(last.Bytes), last.Next, err)
	}
	if err := os.WriteFile(path, append(want, '!'), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := backend.ReadPhoneArtifact(agent.ID, fact.ID, asset.LiveVersion, first.Next); !hasCode(err, appwire.CodeConflict) {
		t.Fatalf("changed file: %v", err)
	}
}
