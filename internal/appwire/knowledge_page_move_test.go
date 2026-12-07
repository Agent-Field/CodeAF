package appwire

import (
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/knowledge"
)

type moveLibrary struct {
	KnowledgeLibrary
	KnowledgePersonal
	moved knowledge.PageMove
}

func (l *moveLibrary) KnowledgePageMove(p knowledge.PageMove) (KnowledgePageWrite, error) {
	l.moved = p
	return KnowledgePageWrite{ID: p.ID, Revision: "r2"}, nil
}

type moveEngine struct {
	fakeEngine
	*moveLibrary
}

// THE MOVE CARRIES ITS TARGET AND ITS REVISION: the desk names the collection
// the page goes to, and the revision it read, in the same call.
func TestKnowledgePageMoveCarriesTheTargetCollection(t *testing.T) {
	lib := &moveLibrary{}
	e := &moveEngine{moveLibrary: lib}
	got, err := methods["knowledge.pages.move"].call(e, json.RawMessage(`{"id":"manual:1","revision":"r1","collection":"collection:ledger"}`))
	if err != nil {
		t.Fatal(err)
	}
	write := got.(*KnowledgePageWrite)
	if write.ID != "manual:1" || write.Revision != "r2" {
		t.Fatalf("result %+v", write)
	}
	if lib.moved.ID != "manual:1" || lib.moved.Revision != "r1" || lib.moved.Collection != "collection:ledger" {
		t.Fatalf("move %+v", lib.moved)
	}
}

func TestKnowledgePageMoveIsAbsentOnAnOlderEngine(t *testing.T) {
	m, ok := methods["knowledge.pages.move"]
	if !ok {
		t.Fatal("knowledge.pages.move is not registered")
	}
	if _, err := m.call(&fakeEngine{}, json.RawMessage(`{"id":"manual:1","revision":"r1","collection":"collection:ledger"}`)); codeOf(err) != CodeUnknownMethod {
		t.Fatalf("want unavailable, got %v", err)
	}
}
