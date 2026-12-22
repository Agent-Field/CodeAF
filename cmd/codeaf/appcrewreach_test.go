package main

// A CREW REACH IN THE APP'S WORDS (session's team_reach.go, since
// 2026-12-21): an agent kept off this computer asks before its words reach a
// crew member that is not. The ask is a permission carrying crew_reach, with
// allow_once and deny alone and no saved rule to offer, and the app's own
// marks say which members can use this computer.

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/remote"
	"github.com/Agent-Field/codeaf/internal/session"
	teamstore "github.com/Agent-Field/codeaf/internal/teams"
)

func TestACrewReachIsAPermissionAskWithItsWordsAndNothingToSave(t *testing.T) {
	q := session.Question{
		ID: 7, Kind: session.QuestionConsent, Ask: session.AskPermission,
		Head:          "Send this to @web in harbor?",
		Reason:        "It can use this computer, and this conversation can't. Approve sends these words this once.",
		Subject:       session.SubjectRef{Kind: session.SubjectCall, CallID: "call-1", Name: "team_send"},
		Options:       []session.AnswerOption{{Key: "1", Label: "approve"}, {Key: "3", Label: "deny", Safe: true}},
		Stakes:        session.StakesCostly,
		ConsentScopes: []string{"tool"}, AlwaysAsk: "acts_as_you", Outside: "outside the folder",
		Crew: &session.CrewReach{Kind: "directive", Text: "Check the build log\nand tell me what failed.", To: []session.CrewReachTo{{Handle: "web", Crew: "harbor"}, {Handle: "docs", Crew: "Docs"}}},
	}
	ask := appAskOf("afi", q)
	if ask.Kind != appwire.AskApproval || ask.Subkind != appwire.SubkindPermission || ask.Irreversible {
		t.Fatalf("the ask is %s/%s irreversible %v", ask.Kind, ask.Subkind, ask.Irreversible)
	}
	if ask.Title != q.Head || ask.Detail != q.Reason {
		t.Errorf("the ask says %q / %q", ask.Title, ask.Detail)
	}
	if len(ask.Scopes) != 0 || ask.AlwaysAsk != "" || ask.Outside != "" {
		t.Errorf("a crew reach offers a rule to save: %v %q %q", ask.Scopes, ask.AlwaysAsk, ask.Outside)
	}
	if len(ask.Options) != 2 || ask.Options[0] != (appwire.AskOption{ID: appwire.OptionAllowOnce, Label: "approve"}) || ask.Options[1] != (appwire.AskOption{ID: appwire.OptionDeny, Label: "deny"}) {
		t.Errorf("options %+v", ask.Options)
	}
	want := appwire.CrewReach{Kind: "directive", Text: "Check the build log\nand tell me what failed.", To: []appwire.CrewReachTo{{Handle: "web", Crew: "harbor"}, {Handle: "docs", Crew: "Docs"}}}
	if ask.CrewReach == nil || ask.CrewReach.Kind != want.Kind || ask.CrewReach.Text != want.Text || len(ask.CrewReach.To) != 2 || ask.CrewReach.To[0] != want.To[0] || ask.CrewReach.To[1] != want.To[1] {
		t.Fatalf("crew_reach %+v, want %+v", ask.CrewReach, want)
	}
	if _, ok := appOptionNamed(q, appwire.OptionAlways); ok {
		t.Error("an always answer would be taken on a crew reach")
	}
	// An ordinary permission keeps its rule to save and carries no crew.
	q.Crew = nil
	if plain := appAskOf("afi", q); plain.CrewReach != nil || len(plain.Scopes) != 1 {
		t.Errorf("an ordinary permission lost its scopes or gained a crew: %+v", plain)
	}
}

// THE APP'S MARKS SAY WHO CAN USE THIS COMPUTER: a member kept off it by
// either mark cannot, one with neither can, and with no app to ask, a member
// can.
func TestAppReachesComputerReadsTheAppsMarks(t *testing.T) {
	previous := appClientToolsBackend.Swap(nil)
	t.Cleanup(func() { appClientToolsBackend.Store(previous) })
	if reaches, err := appReachesComputer(teamstore.Member{File: filepath.Join(t.TempDir(), "x", "transcript.jsonl")}); !reaches || err == nil {
		t.Fatalf("with no app, a member reaches %v (%v)", reaches, err)
	}
	// With no app, the state file speaks for a member of this home: one it
	// marks by neither mark reaches this computer, and a kept one, or one
	// past an unreadable file, is unknown.
	t.Setenv(home.EnvVar, t.TempDir())
	if err := os.MkdirAll(filepath.Dir(appStatePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	inHome := func(id string) teamstore.Member {
		path := filepath.Join(home.Dir(), "sessions", id, "session.jsonl")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		return teamstore.Member{Key: path, File: path}
	}
	if err := os.WriteFile(appStatePath(), []byte(`{"off_computer":{"home-afi":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if reaches, err := appReachesComputer(inHome("plain")); !reaches || err != nil {
		t.Errorf("with no app, an unmarked member reaches %v (%v)", reaches, err)
	}
	if _, err := appReachesComputer(inHome("home-afi")); err == nil {
		t.Error("with no app, a kept member is said known")
	}
	if err := os.WriteFile(appStatePath(), []byte(`{"off_computer":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := appReachesComputer(inHome("plain")); err == nil {
		t.Error("with no app, a member past an unreadable state file is said known")
	}
	asks := &openAsks{}
	backend := newFakeBackend(newAppRecorder(), asks.open)
	defer backend.Close()
	appClientToolsBackend.Store(backend)
	root := t.TempDir()
	member := func(name string) teamstore.Member {
		path := filepath.Join(root, name, "transcript.jsonl")
		return teamstore.Member{Key: path, File: path}
	}
	if err := backend.keepOffComputer(appMemberAgent(member("afi-crew"))); err != nil {
		t.Fatal(err)
	}
	if err := backend.keepAppToolsOnly(appMemberAgent(member("app-only"))); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"afi-crew": false, "app-only": false, "person-crew": true} {
		if reaches, err := appReachesComputer(member(name)); reaches != want || err != nil {
			t.Errorf("%s reaches %v (%v), want %v", name, reaches, err, want)
		}
	}
}

// EVERY CONVERSATION THE APP OPENS reads the app's marks for its crew, kept or
// not: a marked member started by a kept manager is never asked about.
func TestEveryConversationTheAppOpensReadsTheAppsMarksForItsCrew(t *testing.T) {
	for _, launch := range []*remote.LaunchShape{{OffComputer: true}, {AppToolsOnly: true}, {}, nil} {
		var cfg session.Config
		appKeepMarks(&cfg, launch)
		if cfg.ReachesComputer == nil {
			t.Errorf("a conversation opened with %+v cannot read its crew's marks", launch)
		}
		if launch != nil && (cfg.OffComputer != launch.OffComputer || cfg.AppToolsOnly != launch.AppToolsOnly) {
			t.Errorf("a conversation opened with %+v is kept %v/%v", launch, cfg.OffComputer, cfg.AppToolsOnly)
		}
	}
}

// A MEMBER THE PERSON MOVES JOINS ITS NEW CREW WHEN IT MOVES (review round 5):
// it carries no joining moment or start line of the crew it left, so it reads
// none of the new crew's earlier traffic, which a manager kept off this
// computer may have written with no card while nobody there could use it.
func TestAMovedMemberJoinsItsNewCrewWhenItMoves(t *testing.T) {
	backend, _, _, harbor := crewBackend(t)
	shell := teamstore.Member{Key: "/state/v3/places/proj/d0d0d0d0/transcript.jsonl", File: "/state/v3/places/proj/d0d0d0d0/transcript.jsonl", Where: "/w", Word: "shell", Handle: "shell"}
	for name, seat := range map[string]func(*teamstore.Member){
		"started": func(m *teamstore.Member) {
			m.Started, m.StartID, m.StartEntry, m.JoinedAt = true, "s1", "s1", time.Time{}
		},
		"added": func(m *teamstore.Member) { m.JoinedAt = time.Now().Add(-time.Hour) },
	} {
		t.Run(name, func(t *testing.T) {
			dock := teamstore.NewID()
			m := shell
			seat(&m)
			if err := teamstore.Update(backend.profileDir, func(f *teamstore.File) error {
				f.Teams = append(f.Teams, teamstore.Team{ID: dock, Name: "dock-" + name, Made: time.Now()})
				return f.AddMember(dock, m)
			}); err != nil {
				t.Fatal(err)
			}
			before := time.Now().Add(-time.Second)
			if _, err := backend.Member("move", appwire.MemberAsk{Crew: dock, Agent: appMemberAgent(m), To: harbor}); err != nil {
				t.Fatal(err)
			}
			f, err := teamstore.Load(backend.profileDir)
			if err != nil {
				t.Fatal(err)
			}
			team, _ := f.Team(harbor)
			got, ok := team.Member(m.Key)
			if !ok {
				t.Fatal("the member did not move")
			}
			if got.JoinedAt.Before(before) || got.StartID != "" || got.StartEntry != "" || got.Started {
				t.Fatalf("the moved member joined at %v with start %q/%q (started %v)", got.JoinedAt, got.StartID, got.StartEntry, got.Started)
			}
			if err := teamstore.Update(backend.profileDir, func(f *teamstore.File) error { return f.RemoveMember(harbor, m.Key) }); err != nil {
				t.Fatal(err)
			}
		})
	}
}
