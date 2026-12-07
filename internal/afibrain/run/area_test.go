package run

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain/eval"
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

// The scripted person's channel edits play through the brain's own acts:
// rename_channel renames the channel, move_thread puts a thread in one.
func TestReplayPlaysRenameAndMoveActs(t *testing.T) {
	other := `{"t":"signal","at":"2026-12-07T19:00:00-05:00","signal":{"source":"gmail","externalId":"m-lease","version":"1","occurredAt":"2026-12-07T19:00:00-05:00","threadKey":"m-lease","actors":["Lease Desk <desk@lease.example>"],"subject":"Lease renewal","body":"Renewal attached.","headers":{}},"triage":{"kind":"generic","needs_you":false,"noise":false,"importance":1,"topic":{"key":"home:lease","title":"Lease renewal","match":null},"facts":[{"slot":"status","value":"renewal sent","confidence":0.9}],"question":null,"options":[],"recommended":null,"watch_ids":[],"reopen":false,"next":null,"confidence":0.9},"label":{"topic_key":"home:lease"}}`
	fixture := strings.Join([]string{
		candidateLine("Priya", "2026-12-07T09:00:00-05:00"),
		candidateLine("Ade", "2026-12-07T10:00:00-05:00"),
		candidateLine("Tomas", "2026-12-07T11:00:00-05:00"),
		candidateLine("Lena", "2026-12-07T18:00:00-05:00"),
		other,
		`{"t":"user","at":"2026-12-07T18:30:00-05:00","act":"rename_channel","topic_key":"","channel":"hiring","value":"recruiting"}`,
		`{"t":"user","at":"2026-12-07T19:30:00-05:00","act":"move_thread","topic_key":"home:lease","value":"recruiting"}`,
		candidateLine("Noor", "2026-12-07T20:00:00-05:00"),
	}, "\n") + "\n"
	path := filepath.Join(t.TempDir(), "edits.jsonl")
	if err := os.WriteFile(path, []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	toronto, _ := time.LoadLocation("America/Toronto")
	yes := Line{T: LineUser, At: time.Date(2026, 12, 7, 17, 30, 0, 0, toronto), Act: ActAcceptChannel, Value: "hiring"}
	var ev eval.Run
	m, err := RunReplay(context.Background(), path, "", ReplayOptions{Dir: t.TempDir(), Loc: toronto, ExtraLines: []Line{yes}, Eval: &ev})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Channels) != 1 || m.Channels[0] != "recruiting" {
		t.Fatalf("channels %v, want #hiring renamed to #recruiting", m.Channels)
	}
	last := ev.Checkpoints[len(ev.Checkpoints)-1]
	for _, th := range last.Threads {
		if th.Key == "home:lease" && th.Channel != "recruiting" {
			t.Fatalf("the moved thread is in %q, want recruiting", th.Channel)
		}
	}
}
