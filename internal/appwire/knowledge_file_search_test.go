package appwire

import (
	"encoding/json"
	"slices"
	"testing"
)

type fileSearchLibrary struct {
	*fakeEngine
	query string
	limit int
}

func (l *fileSearchLibrary) KnowledgeSearchFiles(query string, limit int) ([]KnowledgeSearchHit, error) {
	l.query, l.limit = query, limit
	return nil, nil
}

func TestKnowledgeSearchFilesIsOptionalAndBoundsSearch(t *testing.T) {
	lib := &fileSearchLibrary{fakeEngine: &fakeEngine{}}
	if !slices.Contains(helloFeatures(t, lib), FeatureKnowledgeSearchFiles) {
		t.Fatal("saved-file search feature is missing")
	}
	call := methods[FeatureKnowledgeSearchFiles]
	out, err := call.call(lib, []byte(`{"query":"launch"}`))
	if err != nil || lib.query != "launch" || lib.limit != 30 {
		t.Fatalf("search = %q, %d, %v", lib.query, lib.limit, err)
	}
	if raw, err := json.Marshal(out); err != nil || string(raw) != "[]" {
		t.Fatalf("empty search result = %s, %v", raw, err)
	}
	if _, err := call.call(&fakeEngine{}, []byte(`{"query":"launch"}`)); err == nil {
		t.Fatal("engine without file search accepted the call")
	}
}
