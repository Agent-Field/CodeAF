package knowledge_test

import (
	"path/filepath"
	"testing"

	"github.com/Agent-Field/codeaf/internal/knowledge"
	"github.com/Agent-Field/codeaf/internal/knowledgefixture"
)

func collectionFixture(t *testing.T, publication string) *knowledge.Vault {
	t.Helper()
	v := knowledge.Open(t.TempDir())
	if err := knowledgefixture.Write(filepath.Join(v.Directory(), "knowledge.sqlite"), []byte(publication), 0600); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestCollectionListRequiresGuidesOrAnExplicitCollection(t *testing.T) {
	v := collectionFixture(t, `{"notes":[
		{"id":"library","kind":"map","folder":["Library"]},
		{"id":"settings","kind":"map","folder":["Settings"]},
		{"id":"work","kind":"map","folder":["Work"]},
		{"id":"guide","kind":"subject","folder":["Release"]}
	]}`)
	manual, err := v.CreateCollection("Settings")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := v.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	list := snapshot.Collections
	if len(list) != 2 || list[0].Title != "Release" || list[1].ID != manual.ID {
		t.Fatalf("collections = %+v", list)
	}
}
