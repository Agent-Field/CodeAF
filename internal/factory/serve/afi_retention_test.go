package serve

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestPrivateAfiExpiryPreservesCursorAcrossRestart(t *testing.T) {
	o := newWSOrg(t)
	_, ws, _, _ := o.orgScene(t)
	base := "/v1/workstreams/" + ws.ID + "/agent"
	transcript := "/v1/resources/session/afi:" + ws.ID + ":santosh/transcript"
	var modelDir string
	runner := func(_ context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		modelDir = turn.Dir
		return AgentTurnEnd{}, nil
	}
	o.serverMode(t, runner)
	post := func(text string) {
		t.Helper()
		o.do(t, "santosh", "POST", base+"/messages", -1, api.AgentMessageNew{Text: text}, 202, nil)
		o.settle()
	}
	post("An expired request")
	initialModelDir := modelDir
	var before api.WorkstreamAgent
	o.do(t, "santosh", "GET", base, -1, nil, 200, &before)
	if before.Seq == 0 || len(before.Entries) == 0 {
		t.Fatal("first request did not reach the transcript")
	}
	o.do(t, "santosh", "PUT", base+"/preferences", 0, api.AfiPreferencesSet{RetentionDays: 1}, 200, nil)
	o.now = o.now.Add(48 * time.Hour)
	// Make retention less strict before either transcript route prunes.
	o.do(t, "santosh", "PUT", base+"/preferences", 1, api.AfiPreferencesSet{}, 200, nil)
	var expired api.SessionTranscript
	o.do(t, "santosh", "GET", transcript, -1, nil, 200, &expired)
	if expired.Seq != before.Seq || len(expired.Entries) != 0 {
		t.Fatalf("expired transcript has cursor %d and %d entries", expired.Seq, len(expired.Entries))
	}

	restartAccessOrg(t, o)
	o.serverMode(t, runner)
	var after api.WorkstreamAgent
	o.do(t, "santosh", "GET", base, -1, nil, 200, &after)
	if after.Seq != before.Seq || len(after.Entries) != 0 {
		t.Fatalf("expiry changed after restart: cursor %d, entries %d", after.Seq, len(after.Entries))
	}
	post("A current request")
	if modelDir == "" || modelDir == initialModelDir {
		t.Fatal("the new turn reused model history from before retention")
	}
	o.do(t, "santosh", "GET", base, -1, nil, 200, &after)
	for _, e := range after.Entries {
		if e.Seq > before.Seq && strings.Contains(e.Text, "A current request") {
			return
		}
	}
	t.Fatalf("new request did not follow retained cursor %d", before.Seq)
}
