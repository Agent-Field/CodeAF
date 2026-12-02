package agentfield

import (
	"encoding/json"
	"testing"
)

// A LINK CODE POSTED FROM SLACK IS PROOF, NEVER WORK: the message files no
// job, and the proof names the Slack workspace and the sender's verified user
// id. The code is read out of the words wherever it sits.
func TestSlackMessageWithALinkCodeIsProofAndFilesNoJob(t *testing.T) {
	event := json.RawMessage(`{"type":"event_callback","team_id":"T0LAN","event":{"type":"message","user":"U061F7AUR","text":"<@U0BOT> my code is codeaf-link-abcdefghjk thanks","channel":"C0LAN2Q65","ts":"1515449522.000016"}}`)
	got, err := Translate(Meta{Source: "slack", EventType: "message"}, event, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.File != nil || got.Proof == nil {
		t.Fatalf("translation = %+v", got)
	}
	if got.Proof.Provider != "slack" || got.Proof.Account != "T0LAN:U061F7AUR" || got.Proof.Code != "codeaf-link-abcdefghjk" {
		t.Fatalf("proof = %+v", got.Proof)
	}
	// Without the workspace the sender's id names nobody: it is not proof.
	noTeam := json.RawMessage(`{"type":"event_callback","event":{"type":"message","user":"U061F7AUR","text":"codeaf-link-abcdefghjk","channel":"C1","ts":"1.2"}}`)
	if got, _ := Translate(Meta{Source: "slack"}, noTeam, ""); got.Proof != nil {
		t.Fatalf("a message with no workspace proved an account: %+v", got.Proof)
	}
	// Another source carrying the same words is never proof: only Slack's own
	// verified sender id names an account.
	generic := json.RawMessage(`{"title":"codeaf-link-abcdefghjk","author":"U061F7AUR"}`)
	if got, _ := Translate(Meta{Source: "generic_bearer"}, generic, ""); got.Proof != nil {
		t.Fatalf("a generic event proved an account: %+v", got.Proof)
	}
}
