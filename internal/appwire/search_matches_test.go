package appwire

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

type searchMatchEngine struct {
	Engine
	Tidier
}

func (searchMatchEngine) SearchAll(string, int) ([]HitGroup, error) {
	return []HitGroup{{Kind: HitMessage, Hits: []Hit{{
		Kind: HitMessage, ID: "chat#3", Excerpt: "🙂\n## Notes\nLaunch and LAUNCH",
	}}}}, nil
}

func TestSearchAllReturnsCharacterRangesAndSectionAnchors(t *testing.T) {
	reply, err := Call(searchMatchEngine{}, "search.all", json.RawMessage(`{"query":"launch"}`))
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(reply)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Groups []struct {
			Kind string
			Hits []struct {
				Matches []struct {
					Field        string
					Start, End   int
					SectionStart *int `json:"section_start"`
				}
			}
		}
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, group := range decoded.Groups {
		if group.Kind != "message" {
			continue
		}
		matches := group.Hits[0].Matches
		if len(matches) != 2 || matches[0].Field != "excerpt" ||
			matches[0].Start != 12 || matches[0].End != 18 ||
			matches[1].Start != 23 || matches[1].End != 29 ||
			matches[0].SectionStart == nil || *matches[0].SectionStart != 3 ||
			matches[1].SectionStart == nil || *matches[1].SectionStart != 3 {
			t.Fatalf("wrong character ranges or section anchors: %s", data)
		}
		return
	}
	t.Fatalf("missing message group: %s", data)
}

type crowdedSearchMatchEngine struct{ searchMatchEngine }

func (crowdedSearchMatchEngine) SearchAll(string, int) ([]HitGroup, error) {
	group := HitGroup{Kind: HitMessage}
	for i := range 50 {
		group.Hits = append(group.Hits, Hit{Kind: HitMessage, ID: strconv.Itoa(i),
			Excerpt: strings.Repeat("needle ", 50) + strings.Repeat("<", 3200)})
	}
	return []HitGroup{group}, nil
}

func TestSearchAllBudgetsTheWholeEncodedReplyAfterAddingMatches(t *testing.T) {
	reply, err := Call(crowdedSearchMatchEngine{}, "search.all", json.RawMessage(`{"query":"needle","limit_per_group":50}`))
	if err != nil {
		t.Fatal(err)
	}
	result := reply.(*GroupsResult2)
	raw, err := json.Marshal(result)
	if err != nil || !result.Truncated || len(raw) >= 1<<20 || len(result.Groups[0].Hits) != 50 {
		t.Fatalf("search reply bytes=%d hits=%d truncated=%v err=%v", len(raw), len(result.Groups[0].Hits), result.Truncated, err)
	}
}
