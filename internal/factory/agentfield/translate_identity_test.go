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

// A SLACK JOB KEEPS THE ACCOUNT SLACK VERIFIED, so a confirmed link can name
// its member; the display author stays Slack's own. No sender can set it: a
// generic event naming an account files a job without one.
func TestSlackEntryKeepsTheVerifiedAccountAndAGenericOneCannotClaimIt(t *testing.T) {
	got, err := Translate(Meta{Source: "slack", EventType: "app_mention"}, fixture(t, "slack_app_mention.json"), "")
	if err != nil || got.File == nil {
		t.Fatalf("translation = %+v, %v", got, err)
	}
	if got.File.Author != "U061F7AUR" || got.File.AuthorAccount != "slack:T061EG9R6:U061F7AUR" {
		t.Fatalf("author = %q, account = %q", got.File.Author, got.File.AuthorAccount)
	}
	generic := json.RawMessage(`{"title":"Fix the ledger","author":"U061F7AUR","author_account":"slack:T061EG9R6:U061F7AUR"}`)
	// A generic event is filed under the delivery's own idempotency key (inbox.Validate refuses a
	// job with no external id), so the forged claim is delivered with one and reaches the account check.
	forged, err := Translate(Meta{Source: "generic_bearer", IdempotencyKey: "idem-forged"}, generic, "")
	if err != nil || forged.File == nil {
		t.Fatalf("translation = %+v, %v", forged, err)
	}
	if forged.File.AuthorAccount != "" {
		t.Fatalf("a generic event claimed an account: %q", forged.File.AuthorAccount)
	}
}

// A SLACK JOB KEEPS THE THREAD IT WAS SAID IN: a reply's thread is its
// parent's time, a message that starts no thread is its own.
func TestSlackEntryKeepsItsThread(t *testing.T) {
	got, err := Translate(Meta{Source: "slack"}, fixture(t, "slack_app_mention.json"), "")
	if err != nil || got.File == nil {
		t.Fatalf("translation = %+v, %v", got, err)
	}
	if got.File.SourceThread != "slack:T061EG9R6:C0LAN2Q65:1515449522.000016" {
		t.Fatalf("thread = %q", got.File.SourceThread)
	}
	reply := json.RawMessage(`{"type":"event_callback","team_id":"T1","event":{"type":"message","user":"U2","text":"same here","channel":"C1","ts":"101.0","thread_ts":"100.0"}}`)
	got, err = Translate(Meta{Source: "slack"}, reply, "")
	if err != nil || got.File == nil || got.File.SourceThread != "slack:T1:C1:100.0" {
		t.Fatalf("reply = %+v, %v", got.File, err)
	}
}
