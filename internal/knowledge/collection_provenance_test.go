package knowledge_test

import (
	"path/filepath"
	"testing"

	"github.com/Agent-Field/codeaf/internal/knowledge"
)

func TestCollectionProvenanceBackfillsOnlyUnanimousProjectEvidence(t *testing.T) {
	v := collectionFixture(t, `{
		"sources":{
			"workstream-file:ws_proof/brief@abc":{"session":"workstream:ws_proof"},
			"workstream-file:ws_other/brief@abc":{"session":"workstream:ws_other"},
			"chat":{"session":"chat","provenance":{"locator":{"project":"afi-proof-3"}}}
		},
		"notes":[
			{"id":"proof","kind":"subject","folder":["afi-proof-3"],"original_evidence":[{"source":"workstream-file:ws_proof/brief@abc"}]},
			{"id":"mixed","kind":"subject","folder":["Combined"],"original_evidence":[{"source":"workstream-file:ws_proof/brief@abc"},{"source":"workstream-file:ws_other/brief@abc"}]},
			{"id":"unknown","kind":"subject","folder":["Unknown"],"original_evidence":[{"source":"chat"}]}
		]
	}`)
	manual, err := v.CreateCollection("afi-proof-3")
	if err != nil {
		t.Fatal(err)
	}
	for _, vault := range []*knowledge.Vault{v, knowledge.Open(filepath.Dir(v.Directory()))} {
		snapshot, err := vault.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		if len(snapshot.Collections) != 4 {
			t.Fatalf("want four independent collections, got %+v", snapshot.Collections)
		}
		for _, collection := range snapshot.Collections {
			want := ""
			if collection.Title == "afi-proof-3" && collection.ID != manual.ID {
				want = "ws_proof"
			}
			wantSpace := ""
			if want != "" {
				wantSpace = "personal"
			}
			if collection.ProjectID != want || collection.ProjectSpace != wantSpace {
				t.Fatalf("collection %+v, want project %q in space %q", collection, want, wantSpace)
			}
		}
	}
}
