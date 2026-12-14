package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/Agent-Field/codeaf/internal/env"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Agent-Field/codeaf/internal/buildinfo"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/devname"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	factorygithub "github.com/Agent-Field/codeaf/internal/factory/github"
	"github.com/Agent-Field/codeaf/internal/factory/intake"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/pipeline"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	factoryrun "github.com/Agent-Field/codeaf/internal/factory/run"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	factoryworker "github.com/Agent-Field/codeaf/internal/factory/worker"
	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/session"
)

// appFactoryHost mounts the solo floor without opening a second listener.
// Service election and worker election use the same files as terminal windows.
type appFactoryHost struct {
	// asleep is what this process was last told by the Mac's power door. A new
	// process starts awake, so its runner corrects what a lost wake left saved.
	asleep atomic.Bool
	// seam is the floor's door the service serves, kept for what the app asks
	// of this machine's factory directly (a job's conversations).
	seam          factory.Seam
	defaultTarget func() (factoryTarget, error)
	parent        func() session.Config
	// pin is a launch's explicit model choice (`runner join --model`) laid
	// over the home's own config when parent is nil; nil, or a pin naming no
	// model, leaves the home's own model.
	pin                                func() session.Config
	mu                                 sync.Mutex
	ctx                                context.Context
	cancel                             context.CancelFunc
	done                               chan struct{}
	floor                              *store.Store
	address, token, workspace, profile string
	credentials                        factorySessions
	handler                            *serve.Handler
	release                            func()
	closeDiscovery                     func()
	// quiet serves the factory's HTTP API and nothing else: no triage (which
	// calls a model) and no GitHub poll. The local host is quiet from start,
	// resume and setup, so those spend nothing; only an explicit
	// factory.local_run ends the quiet, through [appFactoryHost.readLoops]
	// (appfactory_setup.go).
	quiet                      bool
	transientWorkerCredentials bool
	// answered names the requests whose first answer the startup trace has
	// recorded (startup.log on the floor): the first of all, the queue, a job.
	// allAnswered is set once all three are, so every later answer skips the
	// lock.
	answeredMu  sync.Mutex
	answered    map[string]bool
	allAnswered atomic.Bool
	// loopMu guards the read loops' start and their shutdown, loopsOn says this
	// host already started them, loopsClosed that close has begun, and loops
	// counts the goroutines close waits for. THE START IS PER HOST, never per
	// process: a process-wide once would leave a later host in the same
	// process, after this one closed, without its reads for good.
	loopMu               sync.Mutex
	loopsOn, loopsClosed bool
	loops                sync.WaitGroup
	closeDone            chan struct{}
	// closed is set by the first close, for readers that hold mu rather than
	// loopMu. The context is not that signal: a host built to serve only (no
	// election, no model work) is given a context already cancelled.
	closed atomic.Bool
	// afterRead is the intake pass the running read loops run after each
	// poll, nil while none run; a person's door that wants a job routed now
	// ([appFactoryHost.routeNow]) runs the same one.
	afterRead func(context.Context) error
	// pollSource replaces the GitHub source of the poll; tests only, because
	// the forge client has no transport seam.
	pollSource func(ctx context.Context) *factorygithub.Source
	// newIntake replaces [factoryIntake], which refreshes rules and owners from
	// the forge; tests only, so none reaches it.
	newIntake func(*store.Store) *intake.Intake
	// githubHTTP and rules replace the factory's GitHub transport and its
	// pipeline-file reader; tests only, so none reaches the real forge.
	githubHTTP *http.Client
	rules      func(ctx context.Context, repo, dir string) (pipeline.File, error)
	seamHook   func(factory.Seam) factory.Seam
	// jira is the Jira poll beside the GitHub one (app_factory_jira.go).
	jira appJiraLoop
	// agentfield is the factory's AgentField node (app_factory_agentfield.go).
	agentfield appAgentField
	// jobFiled is told a job an AgentField trigger filed; the app's own
	// local host emits factory.jobs_changed with it. nil tells nobody.
	jobFiled func(job int)
}

func newAppFactoryHost(ctx context.Context, root, address, token string, credentials factorySessions) (*appFactoryHost, error) {
	floor, err := store.Open(filepath.Join(root, "v3", "factory"))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	// THE ENGINE'S WORKING DIRECTORY IS ONLY A FALLBACK, and never when it is
	// the codeaf home: a desk starts its engine wherever it likes, ~/.codeaf
	// included, and every chat that fell back to it swept codeaf's own state
	// (factory_chat_folder.go).
	cwd, _ := os.Getwd()
	workspace := factoryHostWorkspace(cwd)
	h := &appFactoryHost{ctx: ctx, cancel: cancel, done: make(chan struct{}), floor: floor, address: address, token: token, workspace: workspace, profile: config.ProfileDir(), credentials: credentials}
	floor.SetOutputPolicy(appFactoryOutputPolicy(h.profile))
	guard.Go("app/factory worker", func() { defer close(h.done); h.workers() })
	return h, nil
}
func (h *appFactoryHost) close() {
	done, first := h.claimClose()
	if !first {
		<-done
		return
	}
	defer close(done)

	h.cancel()
	<-h.done
	// THE READ LOOPS END BEFORE THE FLOOR IS LET GO, so no poll or triage
	// write lands after close. Both stop on the host's context, which is
	// cancelled above, and none can start once loopsClosed is set. THIS WAIT
	// HAS NO TIMEOUT OF ITS OWN, ON PURPOSE: it ends when the one request each
	// loop may have in flight returns, and every such request is bound to the
	// host's context or a per-request timeout. It is not capped at
	// [appLocalStopWait], which bounds only the runner before this point,
	// because letting go of the floor while a loop could still write to it
	// would break the no-write-after-close law.
	h.stopLoops()
	h.stopAgentField()
	stopFactoryLoaders(h.profile)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.handler != nil {
		h.handler.Close()
		path := filepath.Join(h.floor.Root(), "serve.json")
		body, _ := os.ReadFile(path)
		var saved factoryDiscovery
		if json.Unmarshal(body, &saved) == nil && saved.URL == h.address && saved.PID == os.Getpid() {
			_ = os.Remove(path)
		}
		h.handler = nil
	}
	if h.closeDiscovery != nil {
		h.closeDiscovery()
		h.closeDiscovery = nil
	}
	if h.release != nil {
		h.release()
		h.release = nil
	}
}

// claimClose makes the first caller of close the one that tears the host down,
// and hands every later caller the channel that closes when it has. The read
// loops are forbidden in the same critical section, so none starts after the
// first close began.
func (h *appFactoryHost) claimClose() (done chan struct{}, first bool) {
	h.loopMu.Lock()
	defer h.loopMu.Unlock()
	if h.closeDone != nil {
		return h.closeDone, false
	}
	h.closeDone = make(chan struct{})
	h.loopsClosed = true
	h.closed.Store(true)
	return h.closeDone, true
}

func (h *appFactoryHost) solo(_ context.Context) (http.Handler, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.handler != nil {
		return h.handler, nil
	}
	if h.closed.Load() {
		return nil, errors.New("the solo factory is closing")
	}
	trace := filepath.Join(h.floor.Root(), "startup.log")
	began := time.Now()
	if target, ok := liveFactoryDiscovery(); ok {
		traceStartup(trace, "factory: another codeaf serves this floor; used it after %d ms", ms(time.Since(began)))
		return appFactoryProxy(target), nil
	}
	discovered := time.Now()
	release, err := factoryFileLock(filepath.Join(h.floor.Root(), "serve.lock"), true)
	if err != nil {
		release()
		target, e := waitForFactoryDiscovery(factoryLockWait)
		traceStartup(trace, "factory: the floor was locked by another codeaf; waited %d ms (%v)", ms(time.Since(discovered)), e == nil)
		if e != nil {
			return nil, e
		}
		return appFactoryProxy(target), nil
	}
	locked := time.Now()
	history, err := record.Open(h.floor, record.Options{})
	if err != nil {
		release()
		return nil, err
	}
	seam := factorySeam(h.floor, h.workspace, h.profile)
	if h.seamHook != nil {
		seam = h.seamHook(seam)
	}
	seam = rememberGitHub(h.ctx, h.floor.Root(), h.chore, seam)
	h.seam = seam
	h.syncJiraReplier()
	// A stop nobody can ask a main agent about is the person's at once
	// (appfactory_stops.go).
	h.floor.AskMainAgent(h.asksMainAgent)
	priceRetry := factoryTaskCommentEstimate(h.profile)
	handler := serve.New(seam, serve.Config{PassJudge: factoryJudge(h.floor, config.Load), ProfileDir: h.profile, DefaultModel: h.defaultModel, RunnerModels: h.runnerModelsOrNone, GitHubToken: func(ctx context.Context) string { token, _ := factorygithub.TokenAt(ctx, h.profile); return token }, GitHubHTTPClient: h.githubHTTP, Mode: api.FactorySolo, ServedBy: "app", Address: h.address, AccessToken: h.token, Name: appLocalName, Store: h.floor, Root: h.floor.Root(), Record: history, PollingEvery: factoryPollEvery,
		Scout: factoryScoutLook(h.floor, config.Load), Read: factoryClickRead(h.floor, config.Load),
		TaskCommentEstimate: func(ctx context.Context, key, model, text string) (float64, error) {
			if key == "" {
				key = config.APIKeyAt(h.profile)
			}
			return priceRetry(ctx, key, model, text)
		},
		Route: h.routeNow,
		// A stalled job is reported to its manager, one turn of its own
		// conversation (appfactory_watchdog.go).
		Stalled: h.stalled,
		// A stop the main agent may decide is handed to it first, one turn of
		// the job's own conversation (appfactory_stops.go).
		Stopped: h.stopped,
		Pipeline: func(ctx context.Context, repo, dir string) (pipeline.File, error) {
			if h.rules != nil {
				return h.rules(ctx, repo, dir)
			}
			return factoryPipelineRead(ctx, h.floor, repo, dir)
		},
		JobPipeline: func(ctx context.Context, it factory.Item, dir string) (pipeline.File, error) {
			if h.rules != nil {
				return pipeline.JobFile(it, "", func(bool) (pipeline.File, error) { return h.rules(ctx, factory.RepoOf(it), dir) })
			}
			return factoryJobRead(ctx, h.floor, it, dir)
		},
		ChangeAssignee: factorygithub.JobWrites{Token: func(ctx context.Context) string { token, _ := factorygithub.TokenAt(ctx, h.profile); return token }}.Assign,
		// A person's start reads the one item again first (serve's endedOnGitHub).
		Recheck: factorygithub.Rechecker(func(ctx context.Context) string { token, _ := factorygithub.TokenAt(ctx, h.profile); return token }),
		// A drop deletes the job's local branch and folder on this machine,
		// and its conversations and crew.
		Folders: newFactoryJobFolders(h.floor), DeleteChats: factoryDeleteJobChats(h.profile, h.floor),
		PersonProfile: factoryPeopleAt(h.profile).Profile, PersonKnown: factoryPeopleAt(h.profile).Known, CodeOwners: factoryPeopleAt(h.profile).Owners})
	closeDiscovery, err := serveAppFactoryDiscovery(h.floor.Root(), factoryTarget{h.address, h.token})
	if err != nil {
		handler.Close()
		release()
		return nil, err
	}
	data, _ := json.Marshal(factoryDiscovery{URL: h.address, PID: os.Getpid(), App: true})
	if err = writeFactoryPrivate(filepath.Join(h.floor.Root(), "serve.json"), append(data, '\n')); err != nil {
		handler.Close()
		closeDiscovery()
		release()
		return nil, err
	}
	traceStartup(trace, "factory: ready in %d ms (discovery %d, lock %d, serve %d)", ms(time.Since(began)), ms(discovered.Sub(began)), ms(locked.Sub(discovered)), ms(time.Since(locked)))
	h.handler, h.release = handler, release
	h.closeDiscovery = closeDiscovery
	h.tidy(trace)
	// A factory that starts connected to AgentField registers again, as a new
	// instance, whether or not its read loops run.
	h.startAgentField()
	if h.quiet {
		return handler, nil
	}
	h.readLoops()
	return handler, nil
}

// tidy forgets the old standalone PR jobs behind the serving factory. THE
// FACTORY NEVER WAITS ON IT: it once ran before the service started, and one
// job it could not clean failed every launch, so the factory on that Mac never
// came up. It runs once per host while serve.lock is held, under the host's
// context. A job it cannot clean now stays as it is and is tried again at the
// next launch; the trace says what happened, and nothing reaches the person.
func (h *appFactoryHost) tidy(trace string) {
	h.chore("app/factory tidy", func() {
		began := time.Now()
		if err := forgetFactoryPRJobs(h.ctx, h.floor, h.profile); err != nil {
			traceStartup(trace, "factory: old PR jobs kept for the next launch after %d ms: %v", ms(time.Since(began)), err)
			return
		}
		traceStartup(trace, "factory: old PR jobs forgotten in %d ms", ms(time.Since(began)))
	})
}

// chore runs fn in the background under the host, and answers whether it
// started: none starts once close has begun, and close waits for every one
// that did before the floor is let go, so no chore writes after close.
func (h *appFactoryHost) chore(name string, fn func()) bool {
	h.loopMu.Lock()
	defer h.loopMu.Unlock()
	if h.loopsClosed || h.ctx.Err() != nil {
		return false
	}
	h.loops.Add(1)
	guard.Go(name, func() { defer h.loops.Done(); fn() })
	return true
}

// stopLoops forbids any later start and waits for the loops that began.
func (h *appFactoryHost) stopLoops() {
	h.forbidLoops()
	h.loops.Wait()
}

func (h *appFactoryHost) forbidLoops() {
	h.loopMu.Lock()
	defer h.loopMu.Unlock()
	h.loopsClosed = true
}

// readLoops starts what a serving factory reads by itself: the GitHub poll
// with its intake, and the cheap model read of new items (triage). Both run
// under the host's context, so closing the host stops them, and the host waits
// for them. It is idempotent, and a host that closed starts nothing.
//
// A QUIET HOST CALLS THIS ONLY WHEN A PERSON TURNS THE RUNNER ON
// (factory.local_run, after the factory knows whose GitHub this is), and only
// on the factory this host serves itself: it reads nothing of a team factory
// and nothing of another codeaf's. THIS CALL IS THE CONSENT TO THE
// REPOSITORY'S START RULES: the intake it wires in runs after every poll and
// triage tick and launches any New item the repository's factory.yaml allows,
// where before the app never ran an intake. The model never authorizes: triage
// only reads and proposes, and the rules alone decide. The model is the saved
// one, strictly: [factoryTriageModel] has no fallback.
func (h *appFactoryHost) readLoops() {
	h.loopMu.Lock()
	defer h.loopMu.Unlock()
	if h.loopsOn || h.loopsClosed || h.ctx.Err() != nil {
		return
	}
	h.loopsOn = true
	h.afterRead = h.intakeFor(h.floor).Once
	h.startJiraLocked(h.afterRead)
	h.loops.Add(2)
	guard.Go("app/factory triage", func() { defer h.loops.Done(); runFactoryTriage(h.ctx, h.floor, h.intakeFor) })
	guard.Go("app/factory poll", func() {
		defer h.loops.Done()
		var source *factorygithub.Source
		if h.pollSource != nil {
			source = h.waitForPollSource()
		} else {
			token := func(ctx context.Context) string { t, _ := factorygithub.TokenAt(ctx, h.profile); return t }
			source = waitForFactoryGitHub(h.ctx, h.floor, token, factoryWatchEvery)
		}
		if source != nil {
			factorygithub.Poll(h.ctx, source, h.floor, factoryPollEvery, factoryPollLog, factoryAfterPoll(h.intakeFor(h.floor)))
		}
	})
}

// pollLoop starts the GitHub poll, for this Mac's own factory: issues filed
// after setup reach Backlog. No triage reads what it brought, so it asks no
// model. Every pass runs the routing table over new jobs, and the label rule
// rides on it ONLY WHILE THE PERSON HAS TURNED "PICK UP ISSUES" ON in the
// factory's own rules ([appFactoryHost.routeAndPickUp]): then an issue that
// carries a start label and clears every rule starts by itself, and one a
// rule flags waits for the person. It shares [readLoops]' once-per-host
// guard, and closing the host stops it.
func (h *appFactoryHost) pollLoop() {
	h.loopMu.Lock()
	defer h.loopMu.Unlock()
	if h.loopsOn || h.loopsClosed || h.ctx.Err() != nil {
		return
	}
	h.loopsOn = true
	h.afterRead = h.routeAndPickUp
	h.startJiraLocked(h.routeAndPickUp)
	h.loops.Add(1)
	guard.Go("app/factory poll", func() {
		defer h.loops.Done()
		var source *factorygithub.Source
		if h.pollSource != nil {
			source = h.waitForPollSource()
		} else {
			token := func(ctx context.Context) string { t, _ := factorygithub.TokenAt(ctx, h.profile); return t }
			source = waitForFactoryGitHub(h.ctx, h.floor, token, factoryWatchEvery)
		}
		if source != nil {
			factorygithub.Poll(h.ctx, source, h.floor, factoryPollEvery, factoryPollLog, h.routeAndPickUp)
		}
	})
}

// routeAndPickUp is the intake pass after a poll. THE ROUTING TABLE IS READ
// FOR EVERY NEW JOB WHATEVER "PICK UP ISSUES" SAYS, so a rule's repository,
// pipeline, priority and start (auto, ask or backlog) always apply. The
// switch governs the label rule alone ([intake.Options.LabelStarts]): a job
// no rule matched starts or is held by its start labels only while it is on.
// The setting is read again every pass, so turning it off stops the next
// label start without a restart, and a rules file that cannot be read starts
// nothing by its labels.
//
// GITHUB BEHAVES EXACTLY AS IT DID BEFORE ROUTING WHEN THERE ARE NO RULES:
// with the switch off and an empty table, no pass runs at all, so nothing is
// read from GitHub or written on a job that the switch used to leave alone.
// A table that cannot be read runs the pass, whose own read refuses it.
//
// THE GO-AHEAD PASS RUNS EITHER WAY ([intake.Intake.GoAheads]), after the
// routing pass, as [factoryAfterPoll] runs it: a group policy is a person's
// own yes for the jobs it names, not a start rule, so neither Pick up issues
// being off nor an empty routing table withholds it.
func (h *appFactoryHost) routeAndPickUp(ctx context.Context) error {
	in := h.intakeFor(h.floor)
	if !h.picksUpIssues() {
		if rules, err := h.floor.Routes(); err == nil && len(rules) == 0 {
			return in.GoAheads(ctx)
		}
	}
	return errors.Join(in.LabelsGated(h.picksUpIssues).Once(ctx), in.GoAheads(ctx))
}

// picksUpIssues is the factory's Pick up issues switch as it reads now; off
// when its rules cannot be read.
func (h *appFactoryHost) picksUpIssues() bool {
	house, err := h.floor.HouseRules()
	return err == nil && house.StartOnItsOwn
}

// routeNow runs the intake pass the running read loops run, at once, for a
// person's door that just gave a job what routing needs (its repository, or a
// rule that routes it), or a runner that just came on ([routeSoon]). A
// host whose loops are not running routes nothing: its jobs start nowhere.
func (h *appFactoryHost) routeNow(ctx context.Context) error {
	after := h.readAfter()
	if after == nil {
		return nil
	}
	return after(ctx)
}

// routeSoon runs one intake pass in the background, under the host, for a
// change that may route jobs ALREADY WAITING: the runner turning on, or a
// routing table being saved. A FACTORY FED ONLY BY AGENTFIELD HAS NO POLL to
// run the pass for it (no watched repository), so without this a job filed
// while the runner was off, or before the rule that routes it existed, waits
// until some unrelated entry arrives. A host whose loops are off routes
// nothing ([appFactoryHost.routeNow]); a pass already running is not doubled
// (the store's intake lock), and a failed pass says why in the log, as a
// failed poll does.
func (h *appFactoryHost) routeSoon() {
	h.chore("app/factory route now", func() {
		if err := h.routeNow(h.ctx); err != nil && h.ctx.Err() == nil {
			log.Printf("factory: routing waiting jobs: %v", err)
		}
	})
}

// readAfter is [appFactoryHost.afterRead] under the loops' lock.
func (h *appFactoryHost) readAfter() func(context.Context) error {
	h.loopMu.Lock()
	defer h.loopMu.Unlock()
	return h.afterRead
}

// factoryPollLog is where a failed GitHub poll says why: the process's log,
// as the Jira feed's does, with secrets already taken out by the poll.
func factoryPollLog(line string) { log.Print(line) }

// intakeFor is the intake over st: the factory's own, or the test seam.
func (h *appFactoryHost) intakeFor(st *store.Store) *intake.Intake {
	if h.newIntake != nil {
		return h.newIntake(st)
	}
	// THE PERSON THIS FACTORY KNOWS IS ITS OPERATOR: a job a start rule
	// starts here is theirs.
	return factoryIntakeOwned(st, func(ctx context.Context) string {
		handle, _ := h.currentSeam().PersonHandle(ctx)
		return handle
	})
}

// currentSeam is the floor's door the service serves now.
func (h *appFactoryHost) currentSeam() factory.Seam {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.seam
}

// waitForPollSource is [waitForFactoryGitHub] over the test seam.
func (h *appFactoryHost) waitForPollSource() *factorygithub.Source {
	for {
		if source := h.pollSource(h.ctx); source != nil {
			return source
		}
		select {
		case <-h.ctx.Done():
			return nil
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// mountSolo follows the elected service when its hosting window closes.
// A surviving app can serve the same floor without requiring a restart.
func (h *appFactoryHost) mountSolo(ctx context.Context) (http.Handler, error) {
	if _, err := h.solo(ctx); err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler, err := h.solo(r.Context())
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"reason":"no_factory","error":"the solo factory is unavailable"}`))
			return
		}
		served := time.Now()
		handler.ServeHTTP(w, r)
		h.traceAnswer(r, time.Since(served))
	}), nil
}

// traceAnswer writes the first answer of all, of the queue and of a job to the
// startup trace, with how long each took: what a cold start waits on.
func (h *appFactoryHost) traceAnswer(r *http.Request, took time.Duration) {
	if h.allAnswered.Load() {
		return
	}
	kinds := []string{"any"}
	if r.URL.Path == "/v1/queue" {
		kinds = append(kinds, "queue")
	} else if rest, ok := strings.CutPrefix(r.URL.Path, "/v1/jobs/"); ok && rest != "" && !strings.Contains(rest, "/") {
		kinds = append(kinds, "job")
	}
	for _, k := range h.firstAnswers(kinds) {
		what := map[string]string{"any": "first answer", "queue": "first queue", "job": "first job"}[k]
		traceStartup(filepath.Join(h.floor.Root(), "startup.log"), "factory: %s %s %s in %d ms", what, r.Method, traceRoute(r.URL.Path), ms(took))
	}
}

// firstAnswers marks kinds as answered and returns the ones answered for the
// first time.
func (h *appFactoryHost) firstAnswers(kinds []string) []string {
	h.answeredMu.Lock()
	defer h.answeredMu.Unlock()
	var fresh []string
	for _, k := range kinds {
		if !h.answered[k] {
			if h.answered == nil {
				h.answered = map[string]bool{}
			}
			h.answered[k] = true
			fresh = append(fresh, k)
		}
	}
	if len(h.answered) == 3 {
		h.allAnswered.Store(true)
	}
	return fresh
}

func appFactoryProxy(target factoryTarget) http.Handler {
	address, _ := url.Parse(target.url)
	proxy := httputil.NewSingleHostReverseProxy(address)
	director := proxy.Director
	proxy.Director = func(r *http.Request) {
		director(r)
		r.Host = address.Host
		if !factoryWorkerPath(r.URL.Path) {
			r.Header.Set("Authorization", "Bearer "+target.token)
		}
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(503)
		_, _ = w.Write([]byte(`{"reason":"no_factory","error":"the solo factory is unavailable"}`))
	}
	return proxy
}

// targets reads only addresses. App session credentials remain in the key handoff.
func (h *appFactoryHost) targets() []factoryTarget {
	data, _ := os.ReadFile(filepath.Join(h.floor.Root(), "attach.json"))
	var saved struct {
		URL       string                       `json:"url"`
		Factories []struct{ URL, Mode string } `json:"factories"`
	}
	_ = json.Unmarshal(data, &saved)
	out := []factoryTarget{}
	for _, row := range saved.Factories {
		if row.Mode == "solo" {
			if target, ok := liveFactoryDiscovery(); ok {
				out = append(out, target)
			}
		} else if token := h.credentials.FactorySession(row.URL); token != "" {
			out = append(out, factoryTarget{row.URL, token})
		}
	}
	if len(saved.Factories) == 0 && saved.URL != "" {
		if token := h.credentials.FactorySession(saved.URL); token != "" {
			out = append(out, factoryTarget{saved.URL, token})
		}
	}
	if len(out) == 0 && h.defaultTarget != nil {
		if target, err := h.defaultTarget(); err == nil {
			if token := h.credentials.FactorySession(target.url); token != "" {
				target.token = token
			}
			out = append(out, target)
		}
	}
	// THE ORGANIZATION'S SERVER RUNNER: the server the operator's .env names
	// is a target of its own, reached with the runner's service access,
	// beside this machine's own factory, which it keeps working.
	if server, ok := serverRunnerTargetNow(); ok {
		known := false
		for _, t := range out {
			known = known || strings.TrimRight(t.url, "/") == server.url
		}
		if !known {
			out = append(out, server)
		}
	}
	return out
}
func (h *appFactoryHost) workers() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	release, ok := h.electWorker(ticker.C)
	if !ok {
		return
	}
	defer release()
	clearDeadFactoryMirrors(filepath.Join(h.floor.Root(), "workers"))
	closeControl := h.runnerControl()
	defer closeControl()
	type running struct {
		cancel context.CancelFunc
		done   chan struct{}
		token  string
		// needs is what the runner attached lacking ([appFactoryHost.needs]),
		// stored by runWorker as it attaches.
		needs *atomic.Value
	}
	active := map[string]running{}
	generation := config.SettingsGeneration()
	defer func() {
		for _, run := range active {
			run.cancel()
		}
		for _, run := range active {
			<-run.done
		}
	}()
	for h.ctx.Err() == nil {
		wanted := map[string]factoryTarget{}
		for _, target := range h.targets() {
			wanted[target.url] = target
		}
		// A RUNNER READS WHAT IT LACKS ONCE, WHEN IT ATTACHES. The app hands
		// this engine its provider key a moment after launch, often after the
		// runner attached, and such a runner refused every job until the
		// engine restarted. A settings change that supplies what it lacked
		// attaches it again; nothing is leased to a runner that lacks a
		// provider, so no work is cut.
		recheck := false
		if g := config.SettingsGeneration(); g != generation {
			generation, recheck = g, true
		}
		var needsNow *string
		for address, run := range active {
			select {
			case <-run.done:
				delete(active, address)
				continue
			default:
			}
			target, ok := wanted[address]
			stale := !ok || target.token != run.token
			if !stale && recheck {
				stale = runnerGainedWhatItLacked(run.needs, func() string {
					if needsNow == nil {
						n := h.needs()
						needsNow = &n
					}
					return *needsNow
				})
			}
			if stale {
				run.cancel()
				<-run.done
				delete(active, address)
			}
		}
		for address, target := range wanted {
			if _, ok := active[address]; ok {
				continue
			}
			ctx, cancel := context.WithCancel(h.ctx)
			done := make(chan struct{})
			needs := &atomic.Value{}
			active[address] = running{cancel, done, target.token, needs}
			guard.Go("app/factory slots", func() { defer close(done); h.runWorker(ctx, target, needs) })
		}
		select {
		case <-h.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// runnerGainedWhatItLacked is whether a runner that attached lacking something
// (attached holds what, once it attached) would now attach lacking nothing.
func runnerGainedWhatItLacked(attached *atomic.Value, now func() string) bool {
	if attached == nil {
		return false
	}
	was, _ := attached.Load().(string)
	return was != "" && now() == ""
}

// runWorker runs this machine's runner against target and stores in needs
// what it attached lacking.
func (h *appFactoryHost) runWorker(ctx context.Context, target factoryTarget, needs *atomic.Value) {
	sum := sha256.Sum256([]byte(target.url))
	mirror, err := store.Open(filepath.Join(h.floor.Root(), "workers", strconv.Itoa(os.Getpid()), hex.EncodeToString(sum[:8])))
	if err != nil {
		return
	}
	mirror.SetOutputPolicy(appFactoryOutputPolicy(h.profile))
	defer os.RemoveAll(mirror.Root())
	source, raw, ok := h.parentSource()
	if !ok {
		return
	}
	current := source.Config
	turns := factoryShapeTurnsFrom(h.floor, h.workspace, h.profile, current)
	turns.refusal = source.Refusal
	turns.liveOK = factoryLiveOK(raw, h.profile)
	maker := h.stepMaker(mirror, source)
	if target.url == h.address {
		// Memory admission reads Pause and Stop before their worker signal arrives.
		// Receipts still book on the mirror and follow its ordinary settlement path.
		maker.memoryOwner = h.floor
	}
	// A JOB FILED WITH run_on IS RUN BY ITS AGENTFIELD REASONER, over this
	// factory's own connection, and kept here as an ordinary job.
	remote := &afRemote{items: mirror, floor: h.floor, conn: h.agentFieldConn, news: afTellNews, meter: newFactoryMeterClient(env.Get), door: serverRunnerDoor(target)}
	if remote.meter != nil {
		// The runner's own model calls for a job (its conversations, judging,
		// triage) name the job to the organization's model door, which must
		// hold the job's access first. The job is this worker's, or, on this
		// machine's own factory, its floor's (the same job numbers).
		lookup := func(job int) (factory.Item, error) {
			it, err := mirror.Get(job)
			if err != nil && target.url == h.address {
				return h.floor.Get(job)
			}
			return it, err
		}
		defer addFactoryJobOpener(func(job int) bool { _, err := lookup(job); return err == nil }, remote.meter.jobOpener(lookup))()
	}
	runner := buildFactoryRunnerWith(mirror, h.floor, h.workspace, h.profile, maker, turns, remote.Run, factoryrun.ExecutorFunc(remote.Step), remote.Answer, remote.SpendCapClear, serverRunnerDoor(target))
	dial := h.runnerDial(target)
	machine, _ := os.Hostname()
	kind := api.RunnerCI
	if runtime.GOOS == "darwin" {
		kind = api.RunnerMac
		if target.url == h.address {
			kind = api.RunnerThisMac
		}
	}
	dirs, _ := h.floor.Checkouts()
	checkouts := []api.Checkout{}
	takes := map[string]bool{}
	for repo, path := range dirs {
		checkouts = append(checkouts, api.Checkout{Repo: repo, Path: path})
		takes[repo] = true
	}
	if target.url == h.address {
		takes[lease.EveryRepo] = true
	}
	var me api.Me
	server := serverRunnerTarget(target)
	if server {
		// The server runner has no person to ask about: it is the
		// organization's, on a team factory ([serverRunnerWorker] names it).
		me.Mode = api.FactoryTeam
	}
	// A RUNNER THAT REGISTERS STARTS ITS AGENTFIELD NODE when this host is
	// connected to a control plane, so a job it leases that runs on an
	// AgentField reasoner finds the node up. A node already running on what is
	// kept is left as it is.
	if node := h.agentFieldNode(); node != nil {
		if _, _, kept := node.Conn.Kept(); kept && h.ctx != nil && h.ctx.Err() == nil {
			_ = node.Refresh(h.ctx)
		}
	}
	for ctx.Err() == nil && !server {
		if appFactoryRequest(ctx, target, "GET", "/v1/me", nil, &me) == nil {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
	shape := serverRunnerWorker(target, factoryAttachShape{handle: me.Handle, takes: takes})
	me.Handle, takes = shape.handle, shape.takes
	if !server && (me.Mode == api.FactorySolo || (me.Mode == "" && factoryLoopback(target.url))) {
		takes[lease.EveryRepo] = true
		if runtime.GOOS == "darwin" {
			kind = api.RunnerThisMac
		}
	}
	// The worker asks before every lease poll (#2596), and each answer is also
	// left where the lost-runner recovery reads it (#2570), so that reader sees
	// the word the runner last attached with rather than the one it started with.
	lacks := func() string {
		word := h.needs()
		if needs != nil {
			needs.Store(word)
		}
		return word
	}
	// Polls follow the same saved policy as new step conversations, without
	// replacing a refusal a conversation is about to read from its source.
	dial.retryModel = func() (string, bool) {
		cfg, err := factoryApplyTaskPolicy(raw(), h.profile)
		if !cfg.OneModel {
			return "", err == nil
		}
		return strings.TrimSpace(cfg.Model), err == nil && !factoryPolicyRefused(cfg)
	}
	oneModel, _ := dial.retryModel()
	factoryworker.Run(ctx, factoryworker.Options{Dial: dial.dial, Keep: dial.keep, Attach: api.WorkerAttach{BindSession: h.transientWorkerCredentials, Machine: machine, Name: factoryRunnerDisplayName(ctx), Handle: me.Handle, OS: runtime.GOOS, Cores: runtime.NumCPU(), Model: oneModel, CodeafVersion: buildinfo.String(), Kind: kind, Slots: factoryBenches(), Checkouts: checkouts, TakesUnassigned: takes}, Needs: lacks, Slots: factoryBenches(), Desired: dial.desiredSlots, Runner: runner, Mirror: mirror, DeliveryRoot: filepath.Join(h.floor.Root(), "worker-reports"), LocalFactory: target.url == h.address || (me.Mode == api.FactorySolo && factoryLoopback(target.url)), LocalLease: factoryLocalLease(mirror, remote.meter), CarryStop: remote.CarryStop, Reply: func(ctx context.Context, it factory.Item, words string) error {
		_, err := turns.through(ctx, it, words, nil)
		return err
	}})
}

// The registration key must survive a display-name change.
func factoryRunnerDisplayName(ctx context.Context) string {
	if name, ok := devname.Chosen(home.Dir()); ok {
		return devname.Shown(name)
	}
	if runtime.GOOS == "darwin" {
		lookup, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		if raw, err := exec.CommandContext(lookup, "/usr/sbin/scutil", "--get", "ComputerName").Output(); err == nil {
			if name, err := devname.Clean(strings.TrimSpace(string(raw))); err == nil {
				return name
			}
		}
	}
	name := devname.Default()
	if _, err := net.ParseMAC(name); err == nil {
		return "Computer"
	}
	return name
}

// stepMaker opens this worker's step conversations. A step's money is the
// leased job's, so its meter reads and books it on mirror, the copy of the job
// the factory handed over; the report carries what it booked back. A runner
// whose home holds no factory of its own has no other record of the budget.
func (h *appFactoryHost) stepMaker(mirror *store.Store, source *factoryParentSource) stageMaker {
	return factoryStageMakerFrom(h.floor, h.workspace, h.profile, source.Config).withRefusal(source.Refusal).withJobs(mirror)
}

// parentSource is the parent every conversation of this host opens from: the
// injected launch config, or the worker's own governed one, settled on the saved
// Task models policy either way. It is false when the worker cannot build one.
func (h *appFactoryHost) parentSource() (*factoryParentSource, func() session.Config, bool) {
	raw := h.parent
	if raw == nil {
		settings, err := config.LoadKeyless()
		if err != nil {
			return nil, nil, false
		}
		// The worker's own ordinary governed config; the saved Task models policy
		// is settled on it below, exactly as it is on an injected parent.
		base, err := h.homeParent(settings)
		if err != nil {
			return nil, nil, false
		}
		raw = func() session.Config {
			settings, err := config.LoadKeyless()
			if err != nil {
				// THE SAVED POLICY IS STILL READ: its rows do not depend on this load, so
				// a profile switched to one model refuses or runs the one model here
				// rather than the stale Auto crew. RESIDUAL: a config.json that is
				// itself unreadable answers Auto, so the intent cannot be proven and the
				// auto base stays; refusing every load error would change Auto.
				return base
			}
			fresh, err := h.homeParent(settings)
			if err != nil {
				return base
			}
			return fresh
		}
	}
	// THE SAVED TASK MODELS POLICY IS THE FACTORY JOB'S (factory_taskmodels.go),
	// whichever parent this host was given.
	source := &factoryParentSource{raw: raw, profile: h.profile}
	return source, raw, true
}

// homeParent is the governed conversation config this home's own profile
// gives: its model and its model services with their keys, the ones `codeaf
// chat` here would read, with the launch's explicit pin on top. A one-model pin
// goes through governance as `--one-model` does, so no crew rung survives it.
func (h *appFactoryHost) homeParent(settings config.Config) (session.Config, error) {
	// A job's quoted calls price a floating alias at its target's endpoints.
	cfg := session.Config{Workspace: h.workspace, Model: settings.Model, Sources: settings.Sources, PricedID: settings.Models.PricedID}
	if h.pin != nil {
		pin := h.pin()
		if model := strings.TrimSpace(pin.Model); model != "" {
			cfg.Model = model
		}
		cfg.OneModel = pin.OneModel
	}
	return applyV3Governance(cfg, h.profile, false, cfg.OneModel)
}

// needs is the runner state word for what this host lacks before a step can
// run here, "" when it lacks nothing. Only a host whose conversations open from
// this home's own profile can lack a provider: an injected parent carries the
// provider of whoever injected it. The test is the one every launch that
// cannot ask for a key uses ([config.Load]), so a runner says it needs a
// provider exactly when `codeaf chat --once` here would refuse for want of one.
func (h *appFactoryHost) needs() string {
	if h.parent != nil {
		return ""
	}
	if _, err := config.Load(); errors.Is(err, config.ErrNoAPIKey) {
		return api.RunnerNeedsProvider
	}
	return ""
}

// defaultModel is the model this machine's runner opens a step on when the job
// names none and the step says no effort: [factory.StepModel] over the
// factory's default and this runner's models, exactly as the stage maker
// reads it.
func (h *appFactoryHost) defaultModel() string {
	runner, ok := h.runnerModels()
	if !ok {
		return ""
	}
	// A spending file that cannot be read says nothing here, and the start
	// that reads it refuses.
	spending, _ := h.floor.Spending()
	return factory.StepModel(factory.Stage{}, factory.Item{}, factory.ModelDefaults{Factory: spending.DefaultModel, Runner: runner}).Model
}

// runnerModels is what this machine's runner knows about models, read from the
// parent every stage opens from, settled on the saved Task models policy; ok
// is false when the worker cannot build one.
func (h *appFactoryHost) runnerModels() (factory.RunnerModels, bool) {
	source, _, ok := h.parentSource()
	if !ok {
		return factory.RunnerModels{}, false
	}
	return factoryRunnerModels(h.profile, source.Config()), true
}

// runnerModelsOrNone is [appFactoryHost.runnerModels] for the factory's reads:
// none when the worker cannot build a parent.
func (h *appFactoryHost) runnerModelsOrNone() factory.RunnerModels {
	r, _ := h.runnerModels()
	return r
}

// Power uses the elected runner's saved registration, so a second process
// never registers a duplicate merely to report this machine sleeping.
// runnerDial is the worker door into target for this host's runner, which
// knows whether this Mac has said it is going to sleep.
func (h *appFactoryHost) runnerDial(target factoryTarget) *factoryWorkerDial {
	dial := newFactoryWorkerDial(h.floor, func() (factoryTarget, error) { return target, nil })
	dial.awake = func() bool { return !h.asleep.Load() }
	if h.transientWorkerCredentials {
		dial.transient = make(map[string][]string)
	}
	return dial
}

func (h *appFactoryHost) power(ctx context.Context, asleep bool) error {
	h.asleep.Store(asleep)
	dial := newFactoryWorkerDial(h.floor, nil)
	all := dial.readCreds()
	data, err := os.ReadFile(filepath.Join(h.floor.Root(), "attach.json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var attached struct {
		URL       string                       `json:"url"`
		Factories []struct{ URL, Mode string } `json:"factories"`
	}
	if len(data) != 0 && json.Unmarshal(data, &attached) != nil {
		return errors.New("invalid factory connections")
	}
	active := map[string]bool{}
	if attached.URL != "" {
		active[attached.URL] = true
	}
	for _, row := range attached.Factories {
		if row.Mode == "team" {
			active[row.URL] = true
		}
	}
	if target, ok := liveFactoryDiscovery(); ok {
		active[target.url] = true
	}
	var failures []error
	for address, credentials := range all {
		if !active[address] {
			continue
		}
		for _, credential := range credentials {
			if credential == "" {
				continue
			}
			target := factoryTarget{address, credential}
			if err := appFactoryRequest(ctx, target, "POST", "/v1/runners/presence", api.RunnerPresence{Asleep: asleep}, nil); err != nil {
				failures = append(failures, errors.New("factory runner is unavailable"))
			}
			break
		}
	}
	return errors.Join(failures...)
}
func appFactoryRequest(ctx context.Context, target factoryTarget, method, path string, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	data, _ := json.Marshal(body)
	r, err := http.NewRequestWithContext(ctx, method, target.url+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	r.Header.Set("Authorization", "Bearer "+target.token)
	r.Header.Set("Content-Type", "application/json")
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	defer transport.CloseIdleConnections()
	response, err := (&http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(r)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode >= 300 {
		return errors.New("factory refused the request")
	}
	if out != nil {
		return json.NewDecoder(response.Body).Decode(out)
	}
	return nil
}

// Local log policy follows this Mac's profile, including for mirrors of a team factory.
//
// THE POLICY IS THE STORE'S OWN DEFAULT until the profile carries one:
// config.AppOutputPolicyAt is not in this branch's config package, and a nil
// policy is the store's documented "no override", so nothing is invented here.
func appFactoryOutputPolicy(profile string) func() (int, int) { return nil }
