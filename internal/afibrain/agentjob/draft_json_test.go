package agentjob

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// The desk reads every list on a draft as an array, so an empty one must
// cross the wire as [] and never as null.
func TestADraftWithNothingConnectedSendsEmptyListsNotNull(t *testing.T) {
	r := newRig(t)
	r.say(newsAnswer)
	d, err := r.jobs.Draft(context.Background(), ab.ScopePersonal, newsSentence)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"sources"`, `"missing"`, `"mayAlone"`} {
		if strings.Contains(string(raw), key+":null") {
			t.Fatalf("%s is null in %s", key, raw)
		}
	}
}
