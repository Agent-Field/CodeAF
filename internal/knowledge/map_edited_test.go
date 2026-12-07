package knowledge_test

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/knowledge"
)

// A collection says when its topic map was last edited, and nothing before
// the first edit.
func TestCollectionSaysWhenItsMapWasEdited(t *testing.T) {
	v := editableVault(t)
	snap, err := v.Snapshot()
	if err != nil || len(snap.Collections) != 1 || snap.Collections[0].MapEditedAt != "" {
		t.Fatalf("before = %+v %v", snap.Collections, err)
	}
	p, err := v.Read("page")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = v.UpdateTopics(knowledge.TopicUpdate{Collection: snap.Collections[0].ID, Revision: snap.Revision, Moves: []knowledge.TopicMove{{ID: p.ID, Revision: p.Revision, Topic: "Planning"}}}); err != nil {
		t.Fatal(err)
	}
	after, err := v.Snapshot()
	if err != nil || after.Collections[0].MapEditedAt == "" {
		t.Fatalf("after = %+v %v", after.Collections, err)
	}
}
