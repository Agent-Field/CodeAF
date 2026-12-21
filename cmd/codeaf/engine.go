package main

// engine.go is the far half of `codeaf chat --host devbox`: the process that
// ssh starts on the other machine, holding the real conversation and answering
// frames about it on its own stdin and stdout (internal/remote).
//
// IT IS MACHINERY, NOT A COMMAND. It is deliberately absent from the usage text
// because there is nothing a person accomplishes by typing it — it draws
// nothing, reads no keys, and speaks a protocol. A surface dials it; that is the
// whole of its audience.
//
// STDOUT IS THE PROTOCOL AND NOTHING ELSE. One stray line of chatter there is a
// frame the surface cannot parse, which is the end of the session rather than a
// cosmetic fault, so everything this door has to say to a human goes to stderr
// and only when it is fatal.
//
// ── IT IS ALSO, NOW, A DOOR ONTO SOMETHING ALREADY RUNNING ───────────────────
//
// Version 2 of the wire separated a conversation's life from a connection's, so
// this door has two shapes and tries them in one order:
//
//  1. ATTACH. Dial this workspace's session host (internal/enginehost) and
//     splice the ssh pipes to its socket. The conversation is already there,
//     possibly mid-turn, and closing the lid does not end it. If no host is
//     running, one is started and this connection waits a moment for it.
//  1a. AND THE HOST IS ASKED WHICH BUILD IT IS FIRST. A host outlives the
//     binary that started it, so `rm bin/codeaf && make build` on this machine
//     leaves the NEW codeaf answering `codeaf version` while the OLD one is
//     still holding the socket — and a splice that copied bytes handed the new
//     surface straight to it. What came back was the old host's own refusal
//     about protocol versions, telling the person to update a machine they had
//     just updated. So the socket is asked (internal/remote's whois.go) and a
//     host of another build is retired and replaced rather than attached to.
//  2. THE PIPE. If a host cannot be reached or started for ANY reason — no
//     socket directory, a path too long for a unix socket, a spawn that failed,
//     a machine that refuses all of it — this process serves the conversation
//     itself, exactly as version 1 did, and the welcome says
//     [remote.Welcome.Persistent] is false so no surface promises a lifetime
//     this shape does not have.
//
// THE SECOND IS NOT A DEGRADED MODE, IT IS THE FLOOR. A machine where the host
// cannot work must still take a remote session.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/buildinfo"
	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/enginehost"
	"github.com/Agent-Field/codeaf/internal/env"
	"github.com/Agent-Field/codeaf/internal/executor"
	factorystore "github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/remote"
	"github.com/Agent-Field/codeaf/internal/session"
	"github.com/Agent-Field/codeaf/internal/store"
	"github.com/Agent-Field/codeaf/internal/syncsetup"
)

// A session agent is what the wire serves, and this is where the two are held
// against each other. A method added to [remote.WrappedAgent] that the session
// does not have fails HERE, at the door that wires them together, rather than
// as a mysterious refusal on somebody's laptop.
var _ remote.WrappedAgent = (*session.Agent)(nil)

// The name says "remote" because what this door opens is the engine on the
// other end of the wire — the host this surface talks to — and a plain
// runEngine would read as the thing that runs work in this process.
func runRemoteEngine(args []string) error {
	flags := commandFlags("engine")
	workspace := flags.String("workspace", "", "directory to work in; relative paths are relative to the home directory, empty is the home directory")
	file := flags.String("session", "", "session transcript to open; empty opens this workspace's most recent")
	// --daemon is this process BEING the host rather than talking to one. It is
	// machinery of the machinery: nothing types it, [enginehost.Spawn] does.
	daemon := flags.Bool("daemon", false, "hold this workspace's conversations and answer surfaces on a socket")
	// --no-host is the escape hatch, and it exists because a fallback nobody can
	// ask for is a fallback nobody can use when the host is the thing that is
	// wrong. It serves the conversation on this pipe and never dials a socket.
	alone := flags.Bool("no-host", false, "serve this conversation on the pipe instead of attaching to a session host")
	// --stop is the one flag here a PERSON types, and it exists because the
	// refusal below sends them to it: something older is holding this
	// workspace and has to be let go of before a current build can hold it.
	stop := flags.Bool("stop", false, "stop whatever is holding this workspace's conversations on this machine")
	// --stop-all IS THE ONE A PERSON REACHES FOR WHEN THEY DO NOT KNOW WHICH
	// WORKSPACE IS THE PROBLEM, and that is the ordinary case: the refusal names
	// a machine, a person has run codeaf in six folders this month, and finding
	// the one that will not let go means reading a directory of hashes. It is
	// the same stand-down as --stop, asked of every workspace this machine has a
	// host directory for, one at a time and named as it goes.
	stopAll := flags.Bool("stop-all", false, "stop every engine this machine is holding, in every workspace")
	// --status IS THE QUESTION BEFORE THE STOP. On 2026-09-23 a two-day-old
	// engine from another binary held a workspace, a fresh `--daemon` exited
	// without a word, and the only way to see which process was answering was
	// `ps`. This asks the socket instead and prints what is there.
	status := flags.Bool("status", false, "say which engine is holding this workspace's conversations on this machine: pid, binary, build, windows")
	statusAll := flags.Bool("status-all", false, "say which engine is holding each workspace on this machine")
	if err := parseCommandFlags(flags, args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		// --daemon is deliberately not named here. It is how a host is started
		// and nothing a person accomplishes by typing it, so the usage line
		// offers the flags somebody might mean and stays quiet about the one
		// they would only ever mean by accident.
		return fmt.Errorf("usage: codeaf engine [--workspace path] [--session path] [--no-host] [--status] [--status-all] [--stop] [--stop-all]")
	}

	// AN ENGINE CAN OPEN A TEAM CONVERSATION NOBODY HOLDS, so team traffic can
	// wake it (team_resume.go). Only the two roads below that serve sessions
	// ever use the door; the splice between them serves none.
	armTeamResume()
	// AND A CREW'S MANAGER CAN LINK WHAT ITS CREW MADE to the crew the app
	// lists (appteamlink.go).
	armEngineTeamLink()
	if *daemon {
		return runEngineHost(*workspace, *file)
	}
	if *statusAll {
		return runEngineStatusAll(os.Stdout)
	}
	if *status {
		return runEngineStatus(os.Stdout, *workspace)
	}
	if *stopAll {
		// THE TWO FLAGS ARE NOT COMBINED, they are ordered: --stop-all is a
		// superset of --stop, so a person who typed both meant the larger one
		// and being refused for saying it twice would be pedantry.
		return runEngineStopAll()
	}
	if *stop {
		return runEngineStop(*workspace)
	}
	hostedPrepareGit()
	if !*alone {
		conn, err := attachEngineHost(*workspace)
		if err == nil {
			// From here this process reads and writes nothing but bytes: the
			// handshake, the frames and every decision in them are between the
			// surface and the engine on the other side of that socket.
			return enginehost.Splice(os.Stdin, os.Stdout, conn)
		}
		var stale *staleHost
		if errors.As(err, &stale) {
			// THE ONE FAILURE ON THIS ROAD THAT IS NOT ANSWERED WITH THE PIPE,
			// and the reason is the session file. Something older is holding
			// this workspace's conversation, which means it is holding the
			// journal's lock; an engine that fell back to the pipe here would
			// try to open the same file, fail on that lock, and say so in a
			// sentence about a path — burying the one fact the person needs.
			// So the truth goes down the wire instead.
			return quietRefusal(remote.Refuse(os.Stdout, stale.reason))
		}
	}
	stopStorage := syncsetup.StartStorageRefresh(context.Background(), home.Dir())
	defer stopStorage()
	defer syncsetup.StartLiveTransfer(context.Background(), home.Dir())()
	err := remote.Serve(os.Stdin, os.Stdout, remote.Options{
		SyncService: chatSyncService(),
		Boot: func(hello remote.Hello) (*remote.Engine, error) {
			return bootEngine(hello, *workspace, *file)
		},
	})
	// THE USAGE WRITER A REMOTE TURN STARTED HAS AN OWNER ON THIS PATH TOO: the
	// fallback served the conversation on this pipe, and the ledger writer it
	// started belongs to this process exactly as the local launch belongs to
	// its own. The close is the same door [v3Process.closeAll] uses; it drains
	// the queue before joining, so the last row is on disk as well.
	session.CloseUsage()
	closeEngineProcess()
	return quietRefusal(err)
}

// quietRefusal is the door's half of [remote.Refusal]: a handshake this engine
// turned away has already had its reason written down the wire, and OVER SSH
// THIS PROCESS'S STDERR IS THE PERSON'S TERMINAL — the same terminal the
// surface is about to draw that reason on. Printing it here as well is how one
// refusal became two identical `error:` lines on `codeaf chat --host
// devbox:/nowhere`. The exit code stays 1, because the engine did fail.
func quietRefusal(err error) error {
	var refusal *remote.Refusal
	if errors.As(err, &refusal) {
		return exitStatus(1)
	}
	return err
}

// staleHost is an older codeaf still holding this workspace, and it is the ONE
// reason `codeaf engine` refuses instead of falling back to the pipe. The
// sentence has already been written for a person to read; the caller's whole
// job is to put it on the wire.
type staleHost struct{ reason string }

func (s *staleHost) Error() string { return s.reason }

// attachEngineHost is step one: a connection to this workspace's host, starting
// one if nothing answers — and, before any of that, a question about which
// build is already there.
//
// THE WORKSPACE IS RESOLVED BEFORE THE HELLO IS READ, and it can be, because
// the surface puts it on the ssh command line as well as in the frame
// (chatv3_host.go's dialEngine) — which was already true and is what makes
// routing to a per-workspace socket possible at all without parsing a single
// frame here. A hand-run `codeaf engine` with no --workspace resolves to the
// home directory, which is exactly what its hello would have meant.
//
// ── THE THREE THINGS THE QUESTION CAN FIND ──────────────────────────────────
//
// A host of THIS build is spliced onto, which is the ordinary answer and the
// only one that costs anything at all — one extra connection, on a unix socket,
// asking one question.
//
// A host of ANOTHER build is asked to go, and goes if it is holding nothing.
// The conversation it was holding is closed properly on the way out, its
// journal flushed, and the next line of this function starts a fresh host from
// the binary that is on disk now — so a rebuild simply works on the next
// connection instead of trapping somebody.
//
// A host that will not go, or one so old it cannot be asked, is REFUSED with a
// sentence naming the machine and the way out. Nothing here signals a process
// it could not ask, and nothing here decides on somebody else's behalf that
// their turn is over.
//
// EVERY OTHER FAILURE ON THIS PATH IS ANSWERED BY THE CALLER WITH THE PIPE, and
// none of them is worth a sentence: a machine with no host is not a machine
// with a problem.
func attachEngineHost(workspaceFlag string) (net.Conn, error) {
	workspace, err := engineWorkspace(workspaceFlag)
	if err != nil {
		return nil, err
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if _, err := clearStaleEngineHost(workspace); err != nil {
		return nil, err
	}
	return enginehost.Attach(workspace, func() error {
		return enginehost.Spawn(workspace, self, "engine", "--daemon", "--workspace", workspace)
	})
}

// engineBuild is one build as the takeover rule measures it: which source it
// is, when it was built, and which file it runs from.
type engineBuild struct {
	// Build is [buildinfo.Identity]: two builds of one clean source answer
	// the same word.
	Build string
	// BuiltAt puts two builds in ORDER ([enginehost.BuildMoment]). Identity
	// cannot: it says two builds differ and never which came first.
	BuiltAt time.Time
	// Binary is the file this process runs from, "" when the platform will
	// not say.
	Binary string
	// Cells is the cells mode this process runs in. A host answers with its
	// own, and the door settles the two ([settleCellsMode]).
	Cells bool
}

// thisEngineBuild is the build that is running, measured the way a host
// measures itself when it answers the question.
func thisEngineBuild() engineBuild {
	return engineBuild{
		Build:   buildinfo.Identity(),
		BuiltAt: enginehost.BuildMoment(),
		Binary:  enginehost.ThisBinary(),
		Cells:   cell.Available(),
	}
}

// clearStaleEngineHost asks on behalf of the build that is running, which is the
// only caller there has ever been. The yardstick is a parameter one layer down
// because a test needs two builds of one source and a test binary is linked once.
func clearStaleEngineHost(workspace string) (string, error) {
	return clearStaleEngineHostAs(workspace, thisEngineBuild())
}

// clearStaleEngineHostAs is the question and what is done with the answer. A nil
// error means "go ahead and attach"; what was holding the workspace was this
// build, a newer one, or an older one that let go — and then the string is the
// one line saying so.
//
// AN OLDER ENGINE HOLDS ONTO ITS WORK AND LETS GO WHEN IT IS QUIET. A turn
// running, a question waiting, a task handed off, a window attached: all of it
// is somebody's work, and a newer binary connecting is no reason to end it. So
// an older engine holding anything is JOINED, and asked with
// [enginehost.StandDownWhenIdle] to retire at its first quiet moment. One
// holding nothing is RETIRED — through the host's own admission check
// ([enginehost.Retire] with no Anyway), never a signal, which is what makes the
// decision atomic with admitting a conversation. A host on another wire cannot
// be joined, so it is refused in words while it is busy and retired when it is
// not; one too old to answer at all cannot say whether it is holding work, so it
// is refused too rather than signalled. The explicit `codeaf engine --stop` is
// the only force left, and it is a person's own.
//
// WHAT MAKES TWO BUILDS THE SAME ONE IS THE SOURCE AND THE FILE. A host of this
// source running from this file (or one that does not say which file) is this
// build's engine, whatever minute the two were linked in (#730). It is joined
// unless an environment change can retire it without ending anybody's work.
//
// WHICH IS OLDER IS THE BUILD MOMENT AND NOTHING ELSE, and a tie is never a
// replacement, so two windows on two builds agree and the slot cannot go back
// and forth. A NEWER ENGINE IS JOINED when it speaks this build's wire and
// handed to its executable when it does not. If that file cannot be used,
// the older half of the pair is this binary, and the sentence names its update.
func clearStaleEngineHostAs(workspace string, me engineBuild) (string, error) {
	held, err := enginehost.Inspect(workspace)
	if err != nil {
		// Nothing answered at all: no host, or one that has stopped reading.
		// Both are the ordinary road — Attach starts one.
		return "", nil
	}
	host := held.Self
	// A relay choice governs every session the host serves. Joining busy work
	// with the old choice would ignore this terminal's off switch or address.
	if held.Answered && host.Version == remote.Version && enginehost.SyncDiffers(workspace) {
		if err := enginehost.Retire(workspace, false); err != nil {
			if errors.Is(err, enginehost.ErrHostBusy) {
				return "", &staleHost{reason: differentEngineEnvironmentSentence(hostWorkspace(host, workspace))}
			}
			return "", err
		}
		return "the engine restarted to pick up this terminal's sync setting", nil
	}
	if held.Answered && sameEngineBuild(host, me) {
		if !enginehost.EnvironmentDiffers(workspace) {
			return settleCellsMode(workspace, host, me)
		}
		// THE HOST DECIDES WHETHER IT CAN GO. Never send Anyway for an
		// environment change: a window, turn, question or background work must
		// keep its process, but a disconnected window's watch grace need not.
		if err := enginehost.RetireForEnvironment(workspace); err != nil {
			return differentEngineEnvironmentSentence(hostWorkspace(host, workspace)), nil
		}
		return "the engine restarted to pick up this terminal's environment", nil
	}
	if held.Answered && !host.BuiltAt.Before(me.BuiltAt) {
		// A NEWER BUILD (or a tie) IS NOT REPLACED FROM HERE. Same wire: join it.
		if host.Version == remote.Version {
			return settleCellsMode(workspace, host, me)
		}
		if _, handedOff := env.Lookup(engineHandoffEnv); !handedOff && host.BuiltAt.After(me.BuiltAt) {
			if info, err := os.Stat(host.Binary); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
				environment := append(os.Environ(), engineHandoffEnv+"=1")
				if err := execEngineHolder(host.Binary, os.Args, environment); err != nil {
					return "", &staleHost{reason: newerEngineHolderSentence(host, workspace) + " (" + err.Error() + ")"}
				}
			}
		}
		return "", &staleHost{reason: newerEngineHolderSentence(host, workspace)}
	}
	// Too old to answer at all: it cannot say whether it is holding work, so
	// nothing here may decide for it. Words, and the explicit stop.
	if !held.Answered {
		return "", &staleHost{reason: unknownOlderEngineHostSentence(hostWorkspace(host, workspace))}
	}
	if host.Version != remote.Version {
		return olderEngineOnAnotherWire(workspace, held)
	}
	return olderEngineOnThisWire(workspace, held)
}

const engineHandoffEnv = "CODEAF_ENGINE_HANDOFF"

func newerEngineHolderSentence(host remote.HostSelf, workspace string) string {
	return newerEngineHostSentence(hostWorkspace(host, workspace)) + "; the holder's executable " + shellQuote(host.Binary) + " is unavailable or cannot be used"
}

// olderEngineOnThisWire is an older engine that speaks this build's protocol:
// the ordinary road. Busy means joined, idle means asked to go.
func olderEngineOnThisWire(workspace string, held enginehost.Holder) (string, error) {
	host := held.Self
	if host.Busy {
		return waitingEngineHostNote(workspace, held), nil
	}
	err := enginehost.Retire(workspace, false)
	switch {
	case err == nil:
		return replacedEngineHostSentence(held), nil
	case nothingHolds(workspace):
		// It went on its own between the question and the ask: the caller's
		// attach starts a host from this build.
		return "", nil
	case errors.Is(err, enginehost.ErrHostBusy):
		// The host decided, and its answer is the one that counts: something
		// arrived between the two questions, so this build joins it rather than
		// ending the conversation that arrived.
		return waitingEngineHostNote(workspace, held), nil
	default:
		return "", &staleHost{reason: staleEngineHostSentence(false, hostWorkspace(host, workspace))}
	}
}

// waitingEngineHostNote tells the host a newer build is waiting for the slot and
// writes the one line the surface shows. The line is chosen by the host's own
// answer: a host too old to have heard of the note steps aside only when asked,
// and the sentence says that instead of promising a quiet moment it cannot take.
func waitingEngineHostNote(workspace string, held enginehost.Holder) string {
	self, err := enginehost.StandDownWhenIdle(workspace)
	return busyEngineHostSentence(hostWorkspace(held.Self, workspace), err == nil && self.StandDownWhenIdle)
}

// olderEngineOnAnotherWire is an older engine this build cannot speak to: it
// cannot be joined, so while it holds anything the honest answer is a sentence
// and the explicit stop, and when it holds nothing it is asked to go exactly as
// the same-wire one is. Nothing on this road signals anything.
func olderEngineOnAnotherWire(workspace string, held enginehost.Holder) (string, error) {
	host := held.Self
	if host.Busy {
		return "", &staleHost{reason: otherProtocolEngineHostSentence(hostWorkspace(host, workspace))}
	}
	err := enginehost.Retire(workspace, false)
	switch {
	case err == nil:
		return replacedEngineHostSentence(held), nil
	case nothingHolds(workspace):
		return "", nil
	default:
		return "", &staleHost{reason: otherProtocolEngineHostSentence(hostWorkspace(host, workspace))}
	}
}

// nothingHolds reports that no host is answering this workspace any more, which
// is what a host that retired on its own leaves behind.
func nothingHolds(workspace string) bool {
	_, err := enginehost.Inspect(workspace)
	return errors.Is(err, enginehost.ErrNothingHolding)
}

// differentEngineEnvironmentSentence names the host's workspace so the command
// stops the folder actually holding the old environment, including from Home.
// It offers --no-host first: that opens this window with this terminal's
// environment and never interrupts the other window (#2072).
func differentEngineEnvironmentSentence(workspace string) string {
	stop := engineStopWords(workspace)
	return "the background engine for this folder started with a different environment than this terminal and is still in use — codeaf chat --no-host opens this window on its own and leaves the other one running; or, after work finishes, close every window for this workspace and reopen. To stop now (interrupts active turns and tasks), run " + stop
}

// settleCellsMode checks the capability of an already-running host before
// a new window relies on it. An idle older host can retire; a busy host keeps
// its work until the person finishes it or explicitly stops that workspace.
func settleCellsMode(workspace string, host remote.HostSelf, me engineBuild) (string, error) {
	if host.Cells == me.Cells {
		return "", nil
	}
	err := enginehost.Retire(workspace, false)
	if errors.Is(err, enginehost.ErrHostBusy) {
		return "", &staleHost{reason: cellsHostBusySentence(host.Cells, hostWorkspace(host, workspace))}
	}
	if err != nil {
		return "", err
	}
	return cellsRestartedSentence(me.Cells), nil
}

// cellsMode describes the capability an older host reported.
func cellsMode(on bool) string {
	if on {
		return "with moving chats"
	}
	return "without moving chats"
}

// cellsStatus describes actual support without suggesting a feature switch.
func cellsStatus(available bool) string {
	if available {
		return "available"
	}
	return "unavailable"
}

// cellsRestartedSentence is the line owed for replacing an idle host.
func cellsRestartedSentence(now bool) string {
	return fmt.Sprintf("restarted the idle engine because it ran %s; %s available now", cellsMode(!now), cellsCapability(now))
}

// cellsCapability names the capability after an idle host has been replaced.
func cellsCapability(available bool) string {
	if available {
		return "moving chats"
	}
	return "ordinary chats"
}

// cellsHostBusySentence is the refusal for a host in the other mode that is
// still holding work. It names the workspace in the command, for the reason
// [staleEngineHostSentence] gives.
func cellsHostBusySentence(hostCells bool, workspace string) string {
	stop := "codeaf engine --stop"
	if workspace = strings.TrimSpace(workspace); workspace != "" {
		stop += " --workspace " + workspace
	}
	return fmt.Sprintf("engine: the engine on %s runs %s and something is still going in it — let that finish, or run %s, then open again",
		machineOrThis(), cellsMode(hostCells), stop)
}

// machineOrThis is this machine's name, or "this machine" when it has none.
func machineOrThis() string {
	if name := strings.TrimSpace(remote.MachineName()); name != "" {
		return name
	}
	return "this machine"
}

// sameEngineBuild is the host being this build: the same wire, the same source,
// and — when the host names its file — the same file. A host that does not name
// its file is judged on the source alone, which is every host from before the
// field and exactly the rule #730 settled.
func sameEngineBuild(host remote.HostSelf, me engineBuild) bool {
	if host.Version != remote.Version || host.Build == "" || host.Build != me.Build {
		return false
	}
	if strings.TrimSpace(host.Binary) == "" || strings.TrimSpace(me.Binary) == "" {
		return true
	}
	return sameBinaryFile(host.Binary, me.Binary)
}

// sameBinaryFile is two paths naming one file: the same spelling after symlinks
// are followed, or the same file on disk.
func sameBinaryFile(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	if errA == nil && errB == nil && ra == rb {
		return true
	}
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

// staleEngineHostSentence is what the person reads when an older engine would
// not go, and it is written on the far machine because the far machine is the
// one with the problem.
//
// IT NAMES THE MACHINE AND NOT "THE OTHER END". This sentence is printed on a
// laptop by a surface that has three windows open onto three machines, and the
// old version of this refusal — "update the older one" — failed precisely by
// being unable to say WHICH half was old. The name is this machine's own
// hostname, the same one every window in a shared conversation is labelled with
// ([remote.MachineName]).
//
// IT NAMES THE WORKSPACE IN THE COMMAND. `codeaf engine --stop` with NO
// `--workspace` resolves to the HOME directory ([engineWorkspace]), never to the
// workspace being complained about — so a person reading this line inside a
// checkout, and typing it exactly as written, stopped their healthy home host
// and left the offending one running. [sessionHeldElsewhereSentence] in
// chatv3.go spells the flag for the same reason.
//
// The workspace comes from the host's OWN answer ([remote.HostSelf.Workspace]),
// not from what this process thinks it opened: the sentence is about the machine
// that will not let go, so the words a person types have to name what IT is
// holding. An answer that carries no workspace keeps the bare command rather
// than inventing a path.
func staleEngineHostSentence(busy bool, workspace string) string {
	name := remote.MachineName()
	if strings.TrimSpace(name) == "" {
		name = "that machine"
	}
	stop := engineStopWords(workspace)
	if busy {
		return fmt.Sprintf("engine: %s is still running an older %s — after work finishes, close every window for --workspace %s and reopen", name, programName(), shellQuote(workspace))
	}
	return fmt.Sprintf("engine: %s is still holding this conversation on an older %s — run %s on %s", name, programName(), stop, name)
}

// unknownOlderEngineHostSentence is what a person reads when the process holding
// their conversation is older than the version exchange itself: it refused the
// only question there is, so this build cannot tell whether it is mid-turn,
// holding a window or doing nothing at all.
//
// SO IT IS NOT ENDED. The one thing that still ends a build this old is a person
// saying stop — which [enginehost.Stop] reaches by signalling what it cannot
// ask, and which is the command the sentence names.
func unknownOlderEngineHostSentence(workspace string) string {
	name := remote.MachineName()
	if strings.TrimSpace(name) == "" {
		name = "that machine"
	}
	return fmt.Sprintf("engine: %s is holding this conversation on an older %s that cannot say what it is or what it is doing — after work finishes, close every window for --workspace %s and reopen", name, programName(), shellQuote(workspace))
}

// otherProtocolEngineHostSentence is the refusal for an older engine on a wire
// this build cannot speak to while it is holding something: there is nothing to
// join and nothing here will end it. It has to read well in a window of the
// newer build and in a terminal somebody just typed `codeaf` into, which is why
// it names both the work and the way out.
func otherProtocolEngineHostSentence(workspace string) string {
	name := remote.MachineName()
	if strings.TrimSpace(name) == "" {
		name = "that machine"
	}
	return fmt.Sprintf("engine: %s is holding this conversation on a %s that speaks a different protocol — after work finishes, close every window for --workspace %s and reopen", name, programName(), shellQuote(workspace))
}

// engineStopWords is the command a refusal tells a person to run: the explicit
// stop, naming and quoting the workspace so a folder with a space in it survives
// being copied out of a sentence and pasted into a shell.
func engineStopWords(workspace string) string {
	return engineStopWordsAs(enginehost.ThisBinary(), workspace)
}

func engineStopWordsAs(binary, workspace string) string {
	if strings.TrimSpace(binary) == "" {
		binary = "codeaf"
	}
	stop := shellQuote(binary) + " engine --stop"
	if workspace = strings.TrimSpace(workspace); workspace != "" {
		stop += " --workspace " + shellQuote(workspace)
	}
	return stop
}

// newerEngineHostSentence is the refusal the other way round: the engine holding
// this workspace is a NEWER codeaf on a wire this binary cannot speak, so the
// binary that is behind is this one. Nothing is stopped — the newer engine is
// the one that should be there.
func newerEngineHostSentence(workspace string) string {
	name := remote.MachineName()
	if strings.TrimSpace(name) == "" {
		name = "that machine"
	}
	return fmt.Sprintf("engine: %s is holding this conversation on a newer %s — run %s update on this machine", name, programName(), programName())
}

// hostWorkspace is what the host says it is holding, and what this process asked
// about when the host did not say. The host's own answer is preferred because
// the sentence is about the machine that will not let go — but a build old
// enough to leave the field empty must not cost a person the flag, and the
// workspace asked about is the same directory in every case that reaches here.
func hostWorkspace(host remote.HostSelf, asked string) string {
	if held := strings.TrimSpace(host.Workspace); held != "" {
		return held
	}
	return asked
}

// busyEngineHostSentence is the one line a window reads when it joined an engine
// one build behind that is holding something. It is the ordinary line of the
// takeover rule rather than a leftover: an older engine with work in flight is
// joined, not replaced, and the hosted surface quotes this voice for the same
// fact (internal/tui3's newsSilenceNote).
//
// THE PROMISE IS MADE ONLY WHERE IT IS KEPT. "Picks up this build once it goes
// quiet" is [enginehost.StandDownWhenIdle], and a host older than that field
// never heard of it: waits says whether the host acknowledged the request, and
// the other sentence says what actually gets a person onto this build.
func busyEngineHostSentence(workspace string, waits bool) string {
	name := remote.MachineName()
	if strings.TrimSpace(name) == "" {
		name = "this machine"
	}
	note := fmt.Sprintf("this window is using an older %s background engine on %s; restarting one window does not update it. Attached windows count as in use. After work finishes, close every window for this workspace and reopen", programName(), name)
	if waits {
		note += " — the engine will step aside when all windows and work are gone"
	}
	return note
}

// replacedEngineHostSentence is the ONE LINE a takeover owes: which engine was
// holding the workspace, and that this build holds it now. It names the process
// by pid, build and file, because "an older codeaf" is exactly the sentence that
// left a person reading `ps` on 2026-09-23.
func replacedEngineHostSentence(held enginehost.Holder) string {
	name := remote.MachineName()
	if strings.TrimSpace(name) == "" {
		name = "this machine"
	}
	return fmt.Sprintf("replaced the older engine on %s (%s) — this build holds the workspace now", name, holderClause(held))
}

// holderClause is one engine named the way every line about it names it: pid,
// build, file — each only when it is known.
func holderClause(held enginehost.Holder) string {
	var parts []string
	if held.Self.PID > 0 {
		parts = append(parts, fmt.Sprintf("pid %d", held.Self.PID))
	}
	if rev := strings.TrimSpace(held.Self.Revision); rev != "" {
		parts = append(parts, rev)
	} else if !held.Answered {
		parts = append(parts, "a build too old to say which")
	}
	if bin := strings.TrimSpace(held.Self.Binary); bin != "" {
		parts = append(parts, bin)
	}
	if len(parts) == 0 {
		return "an older build"
	}
	return strings.Join(parts, ", ")
}

// runEngineStatus is `codeaf engine --status`: which engine holds this
// workspace, in one screen, or "none".
//
// IT TALKS TO A PERSON, like --stop, which is why it prints. It asks the socket
// and nothing else — no stand-down rides the question — so it is safe to type at
// any moment, including in the middle of somebody's turn.
func runEngineStatus(out io.Writer, workspaceFlag string) error {
	workspace, err := engineWorkspace(workspaceFlag)
	if err != nil {
		return err
	}
	held, err := enginehost.Inspect(workspace)
	if errors.Is(err, enginehost.ErrNothingHolding) {
		fmt.Fprintf(out, "no engine is holding %s on this machine\n", workspace)
		return nil
	}
	if err != nil {
		return err
	}
	writeEngineStatus(out, workspace, held, thisEngineBuild(), time.Now())
	return nil
}

// runEngineStatusAll is --status for every workspace this machine has a host
// directory for, found by the directories and their sockets and never by
// matching process names.
func runEngineStatusAll(out io.Writer) error {
	places, err := enginehost.Held()
	if err != nil {
		return err
	}
	me, now := thisEngineBuild(), time.Now()
	shown := 0
	for _, workspace := range places {
		held, err := enginehost.Inspect(workspace)
		if err != nil {
			continue
		}
		if shown > 0 {
			fmt.Fprintln(out)
		}
		writeEngineStatus(out, workspace, held, me, now)
		shown++
	}
	if shown == 0 {
		fmt.Fprintln(out, "no engine is holding any workspace on this machine")
	}
	return nil
}

// writeEngineStatus is one engine's lines. THE FIRST LINE IS THE ANSWER and the
// rest are the facts behind it, each left off when the engine did not say it
// (the emptiness law): a build too old to answer is named by its pid and file
// alone.
func writeEngineStatus(out io.Writer, workspace string, held enginehost.Holder, me engineBuild, now time.Time) {
	host := held.Self
	verdict := "this build"
	switch {
	case !held.Answered:
		verdict = "an older build — its activity is unknown; a new window will not replace it"
	case sameEngineBuild(host, me):
	case host.BuiltAt.Before(me.BuiltAt):
		if host.Busy && host.Version != remote.Version {
			verdict = "an older incompatible build — still in use; a new window cannot join it"
		} else if host.Busy {
			verdict = "an older build — still in use; a new window keeps using it"
		} else {
			verdict = "an older build — idle; the next launch replaces it"
		}
	default:
		verdict = "a newer build than this binary"
	}
	fmt.Fprintf(out, "%s is held by an engine: %s\n", workspace, verdict)
	if host.PID > 0 {
		fmt.Fprintf(out, "  pid        %d\n", host.PID)
	}
	if bin := strings.TrimSpace(host.Binary); bin != "" {
		fmt.Fprintf(out, "  binary     %s\n", bin)
	}
	if rev := strings.TrimSpace(host.Revision); rev != "" {
		fmt.Fprintf(out, "  build      %s\n", rev)
	}
	if !host.Started.IsZero() {
		fmt.Fprintf(out, "  started    %s (%s ago)\n", host.Started.Local().Format("2006-01-02 15:04"), roughAge(now.Sub(host.Started)))
	}
	if held.Answered {
		fmt.Fprintf(out, "  chat moves %s\n", cellsStatus(host.Cells))
		fmt.Fprintf(out, "  windows    %d attached · %s open\n", host.Surfaces, countWord(host.Conversations, "conversation", "conversations"))
		if host.Busy {
			fmt.Fprintln(out, "  in use     yes — an attached window, turn, task or question keeps it running")
		} else if host.Conversations > 0 {
			fmt.Fprintf(out, "  holding    idle chats keep their lock for %s after the last window closes, then the engine lets go\n", roughAge(enginehost.SessionIdleAfter()))
		}
	}
	if enginehost.EnvironmentDiffers(workspace) {
		fmt.Fprintln(out, "  environment differs from this terminal's")
	}
	fmt.Fprintf(out, "  stop it    %s (interrupts active turns and tasks)\n", engineStopWords(workspace))
	if !held.Answered {
		fmt.Fprintln(out, "  update     activity is unknown; when ready, explicitly stop this workspace engine and reconnect with this build")
	} else if !sameEngineBuild(host, me) && host.BuiltAt.Before(me.BuiltAt) && host.Busy {
		fmt.Fprintln(out, "  update     after work finishes, close every window for this workspace and reopen with this build; restarting one window is insufficient")
	}
}

// roughAge is a duration the way a person reads one on a status line.
func roughAge(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "under a minute"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d/time.Hour), int(d%time.Hour/time.Minute))
	default:
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	}
}

// runEngineStop is `codeaf engine --stop`: whatever is holding this workspace
// on this machine, let go of — and named, so the person knows WHICH process that
// was.
//
// IT TALKS TO A PERSON, WHICH IS WHY IT IS ONE OF THE DOORS IN THIS FILE THAT
// PRINTS. Every other shape of `codeaf engine` owns stdout as the protocol and
// a stray line there is a frame the surface cannot parse; this one is nobody's
// engine, it is somebody typing on the machine itself and waiting to be told
// what happened.
func runEngineStop(workspaceFlag string) error {
	workspace, err := engineWorkspace(workspaceFlag)
	if err != nil {
		return err
	}
	held, inspectErr := enginehost.Inspect(workspace)
	stopped, err := enginehost.Stop(workspace)
	if err != nil {
		return err
	}
	if !stopped {
		fmt.Printf("nothing is holding %s here\n", workspace)
		return nil
	}
	if inspectErr == nil {
		fmt.Printf("stopped the engine holding %s (%s) — the next connection starts fresh from this build\n", workspace, holderClause(held))
		return nil
	}
	fmt.Printf("stopped holding %s — the next connection starts fresh from this build\n", workspace)
	return nil
}

// runEngineStopAll is `codeaf engine --stop-all`: every engine this machine is
// holding, in every workspace, let go of.
//
// IT EXISTS BECAUSE THE REMEDY USED TO REQUIRE KNOWING THE ANSWER. A stale host
// announces itself by refusing a launch, and the fix is `--stop --workspace
// <path>` — but the person reading that has run codeaf in six folders and the
// state root names them by hash. On 2026-09-12 a host on an older wire held one
// checkout for twenty-two hours and eight rebuilds, and clearing it took reading
// a directory of hashes to find which one it was. This is that reading, done by
// the program: the host directories and their sockets, never a process name.
//
// EVERY WORKSPACE IS NAMED AS IT GOES, with the process that was holding it, and
// one that refuses does not stop the sweep: the whole point is the workspace you
// did not know about, so a failure on the third of five must not hide the
// fourth. The refusals are collected and reported together at the end, and the
// exit code says whether any of them happened.
//
// A DIRECTORY WHOSE HOST HAS GONE IS NOT A FAILURE. [enginehost.Stop] answers
// false for a socket nobody is listening on, which is the ordinary state of
// every workspace anybody has ever opened and closed, so those are counted and
// summarised rather than printed one by one — a sweep that listed thirteen
// "nothing there" lines would bury the one line that mattered.
func runEngineStopAll() error {
	held, err := enginehost.Held()
	if err != nil {
		return err
	}
	if len(held) == 0 {
		fmt.Println("nothing is holding any workspace here")
		return nil
	}
	var stopped, quiet int
	var refused []string
	for _, workspace := range held {
		holder, inspectErr := enginehost.Inspect(workspace)
		went, err := enginehost.Stop(workspace)
		switch {
		case err != nil:
			refused = append(refused, fmt.Sprintf("%s: %v", workspace, err))
		case went:
			stopped++
			if inspectErr == nil {
				fmt.Printf("stopped holding %s (%s)\n", workspace, holderClause(holder))
			} else {
				fmt.Printf("stopped holding %s\n", workspace)
			}
		default:
			quiet++
		}
	}
	if stopped == 0 && len(refused) == 0 {
		fmt.Printf("nothing is holding any of the %s here\n", placesWord(quiet))
		return nil
	}
	if quiet > 0 {
		fmt.Printf("%s had nothing holding them\n", placesWord(quiet))
	}
	if len(refused) > 0 {
		return fmt.Errorf("could not stop %s:\n  %s", placesWord(len(refused)), strings.Join(refused, "\n  "))
	}
	fmt.Println("the next connection in any of them starts fresh from this build")
	return nil
}

// placesWord counts workspaces the way a sentence does, because "1 workspaces"
// is the kind of line that makes a person doubt the number beside it.
func placesWord(n int) string {
	if n == 1 {
		return "1 workspace"
	}
	return fmt.Sprintf("%d workspaces", n)
}

// runEngineHost is this process being the host: it moves into the workspace
// once, the way every engine does, and then holds that workspace's
// conversations until the idle policy retires it.
//
// A HOST THAT FINDS ANOTHER HOST EXITS WITHOUT A WORD. That is not a failure —
// the machine is in exactly the state that was asked for — and this process was
// started by another one that is about to dial the socket either way.
func runEngineHost(workspaceFlag, sessionFlag string) error {
	// THE SUPERVISOR'S IDLE WINDOW, applied once before this process holds
	// anything, and only here: the host is the one process the idle policy
	// belongs to, so no other command reads the variable.
	if idle, ok := hostedEngineIdle(); ok {
		enginehost.ApplyIdleOverride(idle)
	}
	stopStorage := syncsetup.StartStorageRefresh(context.Background(), home.Dir())
	defer stopStorage()
	// THE HOST OUTLIVES THE WINDOWS THAT STARTED ITS CHATS, so it is the process
	// that goes on answering for the chats this computer shared live after the
	// terminal that opened them has quit.
	defer syncsetup.StartLiveTransfer(context.Background(), home.Dir())()
	workspace, err := engineWorkspace(workspaceFlag)
	if err != nil {
		return err
	}
	// THE SLOT IS SETTLED BEFORE THIS PROCESS BECOMES THE HOST, so an older
	// engine is either joined (holding work) or asked to go (holding nothing)
	// and this door starts a host of this build rather than exiting into a
	// lock it cannot take ([clearStaleEngineHostAs]). Stderr is the person's
	// terminal when they typed this and the host's log when a window spawned
	// it, so the one line belongs in either.
	note, err := clearStaleEngineHost(workspace)
	if err != nil {
		return err
	}
	if note != "" {
		fmt.Fprintln(os.Stderr, "codeaf engine: "+note)
	}
	if err := os.Chdir(workspace); err != nil {
		return fmt.Errorf("open %s: %w", workspace, err)
	}
	err = enginehost.Run(workspace, enginehost.Options{
		HomeRemoved: func() { os.Exit(0) },
		Cells:       cell.Available(),
		Boot: func(hello remote.Hello) (*remote.Engine, error) {
			return bootEngine(hello, workspace, sessionFlag)
		}, // usage writer owner: see CloseUsage after the host returns
		// WHICH CONVERSATION A HELLO WANTS is the session file it named, and
		// naming none is this workspace's latest-or-new — the same meaning
		// --session has everywhere else. So two surfaces that both say nothing
		// are asking for the same conversation, which is the whole of "sit down
		// somewhere else and be in it".
		Key: func(hello remote.Hello) string {
			return engineHelloKey(hello, workspace, sessionFlag)
		},
	})
	// THE HOST IS GOING AWAY: stop and join the ledger writer a remote turn
	// started, the same door [v3Process.closeAll] uses. CloseUsage drains the
	// queue before joining, so the last row is on disk before this returns.
	// (The refusal path above never booted a conversation, so its registry is
	// empty and this close is a no-op there. It is one owner door, not two.)
	session.CloseUsage()
	closeEngineProcess()
	// AND THE FACTORY THIS HOST WORKED FOR AND SERVED (factory_run.go).
	stopFactoryHere()
	if errors.Is(err, enginehost.ErrHostRunning) {
		// The slot is held by this build (or a newer one, or one that arrived
		// in the instant since the question above): the machine is in the
		// state that was asked for. A person who typed this is told which
		// process that is; a spawned host's line lands in the host log.
		if held, askErr := enginehost.Inspect(workspace); askErr == nil {
			fmt.Fprintf(os.Stderr, "codeaf engine: %s is already held by an engine (%s)\n", workspace, holderClause(held))
		}
		return nil
	}
	return err
}

// engineHelloKey is which conversation a hello is asking for, spelled as a
// TRANSCRIPT PATH and never as the empty string.
//
// A HELLO THAT NAMES NO SESSION IS RESOLVED HERE, THE SAME WAY THE BOOT WOULD
// RESOLVE IT, and that is the whole of what this function is for. It used to
// answer "" for such a hello and the host filed the conversation under that
// empty name — which worked exactly as long as the "" slot held the workspace's
// latest. The moment that conversation ended (it moved to another window, /new
// left it behind, it was closed) while the host went on holding a DIFFERENT one,
// the next plain launch found nothing under "", booted, and [bootEngine]
// resolved the very journal this host already holds the flock on. The host then
// refused its own conversation with "this conversation is open in another
// window", about itself.
//
// So the key is the answer [v3LatestTranscript] gives — one shared reading of
// the resume order, taken without touching the disk — and the host's lookup
// finds the conversation it is already holding before it boots anything.
//
// A NAMED SESSION IS SPELLED THE WAY THE BOOT WILL SPELL IT, through the same
// [engineSessionPath] every other door reads a --session with, so two surfaces
// that named one file two ways ("~/x", "/workspace/x") are asking for one
// conversation rather than two.
func engineHelloKey(hello remote.Hello, workspaceFlag, sessionFlag string) string {
	if named := firstEngineWord(hello.Session, sessionFlag); named != "" {
		path, err := engineSessionPath(named)
		if err != nil {
			return named
		}
		return path
	}
	// The hello's own workspace wins over the flag exactly as it does in
	// [bootEngine]: the two must resolve the same directory or they would be
	// answering about two different projects.
	workspace, err := engineWorkspace(firstEngineWord(hello.Workspace, workspaceFlag))
	if err != nil {
		return ""
	}
	return v3LatestTranscript(workspace)
}

// bootEngine opens the conversation the hello asked for.
//
// THE HELLO WINS over the flags when it names anything, and the flags are what a
// person running this by hand can say. Both exist because both are true: the
// surface puts the workspace on the ssh command line so the engine starts in the
// right place even if the handshake never happens, and it puts it in the hello
// because the hello is the frame that gets an answer.
func bootEngine(hello remote.Hello, workspaceFlag, sessionFlag string) (*remote.Engine, error) {
	workspace, err := engineWorkspace(firstEngineWord(hello.Workspace, workspaceFlag))
	if err != nil {
		return nil, err
	}
	// The engine moves INTO the workspace before it assembles anything, so that
	// every tool the session runs — a bash command, a relative path in an edit —
	// happens where the work is. A session config carries the directory too, and
	// this is the other half of the same statement: the process's own idea of
	// where it is has to agree with it.
	if err := os.Chdir(workspace); err != nil {
		return nil, fmt.Errorf("open %s: %w", workspace, err)
	}
	return assembleEngine(hello, workspace, sessionFlag, "", nil)
}

// assembleEngine is [bootEngine] after the chdir: the conversation built for a
// hello in a workspace that is already resolved. `codeaf app` calls it directly
// because it holds conversations in several workspaces in one process and so
// cannot move the process into any one of them; it names the launch directory a
// new conversation records, which is otherwise the process's own.
func assembleEngine(hello remote.Hello, workspace, sessionFlag, launchDir string, siblingNames func() []string) (*remote.Engine, error) {
	// ONE PROCESS, ONE WORKSPACE — and, when this process is a host, SEVERAL
	// CONVERSATIONS IN IT. The process half of a launch is opened once and
	// shared ([openEngineProcess]): the profile, the model catalog, the harness
	// registry and the recall store are properties of the machine and the
	// directory, not of the conversation, and opening a second set of them
	// would be the second assembly this tree keeps refusing. The chdir above is
	// still the only chdir in the tree (chatv3_process.go), which is exactly
	// why a host holds one workspace and not two.
	proc, err := openEngineProcess()
	if err != nil {
		return nil, err
	}
	// EVERY HELLO GETS THE PROFILE AS IT STANDS NOW. The daemon outlives the
	// surface that may have connected a model service, so its process snapshot
	// is not evidence that the rows on disk have stood still.
	proc.refreshModelSources()
	// THE MODEL IS BUILT INTO THE SESSION AND NOT SET ON IT A MOMENT LATER,
	// which is the whole of what carrying it in the hello bought. The surface
	// used to open the conversation and then switch it (chatv3_host.go's old
	// applyHostChoices), and every turn a person could type rode the model they
	// asked for — but the session file's first line named the model the session
	// was BORN on, which was the wrong one. Nobody on the screen could see the
	// difference. The journal could, and the journal is the record.
	// The hello's launch shape lands the same way, and for the same reason: the
	// approval floor, the compaction posture and the one-model settlement are
	// built INTO the session rather than switched on after it has opened
	// ([engineLaunchOptions] holds the mapping).
	launchOptions := engineLaunchOptions(hello, workspace, sessionFlag)
	launchOptions.LaunchDir = launchDir
	launch, err := openV3Launch(proc, launchOptions)
	if err != nil {
		return nil, err
	}
	// There IS a surface answering the consent cards; it is simply on another
	// machine. This is the same line `codeaf chat` sets and for the same reason,
	// and it is the one fact the shared assembly cannot know for itself.
	cfg := launch.Config
	cfg.AskConsent = !hello.Headless
	cfg.HostedPhoneDir = env.Get("CODEAF_HOSTED_PHONE_DIR")
	// A HEADLESS HELLO IS --once THROUGH A HOST, and is fenced as --once is
	// (fence.go). A later hello that is not headless cannot join it: the
	// server refuses a mismatch (internal/remote's server.go).
	//
	// AND A HOSTED ENGINE FENCES EVERY HELLO, headless or not, and makes the
	// fence a requirement ([hostedFence]): its supervisor says so in the
	// environment, and a person at the far keyboard still answers consent cards
	// (the AskConsent line above is untouched). With the variable unset this is
	// the block it always was.
	if fenced, required := engineFencePlan(hello.Headless, hostedFenceRequired()); fenced {
		var fence *executor.Fence
		var err error
		if required {
			fence, err = hostedFence(launch.Workspace, launch.Settings.ProfileDir)
		} else {
			fence, err = unattendedFence(launch.Workspace, launch.Settings.ProfileDir)
		}
		if err != nil {
			return nil, err
		}
		cfg.Fence = fence
	}
	// The app's one supervisor of kept-running processes, when this process
	// is the app's (appservices.go); every other engine has none.
	cfg.Services = appServiceDoor.Load()
	// AND THE FACTORY FLOOR, ONLY FOR A WINDOW ON THIS MACHINE WITH A FACTORY
	// SET UP ON IT. `factory_add` holds its call open for a person's yes and
	// writes into this machine's floor, and the person's own page reads that
	// same folder; both halves are true only for the local dial, which is the
	// one caller that fills the launch shape and marks it interactive
	// ([engineFactoryHere]). A window over --host or --at sends no shape and a
	// --once probe sends one that is not interactive, and both leave the door
	// nil, so the verb is absent rather than writing to a floor nobody there
	// can see. A machine that has never set a factory up ([factoryConfigured])
	// is the same case: A CAPABILITY THAT CANNOT WORK IS ABSENT, so its belt,
	// its prompt and its processes are exactly what they were before the
	// factory existed. Conversations this engine opens later for the same
	// window inherit the doors from cfg ([remote.Engine.Fresh] and Open below
	// both start from it).
	var floorStore *factorystore.Store
	if engineFactoryHere(hello) && factoryConfigured() {
		// The first floor read must inherit this hello's pin before opening
		// the store starts triage, just as the window publishes its launch.
		setFactoryProcess(func() { factoryProcess.parent = cfg })
		floorStore = engineFactory(proc.ProfileDir)
		cfg.Factory = factoryDoor(floorStore)
		cfg.Recipe = recipeDoor(floorStore, workspace)
		cfg.FactoryItem = itemDoor(floorStore, workspace)
		// And `factory_run`'s, the manager's pen, on the same law.
		cfg.FactoryRun = runDoor(floorStore, workspace, proc.ProfileDir)
		// And the door a job's own conversation spends from the job's
		// budget through (factory_chatspend.go): every conversation opened
		// from this config asks it once whether it is a job's chat.
		cfg.JobChat = jobChatDoorOf(floorStore)
		// AND THE FLOOR'S WORKER LOOP, which on the ordinary launch is this
		// process's: it outlives the window, so a job keeps running when the
		// terminal closes (factory_run.go). Every stage conversation is opened
		// from this hello's config.
		startFactoryWorker(floorStore, workspace, proc.ProfileDir, cfg)
	}

	// A HELLO THAT ASKED FOR A CONVERSATION OF ITS OWN GETS A SIBLING FOLDER,
	// through the very pair [remote.Engine.Fresh] below is written from
	// ([v3NextSession] then [v3PointAt]). The launch above resolved this
	// workspace's LATEST conversation, which is the right answer for every other
	// hello and the wrong one for this: a window opening a second chat beside the
	// one it already has must not be handed the one it already has
	// ([remote.Hello.New] holds the whole of why the two intentions are two
	// flags).
	if hello.New {
		from := launchDir
		if strings.TrimSpace(from) == "" {
			from = v3LaunchDir()
		}
		place, err := v3NextSessionFrom(cfg.Place, workspace, from)
		if err != nil {
			return nil, err
		}
		if cfg, err = v3PointAt(cfg, place); err != nil {
			return nil, err
		}
	}
	// `factory_floor`, now that the hello has settled which conversation this
	// is: on the foreman's belt and no other (factory_foreman.go).
	cfg.Floor = foremanFloorDoor(floorStore, workspace, proc.ProfileDir, cfg.SessionFile)

	// THE THREE ROAD-DEPENDENT CAPABILITIES ARE DECIDED IN ONE PLACE, and this
	// door no longer keeps its own answer to any of them (chatv3_lanes.go). Each
	// is on exactly when the wire carries its lane AND the answer that closes it,
	// which internal/remote states about itself ([remote.StandingLanes]) rather
	// than this file guessing.
	//
	// TODAY THAT IS: the designer and the intake cards ON — version 11 carries
	// their subscription and both answers — and the ADAPTIVE RUNNER STILL OFF,
	// because the run page needs three more doors and the run lane replays
	// nothing, so a fuel gate raised while nobody was attached would be lost.
	// internal/remote's lanes.go holds that list; nothing here restates it.
	//
	// RUNNING a harness or a saved program was never on this list: that rides
	// Harnesses and RunHarness, properties of the machine that the shared
	// assembly fills for every door.
	cfg, open := v3Shape(cfg, v3LanesOverWire())
	open, clientTools := appClientToolsEngineOpener(open)

	// AND AUTOMATIONS ARE ON, which is the one capability on this list that a
	// connection does not take away. The store arrives already filled, from the
	// shared assembly every v3 door goes through (chatv3.go's [openV3Launch]
	// sets Config.Automations), and it is left alone here rather than rebuilt —
	// one source of truth about where the store lives.
	//
	// IT IS SAFE BECAUSE THE ENGINE IS THE MACHINE. The store is a directory
	// under THIS machine's CODEAF_HOME ([automationsRoot]), a run happens under
	// THIS machine's profile rules and in the workspace that is here, and the
	// clock that runs it is THIS machine's, kept going while a window is
	// attached ([engineAutomations]). The card travels as an ordinary event on
	// the turn's own stream (internal/remote's EventWire) and the answer crosses
	// back through the one question door, so the person sitting on the other end
	// of this wire is the person who says yes. A session that could leave
	// nothing behind over --host would have made automations a property of
	// which terminal somebody happened to open.

	// The builder came out of the shape above with the adaptive runner already
	// decided: "runs are on" and "build it through [v3OpenSession]" are one fact
	// (chatv3_lanes.go says why they cannot be two).
	// The desktop app names its conversations from what the person opened them
	// with ([session.Config.IntentNames]); the legacy deterministic flag remains a separate no-model policy.
	if hello.Launch != nil {
		cfg.IntentNames = hello.Launch.IntentNames
		cfg.IntentSiblingNames = siblingNames
		cfg.DeterministicNames = hello.Launch.DeterministicNames
		cfg.HandOverOnAsk = hello.Launch.HandOverOnAsk
		cfg.TeamListeningSince = hello.Launch.TeamListeningSince
		cfg.LiveToolOutput = hello.Launch.LiveToolOutput
		if clock := hello.Launch.ProposalClockS; clock != nil {
			cfg.TaskAutoApproveSeconds = *clock
		}
		cfg.ChoiceClockSeconds = hello.Launch.ChoiceClockS
		cfg.JobQuitGrace = time.Duration(hello.Launch.QuitGraceS) * time.Second
		cfg.StandingOrders = hello.Launch.StandingOrders
		cfg.QuickTasks = hello.Launch.QuickTasks
		cfg.AppToolsOnly = hello.Launch.AppToolsOnly
		cfg.OffComputer = hello.Launch.OffComputer
	}
	// A chat the app's quit stopped mid-turn opens without carrying on by
	// itself; the person's Continue releases it (session's resume_quit.go).
	cfg.HoldInterruptedWork = hello.HoldInterruptedWork
	orgSession := env.Get("CODEAF_ORG_SESSION") == "1"
	if orgSession {
		cfg.HostedCanvases = session.HostedCanvasAccess{URL: env.Get("CODEAF_HOSTED_CANVAS_URL"), Token: os.Getenv("OPENAI_API_KEY")}
	}
	agent, cfg, notice, err := openV3Agent(cfg, workspace, open)
	if err != nil {
		return nil, err
	}
	// AND THIS PROCESS HOLDS THE CONVERSATION IT JUST BUILT, the same way both
	// local doors hold theirs (chatv3.go's boot conversation and
	// chatv3_process.go's /new). It is what makes a service connected while
	// this conversation is open reach this conversation: the broadcast that
	// carries a freshly resolved profile walks the tracked agents
	// ([v3Process.setModelSources]), and a conversation missing from that list
	// keeps the account set it was BORN with. A model id naming a service the
	// agent has never heard of then falls through to the default one with its
	// prefix still on it, which is a 400 from a router that has no such model.
	// The pair is Closed below, and the pair is not optional — an engine
	// process outlives every conversation in it.
	proc.track(agent)
	// The boot override for how hard this session's model is asked to think,
	// landed the same way every local door lands it (chatv3.go's SetReasoning)
	// and on the same model — the one this session opened on. A level the
	// person did not name leaves the session on whatever the profile says,
	// which is what an empty string already means everywhere else.
	if level := strings.TrimSpace(hello.Level); level != "" {
		agent.SetReasoning(level)
	}
	transcript, resumed := launch.SessionFile, launch.Resumed
	if cfg.SessionFile != launch.SessionFile || hello.New {
		// The session file moved under us, so the welcome has to name the new
		// one — everything the surface prints about this conversation comes off
		// that frame. A minted conversation is the same fact said on purpose: it
		// was never the launch's file and it was never resumed.
		transcript, resumed = cfg.SessionFile, false
	}

	proc.warmModels("engine/models", agent, launch.Model)

	return &remote.Engine{
		OrgSession: orgSession,
		EntryNotice: func(file string) string {
			return v3UpgradeNotice(v3PlaceOf(file, workspace).Dir, true)
		},
		ClientTools: clientTools,
		TeamsPaired: teamPaired,
		SyncService: chatSyncService(),
		DeltaWindow: remote.DeltaWindowFor(config.RemoteControlOn()),
		ReleaseOnLeave: func(current remote.WrappedAgent) bool {
			built, ok := current.(*session.Agent)
			if !ok {
				return false
			}
			place := v3PlaceOf(built.SessionPath(), workspace)
			_, err := cell.OpenAt(place.Dir, place.ID())
			return err == nil && syncsetup.MayTalk(home.Dir())
		},
		Headless: hello.Headless,
		Agent:    agent,
		// A model picked through a linked-local surface arrives on the existing
		// model-set call. Re-read the engine's profile immediately before it is
		// applied, so that model's address and key are live for the next turn.
		RefreshModelSources: proc.refreshModelSources,
		// And the pair of the tracking above: a conversation this engine closed
		// is one this process stops holding. Every road out reaches it — a
		// person's own goodbye, a torn pipe, an idle retirement, and the swap
		// /new and /resume make — so the list is the conversations that are
		// actually open rather than every conversation the daemon has ever
		// served. The type assertion is the seam's own shape: the wire holds a
		// remote.WrappedAgent and this process tracks what it built.
		Closed: func(closed remote.WrappedAgent) {
			if built, ok := closed.(*session.Agent); ok {
				proc.forget(built)
			}
		},
		FinishSaving: func(closed remote.WrappedAgent) error {
			if built, ok := closed.(*session.Agent); ok {
				ctx, cancel := context.WithTimeout(context.Background(), v3ReceiptWait)
				defer cancel()
				if err := built.WaitReceipts(ctx); err != nil {
					return session.SavingError(built.SessionPath(), err)
				}
				return session.SavingError(built.SessionPath(), syncDrives.closeCell(v3PlaceOf(built.SessionPath(), workspace).ID()))
			}
			return nil
		},
		// A linked-local surface writes a banked approval into this profile and
		// carries ConsentRule on the answer already crossing the wire. Rebuild
		// this conversation's gate at that door, using this conversation's own
		// workspace and launch posture, before the waiting call is released.
		RefreshApprovals: func() {
			refreshV3Policy(agent, workspace, proc.ProfileDir, launchOptions.Yolo)
		},
		ProfileDir:        proc.ProfileDir,
		UnreadProfileKeys: append([]string(nil), proc.UnreadProfileKeys...),
		Workspace:         workspace,
		SessionFile:       transcript,
		Resumed:           resumed,
		Note:              v3Interrupted(cfg, notice),
		Interrupted:       v3InterruptedLines(cfg),
		// The shape this conversation ended up with, for the surface to compare
		// against what it asked for. It is the shape that was APPLIED, so a
		// hello that joined a conversation somebody else opened reads the other
		// person's shape here and can say so.
		Launch: hello.Launch,
		// Where a picture arriving on the wire lands: the engine's own session
		// folder, the same answer the local launch assembly gives its session.
		Place: cfg.Place,
		// The far half of a remote YOLO badge: this machine's own tool-approval
		// row, read the same way the local surface reads its own
		// (internal/tui3's readApproval). Empty when there is no profile
		// directory to read, which the welcome's omitempty and the badge's
		// emptiness law both already handle.
		ApprovalMode: config.ToolApprovalModeAt(launch.Settings.ProfileDir),
		// The countdown is an engine fact for the same reason: the far surface's
		// profile is a different machine's, and zero is a meaningful off posture.
		BashBackgroundAfterSeconds: cfg.BashBackgroundAfterSeconds,
		// The three doors a remote surface reaches through, and every one of
		// them is a closure the local surface already has by another name: /new,
		// the resume picker, and the welcome box's list of recent conversations.
		// They are built on THIS config, because the model, the gate, the roles
		// and the rail are properties of the launch and a conversation opened
		// from the picker is the same launch.
		Fresh: func() (remote.WrappedAgent, string, error) {
			place, err := v3NextSession(cfg.Place, workspace)
			if err != nil {
				return nil, "", err
			}
			fresh, err := v3PointAt(cfg, place)
			if err != nil {
				return nil, "", err
			}
			fresh.Floor = foremanFloorDoor(floorStore, workspace, proc.ProfileDir, fresh.SessionFile)
			// THROUGH THE SAME BUILDER THE BOOT CONVERSATION WAS OPENED WITH, so
			// a conversation started by /new over a connection is not a lesser
			// one than the conversation it replaced: the adaptive runner is
			// bound to the agent that is actually open, which is the whole of
			// chatv3_orchestrate.go's late binding.
			replacement, err := open(fresh)
			if err != nil {
				return nil, "", err
			}
			// A CONVERSATION OPENED OVER THE WIRE IS TRACKED LIKE THE BOOT ONE.
			// Without this the defect above returns for anybody who reaches a
			// new conversation through /new rather than by relaunching, which
			// is the road a person takes precisely when they have just
			// connected something.
			proc.track(replacement)
			return replacement, fresh.SessionFile, nil
		},
		Open: func(name string) (remote.WrappedAgent, bool, error) {
			path, err := engineSessionPath(name)
			if err != nil {
				return nil, false, err
			}
			earlier, err := v3Reopen(cfg, path, workspace)
			if err != nil {
				return nil, false, err
			}
			earlier.Floor = foremanFloorDoor(floorStore, workspace, proc.ProfileDir, earlier.SessionFile)
			// Whether the file was found is asked BEFORE it is opened, because
			// opening it creates it: a path nobody has written yet is a new
			// conversation, and the surface says so on its first line.
			_, statErr := os.Stat(path)
			replacement, _, _, err := openV3Agent(earlier, workspace, open)
			if err != nil {
				// Returned unwrapped, the way the local picker returns it: a
				// locked file's error names the file, and the surface prints
				// exactly that.
				return nil, false, err
			}
			// And the picker's road, for the reason /new's is tracked.
			proc.track(replacement)
			return replacement, statErr == nil, nil
		},
		// ── THE PLACES, AS THIS MACHINE HOLDS THEM ──────────────────────
		//
		// The world under THIS machine's state root, and the root it was walked
		// under. A surface over --host draws its seven places out of these two
		// facts, and before they existed it drew them out of the LAPTOP's copy
		// of the same directory — so the tasks place listed eight pieces of work
		// and $22.54 that had happened on a machine nobody in the conversation
		// had mentioned (internal/tui3's host.go).
		//
		// IT IS [session.ReadWorld] AND [session.PlacesRoot], WHICH IS WHAT THE
		// LOCAL SURFACE CALLS. The far machine's disk is under the same layout
		// decision as this one's, and a world assembled differently over a
		// connection would be a second law about one layout — the same argument
		// Recent's own comment makes two lines down.
		World: func() session.World {
			world := session.ReadWorld(session.PlacesRoot())
			world.Artifacts = session.ReadArtifacts(artifactsIndexPath())
			return world
		},
		Ledger: func(since time.Time) remote.LedgerReading {
			lines, _ := session.ReadUsage(session.UsageLedgerPath(), since)
			all, _ := session.ReadUsage(session.UsageLedgerPath(), time.Time{})
			held := false
			for _, line := range all {
				if line.USD > 0 {
					held = true
					break
				}
			}
			return remote.LedgerReading{Lines: lines, Held: held}
		},
		Search: func(terms string, limit int) ([]store.ConversationHit, error) {
			// THE SEARCH STORE, NOT THE MEMORY STORE. Memory off used to take
			// this down with it; the process keeps the index open either way
			// ([v3Process.Search]).
			if proc.Search == nil {
				return nil, errors.New("conversation search is unavailable")
			}
			return proc.Search.SearchConversations(terms, limit)
		},
		Memory:  v3MemorySeam(proc.Memory),
		Archive: session.SetArchived,
		DeleteTask: func(file, id string) error {
			return session.DeleteTaskUnder(session.PlacesRoot(), file, id, proc.deleteOwnedTask)
		},
		DeleteConversation: func(file string, choices map[string]string, affected map[string][]string) error {
			return session.DeleteConversationUnder(session.PlacesRoot(), proc.ProfileDir, file, choices, proc.stopConversation, affected)
		},
		PlacesRoot: session.PlacesRoot(),
		// AND ONE ROW OF THAT RECORD, READ DEEPER THAN THE WALK READS IT. The
		// card behind a task row draws the last thing that piece of work said,
		// which is in the node's own journal and not in the index — and a surface
		// over --host has no way to open a journal on this disk. It reads it here
		// instead, under this machine's own places root, which is the boundary
		// [session.ReadTaskRecordUnder] applies rather than trusting the URI the
		// other end handed back.
		TaskRecord: func(uri string, tail int) (session.TaskRecord, error) {
			return session.ReadTaskRecordUnder(session.RecordRoots(), uri, tail)
		},
		Recent: func() []session.Summary {
			// Both shapes, exactly as the local list reads them
			// ([v3RecentSessions]): the far machine's disk is under the same
			// decision as this one's, and a list that answered differently
			// over a connection would be a second law about one layout.
			return session.RecentSessions(launch.Bucket, v3RecentSessionSlots)
		},
		// ── THE AUTOMATIONS, AS THIS MACHINE KEEPS AND RUNS THEM ────────────
		//
		// The store this conversation's `automation` tool proposes into, read
		// and changed by a window over --host or --at, and the presence such a
		// window holds HERE while it is attached — which is what keeps this
		// machine's clock running for somebody sitting at another one
		// ([engineAutomations]).
		Automations: engineAutomations(),
		// A WINDOW THAT JOINS THIS CONVERSATION — the desktop app joining one a
		// terminal opened — gets what of its launch one conversation can carry
		// for two windows: a shell call's output as it arrives. The rest of a
		// launch (its clocks, its hand-over, its naming, saving proposals as
		// standing orders) is how the conversation behaves for EVERY window,
		// and stays the rules of the window that opened it.
		JoinedWith: func(shape remote.LaunchShape) func() {
			if !shape.LiveToolOutput {
				return func() {}
			}
			return agent.WantLiveToolOutput()
		},
	}, nil
}

// engineAutomations is this machine's automations as the wire serves them to a
// window on another machine: the store this process opened once, the zone its
// conversations read a rhythm in, and the same door a local window holds its own
// presence through, so an attached window and a window on this machine are one
// kind of thing to the clock that counts them (chatv3_clock.go).
//
// NIL IS A STORE THAT COULD NOT BE OPENED, and it is never a hook whose doors
// fail: the welcome then says nothing, a window over the connection draws no
// automations, and the conversation never had the `automation` verb either — a
// capability that cannot work is absent, not broken.
func engineAutomations() *remote.EngineAutomations {
	autos := v3Automations()
	if autos == nil || autos.Store == nil {
		return nil
	}
	return &remote.EngineAutomations{Store: autos.Store, Zone: autos.Zone, HoldWindow: keepAutomationsWindow}
}

// engineLaunchOptions is the hello, as the shared assembly takes it.
//
// A NIL SHAPE IS THE ENGINE'S DEFAULTS, which is what every remote surface
// sends: --yolo and its neighbours are settings of the machine the session runs
// on, and cmd/codeaf refuses them over --host and --at by name. The local dial
// is the one caller that fills it (chatv3_local.go).
func engineLaunchOptions(hello remote.Hello, workspace, sessionFlag string) v3Options {
	opts := v3Options{
		Workspace:   workspace,
		Interactive: !hello.Headless,
		Headless:    hello.Headless,
		Model:       strings.TrimSpace(hello.Model),
		Session:     firstEngineWord(hello.Session, sessionFlag),
	}
	// A HELLO MINTING ITS OWN CONVERSATION NAMES NO TRANSCRIPT, and the host's
	// --session flag is not an answer for it either: that flag says which
	// conversation this daemon opens for a hello that did not choose, and this
	// hello chose "another one". The launch resolves the workspace's latest
	// anyway and [bootEngine] points the config at a sibling of it.
	if hello.New {
		opts.Session = ""
	}
	if shape := hello.Launch; shape != nil {
		opts.Yolo = shape.Yolo
		opts.NoCompact = shape.NoCompact
		opts.OneModel = shape.OneModel
		opts.Budget = chatBudget(shape.MaxHours, shape.MaxCost)
		opts.Interactive = shape.Interactive && !hello.Headless
	}
	return opts
}

// engineProcess is the once-per-process half of a v3 launch, opened on the
// first conversation this process serves and shared by every one after it.
//
// IT IS A MEMO BECAUSE A HOST OPENS SEVERAL CONVERSATIONS AND A PIPE OPENS ONE.
// [openV3Process] resolves the profile, the model catalog, the sub-harness
// registry and the recall store — every one of them a fact about the MACHINE
// and the directory rather than about a conversation — and a second copy would
// be a second set of governance rows and a second handle on the same store.
// For the pipe engine this changes nothing at all: one conversation calls it
// once, exactly as before.
//
// A FAILED OPEN IS TRIED AGAIN. The app is handed its keys over the wire AFTER
// it has started ([appBackend.SetKey]), and a host's first connection can
// precede its first vault pull, so the open that failed then is not the answer
// for the rest of the process. A success is never replaced, and mu makes every
// opener wait for the one in flight, so two callers can never build two
// process halves.
var engineProcess struct {
	mu    sync.Mutex
	tried bool
	proc  *v3Process
	err   error
}

// openEngineProcess opens the process half once and keeps only a success. A
// first connection can precede the serving computer's first vault pull, and the
// app is handed its keys after it has started, so a failed open is tried again
// by the next caller rather than handed back for the rest of the process.
func openEngineProcess() (*v3Process, error) {
	engineProcess.mu.Lock()
	defer engineProcess.mu.Unlock()
	if engineProcess.proc == nil {
		engineProcess.proc, engineProcess.err = openV3Process("engine")
		engineProcess.tried = true
	}
	return engineProcess.proc, engineProcess.err
}

// openAppEngineProcess is [openEngineProcess] for the app's doors.
func openAppEngineProcess() (*v3Process, error) { return openEngineProcess() }

// openedEngineProcess is the process half when it is already open, and nil
// when it is not; it never opens one. A key that moves while nothing is open
// has nothing to update, because the open that comes later reads the keys as
// they stand then.
func openedEngineProcess() *v3Process {
	engineProcess.mu.Lock()
	defer engineProcess.mu.Unlock()
	return engineProcess.proc
}

// closeEngineProcess closes the once-per-process resources after the serving
// road has returned. In particular, closeAll cancels and joins model discovery
// before the engine process can exit or its profile can be reused.
func closeEngineProcess() {
	if proc := takeEngineProcess(); proc != nil {
		proc.closeAll()
	}
}

// takeEngineProcess empties the process slot and hands back what it held, so
// the next open starts afresh and only one caller closes the old one.
func takeEngineProcess() *v3Process {
	engineProcess.mu.Lock()
	defer engineProcess.mu.Unlock()
	proc := engineProcess.proc
	engineProcess.tried = false
	engineProcess.proc = nil
	engineProcess.err = nil
	return proc
}

// engineWorkspace resolves the directory the surface asked for.
//
// EMPTY IS THE HOME DIRECTORY and a relative path is relative to it — NOT to the
// process's own directory. That is not a convenience, it is what the person
// typed: `codeaf chat --host devbox:work/api` is read by whoever is holding the
// ssh session, and an ssh command starts in the home directory. Resolving
// "work/api" against wherever sshd happened to leave the process would make the
// same words mean different places on different machines.
//
// A directory that is not there is refused at the door. The alternative is a
// session assembled against a path that does not exist, which fails later, in a
// tool call, with a message about a file.
func engineWorkspace(path string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return home, nil
	}
	expanded, err := expandHome(path)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(expanded) {
		expanded = filepath.Join(home, expanded)
	}
	expanded = filepath.Clean(expanded)
	info, err := os.Stat(expanded)
	if err != nil {
		return "", fmt.Errorf("open %s: %w", expanded, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("open %s: not a directory", expanded)
	}
	return expanded, nil
}

// engineSessionPath is the same reading for a transcript the surface named. A
// session file comes off the engine's own listing in practice, so it is already
// absolute; a relative one is read against the home directory for the reason the
// workspace is.
func engineSessionPath(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("open session: no file was named")
	}
	path, err := expandHome(name)
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Clean(filepath.Join(home, path)), nil
}

func firstEngineWord(words ...string) string {
	for _, word := range words {
		if trimmed := strings.TrimSpace(word); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
