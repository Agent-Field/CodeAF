package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/remote"
	"github.com/Agent-Field/codeaf/internal/session"
	"github.com/Agent-Field/codeaf/internal/syncsetup"
	"github.com/Agent-Field/codeaf/internal/teams"
)

// ── A TEAM CONVERSATION NOBODY HOLDS IS OPENED BY ITS HOST ──────────────────
//
// Team traffic wakes the conversation it is for (internal/session's
// team_wakewatch.go), and a conversation wakes only if some process holds it: a
// directive to a member whose window closed an hour ago, and whose host let it
// go, would wake nobody. So the session asks the engine, through
// [session.SetTeamResume], to open that conversation where it lives, and this
// is the engine's answer: a hello to the session host of the member's folder,
// naming its transcript, exactly as a window opening it would send, and then
// the connection is let go.
//
// THE HOST KEEPS WHAT A HELLO OPENED. A conversation with no surface is kept
// while it does anything at all (internal/enginehost's idle policy), so the
// member opened here runs its woken turn with nobody attached, and a window
// that opens it later is handed that same running conversation rather than a
// second one onto its journal.
//
// IT IS SET ONLY WHERE A PROCESS IS AN ENGINE: the host daemon and the pipe
// engine ([runRemoteEngine]), which is every conversation on the ordinary road
// and every one over --host, since the far `codeaf engine` is one of those two.
// A launch that keeps its conversation in the terminal's own process
// (--no-host, --once) has no door, and the session says in the Traffic that it
// could not wake a member rather than pretending it did.

// teamResumeHello is how long the hello may take: a host may have to start,
// and the conversation has to be loaded before the welcome comes back.
const teamResumeHello = 45 * time.Second

// armTeamResume gives this engine process the door.
func armTeamResume() {
	session.SetTeamResume(func(file, workspace string) error {
		return resumeTeamConversation(file, workspace, attachEngineHost)
	})
}

// resumeTeamConversation opens one conversation in its folder's host, over
// attach (the host dialled, and started when it is not running).
func resumeTeamConversation(file, workspace string, attach func(string) (net.Conn, error)) error {
	file, workspace = strings.TrimSpace(file), strings.TrimSpace(workspace)
	if file == "" {
		return errors.New("no transcript to open")
	}
	if workspace == "" {
		return errors.New("the team has no folder recorded for it")
	}
	if err := appKeptHeadless(file); err != nil {
		return err
	}
	folder, err := engineWorkspace(workspace)
	if err != nil {
		return err
	}
	conn, err := attach(folder)
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(teamResumeHello))
	client, err := remote.Dial(conn, "", remote.Hello{Workspace: folder, Session: file})
	if err != nil {
		_ = conn.Close()
		return err
	}
	return client.Close()
}

// A CONVERSATION THE APP KEEPS OFF THIS COMPUTER IS NEVER OPENED HEADLESS
// HERE. A hello carries no launch, so the host would open it with neither mark
// and the whole belt (assembleEngine's appKeepMarks), and PROTOCOL's rule is
// that a kept conversation is opened in the app's engine with its marks or not
// at all. So the door refuses one the app's state file marks, by either mark or
// as a private task chat, one titled as a private task chat, one outside this
// codeaf home when this home keeps no state file to speak for it, and one
// whose marks cannot be read; the traffic
// waits for it, and the app hands it over when it opens the conversation (the
// app's own door opens its agents itself, appteamresume.go).

// errKeptHeadless is the door's refusal for a kept conversation.
var errKeptHeadless = errors.New("the app keeps it off this computer, so only the app opens it; it reads the message when the app next opens it")

// appKeptHeadless is why file is not opened headless, nil when it may be.
func appKeptHeadless(file string) error {
	id := appAgentID(file)
	var reach appReach
	var err error
	if b := appClientToolsBackend.Load(); b != nil {
		reach, err = b.reach(id)
	} else {
		reach, err = appStateReach(id, file)
	}
	if err != nil {
		return fmt.Errorf("whether the app keeps it off this computer could not be read, so it is not opened without the app (%v)", err)
	}
	if reach.kept() {
		return errKeptHeadless
	}
	// A PRIVATE TASK CHAT IS KEPT BY ITS TITLE TOO, as the app reads it
	// ([appBackend.reach]); here the title is the session's own record.
	meta, err := session.LoadMeta(session.DirOf(file))
	if err != nil {
		return fmt.Errorf("whether the app keeps it off this computer could not be read, so it is not opened without the app (%v)", err)
	}
	if strings.TrimSpace(meta.Title) == privateTaskAfiTitle {
		return errKeptHeadless
	}
	return nil
}

// errOtherHome is why a conversation outside this codeaf home has no marks
// here to read: its app keeps them in its own home.
var errOtherHome = errors.New("the conversation is outside this codeaf home, and this home keeps no app state to say how it is kept")

// appStateReach is [appBackend.reach] read from the app's state file on disk,
// for a process with no app in it. A file that is not there marks nothing for
// a conversation in this home, and is an error for one outside it; one that
// cannot be read or parsed is an error.
func appStateReach(id, file string) (appReach, error) {
	raw, err := os.ReadFile(appStatePath())
	if errors.Is(err, os.ErrNotExist) {
		if !home.Contains(home.Dir(), file) {
			return appReach{}, errOtherHome
		}
		return appReach{}, nil
	}
	if err != nil {
		return appReach{}, err
	}
	var f appStateFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return appReach{}, err
	}
	return appReach{appToolsOnly: f.AppToolsOnly[id] || f.PrivateTaskChats[id], offComputer: f.OffComputer[id]}, nil
}

// The same lookup serves hosted and in-process sessions. A quiet unpaired
// computer neither creates an identity nor sends a directory request here.
// One call opens one synchronization handle and checks all its targets together.
func teamComputers(ctx context.Context, members []teams.Member) (map[string]string, error) {
	if !config.TeamsShareAt(config.ProfilePath("", "")) || !syncsetup.MayTalk(home.Dir()) {
		return nil, nil
	}
	s, ok, err := syncsetup.Open(home.Dir())
	if err != nil || !ok {
		return nil, err
	}
	return s.TeamComputers(ctx, members)
}

// teamPaired supplies the shared quiet gate to packages below relay setup.
func teamPaired() bool {
	return syncsetup.MayTalk(home.Dir()) && syncsetup.StorageForHome(home.Dir()) == "on"
}
