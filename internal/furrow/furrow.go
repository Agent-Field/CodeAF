// Package furrow is codeaf's seam onto `furrow`, a separate program codeaf
// carries inside itself (Agent-Field, Apache-2.0,
// https://github.com/Agent-Field/furrow).
//
// furrow copy-on-write forks a whole workspace — files, dependencies, `.env`,
// the dev database, git's own mutable state — into byte-exact universes in
// about a second, seals that workspace continuously into an immutable
// content-addressed timeline, and syncs it between machines encrypted below the
// transport. It is Rust and codeaf is Go, so THE ONLY INTEGRATION IS THE CLI —
// which is fine, because the CLI is furrow's declared API: `--json` everywhere,
// stable IDs, and destructive operations gated on an explicit ID plus `--yes`.
//
// EVERY codeaf IS A codeaf WITH FURROW. The binary rides inside this one and
// is written out on first need (internal/furrowbin), so the half of the answer
// that used to vary by machine — is furrow installed — no longer does. What
// still varies is the half a person controls per project: a folder nobody ran
// `furrow watch` in is a folder furrow will not act on.
//
// THE LAW THIS WHOLE PACKAGE IS WRITTEN TO IS THE CODEBASE'S OWN: A CAPABILITY
// THAT CANNOT WORK IS ABSENT, NOT BROKEN. A folder furrow was never pointed at
// — or the rare machine where the binary could not be written out at all — and
// [Tools] returns nothing at all: the model is never handed a verb whose every
// call would be a refusal, and no other part of codeaf notices this package
// exists. Everything here hangs off [Detect], which is why [Detect] is the
// first thing in the file and the most carefully cached: it is asked far more
// often than anything else is done.
//
// It is also written to be wrong about furrow safely. furrow's JSON is furrow's
// to change, and a version this package has never seen must degrade to "I could
// not read that" rather than to a panic or, worse, to a confident misreading of
// a restore. So every decode takes the few fields it needs and ignores the
// rest, every optional field is treated as optional, and no exit code is
// trusted over a document that parsed (see [run]).
package furrow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/furrowbin"
	"github.com/Agent-Field/codeaf/internal/home"
)

// Binary is the program this package shells out to. It is normally the copy
// codeaf carries and writes out itself; PATH is the fall-back, and
// CODEAF_FURROW overrides both for somebody who means a particular binary —
// their own build, or a newer furrow than this codeaf is pinned to.
// [lookBinary] has the order and the reason for it.
const (
	Binary       = "furrow"
	BinaryEnvVar = furrowbin.BinaryEnvVar

	// DataDirEnv is furrow's OWN variable, not codeaf's: the one thing that
	// moves its snapshot store. furrow resolves the store as
	// $FURROW_DATA_DIR/store-v1, and when the variable is absent it falls back
	// to the OS data root of the login it runs as — `~/Library/Application
	// Support/dev.furrow.furrow` on macOS, `~/.local/share/furrow` on Linux
	// (directories' ProjectDirs::from("dev", "furrow", "furrow")). Two
	// profiles that share one HOME would therefore share one store behind
	// codeaf's back, which is why [runBinary] always names it. It is furrow's
	// name, so this package reads it with os.LookupEnv and not the env door
	// that guards CODEAF_ variables.
	DataDirEnv = "FURROW_DATA_DIR"
)

// detectTimeout bounds the two cheap calls [Detect] makes. Detection sits in
// front of belt construction, and a furrow whose store is on a wedged network
// mount must cost a session a bounded pause rather than a hang; a detection
// that times out reads as "not attached", which is the answer that leaves the
// belt honest.
//
// It is a variable for the reason [embedded] is: a test has to be able to say
// "a furrow that hangs" without waiting out the real bound. Nothing in the
// product reassigns it.
var detectTimeout = 5 * time.Second

// readTimeout bounds the read-only questions — the timeline, the fork list, a
// restore preview. They touch the store and nothing else, so they are quick,
// but they are quick on furrow's terms and not on ours.
const readTimeout = 30 * time.Second

// detectTTL is how long an answer about one workspace is reused. Attachment
// changes exactly when somebody runs `furrow watch` or `furrow forget` in
// another terminal, which is rare and never urgent, and the belt is built once
// per session anyway — so this is not a freshness dial, it is a promise that a
// burst of tool calls costs one exec rather than one each.
const detectTTL = 30 * time.Second

// Presence is the whole of what this package knows about furrow and one folder,
// and it is deliberately more than a boolean: a caller offering the person
// something wants to say WHICH of the two halves is missing, because "install
// furrow" and "run furrow watch here" are completely different sentences.
type Presence struct {
	// Installed reports that a furrow binary was found, and Path is where. On
	// an ordinary build this is true everywhere — the binary is carried — and
	// the field is kept because the two halves are still separately
	// interesting: a state root that could not be written to is a machine
	// where it is false, and that is a fault worth being able to name.
	Installed bool
	Path      string

	// Version is what `furrow --version` printed, trimmed — "furrow 0.1.0".
	// It is carried for a person to read and for a bug report to quote, and
	// nothing in this package branches on it. Version-sniffing a tool whose
	// contract is its JSON would be a second contract to keep in step with the
	// first, and the decoders here are already written to survive a shape they
	// do not recognise.
	Version string

	// Attached reports that THIS folder is one furrow is watching, which is the
	// half a person controls per project rather than per machine.
	Attached bool

	// Head is the newest sealed snapshot's id, and Watching reports whether the
	// background watcher is running. A workspace can be attached with its
	// watcher stopped — the timeline is then frozen at Head until somebody runs
	// `furrow watch` again — and a caller that offers a restore point without
	// saying so is offering a stale one.
	Head     string
	Watching bool

	// Reason is furrow's own first line when Installed is true and Attached is
	// false. It is furrow's wording and not ours on purpose: the person is
	// going to type furrow's commands to fix it, so they should be reading
	// furrow's account of the problem.
	Reason string
}

// Available is the one condition every caller in this codebase should branch
// on. Both halves have to be true for a single furrow verb to work, so they are
// asked as one question rather than left to each caller to remember to and.
func (p Presence) Available() bool { return p.Installed && p.Attached }

// presenceCache holds one answer per workspace root. It is package-level rather
// than per-Workspace because the expensive half of the answer — whether the
// binary exists at all — is a fact about the machine that every session in the
// process shares.
var (
	presenceMu    sync.Mutex
	presenceCache = map[string]cachedPresence{}
)

type cachedPresence struct {
	presence Presence
	asked    time.Time
}

// attachLocks holds one lock per workspace root, because attaching is the one
// operation in this package that two callers may not do to one folder at once
// ([Attach] says what was measured). It is package-level for the reason the
// presence cache is: the folder is the thing being contended, not the Workspace
// value somebody happens to be holding.
//
// The locks are never removed. A process attaches the handful of folders it
// works in, so the map is small by construction, and a lock deleted while
// somebody is waiting on it is a lock that stopped excluding anything.
var (
	attachMu    sync.Mutex
	attachLocks = map[string]*sync.Mutex{}
)

// lockAttach takes the lock for one root and answers the release.
func lockAttach(root string) func() {
	attachMu.Lock()
	lock, ok := attachLocks[root]
	if !ok {
		lock = &sync.Mutex{}
		attachLocks[root] = lock
	}
	attachMu.Unlock()
	lock.Lock()
	return lock.Unlock
}

// detecting holds the questions that are being asked right now, one per root.
// A caller that finds its root here waits for that question instead of asking
// its own, and can leave the wait when its own context ends ([Detect]).
var (
	detectingMu sync.Mutex
	detecting   = map[string]chan struct{}{}
)

// Forget drops the cached answer for every workspace. It exists for tests,
// which change what is on PATH between cases and would otherwise read a
// neighbour's answer, and for a caller that has just watched the person attach
// a folder and wants the next question answered by furrow rather than by a
// thirty-second-old memory.
func Forget() {
	presenceMu.Lock()
	defer presenceMu.Unlock()
	clear(presenceCache)
}

// Detect answers "is furrow here, and is this folder attached to it?" — the
// question everything else in this package hangs off.
//
// It is at most two short execs: `furrow --version`, which touches nothing, and
// `furrow --repo <root> --json status`, which opens the store. Both are cached
// together for [detectTTL] against the absolute root, because the two halves
// are useless apart and a caller asking one has always just asked the other.
//
// It never returns an error. Every way this can fail — no binary, a binary that
// will not run, a folder furrow was never pointed at, a store that will not
// open — is the same answer to the caller: the seam is not available here, and
// what it does about that does not depend on which. The distinctions a person
// CAN act on are carried in the fields instead.
func Detect(ctx context.Context, root string) Presence {
	root = absoluteRoot(root)
	for {
		if presence, ok := fresh(root); ok {
			return presence
		}
		// ONE ASKER PER FOLDER AT A TIME, AND A WAITER CAN LEAVE. Every session on
		// a workspace starts its own background question, so a window that opens
		// several chats at once would otherwise run the same two execs once per
		// chat. The later callers wait for the first one's answer, but on their
		// OWN context: a session closing, or a ground-ladder rung whose deadline
		// passed, stops waiting at once and leaves the first caller's furrow
		// running for whoever still wants it. (A plain mutex here made a Close
		// wait out another session's five-second bound.)
		detectingMu.Lock()
		if running, ok := detecting[root]; ok {
			detectingMu.Unlock()
			select {
			case <-running:
				// The asker finished. Its answer is in the cache, or it was
				// cut short and wrote nothing, in which case this caller asks.
				continue
			case <-ctx.Done():
				return Presence{}
			}
		}
		running := make(chan struct{})
		detecting[root] = running
		detectingMu.Unlock()
		defer func() {
			detectingMu.Lock()
			delete(detecting, root)
			detectingMu.Unlock()
			close(running)
		}()

		presence := detect(ctx, root)

		// AN ANSWER A CANCELLATION WROTE IS NOT FURROW'S. A caller that was cut
		// mid-question (a session closing while its background refresh was
		// still in `furrow status`) got "not attached" because the exec was
		// killed, not because the folder is unwatched, and leaving that in the
		// cache would tell every other session on the folder the same untruth.
		// A furrow that FAILED or TIMED OUT on its own is different: that is an
		// answer, it is cached like any other, and it is what keeps a hanging
		// furrow to two launches per [detectTTL] however many belts are built.
		if ctx.Err() == nil {
			presenceMu.Lock()
			presenceCache[root] = cachedPresence{presence: presence, asked: time.Now()}
			presenceMu.Unlock()
		}
		return presence
	}
}

// fresh is the cached answer for a root when it is still inside [detectTTL].
func fresh(root string) (Presence, bool) {
	presenceMu.Lock()
	defer presenceMu.Unlock()
	if cached, ok := presenceCache[root]; ok && time.Since(cached.asked) < detectTTL {
		return cached.presence, true
	}
	return Presence{}, false
}

func detect(ctx context.Context, root string) Presence {
	binary, err := lookBinary()
	if err != nil {
		return Presence{}
	}
	presence := Presence{Installed: true, Path: binary}

	versionCtx, cancelVersion := context.WithTimeout(ctx, detectTimeout)
	defer cancelVersion()
	if out, _, err := runBinary(versionCtx, binary, "", "--version"); err == nil {
		presence.Version = strings.TrimSpace(firstLine(string(out)))
	}

	statusCtx, cancelStatus := context.WithTimeout(ctx, detectTimeout)
	defer cancelStatus()
	out, stderr, err := runBinary(statusCtx, binary, root, "--json", "status")
	if err != nil {
		// A non-zero status here is the ordinary "this repository is not
		// watched; run `furrow watch` first". It is not a fault to report — it
		// is the answer — so furrow's sentence is carried and nothing is
		// logged.
		presence.Reason = firstLine(stderr)
		return presence
	}
	var status struct {
		Head           *string `json:"head"`
		WatcherRunning bool    `json:"watcher_running"`
	}
	if err := decodeLast(out, &status); err != nil {
		// furrow exited happily and said something this package cannot read.
		// Attached stays false: an unreadable status is a furrow whose other
		// answers this package cannot trust either, and a belt built on that
		// would be a belt of tools that fail in a way nobody can explain.
		presence.Reason = "furrow answered in a shape codeaf does not understand"
		return presence
	}
	presence.Attached = true
	presence.Watching = status.WatcherRunning
	if status.Head != nil {
		presence.Head = *status.Head
	}
	return presence
}

// embedded is the road to the furrow codeaf carries inside itself, and it is a
// variable for exactly one reason: the tests in this package have to be able to
// say "a machine with no furrow at all", which on a shipped build is a state
// that no longer exists. Nothing in the product reassigns it.
var embedded = furrowbin.Ensure

// lookBinary finds furrow. Three roads, in this order: the path somebody
// configured, the copy codeaf carries, then PATH.
//
// CODEAF_FURROW stays first because it is the only one a person chose. An
// CODEAF_FURROW that names something missing is an error and not a quiet fall
// back to the others: somebody who set that variable meant that binary, and
// silently running a different one is the kind of help nobody asked for.
//
// THE EMBEDDED COPY COMES BEFORE PATH, AND THAT IS THE NO-VARIANCE RULING. The
// version riding inside this binary is the one this codeaf was built and tested
// against; whatever a machine happens to have on its PATH is a different
// program with the same name, possibly older, possibly newer than the JSON the
// decoders here were written for. PATH remains as the fall-back for a build
// that carries nothing — a plain `go build ./...`, or an extraction that could
// not write — which is also why a failure here is never fatal: it is one more
// road not taken, and if none of them answer the seam is absent exactly as it
// always was.
func lookBinary() (string, error) {
	binary, err := lookOwned()
	if errors.Is(err, errNoOwnedEngine) {
		return exec.LookPath(Binary)
	}
	return binary, err
}

// errNoOwnedEngine says neither CODEAF_FURROW nor the embedded copy answered.
var errNoOwnedEngine = errors.New("no engine of codeaf's own")

// lookOwned is the first two roads of [lookBinary] and never PATH: the engine
// somebody named or the one this codeaf carries. A caller that depends on what
// the engine can do, and not merely on there being one, asks for this.
func lookOwned() (string, error) {
	if binary, configured, err := furrowbin.ConfiguredBinary(); configured {
		return binary, err
	}
	carried, err := embedded()
	if err != nil {
		return "", fmt.Errorf("%w: %v", errNoOwnedEngine, err)
	}
	return carried, nil
}

// ResolveBinary is the furrow program this codeaf would run, chosen by the same
// order as every other caller here, PATH included.
func ResolveBinary() (string, error) { return lookBinary() }

// ResolveOwned is the furrow program that is codeaf's to vouch for: the
// configured one or the embedded one, never whatever PATH holds. It is the seam
// for packages that drive the engine themselves (internal/cellstore).
func ResolveOwned() (string, error) { return lookOwned() }

// Workspace is one attached folder, and the receiver every operation in this
// package hangs off. Holding it is a claim that furrow was here and this folder
// was attached at the moment [Open] asked, which is the strongest claim
// anything can make about another process.
type Workspace struct {
	root   string
	binary string
}

// Root is the absolute path of the workspace, canonical as [Open] resolved it.
func (w *Workspace) Root() string { return w.root }

// Open is the seam: the workspace when furrow can act on this folder, and nil
// when it cannot. THE NIL IS THE POINT — a caller writes `if ws := furrow.Open(…);
// ws != nil` and every capability behind it is absent rather than present and
// refusing, which is this codebase's law about tools stated in a return type.
func Open(ctx context.Context, root string) *Workspace {
	presence := Detect(ctx, root)
	if !presence.Available() {
		return nil
	}
	return presence.workspace(root)
}

// workspace is the one place a Workspace is made from an answer, shared by
// [Open] and [PeekTools] so the two cannot disagree about what holding one
// claims.
func (p Presence) workspace(root string) *Workspace {
	return &Workspace{root: absoluteRoot(root), binary: p.Path}
}

// wholeWorkspaceTimeout bounds the two calls whose cost is the person's project
// rather than furrow's. Attaching a workspace reads every file in it once to
// seal the first snapshot, and forking one seals the workspace as it stands
// before it copies it, so both are one read of the whole folder; a minute is
// generous for the repositories codeaf works in and short enough that a task
// waiting on either is never waiting on a hang.
//
// IT IS ONE NUMBER FOR BOTH because they are one cost. The fork had no bound at
// all while every read beside it had one, which is how a task's start came to
// wait on a subprocess nothing could cut. It is a variable for exactly the
// reason [embedded] is: a test has to be able to say "a furrow that hangs"
// without waiting a minute to hear it.
var wholeWorkspaceTimeout = 60 * time.Second

// ErrNotHere is what [Attach] answers on a machine with no furrow to run at all.
// It is the one refusal that costs nothing and says nothing about the folder,
// so it is the one a caller may want to tell apart from a furrow that ran and
// said no.
var ErrNotHere = errors.New("furrow is not on this machine")

// Program names the furrow this package would run — its path, size and
// modification time — or "" when there is none. It runs nothing, so asking is
// one stat.
//
// IT EXISTS FOR A CALLER THAT REMEMBERS WHAT FURROW DID. A furrow that could not
// make something for a folder yesterday may be able to today, and the thing
// that changed is nearly always the program: a codeaf carrying a newer pin
// writes a newer binary under a newer name ([furrowbin]), and a person who
// points [BinaryEnvVar] at their own build has changed it too. A memory keyed on
// this string forgets itself the moment either happens.
func Program() string {
	binary, err := lookBinary()
	if err != nil {
		return ""
	}
	info, err := os.Stat(binary)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s %d %d", binary, info.Size(), info.ModTime().UnixNano())
}

// Attach is [Open] for a caller that is willing to ATTACH THE FOLDER ITSELF.
//
// THE RULING BEHIND IT: every codeaf carries furrow, so a capability that only
// engages when somebody remembered to type `furrow watch` is a capability the
// binary has and never uses — which is this codebase's absent-not-broken law
// running in the bad direction. A folder codeaf is about to write in is a folder
// codeaf may attach, on the same consent as the write; nothing here reaches a
// folder that was not already going to be worked in.
//
// It attaches WITHOUT LEAVING A WATCHER RUNNING (`--no-daemon`). What the
// caller needs is the ability to fork the live workspace, which does not depend
// on a background sealer, and a program that quietly started a daemon in
// somebody's project would be doing more than the write it was consenting to.
//
// Every failure answers nil, exactly as [Open] does, and the caller falls to
// whatever it would have done on a machine without furrow. THE NIL NOW COMES
// WITH ITS REASON, in furrow's own words where furrow gave any: a caller that
// falls to its rung below and cannot say why is a caller whose every task paid
// for an attach nobody could debug — [ErrNotHere] for the machine with nothing
// to run, and furrow's first line for everything else.
func Attach(ctx context.Context, root string) (*Workspace, error) {
	// ONE ATTACH AT A TIME PER FOLDER, and this is not a nicety. Five `furrow
	// watch` runs started on one folder in the same instant were measured: one
	// succeeds and the other four fail outright. The callers that do that are
	// exactly the interesting ones — a task handing five parts out at once, each
	// grounding a child in the same project — and without this the first child
	// gets a universe and its four siblings quietly get the rung below, which is
	// four different worlds for one division and nothing anybody could debug from
	// the outside. Whoever holds the lock does the attach; everybody behind it
	// finds the folder attached and takes the [Open] road above.
	unlock := lockAttach(absoluteRoot(root))
	defer unlock()
	if workspace := Open(ctx, root); workspace != nil {
		return workspace, nil
	}
	binary, err := lookBinary()
	if err != nil {
		return nil, ErrNotHere
	}
	attachCtx, cancel := context.WithTimeout(ctx, wholeWorkspaceTimeout)
	defer cancel()
	if _, stderr, err := runBinary(attachCtx, binary, absoluteRoot(root), "--json", "watch", "--no-daemon"); err != nil {
		return nil, failure(stderr, err)
	}
	// The cached answer was taken before the attach and now says the opposite of
	// what is true. Dropping it is the whole reason this cannot simply call
	// Detect again.
	Forget()
	if workspace := Open(ctx, root); workspace != nil {
		return workspace, nil
	}
	// Attached and still not open: furrow took the folder and then would not
	// answer for it, which is its status's own sentence to give.
	reason := Detect(ctx, root).Reason
	if reason == "" {
		reason = "it attached the folder and then would not answer for it"
	}
	return nil, errors.New("furrow could not do that: " + strings.TrimPrefix(reason, "Error: "))
}

// ── the process seam ─────────────────────────────────────────────────────────

// ErrUnreadable says furrow answered in a shape this package could not decode.
// It is a sentinel because it is the one failure a caller may want to word
// differently from every other: the rest mean furrow said no, this one means
// codeaf and furrow disagree about what furrow says, and only the second is
// worth quoting a version at somebody over.
var ErrUnreadable = errors.New("furrow: unreadable answer")

// outputCap is how much of a captured stream survives into a tool result,
// counted in bytes and cut on a rune boundary. It is one number because both
// the ends it serves — a person reading a merge check's failure, a model
// reading a fork's build log — want the same thing: enough to see what broke,
// not a megabyte of test output spent as context.
const outputCap = 4000

// run is every call this package makes into furrow, and it holds the one rule
// that makes reading furrow safe:
//
// A DOCUMENT THAT PARSED OUTWEIGHS A NON-ZERO EXIT. furrow deliberately exits
// with the status of what it ran — a merge that found conflicts, an `exec`
// whose command failed its own tests — after printing a complete, truthful JSON
// account of what happened. Treating that exit as a failure would throw away
// the answer and report nothing where furrow reported everything, so the exit
// status is consulted only when stdout carried nothing this package could read.
//
// stderr is returned alongside because for two commands it is the payload
// rather than the diagnosis: under `--json`, `furrow exec` redirects the
// command's own stdout to stderr so the JSON on stdout stays clean.
func (w *Workspace) run(ctx context.Context, args ...string) (stdout []byte, stderr string, err error) {
	return runBinary(ctx, w.binary, w.root, args...)
}

// pipeGrace is how long a furrow that was stopped may keep its output open
// through a child before the wait on it is abandoned ([runBinary]).
const pipeGrace = time.Second

func runBinary(ctx context.Context, binary, root string, args ...string) ([]byte, string, error) {
	full := args
	if root != "" {
		full = append([]string{"--repo", root}, args...)
	}
	command := exec.CommandContext(ctx, binary, full...)
	var out, errOut bytes.Buffer
	command.Stdout = &out
	command.Stderr = &errOut
	// THE STORE FOLLOWS THE STATE ROOT. One CODEAF_HOME is one complete,
	// separable profile, and a furrow child that resolves its store from the
	// login's data root would violate that the moment two profiles share a
	// HOME (#1769) — the test-drive store landing inside the developer's own.
	// So every child is pointed at the state root's own furrow/ directory. A
	// variable the environment already names is left alone: a caller that aims
	// the store somewhere on purpose — or a test proving furrow's own
	// retirement behaviour against the real binary — keeps exactly what it
	// set.
	if _, set := os.LookupEnv(DataDirEnv); !set {
		command.Env = append(os.Environ(), DataDirEnv+"="+home.Join("furrow"))
	}
	// furrow's own law is that a prompt in machine mode is an error and not a
	// hang, and its rewind honours that by refusing without --yes when stdin is
	// not a terminal. Handing it a closed stdin is codeaf agreeing to that
	// contract from its side rather than relying on how a session happened to
	// be launched.
	command.Stdin = nil
	// A BOUND HAS TO BE ABLE TO END THE WAIT AND NOT ONLY THE PROCESS. Cancelling
	// the context kills furrow, but a child it started still holds the output
	// pipes open, and without this the Run below would wait on those pipes for as
	// long as the child lives — which is a timeout that kills something and then
	// waits anyway.
	command.WaitDelay = pipeGrace
	err := command.Run()
	return out.Bytes(), errOut.String(), err
}

// decodeLast reads every JSON value on a stream and keeps the last one.
//
// It is a stream and not one document because furrow really does print two: an
// applied `rewind` prints the PLAN it is about to carry out and then the
// account of what it did, one pretty-printed object after the other. The last
// is the outcome in every command that does this, and a decoder that demanded a
// single document would fail on exactly the call whose answer matters most.
//
// A trailing fragment is not an error either. Everything decoded before it
// stands, on the same reasoning: a furrow that grew a new line at the end of
// its output must not cost this package the answer it already read.
func decodeLast(stdout []byte, into any) error {
	last, err := lastDocument(stdout)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(last, into); err != nil {
		return fmt.Errorf("%w: %s", ErrUnreadable, err)
	}
	return nil
}

// documents returns every complete JSON value on a stream, in order.
func documents(stdout []byte) []json.RawMessage {
	decoder := json.NewDecoder(bytes.NewReader(stdout))
	var found []json.RawMessage
	for {
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			// io.EOF is the ordinary end; anything else is a fragment after the
			// documents that did parse, and those are kept.
			if !errors.Is(err, io.EOF) && len(found) == 0 {
				return nil
			}
			return found
		}
		found = append(found, value)
	}
}

func lastDocument(stdout []byte) (json.RawMessage, error) {
	found := documents(stdout)
	if len(found) == 0 {
		return nil, fmt.Errorf("%w: nothing furrow printed was JSON", ErrUnreadable)
	}
	return found[len(found)-1], nil
}

// failure turns a furrow that said no into one sentence in the person's words,
// carrying furrow's own first line because that is the line they will search
// for and the line they can act on.
func failure(stderr string, err error) error {
	line := firstLine(stderr)
	if line == "" {
		return fmt.Errorf("furrow could not do that: %w", err)
	}
	return fmt.Errorf("furrow could not do that: %s", strings.TrimPrefix(line, "Error: "))
}

func firstLine(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	if index := strings.IndexByte(text, '\n'); index >= 0 {
		text = text[:index]
	}
	return strings.TrimSpace(text)
}

// cap trims a captured stream to [outputCap] bytes on a rune boundary and says
// how much was left behind. Saying so is the emptiness law's neighbour: a
// truncation nobody is told about is a result that reads as complete and is
// not.
func capped(text string) string {
	text = strings.TrimRight(text, "\n")
	if len(text) <= outputCap {
		return text
	}
	cut := outputCap
	for cut > 0 && !isRuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + fmt.Sprintf("\n… %d more bytes not shown", len(text)-cut)
}

func isRuneStart(b byte) bool { return b&0xC0 != 0x80 }

func absoluteRoot(root string) string {
	if root == "" {
		root = "."
	}
	if absolute, err := filepath.Abs(root); err == nil {
		return absolute
	}
	return root
}
