package serve

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A SHORTCUT READS AS WHAT IT SHOWS (EP3). ws_file_read on a shortcut hands
// the agent the target's words when the asker may see the target's
// workstream, and refuses without naming the shortcut or its target when not.
func TestServerAgentReadsAShortcutsTarget(t *testing.T) {
	o := newWSOrg(t)
	webhook, launch, _, _ := o.orgScene(t)
	var up api.WorkstreamFile
	o.do(t, "santosh", "POST", "/v1/workstreams/"+launch.ID+"/files", -1,
		api.FileNew{Kind: "upload", Name: "notes.txt", Mime: "text/plain", Data: []byte("retry with backoff")}, 201, &up)
	view := []factory.Share{{Kind: "person", ID: "abir", Role: "view"}}
	o.do(t, "santosh", "PUT", "/v1/workstreams/"+launch.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &view, Rev: &launch.Rev}, 200, nil)
	var short api.WorkstreamFile
	o.do(t, "santosh", "POST", "/v1/workstreams/"+webhook.ID+"/files", -1,
		api.FileNew{Kind: "shortcut", Target: &factory.FileTarget{WS: launch.ID, File: up.ID}}, 201, &short)

	reads := map[string]map[string]any{}
	errs := map[string]error{}
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		line, err := turn.Door.(workDoor).Work(ctx, "ws_file_read", json.RawMessage(`{"file":"`+short.ID+`"}`))
		if err != nil {
			errs[turn.Asker] = err
			return AgentTurnEnd{}, nil
		}
		var out map[string]any
		_ = json.Unmarshal([]byte(line), &out)
		reads[turn.Asker] = out
		return AgentTurnEnd{}, nil
	})
	path := "/v1/workstreams/" + webhook.ID + "/agent/messages"
	o.do(t, "abir", "POST", path, -1, api.AgentMessageNew{Text: "Read the notes."}, 202, nil)
	o.settle()
	o.do(t, "mia", "POST", path, -1, api.AgentMessageNew{Text: "Read the notes."}, 202, nil)
	o.settle()

	if errs["abir"] != nil {
		t.Fatalf("abir ws_file_read: %v", errs["abir"])
	}
	target, _ := reads["abir"]["target"].(map[string]any)
	if target["text"] != "retry with backoff" || target["ws"] != launch.ID {
		t.Fatalf("abir's read of the shortcut = %v", reads["abir"])
	}
	if errs["mia"] == nil || reads["mia"] != nil {
		t.Fatalf("mia cannot see Launch plan, yet read %v (err=%v)", reads["mia"], errs["mia"])
	}
}
