package eval

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Diverged lists the runs of a bundle (by index) that differ from the first
// in what they recorded or how they scored. A cassette replay is
// deterministic, so on recorded triage every run must match the first; a
// live run may differ and is not checked. Engine ids are minted at random
// per run, so they are read as names: a thread id as its engine key, any
// other id by where it first appears.
func Diverged(b Bundle) []int {
	if len(b.Runs) < 2 || len(b.Scored) != len(b.Runs) {
		return nil
	}
	first, err := canonicalRun(b.Runs[0], b.Scored[0])
	if err != nil {
		return nil
	}
	var out []int
	for i := 1; i < len(b.Runs); i++ {
		got, err := canonicalRun(b.Runs[i], b.Scored[i])
		if err != nil || !bytes.Equal(got, first) {
			out = append(out, b.Runs[i].Index)
		}
	}
	return out
}

// mintedID is an engine id: a prefix and 20 random hex digits.
var mintedID = regexp.MustCompile(`\b([a-z]+_)[0-9a-f]{20}\b`)

// canonicalRun is a run and its score as JSON with the run index cleared and
// engine ids renamed (see Diverged).
func canonicalRun(r Run, s RunScore) ([]byte, error) {
	r.Index, s.Run, s.Scores.Run = 0, 0, 0
	raw, err := json.Marshal(struct {
		Run   Run      `json:"run"`
		Score RunScore `json:"score"`
	}{r, s})
	if err != nil {
		return nil, err
	}
	text := string(raw)
	keys := make([]string, 0, len(r.ThreadIDs))
	for k := range r.ThreadIDs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if id := r.ThreadIDs[k]; id != "" {
			text = strings.ReplaceAll(text, `"`+id+`"`, fmt.Sprintf("%q", "thread:"+k))
			text = strings.ReplaceAll(text, "id:"+id, "id:thread:"+k)
		}
	}
	// Re-encode so maps keyed by a renamed id sort by its name, then name
	// the ids left in order of appearance.
	if text, err = reencode(text); err != nil {
		return nil, err
	}
	names := map[string]string{}
	text = mintedID.ReplaceAllStringFunc(text, func(id string) string {
		if n, ok := names[id]; ok {
			return n
		}
		n := mintedID.FindStringSubmatch(id)[1] + fmt.Sprint(len(names))
		names[id] = n
		return n
	})
	text, err = reencode(text)
	return []byte(text), err
}

// reencode decodes JSON and encodes it again, sorting every object's keys.
func reencode(text string) (string, error) {
	var v any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		return "", err
	}
	b, err := json.Marshal(v)
	return string(b), err
}
