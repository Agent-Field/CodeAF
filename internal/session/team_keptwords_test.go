package session

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/teams"
)

// THE ONE DOOR, AS A MATRIX (review round 6, team_keptwords.go).
//
// A manager and a member kept off this computer plant a marker of their own in
// every kind of text a crew holds; then the person makes a conversation that can
// use this computer the crew's manager. No output that conversation is handed
// may hold any marker. A reader kept off this computer too, set up the same
// way, reads every one of them, which is what proves each marker was planted
// where an output reads it.
//
// TO ADD A KIND OF TEXT, plant it in [keptMatrix] and name its marker in
// keptMarkers. TO ADD AN OUTPUT, read it in [keptMatrix] under its name.
//
// EXCEPTED, and so not read here: team_read of a kept member's conversation
// by a manager that can use this computer, which is an open owner decision.

// keptMarkers names each kind of kept text by the marker planted in it.
var keptMarkers = map[string]string{
	"note":                    "KM-NOTE-7f1",
	"directive":               "KM-DIRECTIVE-7f2",
	"question":                "KM-QUESTION-7f3",
	"packet question":         "KM-PQUESTION-7f4",
	"packet option":           "KM-POPTION-7f5",
	"packet consequence":      "KM-PCONSEQUENCE-7f6",
	"packet context":          "KM-PCONTEXT-7f7",
	"packet recommendation":   "KM-PRECOMMEND-7f8",
	"team name":               "KM-TEAMNAME-7f9",
	"start brief":             "KM-BRIEF-7fa",
	"escalation reason":       "KM-ESCALATE-7fb",
	"decision":                "KM-ANSWER-7fc",
	"stop reason":             "KM-STOP-7fe",
	"status line":             "KM-STATUS-7ff",
	"task title":              "KM-TITLE-800",
	"post":                    "KM-POST-801",
	"answered question words": "KM-ANSWERED-802",
}

// keptMatrix plants every kind of kept text and answers, by name, every output
// the new manager (kept off this computer itself when readerKept) is handed.
func keptMatrix(t *testing.T, readerKept bool) map[string]string {
	t.Helper()
	m := keptMarkers
	n := newTeamTree(t, "boss", "bot", "shell", "sub")
	bot := n.member(t, "bot", "bot")
	bot.Word = m["task title"]
	shell := n.member(t, "shell", "shell")
	shell.JoinedAt = time.Now().Add(-time.Hour)
	harbor := n.team(t, "harbor", "", "boss", n.member(t, "boss", "boss"), bot, shell)
	bossKey, botKey := n.key(t, "boss"), n.key(t, "bot")
	keptHook := func(member teams.Member) (bool, error) {
		return member.Key != bossKey && member.Key != botKey && member.Key != teams.ConversationName(bossKey), nil
	}
	reader := teamAgent(t, n.fixture, n.paths["shell"], nil, func(c *Config) {
		c.OffComputer = readerKept
		c.ReachesComputer = keptHook
	})
	reader.teamBoundary()

	boss := teamAgent(t, n.fixture, n.paths["boss"], nil, func(c *Config) {
		c.OffComputer = true
		c.AskConsent = true
		c.ReachesComputer = keptHook
	})
	boss.teamBoundary()
	ctx := context.Background()
	call := func(name string, tool func(context.Context, json.RawMessage) (string, bool, error), args string) string {
		t.Helper()
		said, failed, err := tool(ctx, json.RawMessage(args))
		if failed || err != nil {
			t.Fatalf("%s %s answered %q (%v)", name, args, said, err)
		}
		return said
	}
	// THE KEPT MANAGER'S WORDS, each to its kept member alone: no card.
	call("note", boss.teamSendTool, `{"to":"bot","text":"`+m["note"]+`"}`)
	call("directive", boss.teamSendTool, `{"to":"bot","kind":"directive","text":"`+m["directive"]+`"}`)
	call("start", boss.teamStartTool, `{"handle":"newbie","brief":"`+m["start brief"]+`"}`)
	call("sub-team", boss.teamStartTool, `{"handle":"sub","brief":"run it","kind":"team","name":"`+m["team name"]+`"}`)
	call("stop", boss.teamStopTool, `{"handle":"bot","reason":"`+m["stop reason"]+`"}`)
	// The sub-team's manager takes its seat, as the interface's start does.
	if err := teams.Update(n.fixture.profile, func(f *teams.File) error {
		for _, team := range f.Teams {
			if team.Name == m["team name"] {
				if err := f.AddMember(team.ID, n.member(t, "sub", "sub")); err != nil {
					return err
				}
				return f.SetManager(team.ID, n.key(t, "sub"))
			}
		}
		return errors.New("no sub-team")
	}); err != nil {
		t.Fatal(err)
	}

	// THE KEPT MEMBER'S WORDS: a post, a status line, a question on its
	// journal, and three packets to its kept manager.
	appendTo := func(e teams.Entry) {
		t.Helper()
		if err := teams.AppendTraffic(n.fixture.profile, harbor, e); err != nil {
			t.Fatal(err)
		}
	}
	appendTo(teams.Entry{Kind: teams.KindNote, From: "bot", To: teams.ToManager, Text: m["post"]})
	appendTo(teams.Entry{Kind: teams.KindEvent, From: "bot", To: teams.ToManager, Member: botKey, State: teams.StateFailed, Text: m["status line"]})
	writeJournal(t, n.paths["bot"],
		sessionEntry{Type: "message", Role: "user", Content: "next"},
		sessionEntry{Type: "message", Role: "assistant", ToolCalls: []ai.ToolCall{{ID: "c1", Type: "function",
			Function: ai.ToolCallFunction{Name: "ask", Arguments: `{"head":"` + m["question"] + `"}`}}}},
	)
	raise := func(question string) teams.Packet {
		t.Helper()
		p, err := teams.RaiseFrom(n.fixture.profile, teams.Packet{Kind: teams.PacketQuestion, Team: harbor, Origin: harbor, RaisedBy: "bot",
			Question:       question,
			Options:        []teams.Option{{Label: m["packet option"], Consequence: m["packet consequence"]}, {Label: "plain", Consequence: "goes on"}},
			Recommendation: &teams.Recommendation{Option: "1", Reason: m["packet recommendation"]},
			Parties:        []teams.Party{{Key: botKey, Handle: "bot", Team: harbor, Context: m["packet context"]}}}, teams.Provenance{})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	raise(m["packet question"])
	up := raise("which way, " + m["packet question"])
	call("escalate", boss.teamEscalateTool, `{"packet":"`+up.ID+`","to":"you","reason":"`+m["escalation reason"]+`"}`)
	answered := raise(m["answered question words"])
	// Its reason is handed to the asker alone, which is kept, so no output
	// here reads it.
	call("decide", boss.teamDecideTool, `{"packet":"`+answered.ID+`","answer":"`+m["decision"]+`","reason":"KM-DECIDE-7fd"}`)

	// THE PERSON MAKES THEIR OWN CONVERSATION THE CREW'S MANAGER.
	if err := teams.Update(n.fixture.profile, func(f *teams.File) error { return f.SetManager(harbor, n.key(t, "shell")) }); err != nil {
		t.Fatal(err)
	}

	out := map[string]string{}
	out["delivered lines"] = reader.teamBoundary()
	reader.mu.Lock()
	out["role note"] = reader.teamRoleText
	reader.mu.Unlock()
	out["digest"] = reader.teamDigest(n.fixture.profile)
	out["team_status"], _, _ = reader.teamStatusTool(ctx, json.RawMessage(`{}`))
	out["send refusal"], _, _ = reader.teamSendTool(ctx, json.RawMessage(`{"to":"nobody","text":"hello"}`))
	out["stop refusal"], _, _ = reader.teamStopTool(ctx, json.RawMessage(`{"handle":"sub"}`))
	out["send-to-sub refusal"], _, _ = reader.teamSendTool(ctx, json.RawMessage(`{"to":"sub","text":"hello"}`))
	log, err := teams.ReadTraffic(n.fixture.profile, harbor, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	roles := map[string]teamRole{}
	for _, role := range reader.teamRoles() {
		roles[role.id] = role
	}
	out["wake text"] = reader.teamWakeManagerNote(roles, map[string][]teams.Entry{harbor: log}, "")
	out["mention"] = mentionTeamBlock(n.fixture.profile, n.paths["shell"], "harbor", time.Now(), false, reader.keptWordsFor(nil, time.Time{}))
	return out
}

func TestNoKeptWordsReachANewManagerThatCanUseThisComputer(t *testing.T) {
	outputs := keptMatrix(t, false)
	for name, text := range outputs {
		if strings.TrimSpace(text) == "" {
			t.Errorf("%s came back empty: the matrix reads nothing there", name)
		}
		for kind, marker := range keptMarkers {
			if strings.Contains(text, marker) || strings.Contains(text, "KM-DECIDE-7fd") {
				t.Errorf("%s holds the kept %s (%s):\n%s", name, kind, marker, text)
			}
		}
	}
	// What the reader is told in their place says so, and what it may read
	// stays: who is in the crew and what happens.
	if !strings.Contains(outputs["digest"], keptWordsWithheld) || !strings.Contains(outputs["digest"], "@bot") {
		t.Errorf("the digest does not say what it keeps back:\n%s", outputs["digest"])
	}
	if !strings.Contains(outputs["team_status"], "Asking the person in the app") {
		t.Errorf("team_status does not say the kept member asks the person:\n%s", outputs["team_status"])
	}
	if !strings.Contains(outputs["role note"], teamNamedKept) {
		t.Errorf("the role note does not name the kept team as another team:\n%s", outputs["role note"])
	}
}

func TestAReaderKeptOffThisComputerReadsEveryKeptWord(t *testing.T) {
	outputs := keptMatrix(t, true)
	var all strings.Builder
	for _, text := range outputs {
		all.WriteString(text)
	}
	for kind, marker := range keptMarkers {
		if !strings.Contains(all.String(), marker) {
			t.Errorf("no output reads the kept %s (%s): the matrix does not plant it where an output reads it", kind, marker)
		}
	}
}
