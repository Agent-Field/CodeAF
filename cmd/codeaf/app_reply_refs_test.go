package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
)

func TestSavedAfiReplyKeepsReferencesBeyondTheToolPreview(t *testing.T) {
	at := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC).Format(time.RFC3339)
	journal := `{"type":"session","version":1,"id":"a","cwd":"/work"}` + "\n"
	journal += fmt.Sprintf(`{"type":"message","role":"user","content":"What is ready?","timestamp":%q}`+"\n", at)
	journal += fmt.Sprintf(`{"type":"message","role":"assistant","content":"","toolCalls":[{"id":"read","type":"function","function":{"name":"work_tasks","arguments":"{}"}}],"timestamp":%q}`+"\n", at)
	result := `{"tasks":[{"id":"tk_real","title":"Release checklist","request":"` + strings.Repeat("x", 40<<10) + `"}]}`
	journal += fmt.Sprintf(`{"type":"message","role":"tool","toolCallId":"read","content":%q,"timestamp":%q}`+"\n", result, at)
	journal += fmt.Sprintf(`{"type":"message","role":"assistant","content":"Release checklist is ready.","timestamp":%q}`+"\n", at)
	journal += fmt.Sprintf(`{"type":"message","role":"user","content":"Say its title again.","timestamp":%q}`+"\n", at)
	journal += fmt.Sprintf(`{"type":"message","role":"assistant","content":"Release checklist.","timestamp":%q}`+"\n", at)

	page, _, err := appEntryPage("a", session.ReadTranscriptBytes([]byte(journal)), time.Time{}, nil, "", 20, nil)
	if err != nil {
		t.Fatal(err)
	}
	var answers []appwire.Entry
	for _, row := range page {
		if row.Kind == appwire.EntryAnswer {
			answers = append(answers, row)
		}
	}
	if len(answers) != 2 || len(answers[0].References) != 1 || answers[0].References[0].ID != "tk_real" || len(answers[1].References) != 0 {
		t.Fatalf("saved answer references = %+v", answers)
	}
}
