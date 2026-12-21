package main

// ── codeaf app: THE DESKTOP APP'S BACKEND ───────────────────────────────────
//
// `codeaf app` is started by the desktop app as a child process and spoken to
// over its own stdin and stdout, one JSON object per line
// (docs/design/app-v3/PROTOCOL.md). internal/appwire owns the bytes; this file
// owns what the methods mean.
//
// EVERY AGENT LIVES IN THIS ONE PROCESS, the way a person's tabs do. An agent
// the app opens is a conversation built by the very assembly a host builds one
// with ([assembleEngine]) and spoken to through a real [remote.Client] over an
// in-memory pipe ([remote.Loopback]), so the app's conversations are the same
// conversations, with the same toolbelt, gate and journal, as every other
// window's. Nothing is spawned per agent.
//
// ONE DIFFERENCE FROM A HOST, AND IT IS THE DIRECTORY. A host is one workspace
// and moves the process into it; this process holds conversations in several
// workspaces at once, so it moves nowhere. Every tool already resolves against
// its conversation's own workspace rather than the process's directory, and a
// new conversation records the workspace the app asked for as where the person
// stood, since the process's own directory is wherever the app was started.
//
// AND IT IS LAZY BY LAW. Startup opens agents with work or recovery to settle;
// idle conversations stay as indexed records, crew members included. Viewing,
// sending or waking opens one through the same per-agent gate. Listing agents,
// tasks and crews reads the disk. A conversation left alone for [appAgentIdle]
// without an open view is let go and rebuilt transparently on demand.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Agent-Field/codeaf/internal/afiresult"
	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/automation"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/cellstore"
	"github.com/Agent-Field/codeaf/internal/chatlist"
	"github.com/Agent-Field/codeaf/internal/clientrun"
	"github.com/Agent-Field/codeaf/internal/clipboard"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/directory"
	"github.com/Agent-Field/codeaf/internal/effort"
	"github.com/Agent-Field/codeaf/internal/enginehost"
	"github.com/Agent-Field/codeaf/internal/executor"
	"github.com/Agent-Field/codeaf/internal/factory"
	factorystore "github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/filelock"
	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/leave"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/ollamalimits"
	"github.com/Agent-Field/codeaf/internal/orchestrate"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/redact"
	"github.com/Agent-Field/codeaf/internal/remote"
	"github.com/Agent-Field/codeaf/internal/replyrefs"
	"github.com/Agent-Field/codeaf/internal/session"
	"github.com/Agent-Field/codeaf/internal/shell"
	"github.com/Agent-Field/codeaf/internal/skills"
	"github.com/Agent-Field/codeaf/internal/store"
	teamstore "github.com/Agent-Field/codeaf/internal/teams"
	"github.com/Agent-Field/codeaf/internal/tui3"
	"github.com/Agent-Field/codeaf/internal/workspace"
)

// appAgentIdle is how long a conversation the app holds may sit with no turn
// running, no question waiting and no open view before it is let go. Its
// journal stays on disk, its state still reads idle, and the next send opens
// it again. An explicitly open view keeps the conversation and its hold.
const appAgentIdle = 10 * time.Minute

// appSweepEvery is how often the idle rule above is asked.
const appSweepEvery = 30 * time.Second

// appCrewPoll is how often the teams file is looked at for crew.changed, once
// the app has asked for the crews at all. It is one stat when nothing moved.
const appCrewPoll = 2 * time.Second

// appLazyColdSweep bounds work-file discovery without watching saved chats.
const appLazyColdSweep = time.Minute

// appLazyHotWindow keeps recently viewed conversations on the prompt beat.
const appLazyHotWindow = 10 * time.Minute

// appReleaseWait bounds how long closing one conversation waits for its turn's
// last events to be written before the outbox is shut regardless.
const appReleaseWait = 5 * time.Second

// appQuitReceiptWait is the longest the app's quit waits for the prices its
// cut streams still owe, once they are hurried. A hurried receipt answers within
// about two seconds of the hurry; this is the bound on top of it, so that a
// router that does not answer at all costs the quit three seconds and not the
// seventy of [provider.ReceiptWait].
const appQuitReceiptWait = 3 * time.Second

// inheritLoginPath is a variable so the tests that run the app in this process
// neither probe the developer's own login shell nor change the test binary's
// PATH; testenv_test.go swaps it for a no-op.
var inheritLoginPath = shell.InheritLoginPath

// appHelloWriter starts the heap timer once the wire has actually written its
// first line. The server holds early events until hello and can batch them in
// the same write, so completing the first line is the readiness boundary.
type appHelloWriter struct {
	out        io.Writer
	afterHello func()
}

func (w *appHelloWriter) Write(p []byte) (int, error) {
	n, err := w.out.Write(p)
	if err == nil && w.afterHello != nil && bytes.IndexByte(p[:n], '\n') >= 0 {
		w.afterHello()
		w.afterHello = nil
	}
	return n, err
}

func runApp(args []string) error {
	localGUI := consumeAppLocalGUI()
	names := newAppFlags()
	flags, homeFlag, turnLong, schema := names.set, names.home, names.turnLong, names.schema
	if err := parseCommandFlags(flags, args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("usage: codeaf app [--home dir] [--schema]")
	}
	if *schema {
		out, err := appwire.SchemaJSON()
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(out)
		return err
	}
	// THE ENGINE'S OWN PATH IS WHAT EVERY AGENT SHELL INHERITS. The desktop app
	// starts this process with the GUI's minimal PATH, which omits Homebrew's
	// folders, so it is extended here, once, before anything can start a shell.
	inheritLoginPath()
	restoreHome, homeErr := useAppHome(*homeFlag)
	if homeErr != nil {
		return homeErr
	}
	defer restoreHome()
	if err := holdAppHome(); err != nil {
		return err
	}
	// STDOUT IS THE PROTOCOL'S AND NOBODY ELSE'S. The wire keeps the real
	// descriptor, and anything else in this process that prints to stdout
	// lands on stderr, where the app collects logs.
	wire := os.Stdout
	os.Stdout = os.Stderr
	defer func() { os.Stdout = wire }()
	// THE APP MAY GO BEFORE THIS ENGINE DOES. A quit does not wait for the
	// wrap-up below, and a crash cannot: either way the pipes to the app close
	// while the engine still writes things down. A write to a closed stdout or
	// stderr must fail, not end the process mid-wrap-up (appleave.go).
	surviveBrokenPipes()

	// THE ONE ROAD OUT (internal/leave): a first SIGTERM, SIGINT or SIGHUP
	// starts the quit's careful wrap-up, and a second ends the process at once.
	// The app's process ending is the app leaving too, even while something
	// else still holds its pipe open, and leaving is bounded (appleave.go).
	ctx, leaving := context.WithCancel(context.Background())
	cellstore.SetAppDaemonLifetime(ctx)
	defer leaving()
	defer leave.On(leaving, nil)()
	guard.Go("app/parent", func() { watchAppParent(ctx, os.Getppid, appParentPoll, leaving) })
	startHeapTrimmer(ctx)
	// THE APP'S KEYS LIVE IN THIS PROCESS'S MEMORY, installed before anything
	// can read a key, and no profile write may put one on disk while they are.
	defer config.UseAppCredentials(config.NewAppCredentials())()
	server := appwire.NewServer(&appHelloWriter{out: wire, afterHello: func() { startHeapSettle(ctx) }})
	backend := newAppBackend(server, appOpenInProcess)
	backend.leaving = leaving
	backend.startKeyHealth()
	// A CREW MANAGER THAT MOVED OUT OF THE APP IS STILL WOKEN by its members'
	// replies (appteamresume.go).
	defer backend.armAppTeamResume()()
	// And its manager can link what the crew made (appteamlink.go).
	defer backend.armAppTeamLink()()
	// A QUIT DOES NOT WAIT OUT A RECEIPT'S SCHEDULE (internal/provider's
	// receipt_hurry.go): Close hurries them, and the process half's close waits
	// at most [appQuitReceiptWait] for what is still owed.
	var calmReceipts func()
	backend.hurryReceipts = func() { calmReceipts = provider.HurryReceipts() }
	defer func() {
		if calmReceipts != nil {
			calmReceipts()
		}
	}()
	backend.useSyncDrives(syncDrives)
	backend.startPhoneRunner()
	// A chat's banked pipeline line takes the editor's road while the app
	// holds the factory (factory_recipe_road.go).
	appPipelineRoad.Store(backend)
	defer appPipelineRoad.CompareAndSwap(backend, nil)
	// Deferred here, before the cleanups below are, so it closes only after
	// they have run: the bound still covers every one of them, and stands down
	// once the door has returned (appleave.go).
	returned := make(chan struct{})
	defer close(returned)
	// Keep final local durability inside the app lifetime and its leaving bound.
	// execute reports a retained failure on stderr after the protocol has ended.
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), cellstore.SealWithin)
		defer cancel()
		recordFinalSaveFailure(flushFinalSaves(ctx))
	}()
	guard.Go("app/leave", func() { leaveWithin(ctx, backend.left, returned, appLeaveWait, appLeaveNow) })
	// Capture the previous holders before crews, quit resumes or client calls
	// can open a journal and overwrite the evidence with this process's claim.
	backend.snapshotCloseClaims()
	backend.useClipboard(clipboard.NewSystem(localGUI))
	if *turnLong > 0 {
		backend.turnLong = *turnLong
	}
	defer backend.watchSpendRows()()
	defer backend.watchAgentSpend()()
	// The crews are watched from the start: a manager's start or a member
	// woken by its manager must not wait for the window to ask for crews.
	backend.memoryStore = func() (*store.Store, error) {
		proc, err := openAppEngineProcess()
		if err != nil {
			return nil, err
		}
		if proc.Memory == nil {
			return nil, errors.New("this engine has no saved memory store")
		}
		return proc.Memory, nil
	}
	backend.searchWords = func(terms string, limit int) ([]store.ConversationHit, error) {
		proc, err := openAppEngineProcess()
		if err != nil || proc.Search == nil {
			return nil, errors.New("conversation search is unavailable")
		}
		return proc.Search.SearchConversations(terms, limit)
	}
	// An entries read never opens the engine for this: until something else
	// has opened the conversation store, entries carry no search row.
	appMessageRefs = func(chat string) ([]store.MessageRef, error) {
		proc := openedEngineProcess()
		if proc == nil || proc.Search == nil {
			return nil, nil
		}
		return proc.Search.MessageRefs(chat)
	}
	// ONE SUPERVISOR FOR EVERY CONVERSATION THE APP BUILDS (appservices.go).
	services := openAppServices()
	appServiceDoor.Store(services)
	appClientToolsBackend.Store(backend)
	defer backend.serveChatStarts()()
	backend.attachServices(services)
	// And the press a job's manager makes Merge and Mark ready through, the
	// job page's own (factory_manager_press.go).
	defer installAppLocalPress(backend)()
	// And the turn the Factory manager gives a job's main agent when the
	// person has words for it (factory_foreman_press.go).
	defer installAppLocalTell(backend)()
	guard.Go("app/crews-start", func() { backend.crews() })
	// THE APP IS AN OPEN WINDOW for as long as it runs, so the clock that runs
	// standing orders runs while it is open (apporders.go).
	orders, closeOrders := appOrdersStore()
	backend.orderStore = orders
	defer closeOrders()
	// Do not start a paid-capable clock before the legacy cap is adopted.
	if err := backend.settleDayLimit(); err == nil {
		defer keepAutomationsWindow("app")()
	}
	guard.Go("app/orders", func() { backend.watchOrders(backend.sweepStop) })
	// Personal Afi's brain is up before hello, which offers afi.topics only
	// while it runs (afibrain_host.go).
	defer backend.startAfiBrain()()
	// And what the last quit stopped in the middle of a reply waits for the
	// person's Continue; it never carries on by itself (appinterrupted.go).
	backend.interruptAfterQuit()
	backend.startCloseWatch()
	err := server.Serve(ctx, os.Stdin, appwire.Hello{Version: resolvedVersion(), PID: os.Getpid(), Home: home.Dir(), Features: []string{"agents.create.attachments", appwire.FeatureKnowledgeModelEffort, "crews.message.attachments", appwire.FeatureApprovalBatchDetails, appwire.FeatureTurnClientID, appwire.FeatureTaskWaiting, appwire.FeatureTaskRetriedAs, appwire.FeatureTasksRunsOn, appwire.FeatureTasksTimeline, appwire.FeatureAgentsCreateReads, appwire.FeatureAgentsCreateAppToolsOnly, appwire.FeatureTasksThinkingTokens, appwire.FeatureCrewsPeople, appwire.FeatureRolesSpend, appwire.FeatureMe, appwire.FeatureTurnToolMeaning}}, backend)
	if backend.assembled.Load() {
		// The process half every conversation shared, closed the way the pipe
		// engine closes it once its conversation is gone (engine.go).
		session.CloseUsage()
		if proc := openedEngineProcess(); proc != nil {
			proc.quitReceiptWait.Store(int64(appQuitReceiptWait))
		}
		closeEngineProcess()
	}
	return err
}

// appConversation is what the backend needs of one open conversation. A
// [remote.Agent] is one; a test's fake is another.
type appConversation interface {
	Submit(ctx context.Context, text string) (<-chan session.Event, error)
	// SubmitMessage is Submit with the person's own words and the attachments
	// that rode on them, kept on the message's line in the record.
	SubmitMessage(ctx context.Context, message session.Submission) (<-chan session.Event, error)
	Interrupt()
	Model() string
	Title() string
	NeedsPerson() bool
	WatchTaskUpdates() (<-chan session.Event, func())
	// The question lane and its one answer door, the same pair the chat's
	// question page uses: every approval and every question the conversation
	// raises, answers and withdrawals included, from whichever window.
	WatchQuestions() (<-chan session.Event, func())
	ResolveQuestion(session.Answer) error
	SetModel(model string)
	SetSpendRail(usd float64) error
	// Usage is what the conversation has spent so far, by the provider's own
	// figures, which its budget is measured against.
	Usage() session.Usage
	// ResolveConsentRemember answers one approval and says how long the answer
	// lasts; the app uses it for an always that wrote a rule first.
	ResolveConsentRemember(id uint64, allow bool, scope session.ConsentScope)
	// How hard the model is asked to think, per model.
	ReasoningFor(model string) string
	SetReasoningFor(model, level string)
	// The task graph's app reads and verbs (internal/session's task_app.go),
	// the move of a running reply to a task, and the job registry's notices.
	AppTasks() ([]session.AppTaskView, error)
	AppTask(id string) (session.AppTaskView, bool, error)
	AppTaskAction(intent session.AppTaskIntent) error
	// AppTaskActionReceipt is a note's or a brief's typed outcome
	// (internal/session's task_app_receipt.go): delivered, held, refused, or
	// unknown — never a sentence to classify.
	AppTaskActionReceipt(intent session.AppTaskIntent) session.AppTaskReceipt
	TaskRouting(id string, changes int) (session.TaskRoutingView, error)
	TaskRoutingAct(ctx context.Context, id string, act session.TaskRoutingAction) (session.TaskRoutingResult, error)
	TaskRoutingOptions(id string) (session.TaskRoutingOptions, error)
	AppQuickTasks() ([]session.AppQuickTaskView, error)
	AppQuickTaskAction(intent session.AppTaskIntent) ([]string, []string, error)
	MoveTurnToTask() error
	// Steer puts words into the running turn (internal/session's steer.go),
	// and RetryTask runs a failed task again.
	Steer(text string) (<-chan session.Event, error)
	RetryTask(id uint64) error
	JobNotices() ([]session.JobNotice, error)
	RerunProcess(id int) (session.JobNotice, error)
	Cancel(id string) (string, error)
}

// appOpenAsk is which conversation to open: a saved one by transcript, or a
// new one in a workspace. Minted is a folder this process minted a moment ago
// for agents.create: nobody else can be holding it, so it is never joined.
type appOpenAsk struct {
	jobManager         bool
	firstQuote         *provider.QuoteBudget
	Hosted             *appHostedOpen
	IntentSiblingNames func() []string
	Models             *session.ConversationModels
	AutomaticModels    *bool
	TeamListeningSince time.Time

	Workspace  string
	Transcript string
	Model      string
	New        bool
	Minted     bool
	// ClockS is how many seconds a proposed task waits before it starts on
	// its own: the app's own setting, never the terminal's.
	ClockS int
	// HoldInterruptedWork opens a chat waiting for Continue without carrying
	// on its recovered work ([session.Config.HoldInterruptedWork]).
	HoldInterruptedWork bool
	// AppToolsOnly opens the conversation off this computer, with the app's
	// tools and none of the engine's ([session.Config.AppToolsOnly]).
	AppToolsOnly bool
	// OffComputer opens it off this computer with the person's accounts, the
	// web and memory as well ([session.Config.OffComputer]).
	OffComputer bool
}

// appConn is an opened conversation and the one way to give it back.
type appConsentBatchResolver interface {
	ResolveConsentBatch(string, []session.Answer, func() error) error
}

type appConn struct {
	firstQuote         *provider.QuoteBudget
	projectTaskSubmits *appProjectTaskSubmits
	consentBatch       appConsentBatchResolver
	modelAvailability  appModelAvailabilityReader
	chatPictures       appChatPictureRenderer
	mediaTasks         liveTaskMediaReader
	hosted             *appHostedLink
	Note               string
	Interrupted        []string
	// UserMessages comes from the opener's replay, including compacted history.
	UserMessages int

	Conv       appConversation
	Workspace  string
	Transcript string
	Release    func()
	// Follow is the turns this connection did not start — the ones the
	// conversation starts on its own and the ones another window sends —
	// when the conversation is reached across a connection. Nil is a
	// conversation held in this process, which hands its own turns over
	// directly (appwakes.go).
	Follow func() <-chan remote.Following
	// Passes is the compaction passes asked for outside any turn, as their
	// events arrive (appcompaction.go); nil where the connection has none.
	Passes func() <-chan session.Event
	// Assembled says this process built the conversation itself, so the shared
	// engine half must be closed when the app leaves.
	Assembled bool
	// OlderModels says a host from before the main/fallback pair holds this
	// conversation, so its models cannot be set from here.
	OlderModels bool
	// Lent says this is a factory stage the factory owns, lent as a view
	// (app_lend.go): its model, posture and budget are not the app's to set.
	Lent bool
	// Remote says this is a LIVE VIEW of a chat another computer holds
	// (app_live_open.go): the conversation runs there, and its model, posture,
	// budget and client tools are that computer's to set, never this one's.
	Remote bool
	// Gone is closed when the connection is released, for what watches it and
	// must stop with it; nil where nothing does.
	Gone <-chan struct{}
	// Held says this desktop keeps the chat behind its holder door
	// ([appDeskHost]), so another computer may be in it and the keyboard may be
	// theirs. It is false with remote control off, which is the chat as it
	// always was.
	Held bool
}

type appOpener func(appOpenAsk) (*appConn, error)

// appHostDialTimeout bounds each host dial while looking for the one holding
// a conversation.
const appHostDialTimeout = 500 * time.Millisecond

// appHostJoinWait is one budget for discovering and joining an existing host.
var appHostJoinWait = 5 * time.Second

func appLaunchShape(ask appOpenAsk) *remote.LaunchShape {
	clock := ask.ClockS
	return &remote.LaunchShape{TeamListeningSince: ask.TeamListeningSince, Interactive: true, IntentNames: true, HandOverOnAsk: true, ProposalClockS: &clock, ChoiceClockS: clock, QuitGraceS: appQuitGraceS, LiveToolOutput: true, StandingOrders: true, QuickTasks: true, AppToolsOnly: ask.AppToolsOnly, OffComputer: ask.OffComputer}
}

// appOpenInProcess opens a conversation for the app. A saved conversation that
// a window's host already holds is JOINED there, as a second view of the same
// conversation, because opening it here as well would be a second writer on its
// journal. Everything else is built in this process.
func appOpenInProcess(ask appOpenAsk) (*appConn, error) {
	launch := appLaunchShape(ask)
	if conn, err := appJoinExisting(ask, launch); conn != nil || err != nil {
		if err == nil {
			err = enableAppConversationModels(conn.Conv)
			// AN OLDER HOST LOSES THE PAIR, NOT THE CONVERSATION: it stays
			// open and readable, and the person is told ([appBackend.openingNotices]).
			if appOlderHost(err) {
				conn.OlderModels, err = true, nil
			}
		}
		return conn, err
	}

	workspace := ask.Workspace
	transcript := ask.Transcript
	hello := remote.Hello{
		Workspace: workspace,
		Session:   transcript,
		New:       ask.New,
		Model:     ask.Model,
		// An app agent keeps the name its first message gave it: the engine's
		// own naming does not rename it afterwards.
		// And only the person moves a running reply to a task, and a proposed
		// task's clock is the app's, as is a suggested choice's.
		Launch: launch,
		// A chat waiting for Continue is opened to be looked at, never to
		// carry on by itself (appinterrupted.go).
		HoldInterruptedWork: ask.HoldInterruptedWork,
	}
	projectTaskSubmits := &appProjectTaskSubmits{}
	conn, err := appOpenAssembled(hello, func(h remote.Hello) (*remote.Engine, error) {
		// THE APP'S OWN OPENER FIRST, so a process half that failed for the
		// want of a key before the window handed one over is opened again
		// now; [assembleEngine] then finds it open. Without it a first
		// message sent after the key arrived failed on the memo's old error.
		if _, err := openAppEngineProcess(); err != nil {
			return nil, err
		}
		eng, err := assembleEngine(h, workspace, transcript, workspace, ask.IntentSiblingNames)
		if err == nil {
			eng.LocalSubmitContext = projectTaskSubmits.context(appTurnQuoteContext(chatStartSubmitContext(ask.firstQuote)))
			// In-process chats are the desktop's hot path. Remote surfaces keep
			// one frame per event until someone measures them.
			eng.DeltaWindow = remote.DefaultDeltaWindow
			err = enableAppConversationModels(eng.Agent, ask.Models)
		}
		if err == nil && ask.AutomaticModels != nil {
			if door, ok := eng.Agent.(interface{ SetAutomaticModels(bool) error }); ok {
				err = door.SetAutomaticModels(*ask.AutomaticModels)
			} else {
				err = fmt.Errorf("model selection policy is unsupported")
			}
		}
		return eng, err
	})
	if err == nil {
		conn.firstQuote = ask.firstQuote
		conn.projectTaskSubmits = projectTaskSubmits
	}
	return conn, err
}

// appOpenAssembled opens the conversation boot builds as the app's own, over
// one in-process attach, and returns the connection the app holds it by.
//
// WHEN REMOTE CONTROL IS ON the conversation is kept by a persistent session the
// desktop's holder door can hand to another computer's viewer ([appDeskHost]);
// when it is off, or the door could not start, it is the loopback it has always
// been. Either way the connection's release ends the chat, and what the app sees
// through it is the same.
func appOpenAssembled(hello remote.Hello, boot func(remote.Hello) (*remote.Engine, error)) (*appConn, error) {
	// The agent this boot built, kept so the app can tell when somebody else
	// closes it (below). Boot runs once, before the attach returns.
	var booted atomic.Pointer[closedAgent]
	var batchResolver atomic.Pointer[appConsentBatchResolver]
	var modelAvailability atomic.Pointer[appModelAvailabilityReader]
	var chatPictures atomic.Pointer[appChatPictureRenderer]
	var mediaTasks atomic.Pointer[liveTaskMediaReader]
	loop, held, err := deskHost.open(hello, func(h remote.Hello) (*remote.Engine, error) {
		eng, err := boot(h)
		if err == nil && eng != nil {
			if batch, ok := eng.Agent.(appConsentBatchResolver); ok {
				batchResolver.Store(&batch)
			}
			if reader, ok := eng.Agent.(liveTaskMediaReader); ok {
				mediaTasks.Store(&reader)
			}
			if renderer, ok := eng.Agent.(appChatPictureRenderer); ok {
				chatPictures.Store(&renderer)
			}
			if reader, ok := eng.Agent.(appModelAvailabilityReader); ok {
				modelAvailability.Store(&reader)
			}
			if c, ok := eng.Agent.(closedAgent); ok {
				booted.Store(&c)
			}
		}
		return eng, err
	})
	if err != nil {
		return nil, err
	}
	// AN AGENT THE APP OWNS CAN BE CLOSED UNDERNEATH IT. A paused factory stage
	// is booted here as the app's own conversation by a crew tick; when the
	// stage resumes, the stage maker takes the journal by closing this agent
	// (session.ReleaseIdleJournal), which a remote.Session is never told. Without a watch
	// the view is a zombie that stays held and the resumed stage's card reaches
	// nobody. The app owns this agent, so its own release closes it as before;
	// the watch only learns that somebody else did.
	stop := make(chan struct{})
	var once sync.Once
	release := func() {
		once.Do(func() {
			close(stop)
			// OFF THE DOOR FIRST, so nobody joins a chat that is closing.
			held.drop()
			held.endViewers()
			recordFinalSaveFailure(loop.Close())
			held.close()
		})
	}
	if c := booted.Load(); c != nil {
		watchAgentClosed(*c, stop, release)
	}
	conn := appConnOf(loop.Client, release, true)
	if batch := batchResolver.Load(); batch != nil {
		conn.consentBatch = *batch
	}
	if reader := mediaTasks.Load(); reader != nil {
		conn.mediaTasks = *reader
	}
	if renderer := chatPictures.Load(); renderer != nil {
		conn.chatPictures = *renderer
	}
	if reader := modelAvailability.Load(); reader != nil {
		conn.modelAvailability = *reader
	}
	if held != nil {
		// WHAT WATCHES THE KEYBOARD STOPS WITH THE CHAT ([appBackend.watchHeldDriver]).
		conn.Held, conn.Gone = true, stop
	}
	return conn, nil
}

// appJoinExisting joins only a conversation an engine already holds.
// A nil launch leaves that engine's launch policy untouched for a naming ask.
func appJoinExisting(ask appOpenAsk, launch *remote.LaunchShape) (*appConn, error) {
	if ask.Transcript != "" && !ask.Minted {
		// A CONVERSATION THE APP KEEPS OFF THIS COMPUTER IS NEVER JOINED OR
		// LENT (review of 2026-12-21). A join keeps the belt of the window
		// that opened it, because a join carries only a shell call's live
		// output (engine.go's JoinedWith): an Afi conversation resumed in a
		// terminal's codeaf would be held here with every engine hand while
		// the app said it was kept off. It is opened in this process with its
		// marks, or refused while another window holds it.
		if ask.AppToolsOnly || ask.OffComputer {
			if session.InUse(ask.Transcript) {
				return nil, appwire.Errorf(appwire.CodeConflict, "%s", appKeptHeldElsewhere)
			}
			return nil, nil
		}
		// A JOIN CARRIES THE APP'S LAUNCH, and the engine applies what of it a
		// conversation another window opened can carry (engine.go's JoinedWith).
		hello := remote.Hello{Workspace: ask.Workspace, Session: ask.Transcript, Join: true, Launch: launch}
		// A stage or a job's manager that this process already holds can
		// share its journal with the desk through a borrowed view.
		live := func() (*session.Agent, bool) {
			if ask.jobManager {
				return session.LiveAgentFor(ask.Transcript)
			}
			return liveStageFor(ask.Transcript)
		}
		if agent, ok := live(); ok {
			return appLendLive(agent, ask, hello)
		}
		deadline := time.Now().Add(appHostJoinWait)
		// Keep the workspace host's connect cap as well as the overall deadline.
		dialer := net.Dialer{Timeout: 2 * time.Second, Deadline: deadline}
		join := func(socket net.Conn, err error) *appConn {
			if socket == nil {
				return nil
			}
			if err == nil {
				err = socket.SetDeadline(deadline)
			}
			if err == nil {
				var client *remote.Client
				client, err = remote.Dial(socket, "", hello)
				if err == nil {
					if err = socket.SetDeadline(time.Time{}); err == nil {
						return appConnOf(client, func() { _ = client.Close() }, false)
					}
					_ = client.Close()
				}
			}
			_ = socket.Close()
			return nil
		}
		expired := func() bool { return !time.Now().Before(deadline) }
		unreachable := func() error {
			return appwire.Errorf(appwire.CodeUnreachable, "This chat didn’t answer from the other codeaf window. Try again, or continue there.")
		}
		if conn := join(appDialStartingHost(ask.Workspace, &dialer)); conn != nil {
			return conn, nil
		}
		if expired() {
			return nil, unreachable()
		}
		// HELD, BUT NOT BY THIS WORKSPACE'S HOST: a crew member a manager
		// started lives in its manager's host. Every host is asked, and the
		// one holding it answers; opening it here as well would be refused by
		// its journal's lock, and is never tried while somebody holds it.
		if session.InUse(ask.Transcript) {
			if agent, ok := live(); ok {
				return appLendLive(agent, ask, hello)
			}
			dialer.Timeout = appHostDialTimeout
			for _, path := range enginehost.Sockets() {
				if expired() {
					return nil, unreachable()
				}
				if conn := join(dialer.Dial("unix", path)); conn != nil {
					return conn, nil
				}
			}
			if expired() {
				return nil, unreachable()
			}
			return nil, appwire.Errorf(appwire.CodeConflict, "%s", appWindowConflict)
		}
	}
	return nil, nil
}

// appKeptHeldElsewhere is the refusal to open a conversation the app keeps
// off this computer while another window holds it.
const appKeptHeldElsewhere = "this conversation is open in another codeaf window, and the app keeps it off this computer, so it opens it only here; close it there, then open it again"

// appDialStartingHost keeps the host's brief remove-to-listen grace while
// bounding every connect and retry by the app's remaining join budget.
func appDialStartingHost(workspace string, dialer *net.Dialer) (net.Conn, error) {
	path, err := enginehost.SocketPath(workspace)
	if err != nil {
		return nil, err
	}
	const pause = 10 * time.Millisecond
	until := time.Now().Add(250 * time.Millisecond)
	if dialer.Deadline.Before(until) {
		until = dialer.Deadline
	}
	for {
		conn, err := dialer.Dial("unix", path)
		if err == nil {
			return conn, nil
		}
		transient := errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, os.ErrNotExist)
		if !transient || !time.Now().Before(until) {
			return nil, err
		}
		lockPath, lockErr := enginehost.LockPath(workspace)
		if lockErr != nil {
			return nil, err
		}
		file, lockErr := os.OpenFile(lockPath, os.O_RDWR, 0o600)
		if lockErr != nil {
			return nil, err
		}
		lockErr = filelock.Lock(file, true, true)
		if lockErr == nil {
			_ = filelock.Unlock(file)
		}
		_ = file.Close()
		if !filelock.IsBusy(lockErr) {
			return nil, err
		}
		if left := time.Until(until); left > 0 {
			time.Sleep(min(pause, left))
		}
	}
}

func appConnOf(client *remote.Client, release func(), assembled bool) *appConn {
	welcome := client.Welcome()
	users := 0
	if welcome.UserMessages != nil {
		users = *welcome.UserMessages
	} else {
		// An older holder can still answer from its replay rather than making
		// this process parse a second copy of its journal.
		history := client.Agent().EarlierHistory()
		for _, entry := range appRecordItems(session.Record{Earlier: history.Entries, Floor: history.Floor, Entries: client.Agent().Transcript()}) {
			if entry.Role == "user" {
				users++
			}
		}
	}
	return &appConn{Note: welcome.Note, Interrupted: welcome.Interrupted, UserMessages: users, Conv: client.Agent(), Workspace: welcome.Workspace, Transcript: welcome.SessionFile, Release: release, Follow: client.Follow, Passes: client.Passes, Assembled: assembled}
}

// appBackend is the [appwire.Engine] over this process's conversations.
type appBackend struct {
	chatStartMu     sync.Mutex
	chatStartQuotes map[string]appChatQuote

	pictureMu        sync.Mutex
	pictureQuotes    map[string]appChatPictureQuote
	picturePrices    func(context.Context, string) ([]catalog.MediaPrice, error)
	pictureChatRates func(context.Context, string) ([]catalog.ChatImageRates, error)

	// clientRunner is open while sync is on and this computer has a shared identity.
	clientRunner     atomic.Pointer[clientrun.Runner]
	clientInit       sync.Mutex
	clientCancel     context.CancelFunc
	clientDone       chan struct{}
	clientPhonesStop func()
	clientNamesMu    sync.Mutex
	clientNames      map[string]string

	// hostedUnsure is the hosted first messages (chat and client id) whose
	// send may have arrived on a session host that keeps no message ids
	// (hostedFirstFailed): never sent to that chat again without a look.
	hostedUnsure map[string]bool

	// Hosted views go straight to the wire and stay out of local inventory.
	hostedAgents    map[string]*appAgent
	hostedEmit      appwire.Emitter
	clientTools     appClientTools
	libraryWatch    sync.Once
	roleBuild       appRoleBuild
	knowledgeRecall appKnowledgeRecall
	// askContexts keeps asks.context's summaries; the three funcs are its
	// key, price and model call, nil for the real ones (appask_context.go).
	askContexts   appAskContexts
	askContextKey func() string
	// askContextModel is the summary's model (the afi role's, [afiModelFor]);
	// a test stands in for the settings file.
	askContextModel func() (string, error)
	askContextPrice func(context.Context, string, string) (factory.AfiPrice, error)
	askContextRun   func(ctx context.Context, key, model, input string, price factory.AfiPrice) (string, string, float64, error)
	libraryInboxMu  sync.Mutex
	pluginPauses    map[string]appPluginPause
	pluginOllama    appPluginOllama
	pluginAuth      map[string]*appPluginAttempt
	chats           appChats
	// credentials is what a door gave this launch to keep, waiting for the
	// app to take it (appkept_credentials.go).
	credentials appKeptCredentials
	pair        appPair
	drives      *driveBook
	sync        appSync
	syncPending map[string][]appSyncFact

	// devices observes existing sync traffic without starting a roster watch.
	devices            *appDevices
	stopSyncedSettings func()

	// restMemo is the task lists of members at rest, so reading them does not
	// hold their conversations (apprestmemo.go).
	restMemo  appRestMemo
	restSlots chan struct{}
	// waitReaders joins an explicit close's readers; nil waits on their signal.
	// Tests replace the wait to observe the unlocked admission gate.
	waitReaders func(<-chan struct{})

	// organizeProposer supplies a naming door when the backend is embedded without held conversations.
	organizeProposer session.TeamProposer
	organizeQuote    *appOrganizeQuote

	// factoryRooms runs this connection's one-time stamp of teams the factory made before the
	// stamp was kept (factoryStampStoredRooms).
	factoryRooms sync.Once
	// crewHistory holds the crew process-history walks (appcrewprocesspage.go).
	crewHistory crewHistory
	// searchWords reads every conversation's words for search.all; nil keeps
	// the messages group empty.
	searchWords appSearchWords
	// memoryStore is the memory store the Settings window lists; nil is memory
	// off.
	memoryStore appMemoryStore
	// orderStore is the automations store standing orders are kept in
	// (apporders.go); nil is standing orders off.
	orderStore appOrderStore
	// afi is personal Afi's brain while it runs (afibrain_host.go); nil is off.
	afi atomic.Pointer[afiHost]
	// stopPhases puts the engine's phase news back the way it was, and
	// stopProgress the factory runner's progress news (appfactory_progress.go).
	stopPhases   func()
	stopProgress func()
	// stopStages and stepStreams: the factory steps' events (appfactory_stepstream.go).
	stopStages  func()
	stepStreams map[string]*appStepStream
	// briefs takes the progress news of this machine's factory's jobs as
	// writes of their briefs (appfactory_brief_writer.go).
	briefs *briefDebounce
	// factories is the attached-factory registry (appfactory.go), made by the
	// first factory.* call.
	factories   *appFactoryHub
	factoryOnce sync.Once
	// clipboard is where a made invitation is copied (appfactory_links.go). Nil
	// is UNAVAILABLE, the production default; only useClipboard sets it.
	clipboard clipboard.Copier
	// local is the factory this engine serves or joined for its own person,
	// only once a window asks (appfactory_setup.go).
	local      appLocalFactory
	hostedOrgs appHostedOrgs
	// setupGitHub is the first run's browser sign-ins (appfactory_setup_github.go).
	setupGitHub appSetupGitHub
	// startedAt is when this backend was made, and lastResume what its start
	// carried on after the last quit, nil for nothing (apphealth.go). Both
	// are guarded by mu.
	startedAt  time.Time
	lastResume *appwire.HealthResume
	// stoppingAll is the agents a processes.stop_all is in flight for; a
	// second for the same agent is answered busy (appprocessactions.go).
	stoppingAll map[string]bool
	// profileDir is the profile whose teams are the crews, and the process's
	// own when empty; layer is the crews' app layer and crewRun the watch over
	// them, started by the first crew call.
	profileDir string
	crewOnce   sync.Once
	layer      *appCrewLayer
	crewRun    *appCrewRun
	emit       appwire.Emitter
	open       appOpener
	// listModels answers models.list for checks that must agree with it (a
	// factory step's model); nil is [appBackend.offeredModels]. Tests set it.
	listModels func() ([]appwire.Model, error)
	now        func() time.Time
	// after is the claim-expiry clock, replaceable without sleeping in tests.
	after         func(time.Duration, func()) func()
	closeRecovery appCloseRecovery
	footerMu      sync.Mutex
	turns         atomic.Uint64
	assembled     atomic.Bool

	// liveMu guards liveHosts, the roads to the other computers this process
	// holds live views on (app_live_open.go). It is a leaf lock: nothing else is
	// taken or called while it is held. liveViews counts the live agents, so the
	// hook every agents.* call goes through costs nothing when there are none.
	liveMu    sync.Mutex
	liveHosts map[string]*appLiveHost
	liveViews atomic.Int32

	// unreadSay is held from working an agent's unread and saved spend out
	// to saying them, so the last readings the window hears are the latest
	// (appunread.go). It is taken before mu and the app file's lock, never
	// under them.
	unreadSay sync.Mutex

	mu               sync.Mutex
	referenceWorkers int
	// unreadStart is when this process first asked about unread, the moment an
	// agent with no seen mark is read up to until the app file keeps one
	// (appunread.go); under mu.
	unreadStart time.Time
	// openAsks are the questions put to the person that are still open, by
	// agent and ask, with when each was first put (appunread.go); under mu.
	// They are kept apart from the agents' records, so a crew's ask said
	// before agents.list has made its agent's record still counts.
	openAsks map[string]map[string]time.Time
	// reportReads are the report reads in flight and reportCtx the context they
	// all run under, cancelled by Close (appprogramreport.go); both under mu.
	reportReads  int
	reportCtx    context.Context
	reportCancel context.CancelFunc
	referenceN   int // in-flight and staged reference snapshots, under mu
	agents       map[string]*appAgent
	closing      bool
	// closeClaimed is true once a Close has taken the teardown; closing alone
	// is also set by tests that only simulate a quit, and a Close that waited
	// on it would wait for a teardown nobody started.
	closeClaimed bool
	closedDone   chan struct{}

	// lineSays is when each working agent's live line was last said, under mu
	// (appliveline.go).
	lineSays map[*appAgent]*appLineSay

	sweepStop chan struct{}
	sweepDone chan struct{}

	// The factory outbox (appfactory_outbox.go), made on first use.
	outboxOnce    sync.Once
	factoryOutbox *appFactoryOutbox
	// left closes when Close begins, whatever started the leaving: the app's
	// pipe closing, its shutdown request, a signal or the app's process ending.
	// runApp bounds the leaving from that moment (appleave.go).
	left chan struct{}
	// leaving is runApp's cancellation, installed before the backend starts.
	leaving context.CancelFunc
	// hurryReceipts, when set, is called once as Close begins, so every
	// conversation's cut stream asks for its price once and is answered rather
	// than holding the quit through its seventy-second schedule
	// ([provider.HurryReceipts]). Only the app's own door sets it.
	hurryReceipts func()
	// spent is the last figure spend.changed said, so it is said on a change.
	spent float64
	// mint makes a new conversation's folder and answers its transcript path:
	// the one piece of agents.create that happens before the answer.
	mint func(workspace string, before ...func(string) error) (string, error)
	// unmint takes back a folder mint made when what it was made for was
	// refused (appteamstart.go); nil is [appUnmint].
	unmint func(transcript string)
	// commitStart rewrites a team start's claim to say its goal may be handed
	// over (appteamstartclaim.go); nil is [appStartClaims.commit].
	commitStart func(appStartClaims, appStartClaim) error
	// startMu is the one team start in flight (appteamstart.go): a second
	// concurrent start is refused busy, never queued.
	startMu sync.Mutex
	// starting is the request_id of the start in flight under startMu, read
	// under mu: a claim of it with no crew yet is that start, not a lost one.
	starting string
	// actions is the admission of session.act (appsessionactions.go): which
	// attempts are running, on which conversation.
	actions appActionGate
	// createAction and settleAction write a session action's claim
	// (appsessionactionclaim.go); nil is [appActionClaims.create] and
	// [appActionClaims.settle].
	createAction func(appActionClaims, appActionClaim) (bool, error)
	settleAction func(appActionClaims, appActionClaim) error
	// warmed closes when [appBackend.Warm] has finished, which Close waits
	// for: the process half it opens is closed after the backend is.
	warmed chan struct{}
	// keys are the keys the app handed over (appaccount.go); keyClient and
	// keyAddress replace the network and OpenRouter's API base in a test so
	// the key proof and model listing use the same server. Its listing answers
	// for any bearer, so only the key endpoint proves acceptance. The vendored
	// and codexBegin seams replace the other providers' descriptions and the
	// ChatGPT sign-in's browser flow.
	keyHealth        keyHealthCache
	monitorKeyHealth bool
	keys             *config.AppCredentials
	providerSave     sync.Mutex
	keyClient        *http.Client
	keyAddress       func(provider string) string
	vendored         func() []modelsource.Source
	codexBegin       func(context.Context) (codexConnectFlow, error)
	// balances is providers.balance's memory and lifetime (appproviderbalance.go),
	// made by the first ask.
	balances *appBalances
	// signIn is OpenRouter's browser sign-in waiting for the person, if any.
	signIn appSignIn
	// accountAuth is the ChatGPT account's sign-in, waiting or the last one to
	// end (appaccount_auth.go): its own slot, because it has an attempt and a
	// state the window reads, where OpenRouter's has neither.
	accountAuth *appAccountAuth
	// providerWarm closes when the latest fetch of the providers' model lists
	// is over ([appBackend.warmProviderModels]); models.list waits a moment for it.
	providerWarm chan struct{}
	// stopModelNotices removes the model completion subscription and joins
	// the initial catalog waiter and cancellable sender when this app closes.
	stopModelNotices func()
	// tellModels says models.changed through that subscription's queue;
	// ollamaRelist is the models of the Ollama service a turn's end should ask
	// the app to list again (not running, or a small window, at the last list),
	// ollamaRelisted those a turn has asked that for since, ollamaQuiet those
	// whose asked-for list still found them unloaded, ollamaToldWindow the
	// small window the first list after such a notice read, and ollamaSeen
	// what this app has seen of that service's models, for the lists after
	// ([appBackend.addModelLimits]).
	tellModels       func()
	ollamaRelist     map[string]bool
	ollamaRelisted   map[string]bool
	ollamaQuiet      map[string]bool
	ollamaToldWindow map[string]int
	ollamaSeen       *ollamalimits.Memory
	// state is the app's own file: setup, its settings, budgets and raises.
	state *appState
	// dayAuth is the daily limit's one-time hand-over from this file's old cap.
	dayAuth appDayAuthority
	// today replaces the usage ledger's figure for today in a test.
	today func(time.Time) float64
	// spendRowsPending holds one read of today's figure for rows written
	// together (watchSpendRows).
	spendRowsPending atomic.Bool
	// spendRestates hands saved-spend news off without taking mu or waiting
	// for the window (appspendsaved.go).
	spendRestates appSpendRestates
	// turnLong is how long a reply runs before turn.long ([appTurnLong]).
	turnLong time.Duration
	// inbox is every open ask as one list (appinbox.go); emit is its tap.
	inbox *appInbox
	// toolQuiet is how long a call runs before its row is said again with a
	// fresh tail ([appToolQuiet]).
	toolQuiet time.Duration
	// follows are the processes whose output the app is following.
	follows map[string]*appFollow
	// asleep says the Mac is asleep (power.sleep until power.wake).
	asleep bool
	// collections is the collections store (appcollections.go), opened by
	// the first call that finds a file to open and closed with the backend;
	// collectionsPath replaces where it is in a test.
	collectionsMu     sync.Mutex
	collections       *workspace.Store
	collectionsClosed bool
	collectionsPath   string
	// inboxMarks is Personal's For you marks (appinbox_marks.go), made by the
	// first call and closed with the backend; inboxMarksPath replaces where
	// they are kept in a test.
	inboxMarksMu     sync.Mutex
	inboxMarks       *factorystore.InboxMarksFile
	inboxMarksClosed bool
	inboxMarksPath   string
	// services is the app's one supervisor of kept-running processes
	// (appservices.go); nil is the capability absent.
	services *appServices
	// notices are the episodes' kept notices (appnotices.go), opened once.
	notices     *appNoticeLog
	noticesOnce sync.Once
}

// appAgent is every agent this process has heard of: listed off the disk,
// created or opened. live is nil while no conversation is held for it.
type appAgent struct {
	pictureRequest string // guarded by the backend mutex
	hosted         *appHostedRef
	// syncGate keeps startup facts ahead of later live drive notices.
	syncGate      sync.Mutex
	syncOutage    bool   // guarded by syncGate
	syncOutageSeq uint64 // identifies successive outage and recovery notices
	localNotices  map[string]bool
	windowMoved   bool
	// viewOpen preserves the person's open view through idle sweeps. Retiring
	// it would let its next read immediately take back the released hold.
	viewOpen bool
	// liveRemote is set once the agent has been opened as a live view of a chat
	// another computer holds (app_live_open.go); nil for every other agent.
	liveRemote *appLiveRemote
	// heldKeyboard is who holds the keyboard of this chat when it is held here
	// and another window than the desktop's own has it (app_held_keyboard.go);
	// nil says the desktop's window holds it. Guarded by the backend's lock.
	heldKeyboard *appwire.LiveDriver
	// crewHeld keeps an established crew hold due after its engine closes.
	crewHeld bool
	// openedReach is the marks the conversation held now was opened under
	// (appapptoolsonly.go, appoffcomputer.go). Guarded by the backend's lock.
	openedReach appReach
	// What it has said to the person (appunread.go): repliedAt its last
	// sealed answer and askedElsewhere the question another process is
	// waiting on (its open asks here are [appBackend.openAsks]); and
	// saidUnread the unread the app was last told.
	repliedAt      time.Time
	askedElsewhere time.Time
	saidUnread     bool
	// saidSpend is the saved figure last said in a dressed open/list answer or
	// agent.changed, never a cache for a later view. mu guards it; unreadSay
	// orders sayings.
	saidSpend float64

	// listening is when this light record began watching crew traffic.
	listening time.Time

	// readers keeps the held conversation alive until the last disk/owner read
	// returns. These fields are guarded by b.mu; pinning also holds gate.
	readers     int
	readersDone chan struct{}
	restRead    bool
	releasing   bool
	// gate serializes opening, work admission and release for this agent.
	gate       sync.Mutex
	nameGate   sync.Mutex // serializes a rename RPC and its view update
	view       appwire.Agent
	transcript string
	live       *appLive
	// lastLive keeps brief opens hot even when no lazy pass saw them live.
	lastLive time.Time
	// failed is the words of the last turn that ended in failure, which is
	// what agents.retry sends again; a turn that ends well clears it.
	failed string
	// failedKind is how that turn failed; a turn refused for money is run
	// again when the limit is raised.
	failedKind string
	// failedShown is what that turn's entry showed, when it carried
	// attachments: a retry sends the same words and shows the same message.
	failedShown *appSending
	// failedRead says the footer sidecar was already asked, once in this
	// process, for a failed turn an earlier run left behind ([appRecoverFailed]).
	failedRead bool
	// failedClient is the client id of a first message that failed before it
	// was handed to its conversation (bootFailed), which a retry carries: that
	// message never reached the accepted line, so its id is still unused.
	failedClient string
	// step is the title of the call the running turn is on, the live line
	// a crew's member row and the agent's own row show while it works.
	step string
	// boot is what agents.create asked of a conversation not yet open, taken
	// by whichever road opens it first; opening says one is being assembled.
	boot *appBoot
	// dials are what agents.create asked to set on the conversation before
	// its first turn, kept until an open has set them ([bootDials]).
	dials *appDials
	// jobEffort is the effort of the factory job whose own conversation this
	// is, read as it is opened: a job's chat its page left closed takes the
	// job's effort when a send or Reopen opens it again
	// ([appBackend.FactoryJobChats]).
	jobEffort func() string
	// jobModel is the model of the factory job whose manager this is: the
	// job's own, else its factory's default. A manager that has never been
	// opened starts on it ([jobManagerOpenModels]); one that has keeps the
	// pair saved on it.
	jobModel func() string
	opening  bool
	// openDone closes after initialization, including live publication and watchers.
	// Waiters can abandon an open without leaving a goroutine on the gate.
	openDone chan struct{}
	// starting says agents.create took a first message whose turn has not
	// started yet: the conversation is still being opened (bootAgent). While
	// it lasts the agent reads starting, and nothing waits on the gate the
	// open holds. stopAsked is a stop that came in that time, and early the
	// steers that did: the first turn is then never started, or the steers
	// are given to it the moment it runs ([appBackend.bootSettle]).
	starting  bool
	stopAsked bool
	early     []appEarlySteer
	// minted says this process made the conversation's folder (agents.create),
	// which is what lets it take a blank one away again at quit; briefed says
	// a crew's brief is on its way to it, the first message of a member a
	// manager started, which it reads off the crew's log rather than from the
	// person.
	minted  bool
	briefed bool
	// users is how many messages of the person's the transcript holds, which
	// is what an entry's id is counted from ([appUserEntryID]); counted says
	// it has been read.
	users   int
	counted bool
	// marks are the turn number and client id of each message of the
	// person's this process sent, by its place, so a listing can say them.
	marks map[int]appTurnMark
	// calls is the work log's record of this agent's tool calls (apptools.go).
	calls *appCallLog
	// queue is the person's messages waiting for the turn to end, attach the
	// attachments kept for the next message, and walk the last walk of the
	// workspace's files (appconvo.go).
	queue      []appQueued
	queueN     int
	attach     map[string]appAttach
	attachN    int
	referenceN int // in-flight and staged reference snapshots, under b.mu
	walk       *appWalk
}

// appTurnMark is what this process knows of one of the person's messages: the
// turn it opened and the client's own id for it. A conversation whose engine
// keeps the id on the message's line ([session.Submission.ClientID]) is read
// from there first; this id is the fallback for a line with none, and for a
// host that cannot keep one.
//
// IT IS NOT WHERE A MESSAGE'S WORDS OR ATTACHMENTS COME FROM. Those are on the
// message's own line in the record, written with it ([appSubmission]), so a
// listing reads them the same before a restart and after one.
type appTurnMark struct {
	turn     uint64
	clientID string
}

// appBoot is agents.create's ask, kept for the background open.
type appBoot struct {
	firstQuote *provider.QuoteBudget
	models     *session.ConversationModels
	automatic  *bool
	model      string
	budget     *float64
}

// appDials are the conversation's own dials agents.create named ("" leaves
// each to the scopes above it). Unlike the boot they stay until an open has
// set them, so a retry after a failed first open never runs without them.
type appDials struct {
	effort, posture string
}

// appEarlySteer is a steer that came while the agent was starting, kept for
// its first turn.
type appEarlySteer struct {
	text, clientID string
	shown          *appSending
}

// appFirst is a created agent's first message: the words the model is sent,
// and, when attachments rode on it, what its entry shows instead.
type appFirst struct {
	words, clientID string
	shown           *appSending
}

// appLive is one conversation the process holds.
type appLive struct {
	pictureEpoch string // guarded by the owning agent gate
	// replayJobs holds history facts recovered once, before the standing lane opens.
	replayJobs map[int]session.JobNotice

	conn       *appConn
	box        *appwire.Outbox
	stopTasks  func()
	stopTitles func()
	titlesDone chan struct{}
	running    bool
	// closeWake joins acceptance with the session consuming this keyed note;
	// either can arrive first over the loopback connection.
	closeWake *appCloseWake
	lastUse   time.Time
	pumpDone  chan struct{}
	lanesDone chan struct{}
	asksDone  chan struct{}
	stopAsks  func()
	tasks     map[string]appwire.Task
	// renders is the last record sent for each render, by id: the same news
	// arrives on the turn's stream and on the task lane, and each change is
	// said once (apprender.go).
	renders     map[string]appwire.Render
	mediaRecent []string
	mediaSeen   map[string]bool
	// artifactRecent and artifactSeen are mediaRecent's twin for deliverable
	// creations: a bounded window that drops the same append arriving on the
	// turn stream and the standing lane, never a cache of all history.
	artifactRecent []string
	artifactSeen   map[string]bool
	// asks are the open asks in the order they were raised, and questions the
	// engine's own question behind each, which is what an answer is built from.
	asks      []appwire.Ask
	questions map[string]session.Question
	// answered names the asks this app answered and the option it gave, so
	// their closing says so.
	answered map[string]string
	// consents are the approvals' calls as the turn announced them, by the
	// engine's question id: what an always is written down from.
	consents    map[uint64]appConsentCall
	savedScopes map[string]string
	// stopping says the person stopped the running turn.
	stopping bool
	// progressSaid is the ids of the factory runner's lines this conversation
	// last said live, newest last, at most [appProgressLook]
	// (appfactory_progress.go).
	progressSaid []string
	// money are the open budget asks this process raised itself, by ask id;
	// budgetAsked is the last budget level asked about, so it is asked once;
	// lastAnswer is the agent's last words, which a budget ask quotes.
	money       map[string]appMoneyAsk
	budgetAsked string
	lastAnswer  string
	// turn is the running turn's number and steps how many tool calls it has
	// made, which turn.long says.
	turn  uint64
	steps int
	// phases are the running tasks' phase words, quicks and conflicts the
	// quick tasks as last said and the files an undo found changed, and
	// processes and logs the processes as last said and their spools.
	phases map[string]string
	// said is what each running task last said about its present (the gap
	// it is closing, what it waits on, its own phase), calls the call each
	// is making right now, and pilots the way to stop watching each one.
	said      map[string]string
	calls     map[string]string
	pilots    map[string]func()
	quicks    map[string]appwire.Quick
	conflicts map[string][]string
	processes map[string]appwire.Process
	logs      map[string]string
	// slept are the processes a sleep stopped, said once on wake.
	slept []appSlept
	// steers counts the turn's steers; adopting is how many fallen-through
	// steers are about to become turns; batchDone are the answered calls of
	// each batch of asks; notes are the notes sent to each task not yet
	// read, and noteN counts them; closed says the conversation was let go.
	steers         int
	adopting       int
	batchDone      map[string][]appwire.BatchItem
	batchReceipted sync.Map
	batchEpoch     string
	notes          map[string][]appNotePending
	noteN          int
	// msgBase and noteBase are where the next turn's answer and notice counts
	// start, and lastN, lastMsgs and lastNotices are where the last turn left
	// them under the person's message it answered.
	msgBase, noteBase            int
	lastN, lastMsgs, lastNotices int
	stopWakes                    func()
	// stopPasses stops the pass lane's reader, and compacting says a pass
	// the app asked for is running (appcompaction.go).
	stopPasses func()
	compacting bool
	// retries counts the running turn's waits before a step is asked again,
	// retryPhase and retryUntil are the last one said, and retrySaid says the
	// next void attempt was already said with its countdown.
	retries    int
	retryPhase provider.Phase
	retryUntil time.Time
	retrySaid  bool
	closed     bool
}

// appConsentCall is the call one approval is about.
type appConsentCall struct {
	Tool string
	Args string
}

// needsYou is the one reading of "waiting on the person": an open ask, or the
// engine's own word for a wait the question lane does not carry. Callers hold
// b.mu.
func (live *appLive) needsYou() bool {
	return len(live.asks) > 0 || live.conn.Conv.NeedsPerson()
}

// restingState is what an agent with no turn running reads as. Callers hold
// b.mu.
func (live *appLive) restingState() string {
	if live.needsYou() {
		return appwire.StateNeedsYou
	}
	return appwire.StateIdle
}

func newAppBackend(emit appwire.Emitter, open appOpener) *appBackend {
	keys := config.AppCredentialSource()
	if keys == nil {
		keys = config.NewAppCredentials()
	}
	b := &appBackend{
		keys:       keys,
		state:      &appState{},
		chats:      appChats{publicationWake: make(chan struct{}, 1)},
		turnLong:   appTurnLong,
		toolQuiet:  appToolQuiet,
		follows:    map[string]*appFollow{},
		hostedEmit: emit,
		open: func(ask appOpenAsk) (*appConn, error) {
			if ask.Hosted != nil {
				return ask.Hosted.dial(ask)
			}
			return open(ask)
		},
		now: time.Now,
		after: func(d time.Duration, fn func()) func() {
			t := time.AfterFunc(d, fn)
			return func() { t.Stop() }
		},
		agents:     map[string]*appAgent{},
		restSlots:  make(chan struct{}, appRestReads),
		closedDone: make(chan struct{}),
		sweepStop:  make(chan struct{}),
		sweepDone:  make(chan struct{}),
		left:       make(chan struct{}),
		mint:       appMint,
	}
	b.startedAt = b.now()
	b.emit = b.newAppInbox(emit)
	// A CREDENTIAL A DOOR GAVE THIS LAUNCH IS HANDED TO THE APP TO KEEP
	// (config.AppCredentials.Keep, appkept_credentials.go), and comes back
	// with keys.set at the next.
	keys.OnKept(b.queueCredential)
	keys.OnSynced(b.queueSyncedCredential)
	b.stopSyncedSettings = b.listenSyncedSettings()
	b.devices = b.listenDevices()
	b.stopPhases = b.listenPhases()
	b.briefs = newBriefDebounce(appBriefDebounce, b.writeBriefLater)
	b.stopProgress = b.listenProgress()
	b.stopStages = b.listenStages()
	guard.Go("app/sweep", b.sweep)
	b.startLocalChatPublication()
	return b
}

// appMint makes a new conversation's folder in workspace, the very folder a
// host's new conversation is minted as, with the workspace stamped as where the
// person stood. It is a directory and a small file, so agents.create can answer
// with the agent's lasting id before anything slow happens.
func appMint(workspace string, before ...func(string) error) (string, error) {
	place, err := v3NextSessionFrom(session.Place{}, workspace, workspace, before...)
	if err != nil {
		return "", err
	}
	return place.Transcript(), nil
}

// appAgentID is a conversation's id from its transcript: the folder's name.
// A cell keeps its transcript one level down (<id>/.cell/transcript.jsonl), so
// the folder is session.DirOf's, never the transcript's parent: that parent is
// ".cell" for every cell conversation, and one id for all of them would make
// each new conversation answer for the others.
func appAgentID(transcript string) string {
	return filepath.Base(session.DirOf(filepath.Clean(transcript)))
}

// locked runs fn holding b.mu. Every critical section in this file goes
// through it or opens with a deferred unlock, so a panic a guard absorbs never
// leaves the lock held (internal/guard's lock law).
func (b *appBackend) locked(fn func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	fn()
}

// agent answers the record for id, making one if this is the first time.
func (b *appBackend) agent(id string) (a *appAgent) {
	b.locked(func() { a = b.agentLocked(id) })
	return a
}

// agentLocked answers the record for id, making one if this is the first time.
func (b *appBackend) agentLocked(id string) *appAgent {
	a := b.agents[id]
	if a == nil {
		a = &appAgent{view: appwire.Agent{ID: id, State: appwire.StateIdle}}
		b.agents[id] = a
	}
	return a
}

// rowView is an agent as the disk says it is.
func appRowView(row session.SessionRow) appwire.Agent {
	at := row.At
	if at.IsZero() {
		at = row.Created
	}
	state := appwire.StateIdle
	if row.Live {
		switch {
		case row.Presence.NeedsPerson():
			state = appwire.StateNeedsYou
		case row.Presence.State == session.PresenceWorking:
			state = appwire.StateWorking
		}
	}
	identity := row.ModelIdentity
	if identity != nil {
		copy := *identity
		if !row.Live {
			copy.Active, copy.Pending = "", false
		}
		identity = &copy
	}
	return appwire.Agent{ModelIdentity: identity, FactoryOwned: factoryOwnedConversation(row.Transcript), ID: row.ID, DID: row.AgentDID, Title: row.Title, Workspace: row.Workspace, WorkspaceOrigin: row.Origin, Model: row.Model, State: state, UpdatedAt: at}
}

// remember files what the disk said about an agent, without touching one this
// process is holding: a held conversation's own facts are newer than the disk's.
func (b *appBackend) remember(row session.SessionRow) appwire.Agent {
	b.watchCloseClaim(row.Dir)
	b.recoverFailed(row)
	createdBy := b.createdBy(row.ID)
	// Read freshness against this backend's clock, including in deterministic
	// tests, rather than trusting a row another reader dated earlier.
	row.Presence, row.Live = session.ReadSessionPresence(row.Dir, b.now())
	a, view := b.rememberHeld(row, createdBy)
	b.flushSync(a)
	b.locked(func() { view.Location = a.view.Location })
	return view
}

// rememberHeld files the row under both the chat inventory's lock and the
// backend's. Publish cannot miss an agent first remembered from a saved row:
// holding both makes its initial location agree with the inventory, and a later
// publication will see the new agent and send its location change.
func (b *appBackend) rememberHeld(row session.SessionRow, createdBy string) (*appAgent, appwire.Agent) {
	b.chats.mu.Lock()
	defer b.chats.mu.Unlock()
	b.mu.Lock()
	defer b.mu.Unlock()
	var location *appwire.Location
	if cached, ok := b.chats.byAgent[row.ID]; ok {
		location = chatLocation(cached)
	}
	a := b.agentLocked(row.ID)
	a.noteRowLocked(row.ReplyAt, appRowAskedAt(row))
	return a, b.rememberRowLocked(a, row, location, createdBy)
}

// rememberRowLocked lays the disk's row over the agent's record and answers
// the view it settles on. Callers hold b.mu.
func (b *appBackend) rememberRowLocked(a *appAgent, row session.SessionRow, location *appwire.Location, createdBy string) appwire.Agent {
	if a.transcript == "" {
		a.transcript = row.Transcript
		if a.view.Location == nil {
			a.view.Location = location
		}
	}
	disk := appRowView(row)
	disk.Location = a.view.Location
	disk.CreatedBy = createdBy
	if a.view.CreatedBy == "" {
		a.view.CreatedBy = createdBy
	}
	disk.Retryable = a.failed != "" && a.live == nil
	busyElsewhere := a.live == nil && (disk.State == appwire.StateWorking || disk.State == appwire.StateNeedsYou)
	// An agent this process is opening is its own word too: the disk has not
	// heard of its first turn yet.
	if a.opening || a.starting || (!busyElsewhere && (a.live != nil || a.view.State == appwire.StateClosed || a.view.State == appwire.StateStopped)) {
		// The DID is the disk's word: a conversation's identity is written
		// in its folder the first time it opens (session's agent_identity.go).
		if a.view.DID == "" {
			a.view.DID = row.AgentDID
		}
		view := a.view
		if view.Title == "" {
			view.Title = row.Title
		}
		return view
	}
	// A NAME THIS PROCESS KNOWS OUTLIVES A ROW THAT HAS NONE: a member a
	// manager started is named by its brief here, and its folder's row may
	// never say so, because a conversation does not name itself from a crew's
	// note (session's firstExchangeLocked).
	if disk.Title == "" {
		disk.Title = a.view.Title
	}
	a.view = disk
	return a.view
}

// find answers the agent for id, reading the disk for one this process has not
// heard of yet.
func (b *appBackend) find(id string) (*appAgent, error) {
	if session, org, ok := appwire.ParseHostedAgentID(id); ok {
		return b.findHosted(id, appHostedRef{org: org, session: session})
	}
	return b.findLocal(id)
}

func (b *appBackend) findLocal(id string) (*appAgent, error) {
	var a *appAgent
	held := false
	b.locked(func() {
		a = b.agents[id]
		held = a != nil && (a.transcript != "" || a.liveRemote != nil)
	})
	if held {
		// A cached transcript is not a lease on another window's working state.
		b.refreshElsewhere(a)
		return a, nil
	}
	row, ok := appRowOnDisk(id)
	if !ok {
		return nil, appwire.Errorf(appwire.CodeNotFound, "there is no conversation with id %s", id)
	}
	b.remember(row)
	b.mu.Lock()
	defer b.mu.Unlock()
	if a := b.agents[id]; a != nil {
		return a, nil
	}
	// The folder answered under another id: an old-style chat with a moved
	// copy ready is read back under its new id. No conversation has this one,
	// and a nil agent with no error crashed every caller that used it.
	return nil, appwire.Errorf(appwire.CodeNotFound, "there is no conversation with id %s", id)
}

// appRowOnDisk finds one conversation folder by id under the places root
// without walking every conversation on the machine: one directory listing and
// one stat per project.
func appRowOnDisk(id string) (session.SessionRow, bool) {
	if id == "" || id != filepath.Base(id) || strings.HasPrefix(id, ".") {
		return session.SessionRow{}, false
	}
	root := session.PlacesRoot()
	buckets, err := os.ReadDir(root)
	if err != nil {
		return session.SessionRow{}, false
	}
	for _, bucket := range buckets {
		if !bucket.IsDir() {
			continue
		}
		dir := filepath.Join(root, bucket.Name(), id)
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			continue
		}
		transcript := session.Place{Dir: dir}.Transcript()
		if row, ok := session.ReadRows([]string{transcript})[filepath.Clean(transcript)]; ok {
			return row, true
		}
		// A folder minted and never spoken in is still a conversation the app
		// may have created; its meta names the workspace.
		meta, err := session.LoadMeta(dir)
		if err != nil || meta.ID != id {
			continue
		}
		return session.SessionRow{ID: id, AgentDID: meta.AgentDID(), Dir: dir, Transcript: transcript,
			Title: meta.Title, Workspace: meta.Workspace, Owned: meta.Owned, Model: meta.Model,
			Archived: meta.Archived, Spend: meta.SpentUSD, At: meta.Created, Created: meta.Created}, true
	}
	return session.SessionRow{}, false
}

// ListAgents reads the disk and never opens a conversation.
func (b *appBackend) ListAgents(workspace string) ([]appwire.Agent, error) {
	b.startChatInventory()
	want := ""
	if strings.TrimSpace(workspace) != "" {
		want = filepath.Clean(workspace)
	}
	matches := func(where ...string) bool {
		if want == "" {
			return true
		}
		for _, w := range where {
			if w != "" && filepath.Clean(w) == want {
				return true
			}
		}
		return false
	}
	stale := b.idleCut()
	seen := map[string]bool{}
	var agents []appwire.Agent
	for _, row := range session.ReadWorld(session.PlacesRoot()).Sessions() {
		if appChatStaging(row.Dir) || row.DeletionPending || factoryOwnedConversation(row.Transcript) || !matches(row.Workspace, row.ProjectDir) {
			continue
		}
		seen[row.ID] = true
		agents = append(agents, b.listedView(row, stale))
	}
	// A CONVERSATION THE WALK DID NOT FIND IS LISTED ONLY ONCE SOMEBODY HAS
	// SAID SOMETHING IN IT. The walk skips a folder the person never spoke in,
	// so what this process holds beyond it is an agent made here whose first
	// words are on their way, a crew member a manager started, whose first
	// message is its brief, or a blank conversation, which is never listed
	// (appblank.go). The journal is read outside the lock.
	type beyondWalk struct {
		view       appwire.Agent
		transcript string
		said       bool
	}
	var beyond []beyondWalk
	b.locked(func() {
		for id, a := range b.agents {
			if !seen[id] && !a.view.FactoryOwned && !a.liveOnly() && !factoryOwnedConversation(a.transcript) && (a.live != nil || a.opening) && matches(a.view.Workspace) {
				beyond = append(beyond, beyondWalk{view: a.view, transcript: a.transcript, said: a.saidLocked()})
			}
		}
	})
	for _, held := range beyond {
		if held.said || appSpokenIn(held.transcript) {
			agents = append(agents, held.view)
		}
	}
	b.nameUntitled(agents)
	sort.SliceStable(agents, func(i, j int) bool { return agents[i].UpdatedAt.After(agents[j].UpdatedAt) })
	// UNREAD IS LEFT TO WHAT GOES TO THE WINDOW (agents.list): working it out
	// remembers it as said, and an agent only read here was told nothing.
	for i := range agents {
		b.dressState(&agents[i])
	}
	return agents, nil
}

// idleCut is the moment before which an idle agent nobody touched reads
// closed, and zero when the setting keeps every agent open.
func (b *appBackend) idleCut() time.Time {
	// AN AGENT NOBODY HAS TOUCHED FOR THE SETTING'S DAYS READS CLOSED: its
	// journal is kept, and opening or sending to it opens it again.
	idleDays := appIdleCloseDays
	_ = b.state.read(func(f *appStateFile) { idleDays = f.idleDays() })
	if idleDays <= 0 {
		return time.Time{}
	}
	return b.now().Add(-time.Duration(idleDays) * 24 * time.Hour)
}

// listedView is one conversation on disk as agents.list says it, before it
// is dressed: stale is [appBackend.idleCut].
func (b *appBackend) listedView(row session.SessionRow, stale time.Time) appwire.Agent {
	view := b.remember(row)
	if !stale.IsZero() && view.State == appwire.StateIdle && !view.UpdatedAt.IsZero() && view.UpdatedAt.Before(stale) && !b.held(view.ID) && !b.crewKeeps(view.ID) {
		view.State = appwire.StateClosed
	}
	view.SpentUSD, view.LastActiveAt = row.Spend, row.At
	b.tidyMarks(&view, row.Archived)
	return view
}

// CreateAgent answers a new agent AT ONCE and assembles its conversation
// behind the answer. With no workspace it is the person's home folder; with a
// budget the conversation's own spend limit is set before anything is spent;
// with words the first turn starts as soon as the conversation is open and the
// agent is named by them. A conversation that cannot be opened says so as a
// failed turn and a stopped agent.
func (b *appBackend) CreateAgent(ask appwire.CreateAsk) (appwire.Agent, error) {
	if ask.Org != "" {
		return b.createHostedAgent(ask)
	}
	if ask.Chat != "" {
		return appwire.Agent{}, appwire.Errorf(appwire.CodeBadParams, "chat names a chat on an organization's server; send org with it")
	}
	prep, err := b.prepareCreate(ask)
	if err != nil {
		return appwire.Agent{}, err
	}
	minted := ""
	if ask.BeforeMint != nil {
		minted, err = b.mint(prep.resolved, ask.BeforeMint)
		if err != nil {
			return appwire.Agent{}, err
		}
	}
	return b.commitCreate(prep, minted)
}

func (b *appBackend) commitCreate(prep appCreatePrep, minted string) (appwire.Agent, error) {
	ask := prep.ask
	view, launch, err := b.createAgentHeld(prep, minted)
	if err != nil {
		return appwire.Agent{}, err
	}
	if ask.BeforeStart != nil {
		if err := ask.BeforeStart(view); err != nil {
			a := b.agent(view.ID)
			b.locked(func() {
				a.opening, a.starting, a.boot = false, false, nil
				if a.openDone != nil {
					close(a.openDone)
					a.openDone = nil
				}
			})
			return view, err
		}
	}
	launch()
	return view, nil
}

// appCreatePrep is an agents.create made ready before anything exists: its
// folder resolved and every attachment read, ONCE. A caller that has to make
// something else true between the reading and the making (a team start, which
// commits its team in between) hands this value on rather than reading the
// attachments a second time, so a file that goes away in between cannot turn
// into a refusal after the thing it was refused for already exists.
type appCreatePrep struct {
	firstQuote       *provider.QuoteBudget
	roleInstructions string
	ask              appwire.CreateAsk
	resolved         string
	text             string
	kept             []appAttach
	// reads are the first message's reads as the record keeps them.
	reads []session.MessageRead
	// creation is what the first message states ([appSending.creation]):
	// an explicit none from [appBackend.prepareCreate], a crew's id when a
	// crew start sets it, nil for a bare open with no words.
	creation *session.CreationContext
}

// prepareCreate is everything agents.create can refuse, checked with nothing
// made: the workspace, shutdown, and every attachment read whole.
func (b *appBackend) prepareCreate(ask appwire.CreateAsk) (appCreatePrep, error) {
	if err := b.pairingWorkRefusal(); err != nil {
		return appCreatePrep{}, err
	}
	if err := (session.Submission{ClientID: ask.ClientID}).Check(); err != nil {
		return appCreatePrep{}, appEngineError(err)
	}
	resolved, err := b.createWorkspace(ask.Workspace)
	if err != nil {
		return appCreatePrep{}, appwire.Errorf(appwire.CodeBadParams, "%s", err.Error())
	}
	if b.isClosing() {
		return appCreatePrep{}, appwire.Errorf(appwire.CodeClosed, "codeaf is shutting down")
	}
	// EVERY ATTACHMENT IS READ BEFORE ANYTHING IS MADE: one that is malformed,
	// over a bound, or a file that is not there refuses the create whole, so a
	// refusal leaves no folder, no agent and no event behind it. It is a stat
	// per file, outside every lock.
	if err := appwire.CheckAttachSources(ask.Attachments); err != nil {
		return appCreatePrep{}, err
	}
	kept := make([]appAttach, 0, len(ask.Attachments))
	for _, source := range ask.Attachments {
		attach, err := b.prepareAttach(resolved, nil, appwire.Attachment{
			Kind: source.Kind, Path: strings.TrimSpace(source.Path), URL: strings.TrimSpace(source.URL),
		}, source.Text, true)
		if err != nil {
			return appCreatePrep{}, err
		}
		kept = append(kept, attach)
	}
	if err := appAttachChars(kept); err != nil {
		return appCreatePrep{}, err
	}
	// THE FIRST MESSAGE'S READS ARE CHECKED WHOLE WITH THE REST, as
	// agents.send checks them: a read that is refused makes nothing.
	reads, err := appKeptReads(ask.Reads)
	if err != nil {
		return appCreatePrep{}, err
	}
	if len(reads) > 0 && strings.TrimSpace(ask.Text) == "" && len(kept) == 0 {
		return appCreatePrep{}, appwire.Errorf(appwire.CodeBadParams, "reads need a first message to keep them on")
	}
	return appCreatePrep{ask: ask, resolved: resolved, text: strings.TrimSpace(ask.Text), kept: kept, creation: appNoTeam(), reads: reads}, nil
}

// createAgentHeld is [appBackend.CreateAgent] after its preparation and up to,
// and not including, the background open and first turn: it answers the agent
// and a launch that starts them. A caller that must make something else true
// BEFORE the first message can reach the model (a team the manager belongs to,
// and the durable record of the request that made it) holds the launch until
// it is, and never calls it when that fails. minted, when set, is the
// conversation folder's transcript the caller already made with b.mint; with
// it and no budget, nothing here can refuse.
func (b *appBackend) createAgentHeld(prep appCreatePrep, minted string) (appwire.Agent, func(), error) {
	ask, resolved, text, kept := prep.ask, prep.resolved, prep.text, prep.kept
	transcript := minted
	if transcript == "" {
		var err error
		if transcript, err = b.mint(resolved); err != nil {
			return appwire.Agent{}, nil, appEngineError(err)
		}
	}
	model := strings.TrimSpace(ask.Model)
	a := b.agent(appAgentID(transcript))
	if ask.BudgetUSD != nil && *ask.BudgetUSD > 0 {
		// The budget is the app's to keep: the engine's figure is the open
		// conversation's only, and it is bound again at every open.
		usd, id := *ask.BudgetUSD, appAgentID(transcript)
		err := b.state.write(func(f *appStateFile) error {
			if f.Budgets == nil {
				f.Budgets = map[string]float64{}
			}
			f.Budgets[id] = usd
			return nil
		})
		if err != nil {
			return appwire.Agent{}, nil, appEngineError(err)
		}
	}
	createdBy, err := b.keepCreatedBy(appAgentID(transcript), ask.CreatedBy)
	if err != nil {
		return appwire.Agent{}, nil, appEngineError(err)
	}
	// KEPT BEFORE THE AGENT CAN OPEN, so its first open is already off this
	// computer and every later one is too (appapptoolsonly.go).
	if ask.AppToolsOnly {
		if err := b.keepAppToolsOnly(appAgentID(transcript)); err != nil {
			return appwire.Agent{}, nil, appEngineError(err)
		}
	}
	if ask.OffComputer {
		if err := b.keepOffComputer(appAgentID(transcript)); err != nil {
			return appwire.Agent{}, nil, appEngineError(err)
		}
	}
	var view appwire.Agent
	first := appFirst{clientID: ask.ClientID}
	// A CONVERSATION KEPT OFF THIS COMPUTER IS SENT ITS FILES' WORDS, read
	// here, outside every lock (appattach_offcomputer.go). The create carries
	// no pictures, so every file is read as words or noted.
	offWords := ""
	if (ask.AppToolsOnly || ask.OffComputer) && len(kept) > 0 {
		offWords = appOffComputerWords(resolved, text, kept, nil)
	}
	b.locked(func() {
		// The attachments are numbered as staged ones are, so an id on the
		// first entry is never one a later chip is given.
		for i := range kept {
			a.attachN++
			kept[i].view.ID = "at" + strconv.Itoa(a.attachN)
		}
		first.words = appAttachWords(text, kept)
		if offWords != "" {
			first.words = offWords
		}
		if prep.roleInstructions != "" {
			first.words = "Saved role instructions:\n" + prep.roleInstructions + "\n\nFirst message and attachments:\n" + first.words
		}
		// THE PERSON'S OWN WORDS are what the entry and the record show when
		// they gave them, exactly as given, as agents.send keeps said; the
		// model is sent first.words either way.
		said := text
		if ask.Said != nil {
			said = *ask.Said
		}
		first.shown = appAttachShown(said, kept)
		if first.shown == nil && ask.Said != nil && first.words != "" {
			first.shown = &appSending{text: said}
		}
		// THE FIRST MESSAGE KEEPS ITS READS as a sent one does: the entry shows
		// what the app read for its references.
		if len(prep.reads) > 0 && first.words != "" {
			if first.shown == nil {
				first.shown = &appSending{text: said}
			}
			first.shown.reads = prep.reads
		}
		// The first words are the person's own message, so they state the
		// creation context the door knows: an explicit none for agents.create,
		// the crew's id for the goal crews.start hands its new manager.
		if first.words != "" && prep.creation != nil {
			if first.shown == nil {
				first.shown = &appSending{text: said, bare: true}
			}
			first.shown.creation = prep.creation
		}
		if prep.firstQuote != nil {
			if first.shown == nil {
				first.shown = &appSending{text: said, bare: true}
			}
			first.shown.firstQuote = prep.firstQuote
		}
		// What the app read to write the first message is kept on it, as
		// agents.send keeps a later message's reads.
		if first.words != "" && len(prep.reads) > 0 {
			if first.shown == nil {
				first.shown = &appSending{text: said}
			}
			first.shown.reads = prep.reads
		}
		a.transcript = transcript
		// THE NAME THE TAB DRAWS UNTIL THE ENGINE'S ARRIVES is the one the engine
		// itself writes at acceptance: the person's words, or the names of the
		// files they attached when they said nothing, cut to forty characters
		// (session.OpeningName). Attachment paths do not become file names.
		a.view.Title = session.OpeningName(text, appDescribedAll(kept))
		// A message of a link or a paste alone has no name of the person's to
		// represent: the tab draws what its chip says, as it always has, and the
		// engine leaves the conversation unnamed (intentname.go).
		if a.view.Title == "" && len(kept) > 0 {
			a.view.Title = session.FirstMessageName(kept[0].view.Title)
		}
		a.view.Workspace = resolved
		a.view.Model = model
		a.view.CreatedBy = createdBy
		a.view.AppToolsOnly = ask.AppToolsOnly
		a.view.OffComputer = ask.AppToolsOnly || ask.OffComputer
		a.view.State = appwire.StateIdle
		if first.words != "" {
			// STARTING, NOT WORKING: no turn runs until the conversation is open,
			// which on a large workspace takes a while (bootAgent).
			a.view.State = appwire.StateStarting
			a.view.Retryable = false
			a.starting, a.stopAsked, a.early = true, false, nil
		}
		a.view.UpdatedAt = b.now()
		a.boot = &appBoot{model: model, budget: ask.BudgetUSD, automatic: ask.AutomaticModels, models: ask.Models, firstQuote: prep.firstQuote}
		a.dials = nil
		if ask.Effort != "" || ask.ApprovalPosture != "" {
			a.dials = &appDials{effort: ask.Effort, posture: ask.ApprovalPosture}
		}
		a.opening, a.minted = true, true
		a.openDone = make(chan struct{})
		a.users, a.counted = 0, true
		view = a.view
	})
	view = b.stampAgentBudget(a)
	// A BLANK AGENT IS NOT ANNOUNCED. The caller has its answer; the first
	// words, or the name a manager's start gives a member, are what bring it
	// to every window (appblank.go).
	if first.words != "" {
		b.emit.Emit(appwire.EventAgentChanged, appwire.AgentChanged{Agent: view})
	}
	return view, func() { guard.Go("app/create", func() { b.bootAgent(a, first) }) }, nil
}

// bootAgent opens a created agent's conversation and starts its first turn,
// then settles what came for it while it was starting.
func (b *appBackend) bootAgent(a *appAgent, first appFirst) {
	started := b.bootOpen(a, first)
	// Outside the gate: a kept steer takes the ordinary road, which may take
	// the gate itself.
	b.bootSettle(a, started)
}

// bootOpen is bootAgent's part under the gate, and reports whether the first
// turn started.
func (b *appBackend) bootOpen(a *appAgent, first appFirst) bool {
	a.gate.Lock()
	defer a.gate.Unlock()
	view, opened, err := b.ensureLocked(a)
	stopped := false
	b.locked(func() { stopped = a.stopAsked })
	if err != nil {
		b.bootFailed(a, first, err)
		return false
	}
	if first.words == "" {
		// Opened blank, it is said only once something was said in it in
		// the meantime; otherwise its first words say it (appblank.go).
		said := false
		b.locked(func() { said = a.saidLocked() })
		if opened && said {
			b.emit.Emit(appwire.EventAgentChanged, appwire.AgentChanged{Agent: view})
		}
		return false
	}
	// A STOP THAT CAME WHILE IT WAS OPENING IS HONOURED: the first turn is
	// never started, so nothing runs that the person asked not to run.
	if stopped {
		b.bootStopped(a, first)
		return false
	}
	// The agent reads starting; the turn's own start says working.
	if _, err := b.startLocked(a, first.words, first.clientID, first.shown); err != nil {
		b.bootFailed(a, first, err)
		return false
	}
	return true
}

// bootSettle ends a created agent's starting. A stop that came after the
// check above and before the turn ran interrupts the turn at once; steers that
// came while it was starting are given to the running turn, in order.
func (b *appBackend) bootSettle(a *appAgent, started bool) {
	var stop bool
	var early []appEarlySteer
	var live *appLive
	var id string
	b.locked(func() {
		stop, early, live, id = a.stopAsked, a.early, a.live, a.view.ID
		a.starting, a.stopAsked, a.early = false, false, nil
	})
	if !started || live == nil {
		return
	}
	if stop {
		b.locked(func() { live.stopping = live.running })
		appStopByPerson(live.conn.Conv)
		return
	}
	for _, s := range early {
		if err := b.steer(id, s.text, s.clientID, s.shown); err != nil {
			// The turn ended before its steer could reach it, or its engine
			// refused one: the words are the next message instead, as a
			// steer that falls through is.
			b.queueEarly(a, live, s)
		}
	}
}

// queueEarly keeps a steer the first turn could not take as the next queued
// message, and sends it now if the turn has already ended.
func (b *appBackend) queueEarly(a *appAgent, live *appLive, s appEarlySteer) {
	var queued []appwire.Queued
	var id string
	b.locked(func() {
		a.queueN++
		a.queue = append(a.queue, appQueued{id: "q" + strconv.Itoa(a.queueN), text: s.text, clientID: s.clientID, shown: s.shown})
		queued, id = appQueuedOf(a.queue), a.view.ID
	})
	b.emit.Emit(appwire.EventQueueChanged, appwire.QueueChanged{Agent: id, Queued: queued})
	b.sendQueued(a, live)
}

// appStoppedBeforeStart is what a first message stopped while its
// conversation was opening says: it was never sent, and can be sent again.
const appStoppedBeforeStart = "stopped before it started; the message was not sent"

// bootStopped is a created agent stopped while it was starting: its first
// message was never handed to the conversation, so it is kept for agents.retry,
// the turn it would have been ends stopped, and the agent reads stopped.
func (b *appBackend) bootStopped(a *appAgent, first appFirst) {
	var view appwire.Agent
	b.locked(func() {
		if first.shown == nil || first.shown.firstQuote == nil {
			a.failed, a.failedKind, a.failedShown, a.failedClient = first.words, appwire.ErrorStopped, first.shown, first.clientID
			a.view.Retryable = true
		}
		a.boot = nil
		a.view.State = appwire.StateStopped
		a.view.UpdatedAt = b.now()
		view = a.view
	})
	turn := b.turns.Add(1)
	b.emit.Emit(appwire.EventTurnDone, appwire.TurnDone{Agent: view.ID, Turn: turn, ClientID: first.clientID, OK: false, Error: appStoppedBeforeStart, ErrorKind: appwire.ErrorStopped})
	b.emit.Emit(appwire.EventAgentChanged, appwire.AgentChanged{Agent: view})
}

// bootFailed is a created agent whose conversation could not be opened or
// started: a failed turn, and an agent that reads stopped. A failure BEFORE the
// words were handed to the conversation is one the person can retry: the retry
// sends the same words, shows the same attachments and carries the same client
// id, since the first attempt never reached the accepted line. A failure of the
// hand-over itself ([appUnsureSend]) is NOT armed for a retry: the host may
// have taken the words, and a retry could send them twice. It says so, and the
// accepted line is the client's to look for by its client id.
func (b *appBackend) bootFailed(a *appAgent, first appFirst, err error) {
	text := first.words
	words := err.Error()
	var wire *appwire.Error
	if errors.As(appEngineError(err), &wire) {
		words = wire.Message
	}
	kind := appwire.ErrorOther
	unsure := appSendUnsure(err)
	if unsure {
		kind = appwire.ErrorUncertain
		words = appUnsureWords + " (" + words + ")"
	}
	var view appwire.Agent
	b.locked(func() {
		if text != "" && !unsure && (first.shown == nil || first.shown.firstQuote == nil) {
			a.failed, a.failedKind, a.failedShown, a.failedClient = text, appwire.ErrorOther, first.shown, first.clientID
			a.view.Retryable = true
		}
		a.boot = nil
		if a.live == nil {
			a.view.State = appwire.StateStopped
		} else if a.view.State == appwire.StateStarting {
			a.view.State = a.live.restingState()
		}
		view = a.view
	})
	if text != "" {
		turn := b.turns.Add(1)
		b.emit.Emit(appwire.EventTurnDone, appwire.TurnDone{Agent: view.ID, Turn: turn, ClientID: first.clientID, OK: false, Error: words, ErrorKind: kind})
	}
	b.emit.Emit(appwire.EventAgentChanged, appwire.AgentChanged{Agent: view})
}

// appUnsureWords is what a person reads when words were handed to a
// conversation and no answer came back: they may have been sent.
const appUnsureWords = "this message may have been sent; look at the conversation before sending it again"

// appUnsureSend is a turn whose words were handed to the conversation and
// whose hand-over then failed: a dropped link or a host that took the message
// without saying how can both look like this, so the words MAY HAVE BEEN
// SENT. It wraps the wire error the send has always answered, so a caller that
// does not ask reads exactly what it read before; the first message of a
// created agent and agents.retry ask, and never offer such words again as
// though they were proven unsent.
type appUnsureSend struct{ err error }

func (e *appUnsureSend) Error() string { return e.err.Error() }
func (e *appUnsureSend) Unwrap() error { return e.err }

// appSendUnsure says err is a hand-over that may have delivered its words.
func appSendUnsure(err error) bool {
	var unsure *appUnsureSend
	return errors.As(err, &unsure)
}

// OpenAgent attaches a conversation to a saved agent and answers it.
func (b *appBackend) OpenAgent(id string) (appwire.Agent, error) {
	if _, _, hosted := appwire.ParseHostedAgentID(id); hosted {
		return b.openHostedAgent(id, false)
	}
	// Only a row already read for this paired identity can enable automatic
	// pull. Ordinary local opens and single-device homes add no relay request.
	handoff := b.idleHandoffEnabled()
	if handoff {
		row, found := b.chats.rowFor(id)
		if found && row.CanOpen && !row.Here {
			return b.takeAgent(appwire.TakeParams{Cell: row.Cell, Seen: appwire.Seen{Device: row.Seen.Device, Fence: row.Seen.Fence}}, true)
		}
	}
	// A chat this computer holds is opened here, and its files that failed to
	// arrive are fetched again as part of it ([appBackend.restartHeldFiles]). A
	// hover's prefetch ([appBackend.WarmAgent]) never gets this far on purpose: a
	// guess at a view starts no fetch.
	b.restartHeldFiles(id)
	view, err := b.openAgent(id, false)
	// A sender can reclaim the chat between listing and opening it. If the
	// list already shows that hold, a peer without a local copy gets the
	// same refusal as a peer that lost the race during the take.
	if handoff && isWireCode(err, appwire.CodeNotFound) {
		if row, ok := b.chats.rowFor(id); ok && !row.Here && row.LocalAgent == "" && row.Status == string(chatlist.Running) {
			return appwire.Agent{}, appLocationRefusal(chatLocation(row))
		}
	}
	return view, err
}

// rowFor is the last listed row for an agent id or a shared chat's cell id.
func (c *appChats) rowFor(id string) (appwire.ChatRow, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if row, found := c.byAgent[id]; found {
		return row, true
	}
	for _, row := range c.rows {
		if row.Cell == id {
			return row, true
		}
	}
	return appwire.ChatRow{}, false
}

// WarmAgent is OpenAgent for a window's guess at a view (a hover's prefetch):
// an agent in Closed or the archive is refused, never taken out again
// ([appwire.WarmOpener]). The check holds the agent's gate, as a close's mark
// does, so a warm open asked before a close and run after it is refused too.
func (b *appBackend) WarmAgent(id string) (appwire.Agent, error) { return b.openAgent(id, true) }

func (b *appBackend) openAgent(id string, warm bool) (appwire.Agent, error) {
	if _, _, hosted := appwire.ParseHostedAgentID(id); hosted {
		return b.openHostedAgent(id, warm)
	}
	if run, ok := automation.ParseRunConversationID(id); ok {
		row, err := b.findOrderBrief(id, run)
		if err != nil {
			return appwire.Agent{}, err
		}
		return appRowView(row), nil
	}
	a, err := b.findLocal(id)
	if err != nil {
		return appwire.Agent{}, err
	}
	// AN AGENT BEING OPENED IS ANSWERED AS IT STANDS, never after the open:
	// the open holds the gate for as long as it takes, which on a large
	// workspace is many seconds, and its own agent.changed says the rest.
	var view appwire.Agent
	busy := false
	b.locked(func() {
		view, busy = a.view, a.live == nil && (a.opening || a.starting)
		if busy {
			a.viewOpen = true
		}
	})
	if busy {
		view.SpentUSD = b.savedSpendOf(view.ID)
		return view, nil
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	if warm && b.tidied(id) {
		return appwire.Agent{}, appwire.Errorf(appwire.CodeConflict, "%s is closed; only opening it yourself or Reopen takes it out", id)
	}
	b.locked(func() { a.viewOpen = true })
	view, opened, err := b.ensureLocked(a)
	if err != nil {
		return appwire.Agent{}, err
	}
	if opened {
		b.emit.Emit(appwire.EventAgentChanged, appwire.AgentChanged{Agent: view})
	}
	b.startChatInventory()
	b.dress(&view)
	return view, nil
}

// ensure holds a conversation for a, opening it if none is held, and reports
// whether it had to.
func (b *appBackend) ensure(a *appAgent) (appwire.Agent, bool, error) {
	a.gate.Lock()
	defer a.gate.Unlock()
	return b.ensureLocked(a)
}

// ensureLocked is [appBackend.ensure] for a caller already holding a.gate.
func (b *appBackend) ensureLocked(a *appAgent) (appwire.Agent, bool, error) {
	if a.hosted != nil {
		return appwire.Agent{}, false, b.RefuseHostedAction(a.hosted.org)
	}
	// Opening includes initialization after b.open returns. Readers must not
	// queue on the gate in the gap before the live owner is ready.
	defer b.locked(func() {
		a.opening = false
		if a.openDone != nil {
			close(a.openDone)
			a.openDone = nil
		}
	})
	var moved bool
	var liveRemote *appLiveRemote
	b.locked(func() { moved, liveRemote = a.windowMoved, a.liveRemote })
	// A LIVE VIEW IS OPENED OVER THE LIVE DOOR, NEVER BUILT HERE: the chat runs
	// on another computer, so this process spends nothing on it, moves nothing
	// and is not held by the day's cap (app_live_open.go).
	if liveRemote != nil {
		return b.ensureLive(a, liveRemote)
	}
	if moved {
		return appwire.Agent{}, false, appwire.Errorf(appwire.CodeConflict, "%s", appWindowConflict)
	}
	if err := b.settleDayLimit(); err != nil {
		return appwire.Agent{}, false, appEngineError(err)
	}
	var view appwire.Agent
	var transcript, workspace string
	var boot *appBoot
	var jobModel func() string
	held := false
	b.locked(func() {
		view, held = a.view, a.live != nil
		transcript, workspace = a.transcript, a.view.Workspace
		jobModel = a.jobModel
		if !held {
			boot, a.boot = a.boot, nil
		}
	})
	if held {
		return view, false, nil
	}
	if b.isClosing() {
		return appwire.Agent{}, false, appwire.Errorf(appwire.CodeClosed, "codeaf is shutting down")
	}
	// A stored conversation carries its model even before another turn.
	// Opening without it would replace the saved choice with the profile default.
	ask := appOpenAsk{Workspace: workspace, Transcript: transcript, Model: view.Model, ClockS: appProposedClockS, jobManager: jobModel != nil}
	b.locked(func() { ask.TeamListeningSince = a.listening })
	ask.IntentSiblingNames = func() []string {
		var names []string
		b.locked(func() {
			var ids []string
			for id, other := range b.agents {
				if other != a && other.view.State != appwire.StateClosed && other.view.State != appwire.StateArchived && strings.TrimSpace(other.view.Title) != "" {
					ids = append(ids, id)
				}
			}
			sort.Strings(ids)
			for _, id := range ids {
				if len(names) == session.IntentSiblingNameLimit {
					break
				}
				names = append(names, b.agents[id].view.Title)
			}
		})
		return names
	}
	_ = b.state.read(func(f *appStateFile) { ask.ClockS = f.clock() })
	ask.HoldInterruptedWork = b.holdOpen(view.ID, transcript)
	// AN UNREADABLE MARK OPENS NOTHING (appapptoolsonly.go): the agent may be
	// one the app keeps off this computer, and opening it with the whole belt
	// is the one wrong answer.
	reach, err := b.reach(view.ID)
	if err != nil {
		return appwire.Agent{}, false, err
	}
	ask.AppToolsOnly, ask.OffComputer = reach.appToolsOnly, reach.offComputer
	if boot != nil {
		ask.Model, ask.Minted = boot.model, true
		ask.firstQuote = boot.firstQuote
		ask.AutomaticModels = boot.automatic
		ask.Models = boot.models
	}
	if ask.Models == nil && jobModel != nil {
		ask.Models = jobManagerOpenModels(jobModel(), appDefaultFallback(config.ProfileDir()))
	}
	// OPENING IS SAID WHILE IT LASTS, so a caller that only reads or stops
	// (agents.open, agents.stop, processes.list) does not queue on the gate
	// behind it ([appBackend.findCrewOwner]).
	b.locked(func() {
		a.opening = true
		if a.openDone == nil {
			a.openDone = make(chan struct{})
		}
	})
	conn, err := b.open(ask)
	if err != nil {
		var wire *appwire.Error
		if errors.As(err, &wire) && (wire.Code == appwire.CodeUnreachable || wire.Code == appwire.CodeConflict) {
			return appwire.Agent{}, false, wire
		}
		// Loopback errors may have crossed a codec and lost their Go type.
		// The journal lock still proves an ownership conflict in that case.
		if errors.Is(err, session.ErrSessionLocked) || session.InUse(transcript) {
			return appwire.Agent{}, false, appwire.Errorf(appwire.CodeConflict, "%s", err)
		}
		return appwire.Agent{}, false, appEngineError(err)
	}
	// What this open's belt is, so agents.set_app_tools_only and
	// agents.set_off_computer know whether a held conversation must be opened
	// again (appapptoolsonly.go, appoffcomputer.go). ONLY AN OPEN THIS PROCESS
	// BUILT carries the marks it asked for: a joined or lent conversation keeps
	// the belt its own window gave it, whatever this ask said.
	opened := appReach{}
	if conn.Assembled {
		opened = appReach{appToolsOnly: ask.AppToolsOnly, offComputer: ask.OffComputer}
	}
	b.locked(func() { a.openedReach = opened })
	// Opening an agent that was closed or put away takes it out again.
	b.unmarkTidy(view.ID)
	if boot != nil && boot.budget != nil && *boot.budget > 0 {
		if err := conn.Conv.SetSpendRail(*boot.budget); err != nil {
			conn.Release()
			return appwire.Agent{}, false, appEngineError(err)
		}
	}
	if err := b.bindBudgetConn(view.ID, conn); err != nil {
		conn.Release()
		return appwire.Agent{}, false, appEngineError(err)
	}
	var dials *appDials
	var jobEffort func() string
	b.locked(func() { dials, jobEffort = a.dials, a.jobEffort })
	if jobEffort != nil {
		if word := jobEffort(); word != "" {
			if dial, ok := conn.Conv.(interface{ SetConversationEffort(string) bool }); ok {
				dial.SetConversationEffort(word)
			}
		}
	}
	if err := bootDials(conn.Conv, dials); err != nil {
		conn.Release()
		return appwire.Agent{}, false, err
	}
	b.locked(func() {
		if a.dials == dials {
			a.dials = nil
		}
	})
	return b.hold(a, conn, workspace), true, nil
}

func (b *appBackend) newLive(conn *appConn, emit appwire.Emitter) *appLive {
	return &appLive{
		conn: conn, box: appwire.NewOutbox(emit), lastUse: b.now(),
		tasks: map[string]appwire.Task{}, lanesDone: make(chan struct{}), asksDone: make(chan struct{}),
		questions: map[string]session.Question{}, answered: map[string]string{},
		consents: map[uint64]appConsentCall{}, money: map[string]appMoneyAsk{},
		phases: map[string]string{}, quicks: map[string]appwire.Quick{}, conflicts: map[string][]string{},
		processes: map[string]appwire.Process{}, logs: map[string]string{},
		said: map[string]string{}, calls: map[string]string{}, pilots: map[string]func(){},
	}
}

// hold makes conn the agent's live conversation. Callers hold a.gate.
func (b *appBackend) hold(a *appAgent, conn *appConn, workspace string) appwire.Agent {
	if conn.Assembled {
		b.markAssembled()
	}
	live := b.newLive(conn, b.emit)
	replayTranscript := conn.Transcript
	if replayTranscript == "" {
		b.locked(func() { replayTranscript = a.transcript })
	}
	live.replayJobs = appReplayJobs(replayTranscript)
	startTitles := b.prepareTitles(a, live)
	title, model := conn.Conv.Title(), conn.Conv.Model()
	var modelIdentity *session.ModelIdentity
	if door, ok := conn.Conv.(interface{ ModelIdentity() session.ModelIdentity }); ok {
		state := door.ModelIdentity()
		modelIdentity = &state
		if state.Selected != "" {
			model = state.Selected
		}
	}
	effort := conn.Conv.ReasoningFor(model)
	if dial, ok := conn.Conv.(interface{ ConversationEffort() string }); ok {
		effort = dial.ConversationEffort()
	}
	approval := appApprovalOf(conn.Conv, replayTranscript)
	// A CONVERSATION WITH NO NAME OF ITS OWN THAT A CREW KNOWS goes by the
	// word its crew calls it, which for a member a manager started is its
	// brief's first words: held again after a relaunch, nothing else names it.
	if strings.TrimSpace(title) == "" {
		var id, known string
		b.locked(func() { id, known = a.view.ID, a.view.Title })
		if strings.TrimSpace(known) == "" {
			title = b.memberName(id)
		}
	}
	users := conn.UserMessages
	crewHeld := b.crewKeeps(a.view.ID)
	var view appwire.Agent
	b.locked(func() {
		if !a.counted {
			a.users, a.counted = users, true
		}
		a.view.Effort = effort
		a.view.Approval = approval
		a.view.ModelIdentity = modelIdentity
		if conn.Transcript != "" {
			a.transcript = conn.Transcript
		}
		if conn.Workspace != "" {
			workspace = conn.Workspace
		}
		a.view.Workspace = workspace
		if title != "" {
			a.view.Title = title
		}
		if model != "" {
			a.view.Model = model
		}
		// An agent whose first turn is on its way still reads starting: open
		// is not the same as running, and idle here would say it gave up.
		if !a.starting {
			a.view.State = live.restingState()
		}
		a.view.Context = appContextOf(conn.Conv)
		if a.view.UpdatedAt.IsZero() {
			a.view.UpdatedAt = b.now()
		}
		a.live = live
		a.lastLive = b.now()
		a.crewHeld = a.crewHeld || crewHeld
		view = a.view
	})
	b.holdClientTools(a, live)
	startTitles()
	b.flushSync(a)
	b.locked(func() { view = a.view })
	b.openingNotices(a, conn)
	if conn.Held {
		b.watchHeldDriver(a, conn)
	}
	lane, stop := conn.Conv.WatchTaskUpdates()
	live.stopTasks = stop
	id := view.ID
	guard.Go("app/tasks", func() {
		defer close(live.lanesDone)
		for event := range lane {
			b.workEvent(id, live, event)
		}
	})
	questions, stopQuestions := conn.Conv.WatchQuestions()
	live.stopAsks = stopQuestions
	live.stopWakes = b.watchWakes(a, live)
	live.stopPasses = b.watchPasses(a, live)
	guard.Go("app/asks", func() {
		defer close(live.asksDone)
		for event := range questions {
			b.questionEvent(a, id, live, event)
		}
		// A LANE THAT ENDS WHILE THE CONVERSATION IS STILL HELD IS A DEAD
		// CONNECTION: letting go stops the lane only after taking the
		// conversation away, so the only other way it ends is the engine
		// behind it going (internal/remote's bury finishes every lane).
		b.died(a, live)
	})
	return view
}

// appAskID scopes connection questions to their agent because plugin completion events carry only this id.
func appAskID(agent string, q session.Question) string {
	id := string(q.Kind) + ":" + q.Token()
	if q.Kind == session.QuestionConnect {
		return agent + "/" + id
	}
	return id
}

// appAskOf is the engine's question as the app's ask.
func appAskOf(agent string, q session.Question) appwire.Ask {
	ask := appwire.Ask{ID: appAskID(agent, q), Agent: agent, Kind: appwire.AskQuestion, Title: strings.TrimSpace(q.Head), Detail: strings.TrimSpace(q.Reason)}
	if q.Kind == session.QuestionConsent {
		ask.Kind, ask.Subkind = appwire.AskApproval, appwire.SubkindPermission
		ask.Irreversible = q.Stakes == session.StakesIrreversible
		ask.Scopes, ask.AlwaysAsk, ask.Outside = q.ConsentScopes, q.AlwaysAsk, q.Outside
	}
	if q.Kind == session.QuestionKeep {
		ask.Kind, ask.Subkind = appwire.AskApproval, appwire.SubkindKeepRunning
		ask.KeepRunning = appKeepFacts(q)
	}
	if q.Kind == session.QuestionConsent && q.Crew != nil {
		// A CREW REACH IS ASKED EVERY TIME (session's team_reach.go): no saved
		// rule answers it, so the card offers none to save.
		ask.Scopes, ask.AlwaysAsk, ask.Outside = nil, "", ""
		ask.CrewReach = appCrewReach(*q.Crew)
	}
	for _, option := range appOptionsOf(q) {
		if option.id == appwire.OptionAlways && q.Kind == session.QuestionConsent && len(ask.Scopes) == 0 {
			continue
		}
		ask.Options = append(ask.Options, appwire.AskOption{ID: option.id, Label: option.label})
	}
	ask.Subject = appAskSubject(agent, q.Subject)
	ask.Questions = appAskQuestionsOf(q.Questions)
	if q.SecretAnswer() {
		ask.Secret = &appwire.AskSecret{Placeholder: strings.TrimSpace(q.Input.Prompt)}
		// Only the model's own question keeps what was typed in a file
		// (session's secret_request.go); every other secret box hands it to its
		// lane.
		if q.Kind == session.QuestionAsk {
			ask.Secret.KeepsForS = int(session.SecretKeepFor / time.Second)
		}
	}
	return ask
}

// appCrewReach is a crew reach in the app's words.
func appCrewReach(reach session.CrewReach) *appwire.CrewReach {
	out := &appwire.CrewReach{Kind: reach.Kind, Text: reach.Text, To: make([]appwire.CrewReachTo, 0, len(reach.To))}
	for _, to := range reach.To {
		out.To = append(out.To, appwire.CrewReachTo{Handle: to.Handle, Crew: to.Crew})
	}
	return out
}

// appAskQuestionsOf is a question's several questions in the app's words,
// each saying whether it takes words beside its options.
func appAskQuestionsOf(items []session.AskItem) []appwire.AskItem {
	var out []appwire.AskItem
	for _, item := range items {
		other := item.AllowsOther()
		row := appwire.AskItem{ID: item.ID, Question: item.Question, AllowOther: &other, Optional: item.Optional}
		for _, option := range item.Options {
			row.Options = append(row.Options, appwire.AskItemOption{ID: option.ID, Label: option.Label, Recommended: option.Recommended, Detail: option.Detail})
		}
		out = append(out, row)
	}
	return out
}

// appAskSubject is what a question is about, in the app's words: an order is
// an automation named by its id, a task node by its app task id.
func appAskSubject(agent string, s session.SubjectRef) *appwire.AskSubject {
	switch s.Kind {
	case session.SubjectOrder:
		return &appwire.AskSubject{Kind: appwire.SubjectAutomation, Ref: s.Ref}
	case session.SubjectNode:
		return &appwire.AskSubject{Kind: appwire.SubjectTask, Ref: appTaskID(agent, s.ID)}
	case session.SubjectCall:
		return &appwire.AskSubject{Kind: appwire.SubjectCall, Ref: s.CallID}
	case session.SubjectRun:
		return &appwire.AskSubject{Kind: appwire.SubjectRun, Ref: s.Ref}
	case session.SubjectPage:
		return &appwire.AskSubject{Kind: appwire.SubjectPage, Ref: s.Name}
	case session.SubjectAccount:
		return &appwire.AskSubject{Kind: appwire.SubjectAccount, Ref: s.Ref}
	}
	return nil
}

// appOption is one answer as the app names it, with the engine key behind it.
type appOption struct {
	id, key, label string
}

// appOptionsOf is a question's answers in the app's names. A permission's are
// allow_once, deny and always, in that order, and always is left off a call
// that cannot be undone. Any other question keeps the engine's own keys, and so
// does a permission whose answers are not the three the gate offers.
func appOptionsOf(q session.Question) []appOption {
	var plain []appOption
	for _, option := range q.Options {
		plain = append(plain, appOption{id: option.Key, key: option.Key, label: option.Label})
	}
	if keep, ok := appKeepOptions(q); ok {
		return keep
	}
	if q.Kind != session.QuestionConsent {
		return plain
	}
	byID := map[string]appOption{}
	for _, option := range q.Options {
		action, known := session.AnswerFromKey(session.QuestionConsent, option.Key)
		if !known {
			return plain
		}
		id := appwire.OptionAllowOnce
		switch {
		case !action.Allow:
			id = appwire.OptionDeny
		case action.Scope == session.ConsentToolSession:
			id = appwire.OptionAlways
		}
		if _, twice := byID[id]; twice {
			return plain
		}
		byID[id] = appOption{id: id, key: option.Key, label: option.Label}
	}
	var mapped []appOption
	for _, id := range []string{appwire.OptionAllowOnce, appwire.OptionDeny, appwire.OptionAlways} {
		option, offered := byID[id]
		if !offered || (id == appwire.OptionAlways && q.Stakes == session.StakesIrreversible) {
			continue
		}
		mapped = append(mapped, option)
	}
	return mapped
}

// appOptionNamed finds the answer the app named by its id.
func appOptionNamed(q session.Question, id string) (appOption, bool) {
	for _, option := range appOptionsOf(q) {
		if option.id == id {
			return option, true
		}
	}
	return appOption{}, false
}

// appOptionOfKey is the app's name for an answer the engine reports by key.
func appOptionOfKey(q session.Question, key string) string {
	for _, option := range appOptionsOf(q) {
		if option.key == key {
			return option.id
		}
	}
	return ""
}

// appReceipt is the line a closed ask leaves in the conversation: what was
// decided, by whom, and when, in the person's own clock.
func appReceipt(by, option string, answer *session.Answer, at time.Time) string {
	word := "Answered"
	switch option {
	case appwire.OptionAllowOnce:
		word = "Allowed once"
	case appwire.OptionDeny:
		word = "Denied"
	case appwire.OptionAlways:
		word = "Always allowed"
	case appwire.OptionAllow:
		word = "Kept running"
	case appwire.OptionAllowNever:
		word = "Kept running, never restarted"
	case appwire.ResolvedDismissed:
		word = "Dismissed"
	}
	who := "you"
	switch by {
	case appwire.ClosedByStopped:
		return "Not answered · the agent stopped · " + at.Local().Format("15:04")
	case appwire.ClosedByElsewhere:
		if answer == nil {
			return "No longer needed · " + at.Local().Format("15:04")
		}
		if answer.DecidedBy == session.DecidedByDial {
			who = "your settings"
		}
	}
	return word + " · " + who + " · " + at.Local().Format("15:04")
}

// questionEvent keeps the open asks in step with the question lane and says
// every change on the wire, the agent's state with it.
func (b *appBackend) questionEvent(a *appAgent, id string, live *appLive, event session.Event) {
	if event.Question == nil {
		return
	}
	q := *event.Question
	if q.Kind == session.QuestionConsent && q.ConsentScopes == nil && q.AlwaysAsk == "" {
		var call appConsentCall
		b.locked(func() { call = live.consents[q.ID] })
		if call.Tool == "" {
			call.Tool = q.Subject.Name
		}
		q.ConsentScopes, q.AlwaysAsk = config.ApprovalScopes(call.Tool, json.RawMessage(call.Args))
		if q.Stakes == session.StakesIrreversible && q.AlwaysAsk == "" {
			q.ConsentScopes, q.AlwaysAsk = nil, "critical"
		}
	}
	askID := appAskID(id, q)
	switch event.Kind {
	case session.EventQuestion:
		if q.Subject.Kind == session.SubjectCall {
			b.callAsked(a, id, live, q.Subject.CallID, askID)
		}
		ask := appAskOf(id, q)
		appAskFacts(id, &ask, q)
		restated, changed, moved := false, false, false
		var view appwire.Agent
		b.locked(func() {
			ask.HoldingUp = askHoldingUpLocked(live, ask)
			if _, open := live.questions[askID]; open {
				// Identical subscription replays say nothing new. A changed
				// question, such as a held clock, restates the same ask id.
				restated = true
				live.questions[askID] = q
				ask.Batch, _ = b.batchLocked(live, q)
				if len(ask.Batch) > 0 {
					ask.BatchRev = live.approvalBatchRevision(q.Batch)
				}
				for i := range live.asks {
					if live.asks[i].ID == askID {
						ask.Later = live.asks[i].Later
						changed = !reflect.DeepEqual(live.asks[i], ask)
						live.asks[i] = ask
					}
				}
				return
			}
			live.questions[askID] = q
			live.asks = append(live.asks, ask)
			view, moved = b.restateLocked(a, live)
		})
		if restated && !changed {
			return
		}
		live.box.Event(appwire.EventAskOpened, appwire.AskOpened{Ask: ask})
		if !restated {
			b.noteHostedQuestion(a, ask)
		}
		if q.Kind == session.QuestionConnect {
			live.box.Event(appwire.EventPluginsNeeded, appwire.PluginsNeeded{Agent: id, Plugin: q.Subject.Name, Why: q.Reason, AskID: askID})
		}
		if moved {
			live.box.Event(appwire.EventAgentChanged, appwire.AgentChanged{Agent: view})
		}
		b.restateBatch(live, q)
	case session.EventQuestionAnswered, session.EventQuestionWithdrawn:
		open, moved := false, false
		by, option := appwire.ClosedByElsewhere, ""
		var answer *session.Answer
		var scope string
		var view appwire.Agent
		b.locked(func() {
			if _, open = live.questions[askID]; !open {
				return
			}
			if event.Kind == session.EventQuestionAnswered {
				answer = event.Answer
				if answer == nil {
					answer = &session.Answer{}
				}
				option = appOptionOfKey(live.questions[askID], answer.Key)
				if _, batched := live.batchReceipted.Load(askID); batched {
					by = appwire.ClosedByApp
				}
			}
			if given := live.answered[askID]; given != "" {
				by, option = appwire.ClosedByApp, strings.TrimPrefix(given, appAnsweredMark)
				if answer == nil {
					answer = &session.Answer{}
				}
			}
			scope = live.savedScopes[askID]
			delete(live.savedScopes, askID)
			b.dropAskLocked(live, askID)
			view, moved = b.restateLocked(a, live)
		})
		if !open {
			return
		}
		at := b.now()
		words := appReceipt(by, option, answer, at)
		// HANDED BACK, the agent's own pick answered it, and the receipt says so.
		if picked, decided := strings.CutPrefix(option, appDecideMark); decided {
			option = "you_decide"
			words = "You let it decide · it chose " + picked + " · " + at.Local().Format("15:04")
		}
		// A PROPOSAL ITS CLOCK STARTED closes with no answer from anybody; the
		// task it became, already said, is what tells it from one taken back.
		if q.Kind == session.QuestionTask && answer == nil {
			var task appwire.Task
			known := false
			b.locked(func() { task, known = live.tasks[appTaskID(id, q.ID)] })
			// THE WITHDRAWAL'S OWN WORD WINS: the task lane is read apart from
			// the question lane, so the task's update may not be here yet.
			started := q.Withdrawn != nil && q.Withdrawn.Started
			if started || known && !task.Proposed && task.State != appwire.TaskFailed {
				// THE RECEIPT SAYS HOW LONG THE CLOCK WAS, so a person reading it
				// later knows what they had to answer in.
				clock := appProposedClockS
				_ = b.state.read(func(f *appStateFile) { clock = f.clock() })
				words = "Started on its own after " + strconv.Itoa(clock) + "s · " + at.Local().Format("15:04")
			}
		}
		live.box.Event(appwire.EventAskClosed, appwire.AskClosed{Agent: id, ID: askID, By: by, Option: option, At: at})
		if q.Kind == session.QuestionConnect {
			live.box.Event(appwire.EventPluginsNeededDone, appwire.PluginsNeededDone{AskID: askID})
		}
		receipt := appwire.Entry{ID: appReceiptEntryID(askID), Agent: id, Kind: appwire.EntryReceipt, At: at, Text: words}
		if scope != "" {
			receipt.Text = "Always allowed · " + scope + " · you · " + at.Local().Format("15:04")
			receipt.Link = &appwire.EntryLink{Label: "Settings › Permissions", Target: "settings:permissions"}
		}
		if _, batched := live.batchReceipted.LoadAndDelete(askID); !batched {
			_ = b.keepAppEntry(a, receipt, q.Subject.CallID)
			live.box.Event(appwire.EventEntryAdded, appwire.EntryAdded{Entry: receipt})
		}
		if moved {
			live.box.Event(appwire.EventAgentChanged, appwire.AgentChanged{Agent: view})
		}
	}
}

// dropAskLocked forgets one ask. Callers hold b.mu.
func (b *appBackend) dropAskLocked(live *appLive, askID string) {
	if q, ok := live.questions[askID]; ok && q.Kind == session.QuestionConsent {
		delete(live.consents, q.ID)
	}
	delete(live.savedScopes, askID)
	delete(live.money, askID)
	delete(live.questions, askID)
	delete(live.answered, askID)
	kept := live.asks[:0]
	for _, ask := range live.asks {
		if ask.ID != askID {
			kept = append(kept, ask)
		}
	}
	live.asks = kept
}

// restateLocked recomputes a held agent's state after its asks moved, and
// reports whether it changed. Callers hold b.mu.
func (b *appBackend) restateLocked(a *appAgent, live *appLive) (appwire.Agent, bool) {
	if a.live != live {
		return a.view, false
	}
	state := live.restingState()
	if live.running && state == appwire.StateIdle {
		state = appwire.StateWorking
	}
	if state == a.view.State {
		return a.view, false
	}
	a.view.State = state
	return a.view, true
}

// died is a held conversation whose engine went away without being let go:
// the agent reads stopped, its open asks close as stopped, and the next send
// opens the conversation again.
func (b *appBackend) died(a *appAgent, live *appLive) {
	mine := false
	var view appwire.Agent
	var asks []appwire.Ask
	pluginAsks := map[string]bool{}
	b.locked(func() {
		if mine = a.live == live; !mine {
			return
		}
		a.live = nil
		a.lastLive = b.now()
		a.view.State = appwire.StateStopped
		view = a.view
		asks = live.asks
		for id, q := range live.questions {
			if q.Kind == session.QuestionConnect {
				pluginAsks[id] = true
			}
		}
		live.asks, live.questions = nil, map[string]session.Question{}
	})
	if !mine {
		return
	}
	at := b.now()
	for _, ask := range asks {
		if pluginAsks[ask.ID] {
			live.box.Event(appwire.EventPluginsNeededDone, appwire.PluginsNeededDone{AskID: ask.ID})
		}
		live.box.Event(appwire.EventAskClosed, appwire.AskClosed{Agent: view.ID, ID: ask.ID, By: appwire.ClosedByStopped, At: at})
		live.box.Event(appwire.EventEntryAdded, appwire.EntryAdded{Entry: appwire.Entry{
			ID: appReceiptEntryID(ask.ID), Agent: view.ID, Kind: appwire.EntryReceipt, At: at, Text: appReceipt(appwire.ClosedByStopped, "", nil, at),
		}})
	}
	live.box.Event(appwire.EventAgentChanged, appwire.AgentChanged{Agent: view})
	guard.Go("app/finish", func() { b.finish(live) })
}

// held says this process holds a conversation for the agent id.
func (b *appBackend) held(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	a := b.agents[id]
	return a != nil && (a.live != nil || a.opening)
}

// live answers the agent's held conversation, or nil.
func (b *appBackend) liveOf(a *appAgent) *appLive {
	b.mu.Lock()
	defer b.mu.Unlock()
	return a.live
}

// Send starts one turn, opening the conversation first if it is not held. It
// is the person's own send, so it states an explicit none: an automation made
// in its turn was made in no crew. Words the app writes itself go through
// [appBackend.send] with nothing stated, and stay unknown.
func (b *appBackend) Send(id, text, clientID string) (uint64, error) {
	if _, _, hosted := appwire.ParseHostedAgentID(id); hosted {
		return b.sendHosted(id, appwire.AgentMessage{Text: text, ClientID: clientID})
	}
	b.resetCloseResumes(id)
	return b.send(id, text, clientID, appStated(text, appNoTeam()))
}

// send is [appBackend.Send] with what the person's entry shows, when that is
// not the words sent.
func (b *appBackend) send(id, text, clientID string, shown *appSending) (uint64, error) {
	a, err := b.find(id)
	if err != nil {
		return 0, err
	}
	// A STEP AN AGENTFIELD NODE IS RUNNING takes the person's words as a note
	// to that run, not a turn here (factory_agentfield_run.go).
	if handled, err := b.agentFieldSteer(a, text); handled {
		return 0, err
	}
	// The gate keeps the idle sweep from letting the conversation go between
	// opening it and starting the turn.
	a.gate.Lock()
	defer a.gate.Unlock()
	return b.sendLocked(a, text, clientID, shown)
}

// sendLocked opens a's conversation if it is not held and starts one turn on
// it. The caller holds a.gate.
func (b *appBackend) sendLocked(a *appAgent, text, clientID string, shown *appSending) (uint64, error) {
	if err := b.refreshWorkRefusal(a); err != nil {
		return 0, err
	}
	// Opening can wake saved crew work, so reject an invalid identity before
	// the opener can start any model work on this message's behalf.
	if err := (session.Submission{ClientID: clientID}).Check(); err != nil {
		return 0, appEngineError(err)
	}
	view, opened, err := b.ensureLocked(a)
	if err != nil {
		return 0, err
	}
	if opened {
		b.emit.Emit(appwire.EventAgentChanged, appwire.AgentChanged{Agent: view})
	}
	// A signed task turn must pass the local submit guard before any path can answer it.
	if shown == nil || shown.projectTaskContext == nil || shown.projectTaskContext.signed == nil {
		if turn, handled, err := b.tryFactoryStatus(a, text, clientID, shown); handled {
			return turn, err
		}
		if shown != nil && shown.creation != nil && shown.creation.Team == "" && !shown.queued && shown.from == "" {
			if turn, handled, err := b.tryFactoryRecovery(a, text, clientID, shown); handled {
				return turn, err
			}
		}
	}
	return b.startLocked(a, text, clientID, shown)
}

// knownWorkRefusalGated asks knownWorkRefusal holding the agent's gate, so the
// answer is not read mid-way through an open or a let-go.
func (b *appBackend) knownWorkRefusalGated(a *appAgent) error {
	a.gate.Lock()
	defer a.gate.Unlock()
	return b.idleWorkRefusal(a)
}

// Retry sends the words of the agent's last failed turn again.
func (b *appBackend) Retry(id string) (uint64, error) {
	b.resetCloseResumes(id)
	a, err := b.find(id)
	if err != nil {
		return 0, err
	}
	if err := b.knownWorkRefusalGated(a); err != nil {
		return 0, err
	}
	var text, clientID string
	var shown *appSending
	b.locked(func() { text, shown, clientID = a.failed, a.failedShown, a.failedClient })
	if text == "" {
		return 0, appwire.Errorf(appwire.CodeNotFound, "this agent has no failed turn to run again")
	}
	// A retry is the person's own send, never the queue's.
	if shown != nil && shown.queued {
		var again appSending
		b.locked(func() { again = *shown })
		shown = appRetryShown(again, text)
	}
	turn, err := b.send(id, text, clientID, shown)
	if appSendUnsure(err) {
		// THE RETRY MAY HAVE BEEN SENT. Its words are not offered again: a
		// second press could send them twice.
		b.locked(func() {
			if a.failed == text {
				a.failed, a.failedKind, a.failedShown, a.failedClient = "", "", nil, ""
				a.view.Retryable = false
			}
		})
		return 0, appwire.Errorf(appwire.CodeUncertain, "%s", appUnsureWords)
	}
	return turn, err
}

// appRetryShown is a failed queued message made the person's own send again:
// no longer queued, and nothing at all when what is left is only its words. A
// creation context keeps it: a retried crew message is still the message that
// crew accepted, and a retried ordinary one is still the person's.
func appRetryShown(again appSending, text string) *appSending {
	again.queued = false
	if again.creation == nil && len(again.described) == 0 && len(again.reads) == 0 && again.composed == nil && again.text == text {
		return nil
	}
	return &again
}

// startLocked starts one turn on a held conversation. The caller holds a.gate.
// shown, when set, is what the person's entry shows instead of text: their
// own words and the attachments the text was written from.
func (b *appBackend) startLocked(a *appAgent, text, clientID string, shown *appSending) (uint64, error) {
	return b.startTurnLocked(a, text, clientID, shown, nil)
}

// appTurnStarter replaces only submission; admission, correlation and events
// remain the ordinary send's so a picked harness is still one conversation turn.
type appTurnStarter func(*appLive, string) (<-chan session.Event, error)

func (b *appBackend) startTurnLocked(a *appAgent, text, clientID string, shown *appSending, start appTurnStarter) (uint64, error) {
	// A HELD CONVERSATION OPENED WIDER THAN ITS MARK starts no turn before it
	// is opened again with its marks (appoffcomputer.go).
	if reopened, err := b.rebeltLocked(a); err != nil {
		return 0, err
	} else if reopened {
		var view appwire.Agent
		b.locked(func() { view = a.view })
		b.emit.Emit(appwire.EventAgentChanged, appwire.AgentChanged{Agent: view})
	}
	var projectTaskContext *appProjectTaskReader
	if shown != nil && shown.projectTaskContext != nil {
		projectTaskContext = shown.projectTaskContext
		// The presentation can be saved for retry. Retain only the regular
		// message there, even if the turn fails before or during submission.
		plain := *shown
		plain.projectTaskContext = nil
		shown = &plain
	}
	if a.hosted == nil {
		if err := b.workAllowed(a); err != nil {
			return 0, err
		}
	}
	var id string
	var live *appLive
	var refused error
	b.locked(func() {
		id, live = a.view.ID, a.live
		switch {
		case live == nil:
			refused = appwire.Errorf(appwire.CodeEngine, "the conversation was let go before the turn could start")
		case a.pictureRequest != "":
			refused = appwire.Errorf(appwire.CodeBusy, "wait for the chat picture request to finish")
		case live.running:
			refused = appwire.Errorf(appwire.CodeBusy, "this agent is already working on a turn")
		}
	})
	if refused != nil {
		return 0, refused
	}
	if projectTaskContext != nil && projectTaskContext.signed != nil {
		if start != nil || a.hosted != nil || !live.conn.acceptsPrivateProjectContext() {
			return 0, taskChatSignerChanged()
		}
		// A signer change during preflight refuses the send before it reaches the journal.
		// Each model dispatch independently reads the organization's current project access.
		if _, err := projectTaskContext.signed(context.Background()); err != nil {
			return 0, err
		}
		if err := b.keepPrivateTaskChat(id); err != nil {
			return 0, err
		}
	}
	var firstQuote *provider.QuoteBudget
	if shown != nil {
		firstQuote = shown.firstQuote
	}
	if firstQuote != nil && (start != nil || live.conn.firstQuote != firstQuote || appKeptClientID(live.conn.Conv, clientID) != firstQuote.ID) {
		return 0, provider.ErrQuoteUnsupported
	}
	if start == nil {
		if err := appModelRefusal(live); err != nil {
			return 0, err
		}
	}

	// A HOST THAT CANNOT KEEP MARKS IS SENT THE WORDS of a message whose only
	// extra is its creation context, exactly as it always was: it would drop the
	// context anyway, and the team is unknown there, which is true.
	if shown.marksNothing(text) && !appKeepsQueuedMarks(live.conn.Conv) {
		shown = nil
	}
	// A HOST THAT CANNOT KEEP THE MESSAGE'S MARK IS NOT SENT THE MESSAGE: the
	// refusal is the app's to read before the turn starts, and the person's
	// draft and chips stay as they were.
	if shown != nil && !appKeepsQueuedMarks(live.conn.Conv) {
		return 0, appwire.Errorf(appwire.CodeUnknownMethod, "this conversation cannot keep a message's said, reads or attachments; update its engine before sending")
	}
	// A local capability refusal must stay a definite refusal: no request was
	// dispatched, so referenceRefused may release an unsent snapshot.
	if !appKeepsAttachmentSources(live.conn.Conv, shown) {
		return 0, appwire.Errorf(appwire.CodeUnknownMethod, "this conversation cannot keep a recording's source and time range")
	}
	// PICTURES ARE NEVER SENT AS WORDS ALONE: a conversation whose engine has not
	// said it takes them refuses the message before the turn, and the chips stay.
	var composer appComposer
	if shown != nil && shown.composed != nil {
		var ok bool
		if composer, ok = live.conn.Conv.(appComposer); !ok || !composer.ComposedKnown() {
			return 0, appwire.Errorf(appwire.CodeUnknownMethod, "this conversation cannot take pictures with a message; update its engine before sending")
		}
	}
	// The receipt road also accepts ordinary text. A capable current host gives
	// that actual user message an identity without upgrading an older host's
	// plain-text promise or guessing a message id from its words.
	if composer == nil {
		if receipts, advertised := live.conn.Conv.(interface{ MessageReceiptsKnown() bool }); advertised && receipts.MessageReceiptsKnown() {
			if capable, ok := live.conn.Conv.(appComposer); ok && capable.ComposedKnown() {
				composer = capable
			}
		}
	}
	// THE CLIENT'S ID IS KEPT ON THE ACCEPTED LINE where the conversation's host
	// says it keeps one, so it survives this process; elsewhere it stays the
	// process-local fact it always was (a.marks) and no host is asked to drop it.
	keptID := appKeptClientID(live.conn.Conv, clientID)
	// An id the record would not keep as given is the app's to correct, and is
	// refused here as bad_params before any turn is claimed or record written.
	if keptID != "" {
		if err := (session.Submission{ClientID: keptID}).Check(); err != nil {
			return 0, appEngineError(err)
		}
	}
	// A conversation joined on a window's host can have heard from the person
	// in that window too, so its count is read again before it is used.
	if !live.conn.Assembled && live.conn.Transcript != "" {
		users := appUserCount(live.conn.Transcript)
		b.locked(func() { a.users = users })
	}
	// THE DAY CAP IS CHECKED BEFORE THE ENGINE HEARS OF THE TURN: a refused
	// turn sends nothing and costs nothing, and its words wait for a raise.
	if a.hosted == nil {
		now := b.now()
		// A LIMIT NOBODY CAN READ REFUSES THE TURN: not the default, not none.
		limit, limitErr := b.dayCap(now)
		if limitErr != nil {
			return 0, appEngineError(limitErr)
		}
		if limit > 0 {
			spent, err := b.spentTodayChecked(now)
			if err != nil {
				return 0, appEngineError(err)
			}
			if spent >= limit {
				if err := b.knownWorkRefusal(a); err != nil {
					return 0, err
				}
				if firstQuote != nil {
					return 0, appwire.Errorf(appwire.CodeConflict, "the destination reached its daily spending limit")
				}
				turn := b.dayRefused(a, live, text, clientID, spent, limit)
				b.locked(func() { a.failedShown = shown })
				return turn, nil
			}
		}
		// A ROLE'S DAY BUDGET is held the same way: every chat of the role
		// together, refused before the engine hears of the turn.
		if _, roleLimit, chats := b.roleDayBudget(id); roleLimit > 0 {
			spent, err := roleSpentToday(chats, now)
			if err != nil {
				return 0, appLedgerError(err)
			}
			if spent >= roleLimit {
				if firstQuote != nil {
					return 0, appwire.Errorf(appwire.CodeConflict, "the destination reached its role's day budget")
				}
				turn := b.roleDayRefused(a, live, text, clientID, spent, roleLimit)
				b.locked(func() { a.failedShown = shown })
				return turn, nil
			}
		}
		// The agent's budget is bound again, so a raise for today ends at midnight.
		if err := b.bindBudgetConn(id, live.conn); err != nil {
			return 0, appEngineError(err)
		}
	}
	if projectTaskContext != nil && projectTaskContext.signed != nil && keptID == "" {
		fresh, err := cell.NewID(b.now())
		if err != nil {
			return 0, appEngineError(err)
		}
		keptID = "ptc_" + fresh
	}
	var turn uint64
	var n int
	entryText, attachments, reads := text, []appwire.Attachment(nil), []appwire.MessageRead(nil)
	b.locked(func() {
		if err := appLocationRefusal(a.view.Location); err != nil {
			refused = err
			return
		}
		if live.running {
			refused = appwire.Errorf(appwire.CodeBusy, "this agent is already working on a turn")
			return
		}
		live.running, live.stopping = true, false
		live.lastUse = b.now()
		turn = b.turns.Add(1)
		live.turn, live.steps, live.steers = turn, 0, 0
		live.retries, live.retrySaid, live.retryPhase = 0, false, ""
		n = a.users
		if a.marks == nil {
			a.marks = map[int]appTurnMark{}
		}
		a.marks[n] = appTurnMark{turn: turn, clientID: clientID}
		if shown != nil {
			entryText, attachments, reads = shown.text, shown.attachments, appReadsOf(shown.reads)
		}
	})
	if refused != nil {
		return 0, refused
	}
	// THE MESSAGE AND WHAT IT CARRIED ARE ACCEPTED TOGETHER: one call, one line
	// in the record. A refused call writes neither, and a message with nothing
	// riding on it is the plain Submit it always was.
	var events <-chan session.Event
	var err error
	var composedMark *session.ComposedMark
	if start == nil && a.hosted == nil {
		var release func()
		keptID, release = b.holdPrivateProjectContext(live.conn, keptID, projectTaskContext)
		if release != nil {
			defer release()
		}
	}
	if start != nil {
		events, err = start(live, keptID)
	} else if composer != nil {
		var receipt session.SubmissionReceipt
		message := appSubmission(text, shown)
		message.ClientID = keptID
		receipt, events, err = composer.SubmitComposed(context.Background(), message)
		if err == nil {
			composedMark = &session.ComposedMark{MessageID: receipt.MessageID, Media: receipt.Media, Delivery: &session.MessageDelivery{Mode: receipt.Delivery, Model: receipt.SeenBy}}
			if shown != nil && shown.composed != nil {
				shown.composed.receipt = &receipt
				composedMark.Annotation = shown.composed.annotation
			}
		}
	} else if shown != nil || keptID != "" {
		// An id with no mark beside it is still a SubmitMessage: Text is the
		// words as Submit takes them and Said stays nil, so the line reads as
		// the plain message it is.
		message := appSubmission(text, shown)
		message.ClientID = keptID
		events, err = live.conn.Conv.SubmitMessage(context.Background(), message)
	} else {
		events, err = live.conn.Conv.Submit(context.Background(), text)
	}
	if err != nil {
		var workRefusal *executor.WorkRefusal
		refusedWork := errors.As(err, &workRefusal)
		b.locked(func() {
			live.running = false
			if start != nil || refusedWork || live.conn.hosted != nil {
				delete(a.marks, n)
			}
		})
		if live.conn.hosted != nil {
			return 0, live.conn.hosted.sendError(err)
		}
		if start != nil || refusedWork {
			return 0, appEngineError(err)
		}
		// The words were handed over: whether the host took them is not known.
		return 0, &appUnsureSend{err: appEngineError(err)}
	}
	var view appwire.Agent
	b.locked(func() {
		a.users = n + 1
		a.view.State = appwire.StateWorking
		a.view.Retryable = false
		if live.needsYou() {
			a.view.State = appwire.StateNeedsYou
		}
		a.view.UpdatedAt = b.now()
		view = a.view
		live.pumpDone = make(chan struct{})
	})
	live.box.Event(appwire.EventAgentChanged, appwire.AgentChanged{Agent: view})
	live.box.Event(appwire.EventTurnStarted, appwire.TurnStarted{Agent: id, Turn: turn})
	userEntry := appwire.Entry{
		ID: appUserEntryID(n), Agent: id, Turn: turn, Kind: appwire.EntryUser, At: b.now(), Text: entryText, ClientID: clientID, Attachments: attachments, Reads: reads,
	}
	if shown != nil {
		userEntry.From = shown.from
	}
	userEntry.Queued = shown != nil && shown.queued && appKeepsQueued(live.conn.Conv)
	appComposedFields(&userEntry, composedMark)
	live.box.Event(appwire.EventEntryAdded, appwire.EntryAdded{Entry: userEntry})
	// First messages, ordinary sends and retries share this acceptance point.
	// Staged or refused attachments never become media sources.
	if shown != nil && len(attachments) > 0 {
		var noted bool
		b.locked(func() { noted = shown.mediaNoted })
		if !noted {
			b.recordAttachedMedia(a, attachments)
			b.locked(func() { shown.mediaNoted = true })
		}
	}
	long := b.watchLong(id, live, turn, b.now())
	b.newTurnCalls(a)
	tails := b.tickTools(a, id, live)
	guard.Go("app/turn", func() {
		defer long.Stop()
		defer tails()
		b.pump(a, id, live, turn, n, text, shown, events)
		if a.hosted == nil {
			b.sendQueued(a, live)
		}
	})
	if a.hosted == nil {
		if err := b.touchJobConversation(a.transcript); err != nil {
			return turn, &appUnsureSend{err: appEngineError(err)}
		}
	}
	return turn, nil
}

// pump maps one turn's session events onto the wire. It never waits on the
// writer: everything goes into the agent's outbox. n is the turn's place among
// the person's messages, which every entry id of the turn is counted from.
// shown, when set, is what the person's entry showed, which a failed turn's
// retry shows again.
func (b *appBackend) pump(a *appAgent, id string, live *appLive, turn uint64, n int, text string, shown *appSending, events <-chan session.Event) {
	defer close(live.pumpDone)
	ok, failure := true, ""
	retryable := true
	kind, status := "", 0
	var metered appwire.TurnUsage
	var quoteOverrun *provider.QuoteOverrun
	firstQuoted := shown != nil && shown.firstQuote != nil
	var latestAnswer string
	var discarded bool
	entry := func(e appwire.Entry) {
		e.Agent, e.Turn = id, turn
		if e.At.IsZero() {
			e.At = b.now()
		}
		live.box.Event(appwire.EventEntryAdded, appwire.EntryAdded{Entry: e})
	}
	// EVERY ASSISTANT MESSAGE OF THE TURN HAS ITS INDEX, msg, and the app keys
	// an answer by it: the deltas of message 0 append to answer 0, and answer
	// 0's entry replaces them, so the words before a tool call and the words
	// after it are two answers and neither is ever drawn twice. A message ends
	// where a tool call begins after its words, where the engine closes a reply
	// made in words alone ([session.EventAssistantDone]), or where the turn
	// ends, and it is counted only if it said something — the same rule the
	// listing counts by ([appEntriesOf]), so both name it alike.
	msg, notices, summaries := 0, 0, 0
	// A turn that answers under a message other turns already answered (a
	// woken one) starts its counts where they left off.
	b.locked(func() {
		msg, notices = live.msgBase, live.noteBase
		live.msgBase, live.noteBase = 0, 0
	})
	defer func() {
		b.locked(func() { live.lastN, live.lastMsgs, live.lastNotices = n, msg, notices })
	}()
	var turnKey string
	if a.hosted == nil {
		turnKey = b.openRouterTurnKey(live.conn.Conv.Model())
	}
	var reply strings.Builder
	var refs replyrefs.List
	// markers keeps the reply's cause markers off the streamed words; the
	// reply's entry carries them as anchors instead ([afiresult.ParseAnchors]).
	var markers afiresult.Stream
	sayText := func(text string) {
		if shown := markers.Write(text); shown != "" {
			live.box.Delta(id, turn, msg, appwire.DeltaText, shown)
		}
	}
	// replyRun is the run that streamed the reply so far, or empty once two
	// runs have streamed into it.
	var replyRun string
	// withheld says the reply's words so far could still be the withdrawal token
	// ([session.NoChangeReply]), so they are kept back from the page until
	// they cannot be: a reply that is only the token is never drawn.
	withheld := true
	// thoughtMS is how long the agent thought before the message being
	// streamed, which its entry carries ([appwire.Entry.ThinkingMS]).
	var thoughtMS int64
	// sayReply ends the message being streamed and says it as kind, unless it
	// said nothing or only withdrew itself.
	//
	// A MESSAGE IS AN UPDATE ONLY WHEN ITS OWN TOOL CALL COMES NEXT, which is
	// how the listing names it ([appUpdates]): the reply open when a tool
	// begins is an update, the agent saying what it found mid-turn, and every
	// other reply is an answer — the one the engine closed in words alone
	// ([session.EventAssistantDone]) at once, and the one the turn ends on at
	// its end. A TURN CAN SAY SEVERAL: a stopped turn is sent back to work (the
	// completion check's carry-on, a nudge, team news landing at the boundary)
	// and answers again with no tool call between. Each is its own message, as
	// it is in the record — run together, a withdrawal ("[no change]") was
	// drawn glued to the answer it withdrew from, and every message after it
	// took the wrong id.
	sayReply := func(kind string) {
		words, run := strings.TrimSpace(reply.String()), replyRun
		defer func() {
			reply.Reset()
			withheld = true
			replyRun = ""
			thoughtMS = 0
			markers = afiresult.Stream{}
		}()
		if words == "" || session.IsNoChangeReply(words) {
			return
		}
		if withheld {
			sayText(reply.String())
		}
		if rest := markers.Flush(); rest != "" {
			live.box.Delta(id, turn, msg, appwire.DeltaText, rest)
		}
		words, anchors := afiresult.ParseAnchors(words)
		b.locked(func() { live.lastAnswer = words })
		at := msg
		msg++
		entryID := appAnswerEntryID(n, at)
		if kind == appwire.EntryAnswer && !discarded {
			latestAnswer = entryID
		}
		entry(appwire.Entry{ID: entryID, Kind: kind, Text: words, Msg: &at, RunID: run, References: refs.Match(words), Anchors: anchors, ThinkingMS: thoughtMS})
	}
	// A THOUGHT IS SHOWN WHILE IT HAPPENS AND NEVER SAVED: its words go out
	// as turn.thinking, and its length once the agent moves on.
	var thoughtAt time.Time
	endThought := func() {
		if !thoughtAt.IsZero() {
			took := b.now().Sub(thoughtAt)
			thoughtMS += took.Milliseconds()
			live.box.Event(appwire.EventTurnThinkingDone, appwire.TurnThinkingDone{Agent: id, Turn: turn, Seconds: appwire.ThinkingSeconds(took)})
			thoughtAt = time.Time{}
		}
	}
	titles := map[string]string{}
	for event := range events {
		// A SCRIPT IS ONE CALL ON THE WIRE. The calls it makes are its own
		// business: their rows and the live line stay the script's, as they do
		// in the chat (internal/tui3's feed). A question one of them raises is
		// not a tool event and still goes out.
		if event.FromScript() {
			continue
		}
		switch event.Kind {
		case session.EventModelAvailability:
			if event.Availability != nil && live.conn.modelAvailability != nil {
				live.box.Event(appwire.EventModelAvailability, *event.Availability)
			}
		case session.EventModelIdentity:
			if event.ModelIdentity != nil {
				var view appwire.Agent
				changed := false
				b.locked(func() {
					previous := a.view.ModelIdentity
					if previous != nil && previous.Epoch == event.ModelIdentity.Epoch && previous.Revision > event.ModelIdentity.Revision {
						return
					}
					changed = true
					a.view.ModelIdentity = event.ModelIdentity
					a.view.Model = event.ModelIdentity.Selected
					view = a.view
				})
				if changed {
					live.box.Event(appwire.EventAgentChanged, appwire.AgentChanged{Agent: view})
				}
			}
		case session.EventCloseContinued:
			if a.hosted == nil {
				b.closeWakeStarted(id, live, event.Text)
			}
		case session.EventTextDelta:
			if reply.Len() == 0 {
				replyRun = event.RunID
			} else if replyRun != event.RunID {
				replyRun = ""
			}
			endThought()
			reply.WriteString(event.Text)
			switch {
			case !withheld:
				sayText(event.Text)
			case !strings.HasPrefix(session.NoChangeReply, strings.TrimLeft(reply.String(), " \t\r\n")):
				withheld = false
				sayText(reply.String())
			}
		case session.EventAssistantDone:
			// THE REPLY IS IN THE RECORD AND COMPLETE, made in words alone, so
			// it is an answer, and whatever the turn says next is another
			// message.
			sayReply(appwire.EntryAnswer)
		case session.EventReasoning:
			if thoughtAt.IsZero() {
				thoughtAt = b.now()
			}
			live.box.Delta(id, turn, msg, appwire.DeltaThinking, event.Text)
		case session.EventRetrying:
			latestAnswer, discarded = "", false
			// The attempt is void: what it streamed is dropped, here and on
			// the page, and a move to another model is said once.
			reply.Reset()
			markers = afiresult.Stream{}
			withheld = true
			thoughtAt, thoughtMS = time.Time{}, 0
			// A wait already said with its countdown is not said twice; the
			// attempt is the turn's own count of them either way.
			announce := false
			retry := appwire.TurnRetrying{Agent: id, Turn: turn}
			b.locked(func() {
				announce = !live.retrySaid
				live.retrySaid = false
				if announce {
					live.retries++
				}
				retry.Attempt = max(1, live.retries)
			})
			if news := event.Retry; news != nil {
				if strings.TrimSpace(news.Next) != "" {
					footer := appFooter("f"+strconv.Itoa(n)+".m"+strconv.Itoa(retry.Attempt), id, turn, appwire.FooterFallback, redact.Secrets(strings.TrimSpace(event.Text)), b.now())
					footer.ModelFrom, footer.ModelTo = news.Model, news.Next
					live.box.Event(appwire.EventEntryAdded, appwire.EntryAdded{Entry: footer})
				}
			}
			if announce {
				live.box.Event(appwire.EventTurnRetrying, retry)
			}
		case session.EventCompacted, session.EventSummaryStarted, session.EventSummaryFailed:
			// A PASS IS ITS FACTS (appcompaction.go): its entry is named by its
			// sequence, so the summarizing entry is replaced by how it ended.
			// An engine too old to say them gets the line it always got, said
			// only for a pass that summarized.
			if pass, ok := appPassEvent(id, event); ok {
				pass.Turn = turn
				live.box.Event(appwire.EventEntryAdded, appwire.EntryAdded{Entry: pass})
			} else if event.Kind == session.EventCompacted && event.Summarized > 0 {
				entry(appwire.Entry{ID: "c" + strconv.Itoa(n) + "." + strconv.Itoa(summaries), Kind: appwire.EntrySummary, Text: appCompactionWords})
				summaries++
			}
			b.noteContext(a, live)
		case session.EventToolBegin:
			b.locked(func() { live.steps++ })
			endThought()
			sayReply(appwire.EntryUpdate)
			title := appChatToolTitle(event.Tool, event.Args, event.Hint)
			titles[event.CallID] = title
			if a.hosted == nil {
				b.stepMoved(a, live, title)
			}
			row := b.callBegan(a, id, turn, event, title)
			if event.Tool != appShareTool {
				row.Summary = event.Hint
			}
			live.sayTool(row)
		case session.EventToolOutput:
			b.callOutput(a, id, live, event)
		case session.EventToolFinished:
			b.callFinished(a, event)
		case session.EventToolEnd, session.EventToolFailed:
			succeeded := event.Kind == session.EventToolEnd
			if succeeded {
				refs.Add(event.References)
			}
			summary := event.Hint
			if summary == "" && !succeeded {
				summary = event.Text
				if summary == "" && event.Err != nil {
					summary = event.Err.Error()
				}
			}
			summary = redact.Secrets(summary)
			title := titles[event.CallID]
			if title == "" {
				title = appChatToolTitle(event.Tool, event.Args, "")
			}
			live.sayTool(b.callEnded(a, id, turn, event, title, summary, appDetail(summary), succeeded))
			b.noteContext(a, live)
			// THE SEVENTEENTH PROCESS is refused by the engine, and the turn
			// says so once at its end.
			if !succeeded && strings.Contains(event.Output+summary, "processes are running for this agent.") {
				entry(appFooter("pl"+event.CallID, id, turn, appwire.FooterProcessLimit, strings.TrimSpace(summary), b.now()))
			}
		case session.EventConsentAllowed:
			receipt := appwire.Entry{ID: "ra" + event.CallID, Agent: id, Turn: turn, At: b.now(), Kind: appwire.EntryReceipt,
				Text: "Allowed automatically · " + appChatToolTitle(event.Tool, event.Args, "") + " · you always allow " + event.Rule,
				Why:  "Matches your rule " + event.Rule + " in Settings › Permissions"}
			_ = b.keepAppEntry(a, receipt, event.CallID)
			live.box.Event(appwire.EventEntryAdded, appwire.EntryAdded{Entry: receipt})
		case session.EventConsentRequest:
			call := appConsentCall{Tool: event.Tool, Args: event.Args}
			b.locked(func() { live.consents[event.ID] = call })
		case session.EventNotice:
			if event.ModelSwitch != nil {
				entry(appModelSwitchEntry(id, *event.ModelSwitch))
				break
			}
			// THE ENGINE'S NOTICES ARE ITS DIM LINES — the skills a turn
			// carried, a request reshaped to land — drawn by the terminal as
			// one muted row and never as a message, and quiet says the same.
			// A LINE SAYING THE TURN WAS SENT BACK TO WORK IS NOT ONE OF THEM
			// HERE: the terminal folds it away with the turn's work once the
			// turn settles, the app has no fold for a notice, and the turn
			// going on is what the worked line already says
			// ([session.IsCarryOnNotice]).
			if session.IsCarryOnNotice(event.Text) {
				break
			}
			if words := strings.TrimSpace(event.Text); words != "" {
				notice := appwire.Entry{ID: appLiveNoticeID(n, notices), Agent: id, Turn: turn, At: b.now(), Kind: appwire.EntryNotice, Text: redact.Secrets(words), Quiet: true}
				// ONLY WHAT THE PRODUCER TYPED travels as a fact; a notice
				// with no kind stays ordinary and its words are never read.
				switch event.NoticeKind {
				case session.NoticeKindSkills, session.NoticeKindMemory:
					notice.NoticeKind = event.NoticeKind
				}
				notice.Skills = append([]string(nil), event.Skills...)
				if len(event.Skills) > 0 {
					_ = skills.NoteUses(config.ProfilePath(b.profileDir, ""), event.Skills, id, b.now())
				}
				notice.Unrecorded = event.Unrecorded
				entry(notice)
				// The profile keeps which skills each turn carried, for the
				// Library's Used counts and Recent uses (L08, L09). A log
				// that cannot be written costs a count, never the turn.
				if event.NoticeKind == session.NoticeKindSkills && len(event.Skills) > 0 {
					dir, names := config.ProfilePath(b.profileDir, ""), append([]string(nil), event.Skills...)
					guard.Go("app/skills-record-use", func() { _ = skills.RecordUse(dir, id, names, time.Now()) })
				}
				// AN UNRECORDED NOTICE IS IN NO RECORD A RETURNING SURFACE
				// REDRAWS ([session.Event.Unrecorded]): memory's lines and a
				// factory's progress are said for the moment or held in memory
				// for the life of the session, never written anywhere a relaunch
				// reads. The sidecar is that record, so only a recorded notice
				// is kept; the live emit above still shows it now.
				if !event.Unrecorded {
					_ = b.keepAppEntry(a, notice, "")
				}
				notices++
			}
		case session.EventError:
			discarded = event.Discard
			ok = false
			kind, status, failure = appTurnFailure(event)
			if errors.As(event.Err, &quoteOverrun) {
				kind, status, failure = appwire.CodeQuoteOverrun, 0, quoteOverrun.Error()
			}
			if firstQuoted || quoteOverrun != nil {
				metered.Input += event.Usage.Input
				metered.Output += event.Usage.Output
				metered.CostUSD += event.Usage.CostUSD
			}
			if a.hosted == nil {
				keyFailure, _ := provider.RouteFailureOf(&provider.APIError{Status: status})
				if keyFailure == provider.RouteAuth {
					b.keyHealth.invalid(turnKey)
				}
			} else if strings.Contains(failure, live.conn.hosted.door.token) {
				failure = live.conn.hosted.door.clean(failure)
			}
			retryable = !provider.ReasoningUnsupported(status, failure)
		case session.EventTurnDone:
			discarded = false
			metered.Input += event.Usage.Input
			metered.Output += event.Usage.Output
			metered.CostUSD += event.Usage.CostUSD
			// A turn the person steered ends once per stretch; the last ending
			// on the stream is the turn's.
			ok, failure, kind, status = true, "", "", 0
			b.noteContext(a, live)
		case session.EventTitleChanged:
			// A standing lane is the sole name source when supported; duplicated
			// turn events must not race a newer detached or manual name.
			if live.titlesDone == nil {
				b.titleChanged(a, live, event.Text)
			}
		case session.EventTaskUpdate, session.EventTaskProposal, session.EventTaskPhase, session.EventJobUpdate, session.EventRenderUpdate, session.EventMediaUpdate, session.EventArtifactUpdate:
			// A task a running task call made is that call's task.
			if task := event.Task; task != nil && (event.Kind == session.EventTaskProposal || task.State == "" || task.State == session.TaskQueued) {
				b.callTask(a, appTaskID(id, task.ID))
			}
			b.workEvent(id, live, event)
		}
	}
	endThought()
	sayReply(appwire.EntryAnswer)
	byPerson := false
	// keptWords are the failed turn's words, written beside its error entry so
	// Retry message outlives a restart ([appRecoverFailed]).
	keptWords := ""
	b.locked(func() {
		byPerson = live.stopping
		// A STOPPED TURN ENDS CLEANLY ON THE ENGINE'S SIDE — an interrupt is
		// not an error there — so the person's stop is what says it stopped.
		if live.stopping {
			ok, kind, status = false, appwire.ErrorStopped, 0
		}
		a.failed, a.failedKind, a.failedShown, a.failedClient = "", "", nil, ""
		a.view.Retryable = false
		if !ok && retryable && a.hosted == nil && !firstQuoted && quoteOverrun == nil {
			a.failed, a.failedKind, a.failedShown = text, kind, shown
			a.view.Retryable = text != ""
		}
		keptWords = a.failed
	})
	var caveat *appwire.TurnCaveat
	if !ok && latestAnswer != "" {
		caveat = &appwire.TurnCaveat{Kind: appwire.TurnCaveatPartialResult, Entry: latestAnswer}
	}
	switch {
	case !ok && kind == appwire.ErrorStopped:
		// A STOP IS NOT AN ANSWER AND NOT AN ERROR. It is said once, as a
		// receipt, and the turn's end says stopped; the words the turn had
		// streamed are the answer they already were.
		failure = "stopped"
		at := b.now()
		words := "Stopped · " + at.Local().Format("15:04")
		if byPerson {
			words = "Stopped by you · " + at.Local().Format("15:04")
		}
		footer := appFooter(appStopEntryID(n), id, turn, appwire.FooterStoppedByYou, words, at)
		footer.Caveat = caveat
		_ = b.keepAppEntry(a, footer, "")
		entry(footer)
	case !ok && kind == appwire.ErrorProvider:
		footer := appFooter(appErrorEntryID(n), id, turn, appwire.FooterProviderFailed, failure, b.now())
		footer.ErrorKind, footer.Status, footer.Caveat = kind, status, caveat
		_ = b.keepAppFailure(a, footer, keptWords)
		entry(footer)
	case !ok:
		errEntry := appwire.Entry{ID: appErrorEntryID(n), Agent: id, Turn: turn, At: b.now(), Kind: appwire.EntryError, Text: failure, ErrorKind: kind, Status: status, Caveat: caveat, QuoteOverrun: quoteOverrun}
		_ = b.keepAppFailure(a, errEntry, keptWords)
		entry(errEntry)
	}
	if ok && a.hosted == nil {
		b.resetCloseAfterReply(id)
	}
	// THE TURN'S END NAMES THE MESSAGE THAT STARTED IT ([appwire.TurnDone.ClientID]).
	var startedBy string
	b.locked(func() {
		if mark, ok := a.marks[n]; ok && mark.turn == turn {
			startedBy = mark.clientID
		}
	})
	done := appwire.TurnDone{Agent: id, Turn: turn, ClientID: startedBy, OK: ok, Error: failure, ErrorKind: kind, Status: status, Caveat: caveat, QuoteOverrun: quoteOverrun}
	if metered != (appwire.TurnUsage{}) {
		done.Usage = &metered
	}
	live.box.Event(appwire.EventTurnDone, done)
	// A hosted chat's turn ran on its organisation's server, whose models are
	// not this computer's Ollama ones, however alike their names.
	if a.hosted == nil {
		b.modelLoadedBy(live.conn.Conv.Model())
	}
	held := false
	var view appwire.Agent
	b.locked(func() {
		live.running = false
		live.lastUse = b.now()
		a.step = ""
		b.lineSettledLocked(a)
		// Let go or closed while the turn ran: that road has said the state.
		if held = a.live == live; held {
			a.view.State = live.restingState()
			a.view.UpdatedAt = b.now()
			view = a.view
		}
	})
	if held {
		live.box.Event(appwire.EventAgentChanged, appwire.AgentChanged{Agent: view})
	}
	if a.hosted == nil {
		b.spendMoved(func(spend appwire.Spend) { b.moneyAfter(a, live, spend.TodayUSD) })
	}
}

// ── entry ids ───────────────────────────────────────────────────────────────
//
// AN ENTRY'S ID IS THE SAME LIVE AND READ BACK. Both are counted from the
// conversation's own record: n is the place of the person's message among the
// person's messages (u0, u1 …), an answer is the m-th assistant message after
// it that said something (a<n>.<m>), and a tool entry is its call's own id
// (t<call>). The live pump counts as it streams and the listing counts as it
// reads, by one rule, so agents.entries names what entry.added named.
// Entries the record itself never holds — a turn's error, an ask's receipt,
// the engine's recorded dim notices — take an id of their own kind, kept in
// the footer sidecar (appfooters.go) and laid back in by the listing. An
// unrecorded notice ([session.Event.Unrecorded]) keeps no id there either: it
// is said for the moment and gone on relaunch.

func appUserEntryID(n int) string { return "u" + strconv.Itoa(n) }

func appAnswerEntryID(n, m int) string { return "a" + strconv.Itoa(n) + "." + strconv.Itoa(m) }

// appEntryMessage is the person's message an entry id of those two is under.
func appEntryMessage(id string) (n int, ok bool) {
	at, found := strings.CutPrefix(id, "u")
	if !found {
		answer, isAnswer := strings.CutPrefix(id, "a")
		at, _, found = strings.Cut(answer, ".")
		if !isAnswer {
			return 0, false
		}
	}
	n, err := strconv.Atoi(at)
	return n, found && err == nil
}

func appToolEntryID(call string) string { return "t" + call }

func appNoteEntryID(n, k int) string { return "n" + strconv.Itoa(n) + "." + strconv.Itoa(k) }

func appLiveNoticeID(n, k int) string { return "q" + strconv.Itoa(n) + "." + strconv.Itoa(k) }

func appErrorEntryID(n int) string { return "x" + strconv.Itoa(n) }

func appStopEntryID(n int) string { return "s" + strconv.Itoa(n) }

func appReceiptEntryID(askID string) string { return "r" + askID }

// appUserCount is how many of the person's messages a transcript holds.
func appUserCount(transcript string) int {
	users := 0
	for _, item := range appRecordItems(session.ReadTranscript(transcript)) {
		if item.Role == "user" {
			users++
		}
	}
	return users
}

// appSummaryRole marks where a compaction summarized what came before.
const appSummaryRole = "summary"

// appRecordItems is a record told once and whole: every line above every
// compaction, the live transcript beneath the last one's floor, and a mark
// for each pass at its own place, carrying the pass ([appRecordPass]).
func appRecordItems(record session.Record) []session.DisplayEntry {
	items, _ := appRecordPlaced(record)
	return items
}

// appRecordPlaced is [appRecordItems] with each item's place in the record's
// own count, `Earlier` followed by `Entries[Floor:]` (where a pass and a step
// mark are placed), and -1 for a pass's mark, which is no line of the record.
func appRecordPlaced(record session.Record) ([]session.DisplayEntry, []int) {
	floor := min(max(record.Floor, 0), len(record.Entries))
	if len(record.Earlier) == 0 && len(record.Passes) == 0 {
		places := make([]int, len(record.Entries))
		for i := range places {
			places[i] = max(i-floor, -1)
		}
		return record.Entries, places
	}
	if len(record.Passes) == 0 {
		// A region with no pass facts — a record told by an engine from
		// before they existed — is marked once, where the region ends.
		items := append([]session.DisplayEntry(nil), record.Earlier...)
		items = append(items, session.DisplayEntry{Role: appSummaryRole})
		items = append(items, record.Entries[floor:]...)
		places := make([]int, len(items))
		for i := range places {
			switch {
			case i < len(record.Earlier):
				places[i] = i
			case i == len(record.Earlier):
				places[i] = -1
			default:
				places[i] = i - 1
			}
		}
		return items, places
	}
	told := len(record.Earlier) + len(record.Entries) - floor
	items := make([]session.DisplayEntry, 0, told+len(record.Passes))
	places := make([]int, 0, told+len(record.Passes))
	// In place order; a pass's sequence breaks a tie, so two passes at one
	// place stand in the order they were made.
	passes := slices.Clone(record.Passes)
	slices.SortStableFunc(passes, func(x, y session.CompactionFact) int { return cmp.Compare(x.Entry, y.Entry) })
	mark := func(at int) {
		for len(passes) > 0 && passes[0].Entry <= at {
			pass := passes[0]
			passes = passes[1:]
			if pass.Entry < 0 {
				continue
			}
			items = append(items, session.DisplayEntry{Role: appSummaryRole, Pass: &pass})
			places = append(places, -1)
		}
	}
	position := 0
	for _, part := range [][]session.DisplayEntry{record.Earlier, record.Entries[floor:]} {
		for _, item := range part {
			mark(position)
			items = append(items, item)
			places = append(places, position)
			position++
		}
	}
	mark(told)
	return items, places
}

// appDetailLimit bounds a tool's short result line.
const appDetailLimit = 160

// appDetail is a tool's short result line: its first line, bounded.
func appDetail(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.TrimSpace(line)
	if runes := []rune(line); len(runes) > appDetailLimit {
		line = string(runes[:appDetailLimit-1]) + "…"
	}
	return line
}

// appTurnFailure sorts a turn's error: its kind, the provider's status where
// there is one, and the words a person reads, which for a provider refusal are
// the provider's own.
func appTurnFailure(event session.Event) (kind string, status int, words string) {
	kind, status, words = event.ErrKind, event.ErrStatus, event.ErrWords
	if kind == "" && event.Err != nil {
		kind, status, words = session.ClassifyTurnError(event.Err)
	}
	switch kind {
	case session.TurnErrorProvider, session.TurnErrorBudget, session.TurnErrorStopped:
	case session.TurnErrorOffline:
		// OFFLINE SAYS ITS OWN SENTENCE, never the transport's ladder of
		// retries and attempts: the work is paused, not broken.
		return appwire.ErrorOffline, 0, session.TurnOfflineWords
	default:
		kind = appwire.ErrorOther
	}
	if kind != session.TurnErrorProvider || strings.TrimSpace(words) == "" {
		words = "the turn ended with an error"
		if event.Err != nil {
			words = event.Err.Error()
		}
	}
	return kind, status, redact.Secrets(strings.TrimSpace(words))
}

// appTaskState is a task's state in the protocol's five words, and "" for a
// state none of them says. That includes the engine's interrupted — nothing is
// driving it and every step is kept — which the chat draws as `interrupted`,
// apart from failed; until the protocol has a word for it such a task is left
// out rather than given one it did not say.
func appTaskState(state string) string {
	switch session.TaskState(strings.TrimSpace(state)) {
	case session.TaskQueued:
		return appwire.TaskQueued
	case session.TaskRunning:
		return appwire.TaskRunning
	case session.TaskDone:
		return appwire.TaskDone
	case session.TaskFailed:
		return appwire.TaskFailed
	case session.TaskUnverified:
		return appwire.TaskUnverified
	}
	return ""
}

// workEvent is one task, phase or process event, from the turn's stream or
// the task lane: both carry the same news and each change is said once.
func (b *appBackend) workEvent(id string, live *appLive, event session.Event) {
	if live.conn.hosted != nil {
		return
	}
	switch event.Kind {
	case session.EventTakeover, session.EventMoved:
		b.windowMoved(id, live, event.Kind == session.EventTakeover, event.Text)
	case session.EventTaskUpdate, session.EventTaskProposal:
		if event.Task != nil {
			b.taskNotice(id, live, event.Task, event.Kind == session.EventTaskProposal)
			if event.Kind == session.EventTaskUpdate && appTaskSettled(string(event.Task.State)) {
				b.workSettled(id, live)
			}
		}
	case session.EventTaskPhase:
		if event.TaskPhase != nil {
			b.taskPhase(id, live, event.TaskPhase)
		}
	case session.EventJobUpdate:
		if event.Job != nil {
			b.processMoved(id, live, event.Job)
			if event.Job.State != session.JobRunning {
				b.workSettled(id, live)
			}
		}
	case session.EventRenderUpdate:
		if event.Render != nil {
			b.renderChanged(id, live, event.Render)
		}
	case session.EventMediaUpdate:
		if event.Media != nil {
			b.mediaChanged(id, live, *event.Media)
		}
	case session.EventArtifactUpdate:
		if event.Artifact != nil {
			b.artifactCreated(id, live, *event.Artifact)
		}
	}
}

// workSettled is a task or process of agent id ending: a conversation held
// wider than its mark for it is opened again with its mark once nothing else
// keeps it (appoffcomputer.go).
func (b *appBackend) workSettled(id string, live *appLive) {
	var a *appAgent
	b.locked(func() { a = b.agents[id] })
	if a != nil {
		b.rebeltSettled(a, live)
	}
}

// Stop interrupts the running turn. An agent with nothing held has nothing
// running in this process, which is answered as done. An agent still starting
// is stopped before its first turn: the stop is kept, and the turn is never
// started, or is interrupted the moment it is ([appBackend.bootSettle]). No
// stop waits on the gate an open holds.
func (b *appBackend) Stop(id string) error {
	if _, _, hosted := appwire.ParseHostedAgentID(id); hosted {
		return b.stopHosted(id)
	}
	a, endRead, err := b.findCrewOwner(id)
	if err != nil {
		return err
	}
	defer endRead()
	kept := false
	b.locked(func() {
		if a.starting {
			a.stopAsked, kept = true, true
		}
	})
	if kept {
		return nil
	}
	if live := b.liveOf(a); live != nil {
		b.locked(func() { live.stopping = live.running })
		appStopByPerson(live.conn.Conv)
	}
	return nil
}

// appBoundedStop is a conversation whose stop can carry its second stage.
type appBoundedStop interface {
	InterruptWithin(grace time.Duration)
}

// appStopByPerson is the person's Stop, BOUNDED WHERE THE CONVERSATION CAN BE.
// An interrupt alone only cuts the turn's context, and a turn parked on a wait
// that ignores it (a tool that takes a lock, a read that never looks) stayed
// "working" until the app was quit: the app has no second key to press, so the
// engine is given the bound with the stop ([session.Agent.InterruptWithin]).
// The turn's stream then closes and the turn settles as stopped by the person.
func appStopByPerson(conv appConversation) {
	if bounded, ok := conv.(appBoundedStop); ok {
		bounded.InterruptWithin(session.StopGrace)
		return
	}
	conv.Interrupt()
}

// CloseAgent lets the conversation go and says the agent is closed. Its journal
// stays on disk; agents.open or agents.send opens it again.
func (b *appBackend) CloseAgent(id string) error {
	a, err := b.find(id)
	if err != nil {
		return err
	}
	if a.hosted != nil {
		a.gate.Lock()
		defer a.gate.Unlock()
		view := b.closeAgentLocked(a)
		b.hostedEmit.Emit(appwire.EventAgentChanged, appwire.AgentChanged{Agent: view})
		return nil
	}
	// CLOSING AN AGENT STOPS WHAT IT KEPT RUNNING, and waits for it to be
	// gone; letting it go idle does not. A process that would not stop leaves
	// the agent open, its process listed and the error saying which.
	var agentID string
	b.locked(func() { agentID = a.view.ID })
	// Nothing new starts for it from here until its conversation is let go.
	defer b.fenceAgentServices(agentID)()
	if err := b.stopAgentServices(agentID); err != nil {
		return err
	}
	view := b.closeAgent(a)
	b.emit.Emit(appwire.EventAgentChanged, appwire.AgentChanged{Agent: view})
	return nil
}

// closeAgent lets a's conversation go and marks it closed.
func (b *appBackend) closeAgent(a *appAgent) (view appwire.Agent) {
	a.gate.Lock()
	defer a.gate.Unlock()
	b.lockRelease(a)
	return b.closeAgentLocked(a)
}

// closeAgentLocked is [appBackend.closeAgent] for a caller holding a.gate.
func (b *appBackend) closeAgentLocked(a *appAgent) (view appwire.Agent) {
	b.release(a)
	b.locked(func() {
		a.view.State = appwire.StateClosed
		view = a.view
	})
	return view
}

// release gives a's conversation back and flushes its last events. Callers
// hold a.gate.
func (b *appBackend) release(a *appAgent) {
	var live *appLive
	var id string
	b.locked(func() {
		id = a.view.ID
		live, a.live, a.viewOpen, a.restRead, a.releasing = a.live, nil, false, false, false
		if live != nil {
			a.lastLive = b.now()
			// Its conversation's open questions go with it, unanswered and
			// unsaid, the way a restart reads them.
			b.dropAsksLocked(a.view.ID, live.asks)
		}
	})
	if live == nil {
		return
	}
	b.finish(live)
	if a.hosted == nil {
		b.forgetAsksOf(id, live)
	}
}

func (b *appBackend) releaseIdle(a *appAgent) bool {
	var live *appLive
	var id string
	b.locked(func() {
		if a.readers > 0 || a.viewOpen || a.live == nil || a.live.running || a.live.compacting {
			return
		}
		id = a.view.ID
		live, a.live, a.viewOpen, a.restRead, a.crewHeld, a.releasing = a.live, nil, false, false, false, false
		a.lastLive = b.now()
		b.dropAsksLocked(a.view.ID, live.asks)
	})
	if live == nil {
		return false
	}
	b.finish(live)
	b.forgetAsksOf(id, live)
	return true
}

// finish gives a conversation that is no longer held back, and shuts its
// outbox once the turn and the lanes have said their last.
func (b *appBackend) finish(live *appLive) {
	b.locked(func() { live.closed = true })
	b.landPilots(live)
	if live.stopTitles != nil {
		live.stopTitles()
	}
	if live.stopTasks != nil {
		live.stopTasks()
	}
	if live.stopAsks != nil {
		live.stopAsks()
	}
	if live.stopWakes != nil {
		live.stopWakes()
	}
	if live.stopPasses != nil {
		live.stopPasses()
	}
	live.conn.Release()
	// A closed channel lets every producer observe the same expired deadline.
	wait := make(chan struct{})
	stop := b.after(appReleaseWait, func() { close(wait) })
	defer stop()
	if live.pumpDone != nil {
		select {
		case <-live.pumpDone:
		case <-wait:
		}
	}
	for _, done := range []chan struct{}{live.lanesDone, live.asksDone, live.titlesDone} {
		if done == nil {
			continue
		}
		select {
		case <-done:
		case <-wait:
		}
	}
	live.box.Close()
}

// ListAsks answers the agent's open asks. An agent with no conversation held
// has none this process can answer.
func (b *appBackend) ListAsks(id string) ([]appwire.Ask, error) {
	if _, _, hosted := appwire.ParseHostedAgentID(id); hosted {
		return b.listHostedAsks(id)
	}
	// A member at rest has no question a held conversation would add: one
	// waiting on the person says so in its presence and is not at rest.
	a, endRead, err := b.findCrewReader(id)
	if err != nil {
		return nil, err
	}
	defer endRead()
	var asks []appwire.Ask
	b.locked(func() {
		if a.live != nil {
			asks = append(asks, a.live.asks...)
		}
	})
	asks = append(asks, b.crewAsksOf(id)...)
	return append(asks, b.orderAsksOf(id)...), nil
}

// appAnsweredMark starts the value [appLive.answered] holds for an ask this app
// answered, so an answer of words alone, with no option, is still marked.
const appAnsweredMark = "app:"

// AnswerAsk answers one open ask through the engine's own answer door, the one
// the chat's question page uses. Its closing arrives on the question lane.
func (b *appBackend) AnswerAsk(id, askID, option, text string) error {
	return b.answerAskScope(id, askID, option, text, "")
}

// answerAskScope validates the chosen rule before writing or resolving anything.
func (b *appBackend) answerAskScope(id, askID, option, text, scope string) error {
	return b.answerAskThrough(id, askID, option, text, scope, false)
}

// answerAskThrough is answerAskScope told which door the words came by.
//
// A SECRET ASK'S WORDS COME ONLY BY asks.answer_secret. The engine would keep
// them out of the conversation whichever door they took, but a client's trace
// of this wire drops a credential by the METHOD that carries it, so words sent
// to a secret ask by asks.answer are a key in plain text in that trace (the
// app's UI2_WIRE_LOG). Refused here, every ordinary door refuses them at once:
// asks.answer, its scoped and batched forms, and anything added beside them.
func (b *appBackend) answerAskThrough(id, askID, option, text, scope string, secretDoor bool) error {
	return b.answerAskThroughChecked(id, askID, option, text, scope, secretDoor, nil)
}

func (b *appBackend) answerAskThroughChecked(id, askID, option, text, scope string, secretDoor bool, check func([]appwire.Ask) error) error {
	if _, _, hosted := appwire.ParseHostedAgentID(id); hosted {
		return b.answerHostedAsk(id, askID, option, text, scope, secretDoor)
	}
	b.resetCloseResumes(id)
	if handled, err := b.answerOrderAsk(askID, option); handled {
		return err
	}
	if handled, err := b.answerCrewAsk(id, askID, option, text, ""); handled {
		return err
	}
	a, endRead, err := b.findCrewOwner(id)
	if err != nil {
		return err
	}
	defer endRead()
	if handled, err := b.answerMoney(a, askID, option, text); handled {
		return err
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	var live *appLive
	var q session.Question
	var key string
	var refused error
	b.locked(func() {
		live = a.live
		open := false
		if live != nil {
			q, open = live.questions[askID]
		}
		if !open {
			refused = appwire.Errorf(appwire.CodeNotFound, "the ask %s is not open; it may have been answered elsewhere", askID)
			return
		}
		if check != nil {
			var asks []appwire.Ask
			for _, ask := range live.asks {
				if ask.ID == askID && live.answered[askID] == "" {
					asks = append(asks, ask)
					break
				}
			}
			if refused = check(asks); refused != nil {
				return
			}
		}
		q = b.connectedPluginQuestion(q)
		if q.SecretAnswer() && !secretDoor && strings.TrimSpace(text) != "" {
			refused = appwire.Errorf(appwire.CodeBadParams, "the ask %s takes a secret; send it by %s, never as an answer's text", askID, appwire.MethodAnswerSecret)
			return
		}
		key, refused = appValidateQuestionAnswer(askID, q, option, text, scope)
		if refused != nil {
			return
		}
		live.answered[askID] = appAnsweredMark + option
		live.lastUse = b.now()
	})
	if refused != nil {
		return refused
	}
	if q.Kind == session.QuestionConsent && option == appwire.OptionAlways {
		if !b.rememberAlways(b.consentCall(live, q.ID), scope) {
			b.locked(func() { delete(live.answered, askID) })
			return appwire.Errorf(appwire.CodeEngine, "the permission rule could not be saved")
		}
		b.locked(func() {
			if live.savedScopes == nil {
				live.savedScopes = map[string]string{}
			}
			live.savedScopes[askID] = scope
		})
		live.conn.Conv.ResolveConsentRemember(q.ID, true, session.ConsentRule)
		return nil
	}
	answer := session.Answer{Kind: q.Kind, ID: q.ID, Ref: q.Ref, Ask: q.Ask, Key: key, Change: strings.TrimSpace(text)}
	if key != "" {
		answer.Picked = []string{key}
	}
	if err := live.conn.Conv.ResolveQuestion(answer); err != nil {
		b.locked(func() { delete(live.answered, askID) })
		return appEngineError(err)
	}
	return nil
}

// appValidateQuestionAnswer is shared by immediate answers and Inbox preflight.
// Words alone remain valid for model questions and task redirects.
func appValidateQuestionAnswer(id string, q session.Question, option, text, scope string) (string, error) {
	key := ""
	if option != "" {
		picked, offered := appOptionNamed(q, option)
		if !offered {
			return "", appwire.Errorf(appwire.CodeBadParams, "the ask %s offers no option %q", id, option)
		}
		key = picked.key
	} else {
		required := false
		switch q.Kind {
		case session.QuestionConsent, session.QuestionKeep, session.QuestionLanding:
			required = true
		case session.QuestionTask, session.QuestionFactory, session.QuestionRecipe, session.QuestionItem, session.QuestionAutomation:
			required = strings.TrimSpace(text) == ""
		}
		if required {
			return "", appwire.Errorf(appwire.CodeBadParams, "the ask %s needs an option", id)
		}
	}
	switch q.Kind {
	case session.QuestionConsent:
		if err := appValidateScope(option, scope, q.ConsentScopes); err != nil {
			return "", err
		}
	case session.QuestionLanding, session.QuestionConflict:
		if key == session.LandingTellKey && strings.TrimSpace(text) == "" {
			return "", appwire.Errorf(appwire.CodeBadParams, "the ask %s needs words for Tell", id)
		}
	case session.QuestionFuel:
		answer := strings.ToLower(strings.TrimSpace(text))
		switch key {
		case "1":
			answer = orchestrate.GateTopup + ":" + answer
		case "2":
			answer = orchestrate.GateFinish
		case "3":
			answer = orchestrate.GateStop
		}
		if answer != orchestrate.GateFinish && answer != orchestrate.GateStop {
			amount, topup := strings.CutPrefix(answer, orchestrate.GateTopup+":")
			if _, valid := appParseUSD(amount); !topup || !valid {
				return "", appwire.Errorf(appwire.CodeBadParams, "the ask %s needs a positive top-up amount, finish or stop", id)
			}
		}
	}
	return key, nil
}

// appValidateScope keeps both answer doors on the permission's offered rules.
func appValidateScope(option, scope string, scopes []string) error {
	if option == appwire.OptionAlways && (scope == "" || !slices.Contains(scopes, scope)) {
		return appwire.Errorf(appwire.CodeBadScope, "choose one of this ask's scopes")
	}
	return nil
}

// appConsentWait bounds how long an always waits for the turn to have said
// which call it is about. The question and the call travel on two lanes and the
// question can arrive first; the wait is only ever paid on an always.
const appConsentWait = 2 * time.Second

// consentCall is the call approval id is about, as the turn announced it.
func (b *appBackend) consentCall(live *appLive, id uint64) appConsentCall {
	deadline := time.Now().Add(appConsentWait)
	for {
		var call appConsentCall
		seen := false
		b.locked(func() { call, seen = live.consents[id] })
		if seen || time.Now().After(deadline) {
			return call
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// rememberAlways uses the terminal's persistence path with the chosen scope.
func (b *appBackend) rememberAlways(call appConsentCall, scope string) bool {
	_, saved := config.SaveApproval(call.Tool, scope,
		func(shape string) error { return config.RememberBashApproval(config.ProfileDir(), shape) },
		func(tool string) error { return config.RememberToolApproval(config.ProfileDir(), tool, "allow") })
	return saved
}

// appRecords keeps the readings of journals that have not changed, so paging
// back through a long conversation parses its journal once rather than once a
// page, and bounds how many readings run at once. Its limits are the session
// package's own.
var appRecords = session.NewRecordCache(session.RecordCacheLimits{})

// Entries reads the agent's transcript off the disk, whether or not a
// conversation is held for it: the journal is written as the turn goes.
func (b *appBackend) Entries(id, before string, limit int) ([]appwire.Entry, bool, error) {
	page, err := b.EntriesWithFallback(id, before, limit)
	return page.Entries, page.More, err
}

func (b *appBackend) EntriesWithFallback(id, before string, limit int) (appwire.EntriesResult, error) {
	if run, ok := automation.ParseRunConversationID(id); ok {
		return b.orderBriefEntries(id, run, before, limit)
	}
	a, err := b.find(id)
	if err != nil {
		return appwire.EntriesResult{}, err
	}
	// A LIVE VIEW READS ITS HISTORY OVER THE LIVE DOOR, never from a folder
	// here and never from a saved head (app_live_open.go).
	var liveView bool
	b.locked(func() { liveView = a.liveRemote != nil })
	if liveView {
		return b.liveEntries(a, before, limit)
	}
	if a.hosted != nil {
		return b.hostedEntries(a, before, limit)
	}
	page, more, head, remoteErr := b.remoteEntries(a, before, limit)
	if head != "" {
		return appwire.EntriesResult{Entries: page, More: more, RemoteHead: head}, nil
	}

	var transcript string
	var at time.Time
	var totals appwire.EntryTotals
	var older int
	marks := map[int]appTurnMark{}
	b.locked(func() {
		transcript, at = a.transcript, a.view.UpdatedAt
		for n, mark := range a.marks {
			marks[n] = mark
		}
	})
	if transcript == "" {
		return appwire.EntriesResult{}, appEntriesBusy(remoteErr)
	}
	if remoteErr != nil {
		if _, err := os.Stat(transcript); err != nil {
			return appwire.EntriesResult{}, appEntriesBusy(remoteErr)
		}
	}
	err = appRecords.WithRecord(transcript, func(record session.Record) error {
		var activePicture string
		b.locked(func() { activePicture = a.pictureRequest })
		footers, err := b.readAppFooters(transcript)
		if err != nil {
			return err
		}
		appMarkInterruptedPictures(footers, activePicture)
		notes := func() (*appNoticeReader, error) { return b.noticeLog().Reader(id) }
		rows, _ := session.ReadProcessNotices(transcript)
		jobs := make(map[int]session.JobNotice, len(rows))
		for _, row := range rows {
			jobs[row.ID] = row
		}
		appFillJobHistory(jobs, appRecordItems(record))
		record.Earlier = appLinkJobHistory(record.Earlier, jobs)
		record.Entries = appLinkJobHistory(record.Entries, jobs)
		page, more, older, err = appEntryPageTotaled(id, record, at, marks, notes, before, limit, func(item session.DisplayEntry) appwire.ToolFacts {
			return b.appEntryFacts(a, item)
		}, b.crewFormedEntries(id), &totals, footers)
		return err
	})
	if err != nil {
		return appwire.EntriesResult{}, appEntriesBusy(err)
	}
	appMarkStepBrief(page, transcript)
	return appwire.EntriesResult{Entries: page, More: more, Older: &older, LocalFallback: remoteErr != nil, Messages: &totals}, nil
}

// appEntriesBusy says a reading refused at the gate as busy, so a client asks
// again rather than drawing an empty conversation; any other error is itself.
func appEntriesBusy(err error) error {
	if errors.Is(err, session.ErrRecordReadBusy) {
		return appwire.Errorf(appwire.CodeBusy, "too many conversations are being read at once; ask again in a moment")
	}
	return err
}

// appEntryPage is one page of a record's entries, newest last, and whether
// older entries sit before it.
//
// THE PAGE IS CUT BEFORE ANY TOOL ROW IS DRESSED OR ITS FACTS READ. A tool's
// title and lines are redacted and its facts can open its output file, so
// doing that for every call in a long conversation and then keeping two
// hundred was most of the cost of a page; the entries, their ids and the
// cursor are still told over the WHOLE record, because an id counts the
// person's messages from the first and an update is known only by a later call.
func appEntryPage(id string, record session.Record, at time.Time, marks map[int]appTurnMark, before string, limit int, facts func(session.DisplayEntry) appwire.ToolFacts) ([]appwire.Entry, bool, error) {
	return appEntryPageOf(id, record, at, marks, nil, before, limit, facts, nil)
}

// appEntryPageWithFormed is [appEntryPage] with a crew's formation facts laid
// in at their moments (appcrews.go).
func appEntryPageWithFormed(id string, record session.Record, at time.Time, marks map[int]appTurnMark, before string, limit int, facts func(session.DisplayEntry) appwire.ToolFacts, formed []appwire.Entry) ([]appwire.Entry, bool, error) {
	return appEntryPageOf(id, record, at, marks, nil, before, limit, facts, formed)
}

// appEntryPageWith is [appEntryPage] with the agent's kept notices of its
// kept-running processes (appnotices.go) laid in by time.
func appEntryPageWith(id string, record session.Record, at time.Time, marks map[int]appTurnMark, notes func() (*appNoticeReader, error), before string, limit int, facts func(session.DisplayEntry) appwire.ToolFacts) ([]appwire.Entry, bool, error) {
	return appEntryPageOf(id, record, at, marks, notes, before, limit, facts, nil)
}

// appEntryPageOf is one page with both: the crew's formation facts are laid
// into the entries first, so they are cursors like any other entry, and the
// kept notices of its kept-running processes are then laid in by time, each
// after the last entry at or before its moment. The record of notices is read
// backwards from the page's cursor, so a page holds at most limit of them
// however long the record is, and a notice's id is a cursor like any other
// entry's.
func appEntryPageOf(id string, record session.Record, at time.Time, marks map[int]appTurnMark, notes func() (*appNoticeReader, error), before string, limit int, facts func(session.DisplayEntry) appwire.ToolFacts, formed []appwire.Entry, kept ...[]appKeptFooter) ([]appwire.Entry, bool, error) {
	page, more, _, err := appEntryPageTotaled(id, record, at, marks, notes, before, limit, facts, formed, nil, kept...)
	return page, more, err
}

// appEntryPageCounted is appEntryPageOf with older: how many of the record's
// own entries (messages, tool rows, formed rows) sit before the page. Service
// notices are not counted.
func appEntryPageCounted(id string, record session.Record, at time.Time, marks map[int]appTurnMark, notes func() (*appNoticeReader, error), before string, limit int, facts func(session.DisplayEntry) appwire.ToolFacts, formed []appwire.Entry, kept ...[]appKeptFooter) ([]appwire.Entry, bool, int, error) {
	return appEntryPageTotaled(id, record, at, marks, notes, before, limit, facts, formed, nil, kept...)
}

// appEntryPageTotaled is [appEntryPageCounted] that also counts the whole
// transcript's messages into totals when it is not nil, from the same shaped
// entries every page is cut from.
func appEntryPageTotaled(id string, record session.Record, at time.Time, marks map[int]appTurnMark, notes func() (*appNoticeReader, error), before string, limit int, facts func(session.DisplayEntry) appwire.ToolFacts, formed []appwire.Entry, totals *appwire.EntryTotals, kept ...[]appKeptFooter) ([]appwire.Entry, bool, int, error) {
	items, places := appRecordPlaced(record)
	all, from := appEntryShapes(id, items, at, marks)
	appStampMessageSeqs(id, all, from, items)
	appMarkProgress(all, from, places, record.Progress)
	if len(record.ReplyReferences) > 0 {
		for i, item := range from {
			if place := places[item]; place >= 0 {
				all[i].References = record.ReplyReferences[place]
			}
		}
	}
	if len(kept) > 0 {
		all, from = appInsertFooters(all, from, kept[0], items)
	}
	if len(record.ModelSwitches) > 0 {
		formed = append([]appwire.Entry(nil), formed...)
	}
	for _, change := range record.ModelSwitches {
		formed = append(formed, appModelSwitchEntry(id, change))
	}
	if len(formed) > 0 {
		all = appWithFormed(all, formed, at, &from)
	}
	if words := strings.TrimSpace(record.Unreadable); words != "" {
		all = append(all, appwire.Entry{ID: "unreadable", Agent: id, Kind: appwire.EntryNotice, At: at, Text: words})
	}
	if totals != nil {
		*totals = appEntryTotalsOf(all)
	}
	var reader *appNoticeReader
	if notes != nil {
		r, err := notes()
		if err != nil {
			return nil, false, 0, err
		}
		reader = r
	}
	if reader != nil {
		defer reader.Close()
	}
	end := len(all)
	// bound is the moment notices on this page come before; a page cut at a
	// transcript entry holds only notices from before it.
	var bound *time.Time
	if before != "" {
		end = -1
		for i, entry := range all {
			if entry.ID == before {
				end = i
				break
			}
		}
		if end >= 0 {
			cut := all[end].At
			bound = &cut
		} else if reader != nil && strings.HasPrefix(before, "svc") {
			// A notice's id: the page is what came before that notice.
			for {
				n, ok := reader.Prev()
				if !ok {
					break
				}
				if n.id() == before {
					end = len(all)
					for end > 0 && all[end-1].At.After(n.At) {
						end--
					}
					break
				}
			}
		}
		if end < 0 {
			return nil, false, 0, appwire.Errorf(appwire.CodeNotFound, "this conversation has no entry %s", before)
		}
	}
	if reader != nil && bound != nil {
		for {
			n, ok := reader.Peek()
			if !ok || n.At.Before(*bound) {
				break
			}
			reader.Prev()
		}
	}
	// Walked back from the cursor: a notice at or after the entry before it
	// comes first, and a notice id given once in a page is not given twice.
	var notices []appwire.Entry
	order := make([]bool, 0, limit) // true is a notice
	seen := map[string]bool{}
	start := end
	for len(order) < limit {
		n, haveN := appwire.Entry{}, false
		if reader != nil {
			if notice, ok := reader.Peek(); ok && (start == 0 || !notice.At.Before(all[start-1].At)) {
				reader.Prev()
				if seen[notice.id()] {
					continue
				}
				seen[notice.id()] = true
				n, haveN = appServiceNoticeEntry(notice), true
			}
		}
		if haveN {
			notices = append(notices, n)
			order = append(order, true)
			continue
		}
		if start == 0 {
			break
		}
		start--
		order = append(order, false)
	}
	more := start > 0
	if reader != nil && !more {
		_, more = reader.Peek()
	}
	transcript, err := appDressedPage(items, all, from, start, end, facts)
	if err != nil {
		return nil, false, 0, err
	}
	page := make([]appwire.Entry, 0, len(order))
	ti, ni := 0, len(notices)-1
	for i := len(order) - 1; i >= 0; i-- {
		if order[i] {
			page = append(page, notices[ni])
			ni--
		} else {
			row := transcript[ti]
			row.References = slices.Clone(row.References)
			page = append(page, row)
			ti++
		}
	}
	return page, more, start, nil
}

// appDressedPage is the transcript entries start to end, each tool row
// dressed and given its call's facts, which is only done for a page.
func appDressedPage(items []session.DisplayEntry, all []appwire.Entry, from []int, start, end int, facts func(session.DisplayEntry) appwire.ToolFacts) ([]appwire.Entry, error) {
	page := append([]appwire.Entry{}, all[start:end]...)
	intents := appIntentCarriers(items)
	for i := range page {
		if start+i < len(from) && from[start+i] >= 0 {
			appDressTool(&page[i], items[from[start+i]])
			appDressIntent(&page[i], intents, from[start+i])
		}
	}
	// Existing facts keep their last same-id source, as older pages did. Only
	// the new process identity belongs to the exact result occurrence.
	wanted := map[string]bool{}
	for _, entry := range page {
		if entry.Kind == appwire.EntryTool && entry.Call != "" {
			wanted[entry.Call] = true
		}
	}
	if len(wanted) == 0 || facts == nil {
		return page, nil
	}
	calls := make(map[string]session.DisplayEntry, len(wanted))
	for _, item := range items {
		if item.Role == "tool" && wanted[item.CallID] {
			calls[item.CallID] = item
		}
	}
	for i := range page {
		if item, ok := calls[page[i].Call]; ok && page[i].Kind == appwire.EntryTool {
			item.ToolProcess = nil
			if start+i < len(from) && from[start+i] >= 0 {
				item.ToolProcess = items[from[start+i]].ToolProcess
			}
			page[i].ToolFacts = facts(item)
			if f := page[i].ToolFacts; f.Kind == appwire.ToolConnector && f.Connector != "" {
				page[i].Label = appSavedStepLabel(item.Tool, f.Connector, item.Args, page[i].OK, f.Refused || f.RejectedBeforeRun)
			}
		}
	}
	return page, nil
}

// appEntriesOf is a transcript as the app's entries, named by the rule the
// live pump names them by (see the entry ids above). The journal keeps no
// clock per message, so every entry carries the conversation's own last moment.
//
// A message this process sent carries its turn number, and the person's entry
// its client id, from marks; one sent before this launch has neither.
func appEntriesOf(agent string, items []session.DisplayEntry, at time.Time, marks map[int]appTurnMark) []appwire.Entry {
	entries, from := appEntryShapes(agent, items, at, marks)
	intents := appIntentCarriers(items)
	for i := range entries {
		appDressTool(&entries[i], items[from[i]])
		appDressIntent(&entries[i], intents, from[i])
	}
	return entries
}

func appChatToolTitle(tool, args, hint string) string {
	if tool == appShareTool {
		return appShareTitle
	}
	return redact.Secrets(tui3.ToolTitle(tool, args, hint))
}

// appDressTool writes a tool entry's title, summary and detail line, which
// are the costly part of an entry: each is redacted. Any other entry is left
// as it is.
func appDressTool(entry *appwire.Entry, item session.DisplayEntry) {
	if entry.Kind != appwire.EntryTool {
		return
	}
	entry.Title = appChatToolTitle(item.Tool, item.Args, item.Hint)
	entry.Label = appSavedStepLabel(item.Tool, "", item.Args, entry.OK, item.ToolResult.Refused() || item.ToolResult.RejectedBeforeRun())
	appDressMeaning(entry, item)
	if item.Tool == appShareTool {
		entry.OK, entry.Detail = appShareOutcome(item.Output, entry.OK)
		return
	}
	entry.Summary = redact.Secrets(item.Hint)
	entry.Detail = appDetail(redact.Secrets(item.Output))
}

// appDressMeaning writes a saved tool entry's meaning, read from its call by
// the rules its live row was (session.ToolStepMeaning), so a reopened
// conversation says what its live rows said.
func appDressMeaning(entry *appwire.Entry, item session.DisplayEntry) {
	if entry.Kind == appwire.EntryTool {
		entry.StepMeaning = appSavedMeaning(item, entry.ToolFacts.Connector)
	}
}

// appSavedMeaning is a recorded call's meaning, read from the record's own
// occurrence alone. The record keeps no tool's failure flag, so a call reads
// as failed only when a door refused it or its command said a nonzero exit.
func appSavedMeaning(item session.DisplayEntry, connector string) session.StepMeaning {
	if strings.TrimSpace(item.Tool) == "" {
		return session.StepMeaning{}
	}
	refused := item.ToolResult.Refused() || item.ToolResult.RejectedBeforeRun()
	exit := appExitOf(item.Output)
	call := session.StepCall{Tool: item.Tool, Connector: connector, Args: item.Args, Output: item.Output,
		Ended: true, OK: !refused && (exit == nil || *exit == 0), Refused: refused}
	return appRedactedMeaning(session.ToolStepMeaning(call))
}

// appIntentCarriers is, by item index, the intent of each turn's first tool
// call that acts for the person (session.ToolStepIntent): the call its live
// rows carried the turn's intent on. A person's message starts a turn.
func appIntentCarriers(items []session.DisplayEntry) map[int]string {
	out := map[int]string{}
	said := false
	for i, item := range items {
		switch {
		case item.Role == "user":
			said = false
		case item.Role == "tool" && !said:
			if intent := session.ToolStepIntent(item.Tool, item.Args); intent != "" {
				out[i], said = redact.Secrets(intent), true
			}
		}
	}
	return out
}

func appDressIntent(entry *appwire.Entry, intents map[int]string, from int) {
	if entry.Kind == appwire.EntryTool {
		entry.Intent = intents[from]
	}
}

// appEntryShapes is the entries with their ids, kinds and words, and for each
// the index of the item it was told from, with tool entries not yet dressed.
// Ids are counted over the whole record, so this is always told whole.
func appEntryShapes(agent string, items []session.DisplayEntry, at time.Time, marks map[int]appTurnMark) ([]appwire.Entry, []int) {
	entries := make([]appwire.Entry, 0, len(items))
	from := make([]int, 0, len(items))
	n, m, k, c := -1, 0, 0, 0
	update := appUpdates(items)
	for i, item := range items {
		// Each entry carries the instant its own line was written; the
		// conversation's latest moment stands in only where the record never
		// said.
		entry := appwire.Entry{Agent: agent, At: at, RunID: item.RunID}
		if !item.At.IsZero() {
			entry.At = item.At
		}
		switch item.Role {
		case appSummaryRole:
			if item.Pass != nil && item.Pass.Seq > 0 {
				entry = appCompactionEntry(agent, *item.Pass, appCompactionState(*item.Pass))
			} else {
				entry.ID, entry.Kind, entry.Text = "c"+strconv.Itoa(max(n, 0))+".s"+strconv.Itoa(c), appwire.EntrySummary, appCompactionWords
			}
			c++
		case "user":
			n, m, k = n+1, 0, 0
			// The words are the person's own and the attachments the ones that
			// rode on them, as the record keeps them on the message's line; a
			// line without that mark is its words, and has no attachments.
			entry.ID, entry.Kind, entry.Text, entry.Attachments = appUserEntryID(n), appwire.EntryUser, item.Text, appAttachmentsOf(item.Person)
			entry.Queued = item.Person != nil && item.Person.Queued
			entry.Reads = appPersonReads(item.Person)
			if item.Person != nil {
				appComposedFields(&entry, item.Person.Composed)
			}
		case "assistant", "aside":
			if strings.TrimSpace(item.Text) == "" {
				continue
			}
			// AN ANSWER CUT SHORT BY A STOP IS STILL THE ANSWER IT WAS. The
			// journal keeps it apart from the conversation, as a line the
			// session wrote, but it is the message the person watched stream
			// under this id; read back as a notice it was that paragraph said
			// a second time. Every other aside is the session's own dim line.
			// A LINE THE SESSION WROTE TO ITS MODEL IS NOT SHOWN: it is the
			// model's instruction — a wake, a landing note, the carry-on after a
			// quit — and never words to the person. A team's delivery is the
			// exception and is the crew's line.
			if item.Role == "aside" && item.ForModel && len(item.Team) == 0 {
				continue
			}
			// A REPLY THAT IS ONLY THE WITHDRAWAL TOKEN WITHDREW ITSELF: the
			// answer before it stands, and the token is never drawn.
			if item.Role == "assistant" && session.IsNoChangeReply(item.Text) {
				continue
			}
			if item.Role == "aside" && !item.Interrupted {
				entry.ID, entry.Kind, entry.Text, entry.Quiet = appNoteEntryID(n, k), appwire.EntryNotice, item.Text, true
				// A TEAM'S DELIVERY IS ITS LINES. The words around them are the
				// session's instruction to its model, and so is any other note
				// that rode in the same message; the crew's lines are what the
				// person reads.
				if len(item.Team) > 0 {
					entry.Text, entry.Team = appTeamDelivery(item.Team), appTeamLines(item.Team)
				}
				k++
				break
			}
			msg := m
			entry.ID, entry.Kind, entry.Text, entry.Msg = appAnswerEntryID(n, msg), appwire.EntryAnswer, strings.TrimSpace(item.Text), &msg
			entry.Text, entry.Anchors = afiresult.ParseAnchors(entry.Text)
			entry.ThinkingMS = item.ThinkingMS()
			if update[i] && item.Role == "assistant" {
				entry.Kind = appwire.EntryUpdate
			}
			m++
			// Older runners echoed the person's steering as a progress answer.
			// Hide only that producer-marked receipt, after reserving its id:
			// authored prose stays visible and later answers never renumber.
			if item.FactoryProgress && strings.HasPrefix(entry.Text, "steer: ") {
				continue
			}
		case "tool":
			// A TOOL'S RESULT MESSAGE IS NOT A SECOND CALL. The shaping keeps a
			// row for it with no call id and no name; the call it answers is
			// the entry above, with its output, so drawn alone it is a blank
			// step that no live event ever named. A call is told by its id or
			// its name, and one with either stays.
			if item.CallID == "" && item.Tool == "" {
				continue
			}
			call := item.CallID
			if call == "" {
				call = "#" + strconv.Itoa(i)
			}
			entry.ID, entry.Kind, entry.Call, entry.Name = appToolEntryID(call), appwire.EntryTool, item.CallID, item.Tool
		case "note":
			if strings.TrimSpace(item.Text) == "" {
				continue
			}
			entry.ID, entry.Kind, entry.Text, entry.Quiet = appNoteEntryID(n, k), appwire.EntryNotice, item.Text, true
			k++
		default:
			continue
		}
		if mark, ok := marks[n]; ok && n >= 0 {
			entry.Turn = mark.turn
			if entry.Kind == appwire.EntryUser {
				entry.ClientID = mark.clientID
			}
		}
		// THE RECORD'S ID WINS: it was written with the message and outlives the
		// process whose map the fallback above is. A line with none keeps the
		// process-local one, and a legacy line with neither has none — an id is
		// never matched up by turn, time or words.
		if entry.Kind == appwire.EntryUser && item.Person != nil && item.Person.ClientID != "" {
			entry.ClientID = item.Person.ClientID
		}
		if entry.Kind == appwire.EntryUser && item.Person != nil {
			entry.From = item.Person.From
		}
		entry.Author = appEntryAuthor(entry, item)
		entries = append(entries, entry)
		from = append(from, i)
	}
	return entries, from
}

// appUpdates marks each assistant message that was an UPDATE, as the live pump
// named it: a message whose own tool calls ran after it (the pump says the
// reply before a tool begins as an update, and the turn's last reply as its
// answer). The shaping writes a message's calls straight after it, so the
// mark is the very next item being a call. A later turn's calls never reach
// back: a turn a team delivery or a wake opened has no person's line in
// between, and its work once turned the previous turn's answer into an update.
func appUpdates(items []session.DisplayEntry) []bool {
	update := make([]bool, len(items))
	for i := 0; i+1 < len(items); i++ {
		next := items[i+1]
		update[i] = items[i].Role == "assistant" && next.Role == "tool" && (next.CallID != "" || next.Tool != "")
	}
	return update
}

// SetAutomaticModels changes fallback policy without changing the active request.
func (b *appBackend) SetAutomaticModels(id string, enabled bool) error {
	a, err := b.find(id)
	if err != nil {
		return err
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	if err := b.lentFence(a, "model selection"); err != nil {
		return err
	}
	if _, _, err := b.ensureLocked(a); err != nil {
		return err
	}
	var live *appLive
	b.locked(func() { live = a.live })
	door, ok := live.conn.Conv.(interface{ SetAutomaticModels(bool) error })
	if !ok {
		return fmt.Errorf("model selection policy is unsupported by this engine")
	}
	return door.SetAutomaticModels(enabled)
}

// SetModel moves the agent to another model, opening its conversation first if
// none is held: the choice is the conversation's own and is saved with it.
func (b *appBackend) SetModel(id, model string) (appwire.Agent, error) {
	model = strings.TrimSpace(model)
	if model == "" {
		return appwire.Agent{}, appwire.Errorf(appwire.CodeBadParams, "name a model")
	}
	a, err := b.find(id)
	if err != nil {
		return appwire.Agent{}, err
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	if a.hosted != nil {
		return b.setHostedModel(a, model)
	}
	if err := b.lentFence(a, "model"); err != nil {
		return appwire.Agent{}, err
	}
	if _, _, err := b.ensureLocked(a); err != nil {
		return appwire.Agent{}, err
	}
	var live *appLive
	b.locked(func() {
		live = a.live
		live.lastUse = b.now()
	})
	if live.conn.Lent || live.conn.Remote {
		return appwire.Agent{}, appFenceError(live.conn, "model")
	}
	if checked, ok := live.conn.Conv.(interface{ SetModelChecked(string) error }); ok {
		if err := checked.SetModelChecked(model); err != nil {
			return appwire.Agent{}, appEngineError(err)
		}
	} else {
		live.conn.Conv.SetModel(model)
	}
	if now := live.conn.Conv.Model(); now != "" {
		model = now
	}
	var view appwire.Agent
	b.locked(func() {
		a.view.Model = model
		if door, ok := live.conn.Conv.(interface{ ModelIdentity() session.ModelIdentity }); ok {
			state := door.ModelIdentity()
			a.view.ModelIdentity = &state
		}
		view = a.view
	})
	b.emit.Emit(appwire.EventAgentChanged, appwire.AgentChanged{Agent: view})
	// The answer says unread as agent.changed does.
	view.Unread = b.unreadOf(view.ID)
	return view, nil
}

// SetEffort sets how hard the agent's model is asked to think, opening its
// conversation first if none is held. The terminal's /effort uses this same
// conversation dial, so auto clears the stored override on either surface.
func (b *appBackend) SetEffort(id, word string) (appwire.Agent, error) {
	rung, ok := effort.Parse(word)
	if !ok {
		return appwire.Agent{}, appwire.Errorf(appwire.CodeBadParams, "effort is low, medium or high")
	}
	a, err := b.find(id)
	if err != nil {
		return appwire.Agent{}, err
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	if _, _, err := b.ensureLocked(a); err != nil {
		return appwire.Agent{}, err
	}
	var live *appLive
	b.locked(func() {
		live = a.live
		live.lastUse = b.now()
	})
	dial, ok := live.conn.Conv.(interface {
		SetConversationEffort(string) bool
		ConversationEffort() string
	})
	took := false
	if ok {
		if checked, yes := dial.(interface{ SetConversationEffortChecked(string) (bool, error) }); yes {
			took, err = checked.SetConversationEffortChecked(rung.String())
			if err != nil {
				return appwire.Agent{}, appEngineError(err)
			}
		} else {
			took = dial.SetConversationEffort(rung.String())
		}
	}
	if !ok || !took {
		return appwire.Agent{}, appwire.Errorf(appwire.CodeEngine, "this conversation has no thinking dial; update the engine and reconnect")
	}
	chosen := dial.ConversationEffort()
	if err := b.saveJobEffort(a.transcript, chosen); err != nil {
		return appwire.Agent{}, err
	}
	var view appwire.Agent
	b.locked(func() {
		a.view.Effort = chosen
		view = a.view
	})
	b.emit.Emit(appwire.EventAgentChanged, appwire.AgentChanged{Agent: view})
	// The answer says unread as agent.changed does.
	view.Unread = b.unreadOf(view.ID)
	return view, nil
}

// Warm opens the engine's process half — the profile, the model catalog, the
// harness and skill shelves every conversation is built on — behind the hello,
// so the first agents.create does not wait for it. It is what the terminal does
// as it starts, network included.
func (b *appBackend) Warm() {
	run := false
	b.locked(func() {
		if !b.closing && b.warmed == nil {
			b.warmed, run = make(chan struct{}), true
		}
	})
	if !run {
		return
	}
	defer close(b.warmed)
	defer guard.Recover("app/warm")
	if proc, err := b.process(); err == nil {
		b.warmFirstChat(proc)
	}
	b.sweepOutputs()
}

// createWorkspace is the folder agents.create opens a conversation in: the
// one asked for, or with none the work folder the person chose, or their home
// folder.
func (b *appBackend) createWorkspace(asked string) (string, error) {
	workspace := asked
	if strings.TrimSpace(workspace) == "" {
		_ = b.state.read(func(f *appStateFile) { workspace = f.workFolder() })
	}
	return engineWorkspace(workspace)
}

// warmFirstChat does now what a new chat's start would otherwise wait for:
// the skill shelf read for the folder a new chat opens in, and the day's spend
// the first turn is checked against. Both are kept, so the first message finds
// them done and only what changed since is read again.
func (b *appBackend) warmFirstChat(proc *v3Process) {
	if workspace, err := b.createWorkspace(""); err == nil {
		importForeignSkillsBeforeFirstMessage(proc.skillShelf(), workspace)
	}
	_, _ = session.DailySpendUSD(session.UsageLedgerPath(), b.now())
}

// process is the engine's shared process half. Once open it is kept; an open
// that failed is tried again on the next call ([openAppEngineProcess]),
// because the window may ask for models before it has handed over the key the
// open needs.
func (b *appBackend) process() (*v3Process, error) {
	if err := b.settleDayLimit(); err != nil {
		return nil, err
	}
	proc, err := openAppEngineProcess()
	if err == nil {
		b.markAssembled()
	}
	return proc, err
}

// markAssembled records that the process half is open. The first time, the
// providers it has no model list for yet are fetched in the background
// ([appBackend.warmProviderModels]): a provider connected before the process
// opened — the keys a launch hands over, a setup finished on its first screen
// — would otherwise offer nothing in models.list until the next fetch.
func (b *appBackend) markAssembled() {
	if proc := openedEngineProcess(); proc != nil {
		b.watchModelCompletions(proc)
	}
	if !b.assembled.Swap(true) {
		b.warmProviderModels()
	}
}

// appModelsWait bounds how long models.list waits for a model list still
// arriving when nothing is remembered on disk yet.
const appModelsWait = 3 * time.Second

// ListModels answers exactly what the terminal's model picker offers for the
// configured services — the same process catalog, the same per-service shelf,
// the same caches, through the picker's own composer ([tui3.PickerModels]) —
// in the picker's groups and order, with the model a new conversation runs on
// marked default, and added when no list names it, so the answer is never
// empty while a turn can run.
//
// A MODEL'S PROVIDER IS THE SERVICE THE PICKER GROUPS IT UNDER: the name it was
// connected as ("local" for a custom endpoint written that way, "codex" for
// the ChatGPT sign-in, "openrouter" for the default), and provider_name the
// service's own name. Only services with a key are listed, as in the picker.
//
// WITH NO PROVIDER CONNECTED THE ANSWER IS AN EMPTY LIST, NOT A FAILURE. Nothing
// has failed: there is no model a turn could run on, which is the ordinary
// state of an app whose setup was skipped. It used to be the process half's
// refusal to open, spelled for a terminal ("export OPENROUTER_API_KEY and run
// it again"); and once a process half that had opened lost its last provider,
// it was the default model alone, offered although nothing could run it.
// Connected is the rule providers.list answers signed_in by
// ([appBackend.providerConnected]), so the two never disagree.
func (b *appBackend) ListModels() ([]appwire.Model, error) {
	// What a local server says about its models is asked inside the list's
	// own wait, so a list that spent the wait on a catalog asks nothing.
	until := time.Now().Add(appModelsWait)
	models, sources, err := b.modelRows()
	if err != nil {
		return nil, err
	}
	b.addModelLimits(until, models, sources)
	return models, nil
}

// offeredModels is [appBackend.ListModels] for a check on what a person
// picked: the same rows, without the limits, which no check reads and which
// cost a question to a local server.
func (b *appBackend) offeredModels() ([]appwire.Model, error) {
	models, _, err := b.modelRows()
	return models, err
}

// modelRows is the rows of models.list and the services they were read from.
func (b *appBackend) modelRows() ([]appwire.Model, modelsource.Set, error) {
	if !b.providerConnected() {
		return []appwire.Model{}, modelsource.Set{}, nil
	}
	proc, err := b.process()
	if err != nil {
		return nil, modelsource.Set{}, appEngineError(err)
	}
	// THE DEFAULT SERVICE'S CATALOG IS WAITED FOR EVEN WHEN ANOTHER SERVICE HAS
	// ANSWERED: a list read before it lands is every other service's models
	// and none of the default's, which reads as the default not being there.
	// AND A PROVIDER JUST CONNECTED IS WAITED FOR TOO, within the same few
	// seconds: its list is being fetched behind the connection, and a list read
	// before it lands offers none of the models the person just connected.
	ctx, cancel := context.WithTimeout(context.Background(), appModelsWait)
	if proc.Models != nil {
		proc.Models.Warmed(ctx)
	}
	var warming chan struct{}
	b.locked(func() { warming = b.providerWarm })
	if warming != nil {
		select {
		case <-warming:
		case <-ctx.Done():
		}
	}
	cancel()
	_, sources := proc.currentAccount()
	rows := tui3.PickerModels(proc.ProfileDir, sources, proc.Shelf.pickerModels, proc.Shelf.modelsForService)
	names := map[string]string{}
	customIDs := map[string]string{}
	for _, service := range sources.All() {
		group := strings.ToLower(strings.TrimSpace(service.Source.Written))
		if group == "" {
			group = strings.ToLower(strings.TrimSpace(service.Source.Name))
		}
		name := strings.TrimSpace(service.Source.Name)
		if modelsource.IsCustomID(service.Source.ID) || name == "" {
			name = strings.TrimSpace(service.Source.Written)
		}
		names[group] = name
		if modelsource.IsCustomID(service.Source.ID) {
			customIDs[group] = service.Source.ID
		}
	}
	chosen := appDefaultModel()
	models := make([]appwire.Model, 0, len(rows)+1)
	seen := false
	for _, row := range rows {
		provider := strings.TrimSpace(row.Group)
		if provider == "" {
			provider = modelsource.DefaultID
		}
		name := row.ID
		if row.Direct {
			name = strings.TrimPrefix(row.ID, provider+"/")
		}
		model := appwire.Model{ID: row.ID, Name: name, Provider: provider, ProviderName: names[provider], Default: row.ID == chosen}
		if row.ListedAt > 0 {
			model.ListedAt = row.ListedAt
		}
		appModelFacts(&model, row)
		if model.ProviderName == "" && provider == modelsource.DefaultID {
			model.ProviderName = modelsource.DefaultSource("").Name
		}
		seen = seen || model.Default
		models = append(models, model)
	}
	// A PROVIDER THAT LISTS NO MODELS STILL OFFERS ITS OWN. The terminal's
	// picker draws such a provider as a line that says to type a model id,
	// which a menu cannot do; the app offers the model the terminal moves a
	// conversation onto when that provider connects
	// ([modelsource.Source.PreferredModel]), and offers nothing where there is
	// no such model rather than guess one.
	offered := map[string]bool{}
	for _, model := range models {
		offered[model.Provider] = true
	}
	for _, service := range sources.All() {
		group := strings.ToLower(strings.TrimSpace(service.Source.Written))
		if strings.EqualFold(service.Source.ID, modelsource.DefaultID) || group == "" || offered[group] || !service.HasCredentials() {
			continue
		}
		preferred := service.Source.PreferredModel(service.Door, nil)
		if preferred == "" {
			continue
		}
		id := service.Qualify(preferred)
		model := appwire.Model{ID: id, Name: preferred, Provider: group, ProviderName: names[group], Default: id == chosen}
		seen = seen || model.Default
		offered[group] = true
		models = append(models, model)
	}
	// The engine's default is offered as an extra row only when a connected
	// service can send it. With a provider connected whose list has not landed
	// yet, the default can still be the built-in OpenRouter model, and a row for
	// it would let first-run setup save a model nobody can reach.
	if !seen && chosen != "" && appCanSend(sources, chosen) {
		provider := modelsource.DefaultID
		if service, bare := sources.For(chosen); bare != chosen && service.Source.Written != "" {
			provider = strings.ToLower(service.Source.Written)
		}
		models = append(models, appwire.Model{ID: chosen, Name: chosen, Provider: provider, ProviderName: names[provider], Default: true})
	}
	// The picker groups by the routing name, but the app joins models to
	// providers by persisted identity. Keep qualified model IDs untouched: their
	// prefixes still select the same server when a conversation sends a turn.
	for i := range models {
		if id := customIDs[models[i].Provider]; id != "" {
			models[i].Provider = id
		}
	}
	return models, sources, nil
}

// appDefaultModel is the model a new conversation runs on, by the rule every
// local door opens one with ([v3TalkModel]).
func appDefaultModel() string {
	settings, err := config.LoadKeyless()
	if err != nil {
		return ""
	}
	return v3TalkModel("", settings)
}

// appFigure is a money figure, or nil for none.
func appFigure(usd float64) *float64 {
	if usd <= 0 {
		return nil
	}
	return &usd
}

// SpendToday reads this machine's usage ledger for today.
func (b *appBackend) SpendToday() (appwire.Spend, error) {
	now := b.now()
	limit, err := b.dayCap(now)
	if err != nil {
		return appwire.Spend{}, appEngineError(err)
	}
	spent, err := b.spentTodayChecked(now)
	if err != nil {
		return appwire.Spend{}, appEngineError(err)
	}
	spend := appwire.Spend{TodayUSD: spent, DayCapUSD: appFigure(limit)}
	if b.today == nil {
		reading, err := session.ReadDailySpend(session.UsageLedgerPath(), now)
		if err != nil {
			return appwire.Spend{}, appEngineError(err)
		}
		spend.FactoryAIUSD = appFigure(reading.FactoryAIUSD)
	}
	return spend, nil
}

// appSpendSettle is how long after a turn ends its spending is read again: the
// ledger is written behind the turn, not in front of its ending.
const appSpendSettle = 300 * time.Millisecond

// spendMoved says spend.changed once a turn's spending has reached the ledger,
// if today's figure moved, and hands today's figure to after.
func (b *appBackend) spendMoved(after func(appwire.Spend)) {
	time.AfterFunc(appSpendSettle, func() {
		defer guard.Recover("app/spend")
		if b.isClosing() {
			return
		}
		spend, err := b.SpendToday()
		if err != nil {
			return
		}
		moved := false
		b.locked(func() {
			moved = spend.TodayUSD != b.spent
			b.spent = spend.TodayUSD
		})
		if moved {
			b.emit.Emit(appwire.EventSpendChanged, appwire.SpendChanged{Spend: spend})
		}
		if after != nil {
			after(spend)
		}
	})
}

// watchSpendRows says spend.changed for ledger rows no turn ended with. Rows
// that arrive together cost one read. The answer stops the watching.
func (b *appBackend) watchSpendRows() (stop func()) {
	return session.OnUsageWritten(func() {
		if b.spendRowsPending.CompareAndSwap(false, true) {
			time.AfterFunc(appSpendSettle, func() {
				b.spendRowsPending.Store(false)
				b.spendMoved(nil)
			})
		}
	})
}

// ListTasks reads the agent's tasks off the disk whether or not its
// conversation is held — its own checkpoint first, which holds every task it
// ever had, finished ones included, then its project's task index for any the
// checkpoint does not name — and lays over them what a held conversation has
// said since.
func (b *appBackend) ListTasks(id string) ([]appwire.Task, error) {
	if a, err := b.find(id); err == nil && b.crewKeeps(id) && !b.isClosing() && !b.tidied(id) && b.memberRests(a) {
		return b.restingTasks(a, id)
	}
	return b.listTasksOf(id)
}

// listTasksOf is ListTasks for a conversation the crew keeps held when it is
// busy, and the files' answer otherwise.
func (b *appBackend) listTasksOf(id string) ([]appwire.Task, error) {
	a, endRead, err := b.findCrewOwner(id)
	if err != nil {
		return nil, err
	}
	defer endRead()
	return b.listTasksHeld(a, id)
}

// listTasksHeld reads disk and overlays the owner while the caller pins a.
func (b *appBackend) listTasksHeld(a *appAgent, id string) ([]appwire.Task, error) {
	var transcript string
	var fallback time.Time
	// A quick task is listed by AppQuickTasks, never as a task here (#1880).
	quickIDs := map[string]bool{}
	b.locked(func() {
		transcript, fallback = a.transcript, a.view.UpdatedAt
		if a.live != nil {
			for id := range a.live.quicks {
				quickIDs[id] = true
			}
		}
	})
	var tasks []appwire.Task
	index := map[string]int{}
	add := func(task appwire.Task) {
		if _, dup := index[task.ID]; dup {
			return
		}
		index[task.ID] = len(tasks)
		tasks = append(tasks, task)
	}
	// Running is a live claim, not the checkpoint's permanent resting state.
	presence, fresh := session.ReadSessionPresence(session.DirOf(transcript), b.now())
	for _, notice := range session.ReadSessionTasks(transcript) {
		if notice.State == session.TaskRunning && appTaskWasInterrupted(presence, fresh, strconv.FormatUint(notice.ID, 10), notice.StartedAt) {
			notice.State = session.TaskInterrupted
		}
		if notice.Kind == session.TaskKindQuick {
			quickIDs[appTaskID(id, notice.ID)] = true
			continue
		}
		// A TASK THE CONVERSATION LEFT RUNNING WHEN IT CLOSED is interrupted:
		// nothing is driving it. The protocol has no word for that, and it is
		// not done, so it is listed as failed with the reason as its result.
		if notice.State == session.TaskInterrupted {
			notice.State = session.TaskFailed
			if strings.TrimSpace(notice.Result) == "" {
				notice.Result = "Interrupted"
			}
		}
		at := notice.EndedAt
		if at.IsZero() {
			at = notice.StartedAt
		}
		if at.IsZero() {
			at = fallback
		}
		notice := notice
		if task, ok := appTaskOf(id, &notice, false, "", at); ok {
			add(task)
		}
	}
	if path := session.TaskIndexPath(transcript); path != "" {
		for _, row := range session.ReadTaskIndex(path) {
			if row.SessionID != id {
				continue
			}
			if row.Kind == session.TaskKindQuick {
				quickIDs[appIndexTaskID(id, row.ID)] = true
				continue
			}
			state := appTaskState(row.Status)
			interrupted := state == appwire.TaskRunning && appTaskWasInterrupted(presence, fresh, row.ID, row.StartedAt)
			if interrupted {
				state = appwire.TaskFailed
			}
			if state == "" {
				continue
			}
			at := row.EndedAt
			if at.IsZero() {
				at = row.StartedAt
			}
			if at.IsZero() {
				at = fallback
			}
			title := row.Title
			if title == "" {
				title = row.Label
			}
			parent := ""
			if row.Parent != "" && row.Parent != row.ID {
				parent = appIndexTaskID(id, row.Parent)
			}
			result := ""
			if interrupted {
				result = "Interrupted"
			}
			add(appwire.Task{
				ID: appIndexTaskID(id, row.ID), Agent: id, Parent: parent, Title: title,
				State: state, Result: result, Ending: string(row.Ending),
				UpdatedAt: at, YourCall: state == appwire.TaskUnverified,
			})
		}
	}
	owner, err := b.heldTaskViews(a)
	if err != nil {
		return nil, err
	}
	for taskID, task := range owner {
		if quickIDs[taskID] {
			continue
		}
		if i, ok := index[taskID]; ok {
			if task.UpdatedAt.IsZero() {
				task.UpdatedAt = tasks[i].UpdatedAt
			}
			if task.Title == "" {
				task.Title = tasks[i].Title
			}
			if task.Parent == "" {
				task.Parent = tasks[i].Parent
			}
			tasks[i] = task
			continue
		}
		if task.UpdatedAt.IsZero() {
			task.UpdatedAt = fallback
		}
		tasks = append(tasks, task)
	}
	appTaskExtras(tasks)
	return tasks, nil
}

// appIndexTaskID is a task index row's id on the wire: the agent's own number
// named with the agent, as every task id is (appwork.go).
func appIndexTaskID(agent, raw string) string {
	if n, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64); err == nil {
		return appTaskID(agent, n)
	}
	return raw
}

// appMemberAgent is a team member's agent id: its transcript's folder name.
func appMemberAgent(member teamstore.Member) string {
	transcript := member.File
	if strings.TrimSpace(transcript) == "" {
		transcript = member.Key
	}
	return appAgentID(transcript)
}

// Close lets every conversation go and stops the watchers.
func (b *appBackend) Close() error {
	// EOF must arm the process bound before any backend lock or crew wait.
	if b.leaving != nil {
		b.leaving()
	}
	b.clientTools.disconnect()
	appClientToolsBackend.CompareAndSwap(b, nil)
	// The links to other computers go first: a view being redialled would
	// otherwise hold the relay's tunnel while the app leaves.
	b.closeLive()
	already := false
	var waitClosed chan struct{}
	var crews *appCrewRun
	var agents, hosted []*appAgent
	var warmed chan struct{}
	var balances *appBalances
	var stopModelNotices func()
	var pluginAttempts []*appPluginAttempt
	b.locked(func() {
		if b.closedDone == nil {
			b.closedDone = make(chan struct{})
		}
		waitClosed = b.closedDone
		if already = b.closeClaimed; already {
			return
		}
		b.closeClaimed = true
		b.closing = true
		for id, attempt := range b.pluginAuth {
			pluginAttempts = append(pluginAttempts, attempt)
			delete(b.pluginAuth, id)
		}
		if b.left != nil {
			close(b.left)
		}
		if b.reportCancel != nil {
			b.reportCancel()
		}
		if b.accountAuth != nil {
			b.accountAuth.cancel()
			b.accountAuth.flow.Cancel()
		}
		crews, warmed, balances = b.crewRun, b.warmed, b.balances
		stopModelNotices = b.stopModelNotices
		if b.signIn != nil {
			b.signIn.Cancel()
			b.signIn = nil
		}
		for id, f := range b.follows {
			close(f.stop)
			delete(b.follows, id)
		}
		for _, a := range b.agents {
			agents = append(agents, a)
		}
		for _, a := range b.hostedAgents {
			hosted = append(hosted, a)
		}
	})
	if already {
		<-waitClosed
		return nil
	}
	defer close(waitClosed)
	if b.hurryReceipts != nil {
		b.hurryReceipts()
	}
	for _, attempt := range pluginAttempts {
		attempt.cancel()
		if attempt.flow != nil {
			attempt.flow.Cancel()
		}
	}
	lap := leaveLaps()
	b.closePair()
	if b.stopSyncedSettings != nil {
		b.stopSyncedSettings()
	}
	b.closeChats()
	lap("chats")
	if stopModelNotices != nil {
		stopModelNotices()
	}
	if b.devices != nil {
		b.devices.close()
	}
	b.stopClients()
	// THIS MACHINE'S FACTORY IS LET GO BEFORE ANYTHING THAT WAITS ON A
	// CONVERSATION. Stopping the close watch waits for a carry-on that may be
	// opening a conversation, and nothing below it is the factory's business;
	// the next engine cannot serve the factory until this one has let it go.
	// Its runner stops here the way a quit has always stopped it.
	b.closeLocalFactory()
	lap("local factory")
	b.stopCloseWatch()
	lap("close watch")
	if balances != nil {
		balances.stop()
	}
	b.closeFactories()
	b.closeHostedOrgs()
	lap("factories")
	// What was mid-reply and what was running is written down before anything
	// stops, so the next start can carry on (appquit.go).
	b.markQuit(agents)
	lap("mark quit")
	close(b.sweepStop)
	<-b.sweepDone
	if b.stopPhases != nil {
		b.stopPhases()
	}
	if b.stopStages != nil {
		b.stopStages()
	}
	if b.stopProgress != nil {
		b.stopProgress()
	}
	if b.briefs != nil {
		b.briefs.stop()
	}
	lap("background loops")
	if warmed != nil {
		<-warmed
	}
	// THE FACTORY'S GITHUB READERS END WITH THE BACKEND. The engine process's
	// own errands, the provider-model warm-up among them, are NOT stopped here:
	// the wire still waits for calls in flight after this Close returns, and
	// the engine closes after that, where RunApp closes it, so a receipt that
	// lands after the quit still reaches the ledger.
	stopFactoryLoaders(b.localProfile())
	lap("warm-up")
	if crews != nil {
		crews.close()
	}
	lap("crews")
	// EVERY CONVERSATION IS LET GO AT ONCE, each on its own goroutine, so the
	// quit waits for the slowest of them and never for their sum. Each is
	// timed in its two halves, the wait for its gate and its own close, and
	// one slower than [appLeaveSlowLap] is named on stderr: the sixth live
	// A+B run spent 18 seconds here with about 24 chats open, and nothing it
	// wrote said which conversation, or which half, it was waiting on.
	var wg sync.WaitGroup
	for _, a := range agents {
		if b.liveOf(a) == nil {
			continue
		}
		wg.Add(1)
		guard.Go("app/close", func() {
			defer wg.Done()
			// Stop first: a turn still running is interrupted rather than left
			// holding the gate while the process leaves.
			// A conversation joined on a window's host is that window's, and
			// is only detached from.
			if live := b.liveOf(a); live != nil && live.conn.Assembled {
				// The app is leaving; the person did not press stop.
				appInterruptFor(live.conn.Conv, session.StopByClosing)
			}
			b.letGoTimed(a, os.Stderr)
		})
	}
	for _, a := range hosted {
		wg.Add(1)
		guard.Go("app/hosted close", func() {
			defer wg.Done()
			b.letGo(a)
		})
	}
	wg.Wait()
	lap("conversations")
	// THE HOLDER DOOR GOES DOWN LAST OF THE CHATS' BUSINESS: every chat has
	// been let go, so nothing is left for another computer to be handed.
	deskHost.closeListener()
	// An unfinished crew open owns its gate but has no held conversation to
	// release. Optional file cleanup must not join that open; retain its files.
	var settled []*appAgent
	for _, a := range agents {
		if a.gate.TryLock() {
			a.gate.Unlock()
			settled = append(settled, a)
		}
	}
	b.closeReferences(settled)
	// A BLANK CONVERSATION LIVES NO LONGER THAN THE PROCESS THAT MADE IT
	// (appblank.go): with everything let go, each one this process made that
	// nobody said anything in is taken away.
	for _, a := range settled {
		b.reapBlank(a)
	}
	b.closeCollections()
	b.closeInboxMarks()
	lap("references")
	// Kept-running processes stay up through a quit; services.stop_all is
	// how a quit stops them (appservices.go).
	b.closeServices()
	lap("services")
	return nil
}

// letGo gives a's conversation back under its gate.
func (b *appBackend) letGo(a *appAgent) {
	a.gate.Lock()
	defer a.gate.Unlock()
	b.lockRelease(a)
	b.release(a)
}

// letGoTimed is letGo at quit, naming on w a conversation whose wait for its
// gate or whose own close took longer than [appLeaveSlowLap].
func (b *appBackend) letGoTimed(a *appAgent, w io.Writer) {
	began := time.Now()
	a.gate.Lock()
	defer a.gate.Unlock()
	b.lockRelease(a)
	gated := time.Now()
	var id string
	b.locked(func() { id = a.view.ID })
	b.release(a)
	if line := appSlowCloseLine(id, gated.Sub(began), time.Since(gated)); line != "" {
		fmt.Fprintln(w, line)
	}
}

// appSlowCloseLine is the stderr line for one slow conversation at quit, or ""
// for a quick one. It names the conversation by its id, which is no secret,
// and says which half was slow: a long wait for the gate is something else
// holding the conversation (an open still assembling it), and a long close is
// the conversation's own wrap-up (its turn, its commands, its save).
func appSlowCloseLine(id string, gate, close time.Duration) string {
	if gate+close <= appLeaveSlowLap {
		return ""
	}
	return fmt.Sprintf("codeaf app: leaving: conversation %s took %s (waiting for it %s, closing it %s)",
		id, (gate + close).Round(100*time.Millisecond), gate.Round(100*time.Millisecond), close.Round(100*time.Millisecond))
}

func (b *appBackend) liveNeedsYou(live *appLive) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return live.needsYou()
}

func (b *appBackend) isClosing() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.closing
}

// sweep lets idle conversations go ([appAgentIdle]).
func (b *appBackend) sweep() {
	defer close(b.sweepDone)
	ticker := time.NewTicker(appSweepEvery)
	defer ticker.Stop()
	for {
		select {
		case <-b.sweepStop:
			return
		case <-ticker.C:
			b.sweepOnce()
		}
	}
}

// sweepOnce is one look at the idle rule. A conversation is kept while a turn
// runs, a question waits for the person or a view stays open, whatever the clock says.
func (b *appBackend) sweepOnce() {
	var syncing bool
	b.locked(func() { syncing = b.drives != nil })
	if syncing {
		_, _ = b.SyncStatus()
	}
	now := b.now()
	appRestDisk.maintain(now)
	var idle []*appAgent
	b.locked(func() {
		for _, a := range b.agents {
			if live := a.live; live != nil && !a.viewOpen && !live.running && a.readers == 0 && now.Sub(live.lastUse) >= appAgentIdle {
				idle = append(idle, a)
			}
		}
	})
	for _, a := range idle {
		b.sweepAgent(a, now)
	}
}

// sweepAgent lets one idle conversation go, unless something took its gate or
// woke it since the look.
func (b *appBackend) sweepAgent(a *appAgent, now time.Time) {
	if !a.gate.TryLock() {
		return
	}
	defer a.gate.Unlock()
	var live *appLive
	keep := true
	b.locked(func() {
		live = a.live
		keep = live == nil || a.viewOpen || live.running || a.readers > 0 || now.Sub(live.lastUse) < appAgentIdle
	})
	// A CHAT ANOTHER COMPUTER IS WATCHING THROUGH THIS DESKTOP IS KEPT, whatever
	// the clock says: the viewer is somebody looking at it, the same as a view
	// open here (app_live.go). The clock starts again when the viewer leaves.
	if !keep && b.deskViewed(a) {
		b.locked(func() {
			if a.live == live {
				live.lastUse = b.now()
			}
		})
		return
	}
	// A member of an open crew stays held while it has work in flight or a
	// reason the crew would open it again at once; one with nothing to do goes
	// like any other, and the crew opens it when traffic comes (applazy.go).
	if !keep && appLiveWorkSettled(live) && !b.liveNeedsYou(live) && !b.serviceKeeps(a.view.ID) && (!b.crewKeeps(a.view.ID) || b.memberQuiet(a)) {
		// The state the app reads does not move: the conversation is as
		// idle on disk as it was in memory.
		b.releaseIdle(a)
	}
}

// appNoProvider is what the app is told when something could not start
// because no model provider is connected.
const appNoProvider = "no model provider is connected"

// appEngineError keeps a wire error's code and calls anything else the
// engine's failure, in words fit for a person.
//
// THE MISSING-KEY REFUSAL IS SAID IN THE APP'S WORDS. The terminal's remedy for
// it is to export OPENROUTER_API_KEY and run the command again, which a person
// in the app can do nothing with: the app connects providers itself, and a
// refusal that names a variable reads as something broken. It arrives as a
// value from the process half and as a sentence from across the loopback, so
// both are recognised ([appMissingKey]).
func appEngineError(err error) error {
	var wire *appwire.Error
	if errors.As(err, &wire) {
		return wire
	}
	var refusal *executor.WorkRefusal
	if errors.As(err, &refusal) {
		if refusal.Retryable {
			return &appwire.Error{Code: appwire.CodeUnreachable, Message: refusal.Line}
		}
		location := &appwire.Location{Here: false, Line: refusal.Line}
		if refusal.HolderID != "" {
			location.Holder = &appwire.LocationHolder{ID: refusal.HolderID, Name: refusal.HolderName}
		}
		return appLocationRefusal(location)
	}
	// A description of the message the engine would not keep is the app's to
	// correct, not the engine failing.
	if errors.Is(err, session.ErrMessageMark) {
		return &appwire.Error{Code: appwire.CodeBadParams, Message: redact.Secrets(plainWords(err.Error()))}
	}
	if appMissingKey(err) {
		return &appwire.Error{Code: appwire.CodeEngine, Message: appNoProvider}
	}
	// A removed computer reads the removal and its remedy, never the wire's sentinel.
	if errors.Is(err, directory.ErrRevoked) {
		return &appwire.Error{Code: appwire.CodeEngine, Message: appRemoved}
	}
	return appwire.Because(appwire.CodeEngine, redact.Secrets(plainWords(err.Error())), err)
}

// appMissingKey says whether err is the refusal for want of any provider: the
// value itself ([config.ErrNoAPIKey]), its sentence from across the loopback,
// or the wire error [appEngineError] made of either. It is the one reading of
// that refusal, so whatever waits on a key reads it the way it is said.
func appMissingKey(err error) bool {
	if err == nil {
		return false
	}
	var wire *appwire.Error
	if errors.As(err, &wire) && wire.Message == appNoProvider {
		return true
	}
	return errors.Is(err, config.ErrNoAPIKey) || strings.Contains(strings.ToLower(err.Error()), strings.ToLower(config.ErrNoAPIKey.Error()))
}

// appTeamLines is a team delivery's lines as facts, words redacted as the
// notice's own text is.
func appTeamLines(lines []session.TeamLine) []appwire.TeamLine {
	out := make([]appwire.TeamLine, 0, len(lines))
	for _, line := range lines {
		out = append(out, appwire.TeamLine{CrewName: line.Team, From: line.From, To: line.To, Kind: line.Kind, Text: redact.Secrets(strings.TrimSpace(line.Text)), Post: line.Thread})
	}
	return out
}

// appHandoff is what a finished team_post call delivered, read from its own
// answer (session.ReadTeamPost); nil for any other call, one with no answer,
// and one whose words named no recipient.
func appHandoff(tool, args, answer string) *appwire.Handoff {
	if tool != "team_post" || strings.TrimSpace(answer) == "" {
		return nil
	}
	if post, ok := session.ReadTeamPost(answer); ok {
		h := &appwire.Handoff{CrewName: post.Team, Crew: post.TeamID, To: post.To, Post: post.Post, Answers: post.Answers, Delivered: true, Up: post.Up}
		if post.Up {
			h.FromCrew = post.From
		}
		return h
	}
	var asked struct{ To string }
	if json.Unmarshal([]byte(args), &asked) != nil {
		return nil
	}
	to := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(asked.To)), "@")
	switch to {
	case "":
		return nil
	case "everyone":
		to = "room"
	}
	return &appwire.Handoff{To: to, Delivered: false, Reason: redact.Secrets(strings.TrimSpace(answer))}
}

// appTeamDelivery is a team delivery's lines as the person reads them: who
// said each, and what.
func appTeamDelivery(lines []session.TeamLine) string {
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		who := line.From
		switch who {
		case "you", "manager":
		case "system":
			who = "codeaf"
		default:
			who = "@" + who
		}
		out = append(out, who+": "+strings.TrimSpace(line.Text))
	}
	return redact.Secrets(strings.Join(out, "\n"))
}

// appModelFacts copies the catalog's per-model facts onto a models.list row:
// prices per million tokens, the context length and the Arena Elo.
//
// A PRICE IS SENT ONLY WHEN IT IS KNOWN. The picker rows carry PriceKnown where
// the catalog said its figures are real (a zero then is a free model); a row
// without it counts only when both figures are positive, the terminal's own
// rule for its in/M and out/M cells. Anything else sends no price, so the app
// shows a blank and never $0.
func appModelFacts(model *appwire.Model, row tui3.Model) {
	// A MODEL PRICED BY THE REQUEST has no per-million figure: a 0 there
	// would read as free.
	if row.RequestPrice <= 0 && row.PromptPrice >= 0 && row.CompletionPrice >= 0 && (row.PriceKnown || (row.PromptPrice > 0 && row.CompletionPrice > 0)) {
		in, out := appPerMillion(row.PromptPrice), appPerMillion(row.CompletionPrice)
		model.PriceInPerM, model.PriceOutPerM = &in, &out
	}
	if row.ContextLength > 0 {
		model.ContextLength = row.ContextLength
	}
	if row.ArenaElo > 0 {
		model.ArenaElo = row.ArenaElo
	}
}

// appPerMillion is a per-token price per million tokens, rounded to a
// billionth of a dollar so the float's noise (0.09999999999999999 for $0.10)
// never goes out.
func appPerMillion(perToken float64) float64 {
	return math.Round(perToken*1e6*1e9) / 1e9
}

// appCanSend reports whether model routes to a service that can authenticate.
func appCanSend(sources modelsource.Set, model string) bool {
	service, _ := sources.For(model)
	return service.HasCredentials()
}
