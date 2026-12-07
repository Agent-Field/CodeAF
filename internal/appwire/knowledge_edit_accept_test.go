package appwire

import (
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/knowledge"
)

type editAcceptLibrary struct {
	KnowledgeLibrary
	KnowledgePersonal
	reviewed []knowledge.ReviewTarget
}

func (l *editAcceptLibrary) KnowledgeEdit(p KnowledgeMutation) (KnowledgeRevision, error) {
	return KnowledgeRevision{Revision: "r2"}, nil
}

func (l *editAcceptLibrary) KnowledgeReview(r knowledge.ReviewRequest) (knowledge.ReviewResult, error) {
	l.reviewed = append(l.reviewed, r.Pages...)
	return knowledge.ReviewResult{Pages: r.Pages}, nil
}

type editAcceptEngine struct {
	fakeEngine
	*editAcceptLibrary
}

// EDIT, THEN ACCEPT, ACCEPTS WHAT THE EDIT WROTE: the acceptance names the
// revision the edit returned, never the one the caller read.
func TestKnowledgeEditAcceptAcceptsTheEditedRevision(t *testing.T) {
	lib := &editAcceptLibrary{}
	e := &editAcceptEngine{editAcceptLibrary: lib}
	got, err := methods["knowledge.edit"].call(e, json.RawMessage(`{"id":"guide","revision":"r1","markdown":"x","accept":true}`))
	if err != nil {
		t.Fatal(err)
	}
	r := got.(*KnowledgeRevision)
	if !r.Accepted || r.Revision != "r2" || len(lib.reviewed) != 1 || lib.reviewed[0].Revision != "r2" {
		t.Fatalf("result %+v, reviewed %+v", r, lib.reviewed)
	}
}
