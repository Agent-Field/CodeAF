package serve

import (
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// EVERY SIGNED-IN PERSON ON THE PEOPLE LIST SAYS WHEN THEY JOINED, from
// their own member record.
func TestPeopleSayWhenTheyJoined(t *testing.T) {
	sc := newOrgRepoScene(t)
	var people api.People
	if w := sc.do("GET", "/v1/people", sc.santosh, nil, ""); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &people) != nil {
		t.Fatalf("people = %d %s", w.Code, w.Body)
	}
	if len(people.People) == 0 {
		t.Fatal("no people")
	}
	for _, p := range people.People {
		if p.JoinedAt == nil || p.JoinedAt.IsZero() {
			t.Fatalf("%s has no joined_at", p.Handle)
		}
	}
}
