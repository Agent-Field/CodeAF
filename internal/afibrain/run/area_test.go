package run

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// candidateLine is a synthetic hiring thread: a generic kind whose recorded
// triage names its area in topic.channel.
func candidateLine(name, at string) string {
	key := "cand:" + strings.ToLower(name)
	return fmt.Sprintf(`{"t":"signal","at":%q,"signal":{"source":"gmail","externalId":"m-%s","version":"1","occurredAt":%q,"threadKey":"m-%s","actors":["%s <%s@mail.example>"],"subject":"Application: %s","body":"CV attached.","headers":{}},"triage":{"kind":"generic","needs_you":false,"noise":false,"importance":1,"topic":{"key":%q,"title":"%s, engineer","match":null,"channel":"hiring"},"facts":[{"slot":"status","value":"applied","confidence":0.9}],"question":null,"options":[],"recommended":null,"watch_ids":[],"reopen":false,"next":null,"confidence":0.9},"label":{"topic_key":%q}}`,
		at, name, at, name, name, strings.ToLower(name), name, key, name, key)
}

// Triage's area for a generic thread (topic.channel, a starter name) is what
// earns its channel: three hiring threads earn #hiring, made on the step
// after the person says yes.
func TestReplayTriageAreaEarnsAChannelForGenericThreads(t *testing.T) {
	fixture := strings.Join([]string{
		candidateLine("Priya", "2026-12-07T09:00:00-05:00"),
		candidateLine("Ade", "2026-12-07T10:00:00-05:00"),
		candidateLine("Tomas", "2026-12-07T11:00:00-05:00"),
		candidateLine("Lena", "2026-12-07T18:00:00-05:00"),
	}, "\n") + "\n"
	path := filepath.Join(t.TempDir(), "hiring.jsonl")
	if err := os.WriteFile(path, []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	toronto, _ := time.LoadLocation("America/Toronto")
	yes := Line{T: LineUser, At: time.Date(2026, 12, 7, 17, 30, 0, 0, toronto), Act: ActAcceptChannel, Value: "hiring"}
	m, err := RunReplay(context.Background(), path, "", ReplayOptions{Dir: t.TempDir(), Loc: toronto, ExtraLines: []Line{yes}})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Channels) != 1 || m.Channels[0] != "hiring" {
		t.Fatalf("channels %v proposed %v, want #hiring", m.Channels, m.Proposed)
	}
}
