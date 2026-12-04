package session

import (
	"reflect"
	"sort"
	"strings"
	"testing"
)

// A finished search says what it found, from the tool's own count line, and
// where it looked: the person's account by name.
func TestStepMeaningSaysWhereItLookedAndWhatItFound(t *testing.T) {
	got := ToolStepMeaning(StepCall{
		Tool: "gmail_search", Args: `{"query":"venue"}`, Ended: true, OK: true,
		Output: "2 messages match \"venue\".\n\nFrom: the venue …",
	})
	want := StepMeaning{
		Source: &StepRef{Kind: StepRefConnector, ID: "google", Name: "Gmail"},
		Found:  `2 messages match "venue"`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("meaning = %+v, want %+v", got, want)
	}
	empty := ToolStepMeaning(StepCall{Tool: "gmail_search", Ended: true, OK: true, Output: `No messages match "venue".`})
	if empty.Found != `No messages match "venue"` {
		t.Fatalf("empty search found = %q", empty.Found)
	}
}

// A list a workstream tool answered is counted, never summarised by a model.
func TestStepMeaningCountsAListAnswer(t *testing.T) {
	for _, c := range []struct {
		tool, output, want string
	}{
		{"ws_tasks", `{"tasks":[{"id":"t1","title":"Book the venue"},{"id":"t2","title":"Send invites"}]}`, "2 tasks"},
		{"ws_tasks", `{"tasks":[]}`, "No tasks"},
		{"ws_files", `{"files":[{"id":"f1","name":"Plan"}]}`, "1 file"},
		{"grep", "a.go:1: x\nb.go:2: y\n", "2 matches"},
		{"grep", "", "No matches"},
	} {
		if got := ToolStepMeaning(StepCall{Tool: c.tool, Ended: true, OK: true, Output: c.output}).Found; got != c.want {
			t.Errorf("%s found = %q, want %q", c.tool, got, c.want)
		}
	}
}

// A step that makes something for the person says so before it runs, and once
// it is made it names what it made and how to take it back.
func TestStepMeaningSaysWhatItDoesForThePerson(t *testing.T) {
	running := ToolStepMeaning(StepCall{Tool: "ws_task_create", Args: `{"title":"Book the venue"}`})
	if running.Effect == nil || running.Effect.Kind != EffectCreate || running.Effect.Target == nil ||
		running.Effect.Target.Kind != StepRefTask || running.Effect.Target.Name != "Book the venue" {
		t.Fatalf("running effect = %+v", running.Effect)
	}
	done := ToolStepMeaning(StepCall{Tool: "ws_task_create", Ended: true, OK: true, Asked: true,
		Output: `{"said":"Made it","task":{"id":"t9","rev":1,"title":"Book the venue"}}`})
	if running.Effect.Words != "Creating a task: Book the venue" {
		t.Fatalf("running words = %q", running.Effect.Words)
	}
	want := &StepEffect{
		Kind:     EffectCreate,
		Words:    "Created a task: Book the venue",
		Target:   &StepRef{Kind: StepRefTask, ID: "t9", Name: "Book the venue"},
		Undo:     "t9",
		UndoRev:  1,
		Approval: true,
	}
	if !reflect.DeepEqual(done.Effect, want) {
		t.Fatalf("done effect = %+v (target %+v), want %+v", done.Effect, done.Effect.Target, want)
	}
	sent := ToolStepMeaning(StepCall{Tool: "gmail_send", Args: `{"to":"venue@example.com","subject":"Dates"}`, Ended: true, OK: true})
	if sent.Effect == nil || sent.Effect.Kind != EffectSend || sent.Effect.Undo != "" || sent.Effect.Words != "Sent an email to venue@example.com" ||
		sent.Effect.Target == nil || sent.Effect.Target.Kind != StepRefPerson || sent.Effect.Target.Name != "venue@example.com" {
		t.Fatalf("send effect = %+v", sent.Effect)
	}
	if read := ToolStepMeaning(StepCall{Tool: "ws_tasks", Ended: true, OK: true}); read.Effect != nil {
		t.Fatalf("a read has effect %+v", read.Effect)
	}
	if failed := ToolStepMeaning(StepCall{Tool: "gmail_send", Args: `{"to":"a@example.com"}`, Ended: true}); failed.Effect != nil {
		t.Fatalf("a failed send still says it sent: %+v", failed.Effect)
	}
}

// A failed step says why in a class a person can act on, and the fix.
func TestStepMeaningSaysWhatAFailureMeans(t *testing.T) {
	for _, c := range []struct {
		call StepCall
		want StepFailure
	}{
		{StepCall{Tool: "notion_search", Service: "notion", Connector: "Notion", Ended: true, Output: "Notion is not connected any more: no token. Say so plainly."},
			StepFailure{Reason: FailureNotConnected, Fix: &StepFix{Action: FixConnect, Connector: "notion", Label: "Connect Notion"}}},
		{StepCall{Tool: "ws_mail", Ended: true, Output: "Mail is not connected for this viewer"},
			StepFailure{Reason: FailureNotConnected, Fix: &StepFix{Action: FixConnect, Connector: "mail", Label: "Connect Mail"}}},
		{StepCall{Tool: "web_fetch", Ended: true, Output: "fetch: context deadline exceeded"}, StepFailure{Reason: FailureTimedOut}},
		{StepCall{Tool: "ws_task_update", Ended: true, Output: "task not found; read the list again for the ids"}, StepFailure{Reason: FailureNotFound}},
		{StepCall{Tool: "bash", Ended: true, Refused: true, Output: "denied"}, StepFailure{Reason: FailureNoAccess}},
		{StepCall{Tool: "bash", Ended: true, Output: "exit status 2"}, StepFailure{Reason: FailureOther}},
	} {
		got := ToolStepMeaning(c.call).Failure
		if got == nil || !reflect.DeepEqual(*got, c.want) {
			t.Errorf("%s failure = %+v, want %+v", c.call.Tool, got, c.want)
		}
	}
	if ok := ToolStepMeaning(StepCall{Tool: "bash", Ended: true, OK: true}); ok.Failure != nil {
		t.Fatalf("a step that ended well has failure %+v", ok.Failure)
	}
}

// The turn's action restated from the step's own arguments, when it acts.
func TestToolStepIntentRestatesTheAction(t *testing.T) {
	for _, c := range []struct{ tool, args, want string }{
		{"ws_remind", `{"title":"Call the venue","when":{"words":"tomorrow at 9"},"say":"Call the venue"}`, "Set up a reminder: Call the venue, tomorrow at 9"},
		{"gmail_send", `{"to":"venue@example.com","subject":"Dates"}`, "Send an email to venue@example.com: Dates"},
		{"ws_task_create", `{"title":"Book the venue"}`, "Create a task: Book the venue"},
		{"write", `{"path":"/work/notes.txt","content":"x"}`, "Write a file: notes.txt"},
		{"ws_tasks", `{}`, ""},
	} {
		if got := ToolStepIntent(c.tool, c.args); got != c.want {
			t.Errorf("intent(%s) = %q, want %q", c.tool, got, c.want)
		}
	}
}

// LAW: EVERY TOOL WITH STEP WORDS DECLARES WHAT IT DOES FOR THE PERSON. A tool
// in stepPhrases with no row in stepEffects could act for a person while its
// step said nothing of it; a tool whose own words say it sends, makes,
// changes or removes something must declare an effect.
func TestLawEveryToolDeclaresItsEffect(t *testing.T) {
	var missing, silent []string
	for name, phrase := range stepPhrases {
		kind, ok := stepEffects[name]
		if !ok {
			missing = append(missing, name)
			continue
		}
		if kind == EffectNone && actingVerbs[phrase.verb.base] {
			silent = append(silent, name+" ("+phrase.verb.base+")")
		}
	}
	for name := range stepEffects {
		if _, ok := stepPhrases[name]; !ok {
			missing = append(missing, name+" (effect row with no step words)")
		}
	}
	sort.Strings(missing)
	sort.Strings(silent)
	if len(missing) > 0 {
		t.Errorf("tools with no effect declared in stepEffects (stepmeaning.go): %s", strings.Join(missing, ", "))
	}
	if len(silent) > 0 {
		t.Errorf("tools whose words act but declare no effect: %s", strings.Join(silent, ", "))
	}
}

// A workstream_pages call that only reads (ask read or page) does nothing for
// the person: it has no effect and no intent, so a turn's intent stays with
// the step that acts. Writing or making a page still changes something.
func TestWorkstreamPagesReadIsNoEffect(t *testing.T) {
	for _, ask := range []string{"read", "page"} {
		args := `{"ask":"` + ask + `"}`
		if m := ToolStepMeaning(StepCall{Tool: WorkstreamPagesTool, Args: args, Ended: true, OK: true}); m.Effect != nil {
			t.Fatalf("ask %s: effect %+v", ask, m.Effect)
		}
		if intent := ToolStepIntent(WorkstreamPagesTool, args); intent != "" {
			t.Fatalf("ask %s: intent %q", ask, intent)
		}
	}
	m := ToolStepMeaning(StepCall{Tool: WorkstreamPagesTool, Args: `{"ask":"new","title":"Runbook"}`, Ended: true, OK: true})
	if m.Effect == nil || m.Effect.Kind != EffectChange {
		t.Fatalf("ask new: effect %+v", m.Effect)
	}
}
