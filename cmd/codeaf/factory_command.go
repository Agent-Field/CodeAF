package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	factorygithub "github.com/Agent-Field/codeaf/internal/factory/github"
	"github.com/Agent-Field/codeaf/internal/phonepush"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/env"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/canvasrpc"
	"github.com/Agent-Field/codeaf/internal/factory/intake"
	"github.com/Agent-Field/codeaf/internal/factory/pipeline"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/filelock"
	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/home"
)

const factoryDefaultListen = "127.0.0.1:7420"

// factoryDiscovery lets another local client find the bound port, including
// when the host requested port zero. The token file is private like the config.
type factoryDiscovery struct {
	URL   string `json:"url"`
	PID   int    `json:"pid"`
	Token string `json:"token,omitempty"`
	App   bool   `json:"app,omitempty"`
}

// factoryRemovedDoor is what `codeaf factory add` and `codeaf factory webhook`
// answer now that the factory takes no work from a command or a script.
const factoryRemovedDoor = "codeaf factory add and codeaf factory webhook were removed: file work in the desktop app, connect GitHub or Jira there, or send custom triggers through AgentField"

func runFactory(args []string) error {
	verb := "serve"
	if len(args) > 0 {
		switch args[0] {
		case "serve", "steps", "convert", "token", "revoke", "revoke-sessions", "name", "add", "webhook":
			verb, args = args[0], args[1:]
		}
	}
	if verb == "steps" {
		flags := commandFlags("factory steps")
		if err := parseCommandFlags(flags, args); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return wrongCall("codeaf factory steps takes no arguments")
		}
		return printFactorySteps(os.Stdout)
	}
	if verb == "convert" {
		return runFactoryConvert(args, os.Stdout, os.Stderr)
	}
	if verb == "token" {
		return runFactoryToken(args)
	}
	// THE FACTORY HAS NO PROGRAMMATIC DOOR OF ITS OWN. Work is filed in the
	// desktop app, by a built-in connector set up there with clicks (GitHub,
	// Jira), or through AgentField; `add` and `webhook` were removed with the
	// open intake, and are named here only so a person who remembers them is
	// told where the work goes now.
	if verb == "add" || verb == "webhook" {
		return wrongCall(factoryRemovedDoor)
	}
	if verb == "name" {
		return runFactoryName(args)
	}
	if verb == "revoke" {
		return runFactoryRevoke(args)
	}
	if verb == "revoke-sessions" {
		flags := commandFlags("factory revoke-sessions")
		if err := parseCommandFlags(flags, args); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return wrongCall("codeaf factory revoke-sessions takes no arguments")
		}
		return revokeFactorySessions(os.Stdout)
	}
	flags := commandFlags("factory")
	listen := flags.String("listen", "", "address to listen on")
	path := flags.String("config", home.Join("factory", "config.yaml"), "host configuration")
	model := flags.String("model", "", "model slug for the factory")
	newOperator := flags.Bool("new-operator-link", false, "print a fresh one-time operator recovery link")
	oneModel := flags.Bool("one-model", false, "every factory text call runs on the named model; the tier rows stand down")
	if err := parseCommandFlags(flags, args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return wrongCall("use codeaf factory serve, steps, convert, token, revoke, revoke-sessions or name")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	modelName := strings.TrimSpace(*model)
	if *oneModel && modelName == "" {
		settings, err := config.LoadKeyless()
		if err != nil {
			return err
		}
		modelName = v3TalkModel("", settings)
	}
	return serveFactory(ctx, *path, *listen, os.Stdout, modelName, *oneModel, *newOperator)
}

func printFactorySteps(out io.Writer) error {
	_, err := io.WriteString(out, pipeline.FormatSteps())
	return err
}

// serveFactory owns the HTTP service and triage: it runs no job. Its runner doors
// are the lease's, so a run pressed anywhere queues the job for whichever
// attached worker pulls it, and every other verb reaches that worker through
// its lease (factory_run.go).
func serveFactory(ctx context.Context, configPath, listen string, out io.Writer, model string, oneModel bool, recovery ...bool) error {
	st, err := store.Open(v3FactoryRoot())
	if err != nil {
		return err
	}
	release, err := factoryFileLock(filepath.Join(st.Root(), "serve.lock"), true)
	defer release()
	if err != nil {
		return err
	}
	// Old PR jobs are forgotten behind the service, which never waits on it
	// (appFactoryHost.tidy); one that cannot be cleaned stays for the next start.
	guard.Go("factory/tidy", func() {
		if err := forgetFactoryPRJobs(ctx, st, config.ProfileDir()); err != nil {
			fmt.Fprintf(os.Stderr, "codeaf factory: some old PR jobs are kept for the next start: %v\n", err)
		}
	})
	cfg, err := factoryHostConfigAt(configPath, false)
	if err != nil {
		return err
	}
	if cfg.Repos != nil {
		if err := st.SetRepos(cfg.Repos); err != nil {
			return err
		}
	}
	if listen == "" {
		listen = cfg.Listen
	}
	secure, err := resolveFactoryTLS(cfg, listen, filepath.Dir(configPath))
	if err != nil {
		return fmt.Errorf("factory config %s: %w", configPath, err)
	}
	cfg.secure = &secure
	cfg.operatorLinks = true
	cfg.operatorRecovery = len(recovery) > 0 && recovery[0]
	listener, err := net.Listen("tcp", listen)
	if err != nil {
		return fmt.Errorf("factory cannot listen on %s: %w", listen, err)
	}
	defer listener.Close()
	// The server reads GitHub through its own grant while each caller's
	// signed-in identity supplies Activity and job ownership.
	limit := newGitHubLimit(os.Stderr)
	cfg.githubLimit = limit
	// A GITHUB APP THE HOST NAMES IS THE ORGANIZATION'S GITHUB: its installation
	// decides which repositories the server lists and reads. A key that cannot
	// be read stops the start here, in words, instead of serving an
	// organization that silently reads nothing.
	app, err := factorygithub.AppFromEnv()
	if err != nil {
		return fmt.Errorf("factory GitHub App: %w", err)
	}
	factorygithub.UseApp(app)
	seam := factoryServerSeam(st, factoryTokensPath(configPath), limit)
	service, err := startFactoryService(ctx, st, seam, listener, cfg.AccessToken, factoryTokensPath(configPath), cfg)
	if err != nil {
		return err
	}
	defer service.close()
	// THE SERVER HAS NO CONVERSATION, so its launch supplies the model pin
	// on the same parent the desk's worker uses. Triage reads it for every request.
	setFactoryModelPin(model, oneModel)
	// A JOB A START RULE STARTS ON A TEAM SERVER IS ITS OPERATOR'S.
	operator := factoryOperatorOwner(factoryTokensPath(configPath))
	startFactoryTriage(ctx, st, func(st *store.Store) *intake.Intake { return factoryIntakeOwned(st, operator) })
	// A GO-AHEAD ON A TEAM SERVER IS FOLLOWED BY THE SERVER ITSELF, after every
	// poll tick, so the jobs it covers start with no app attached.
	// A NEW ISSUE A WORKSTREAM'S FACTORY SWITCH TAKES joins that workstream
	// first ([serve.Handler.ClaimFactoryJobs]), so the go-ahead pass starts it
	// within the workstream's "start without asking" rule.
	stopPoll := startFactoryServerPoll(ctx, st, factoryTokensPath(configPath), limit, factoryServerChecks(service.handler.CheckReadAccess), func(ctx context.Context) error {
		return errors.Join(service.handler.ClaimFactoryJobs(ctx), factoryIntakeOwned(st, operator).GoAheads(ctx))
	})
	defer stopPoll()
	server, done := service.server, service.done
	// READY MEANS USABLE: the operator link's row is written before the
	// address is printed. A server that takes passwords never names it for a
	// GitHub login (film D14), so only a server that takes none waits on GitHub.
	operatorRow, err := service.handler.MintOperatorLink(cfg.operatorRecovery)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(out, service.public); err != nil {
		return err
	}
	operatorLink, err := factoryOperatorLink(ctx, service.handler, operatorRow, limit)
	if err != nil && ctx.Err() == nil {
		return err
	}
	if operatorLink.URL != "" {
		if _, err := fmt.Fprintln(out, "operator access link: "+operatorLink.URL); err != nil {
			return err
		}
	}
	for _, line := range service.notes {
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			return err
		}
		err := <-done
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// factoryService is one running factory HTTP service: the handler over a
// seam, its server on a listener, and the serve.json receipt naming it.
type factoryService struct {
	// url is the address this machine's own clients dial, which serve.json
	// names; public is the one a person is given. They differ when TLS is on.
	url       string
	public    string
	notes     []string
	server    *http.Server
	running   atomic.Bool
	door      *http.Server
	handler   *serve.Handler
	done      chan error
	discovery string
}

// startFactoryService serves seam on listener and writes serve.json, the
// receipt other codeaf processes on this machine discover it by. It is the one
// start both `codeaf factory` and a window serving in-process make, so the two
// can never answer differently. ctx bounds the long polls and change streams.
func startFactoryService(ctx context.Context, st *store.Store, seam factory.Seam, listener net.Listener, token, tokensPath string, hostConfigs ...factoryHostConfig) (*factoryService, error) {
	address := "http://" + listener.Addr().String()
	history, err := record.Open(st, record.Options{})
	if err != nil {
		return nil, err
	}
	// The service's watch, worker reports and record share the jobs' root, so
	// clients observe the same files the runner writes.
	var host factoryHostConfig
	if len(hostConfigs) > 0 {
		host = hostConfigs[0]
	}
	// A window and the explicit server both poll, while a service opened
	// only for local discovery does not promise a background read.
	servedBy := "factory"
	var poll time.Duration
	if token == "" {
		servedBy = "tui"
		poll = factoryPollEvery
	}
	if host.operatorLinks {
		poll = factoryPollEvery
	}
	mode := host.Mode
	if mode == "" {
		mode = api.FactoryTeam
		if servedBy == "tui" {
			mode = api.FactorySolo
		}
	}
	secure := factoryTLS{mode: factoryTLSOff}
	if host.secure != nil {
		secure = *host.secure
	}
	public := secure.publicURL(listener.Addr().String())
	jobWrites := factorygithub.JobWrites{Token: func(ctx context.Context) string { t, _ := factorygithub.TokenAt(ctx, home.Dir()); return t }}
	// Hosted chats are an organization server's opt-in: they are read only
	// for the explicit server, never for a window serving in-process, and a
	// setting that is half written stops the start with a sentence instead of
	// running chats on a secret nobody checked.
	var hosted *serve.HostedConfig
	var serverKey string
	if servedBy == "factory" && !host.appHosted {
		hosted, err = serve.ParseHostedConfig(env.Get("CODEAF_HOSTED_URL"), env.Get("CODEAF_HOSTED_SECRET"),
			env.Get("CODEAF_HOSTED_MODEL_URL"), env.Get("CODEAF_HOSTED_MODEL_UPSTREAM"), env.Get("CODEAF_HOSTED_MODEL_KEY"), true)
		if err != nil {
			return nil, err
		}
		if hosted != nil {
			if err := hostedFactorySettings(hosted, st, env.Get); err != nil {
				return nil, err
			}
			serverKey = hosted.ServerKey
		} else if mode == api.FactoryTeam {
			serverKey = strings.TrimSpace(env.Get("CODEAF_SERVER_KEY"))
			if err := serve.CheckServerKey(serverKey, st); err != nil {
				return nil, err
			}
		}
	}
	// The Factory's model door is the organization server's too: on when the
	// operator gave the Factory services their accesses (factory_meter_settings.go).
	var factoryMeter *serve.FactoryMeterConfig
	if servedBy == "factory" && !host.appHosted {
		if factoryMeter, err = factoryMeterSettings(env.Get, os.Getenv(config.APIKeyEnv), home.Dir()); err != nil {
			return nil, err
		}
	}
	// The server's own AI features (briefs, asks, planning, agents, recall,
	// ...) call models with the key saved in Settings, else with the key the
	// deployment gave the server itself: the same sources the model door
	// reads just above.
	var serverModelKey string
	if servedBy == "factory" && !host.appHosted {
		serverModelKey = strings.TrimSpace(env.Get("CODEAF_FACTORY_MODEL_KEY"))
		if serverModelKey == "" {
			serverModelKey = strings.TrimSpace(os.Getenv(config.APIKeyEnv))
		}
	}
	handlerConfig := serve.Config{
		Push:                    phonepush.FromEnvironment(),
		FactoryMeter:            factoryMeter,
		ServerModelKey:          serverModelKey,
		GitHubToken:             jobWrites.Token,
		LoopbackTrust:           host.LoopbackTrust,
		OrganizationRunnersOnly: host.OrganizationRunnersOnly,

		ProfileDir:     home.Dir(),
		ChangeAssignee: jobWrites.Assign,
		// A read, not a write: a person's start checks the one item is still
		// open on GitHub, so the team server keeps it too.
		// On an organization's server a member's start rechecks as that
		// member, never through the server's connection
		// (factory_member_github.go).
		Recheck: factorygithub.Rechecker(factoryMemberToken(jobWrites.Token)),
		// A drop deletes the job's local branch and folder on this machine,
		// and the conversations and crew kept on this machine, never anything
		// on GitHub, so the team server does it too.
		Folders: newFactoryJobFolders(st), DeleteChats: factoryDeleteJobChats(config.ProfileDir(), st), Mode: mode, OperatorLogin: host.OperatorLogin, TrustedProxies: secure.proxies, ServerKey: serverKey, AppHosted: host.appHosted, Hosted: hosted, HSTSSubdomains: host.HSTSIncludeSubdomains, Name: host.Name, GitHubClientID: host.GitHubClientID, RelayURL: host.RelayURL, Team: host.Team, Address: public, AccessToken: token, TokensPath: tokensPath, Store: st, Root: st.Root(), Record: history,
		ServedBy: servedBy, PollingEvery: poll, GitHubLimit: host.githubLimit.resets,
		Scout: factoryScoutLook(st, config.Load), Read: factoryClickRead(st, config.Load),
		// The organization's workstream agents, when the operator runs them
		// on this server with the organization's own key.
		WorkstreamAgent:       factoryWorkstreamAgent(st, config.Load),
		TaskCommentEstimate:   factoryTaskCommentEstimate(home.Dir()),
		AfiPlanningEstimate:   factoryAfiPlanningEstimate(home.Dir()),
		AfiBriefModel:         func() string { return factoryWorkstreamAgentModel(st, config.Load, home.Dir()) },
		WorkstreamAgentModel:  func(profile string) string { return factoryWorkstreamAgentModel(st, config.Load, profile) },
		AfiBriefPrice:         factoryAfiPrice(home.Dir()),
		AfiBriefRun:           factoryAfiComplete,
		AfiAskContextRun:      factoryAfiAskContext,
		AfiBriefPreviewRun:    factoryAfiPreview,
		OrgLearnRun:           factoryOrgLearnComplete,
		OrganizeSuggestRun:    factoryOrganizeSuggest,
		FollowSummaryEstimate: factoryFollowSummaryEstimate(home.Dir()),
		TextModel:             factoryOneModel,
		FollowSummary: func(ctx context.Context, key, model, text string, ceiling float64) (string, string, float64, error) {
			return factoryFollowSummary(ctx, home.Dir(), key, model, text, ceiling)
		},
		OrgRecallModel: factoryOrgRecallModel(st, home.Dir()),
		OrgModels:      factoryOrgModels(home.Dir()),
		AfiSources: serve.AfiSourceConfig{Key: env.Get("CODEAF_AFI_SOURCE_KEY"),
			RedirectOrigin: env.Get("CODEAF_AFI_REDIRECT_ORIGIN"),
			GoogleID:       env.Get("CODEAF_AFI_GOOGLE_CLIENT_ID"), GoogleSecret: env.Get("CODEAF_AFI_GOOGLE_CLIENT_SECRET"),
			SlackID: env.Get("CODEAF_AFI_SLACK_CLIENT_ID"), SlackSecret: env.Get("CODEAF_AFI_SLACK_CLIENT_SECRET")},
		// A `manager when …` approval's condition is judged by the floor's AI
		// filter, as a routing rule's question is.
		PassJudge:     factoryJudge(st, config.Load),
		PersonProfile: factoryMemberProfile(factoryPeople), PersonKnown: factoryPeople().Known, CodeOwners: factoryMemberOwners(factoryPeople),
		Pipeline: func(ctx context.Context, repo, dir string) (pipeline.File, error) {
			return factoryPipelineRead(ctx, st, repo, dir)
		},
		JobPipeline: func(ctx context.Context, it factory.Item, dir string) (pipeline.File, error) {
			return factoryJobRead(ctx, st, it, dir)
		},
	}
	// An organization's canvases are kept by canvas-core, run as the
	// `canvas` program beside this one (canvasrpc.Find). A server without it
	// keeps none and says so once; the routes are left off rather than
	// failing every request.
	if bin := canvasrpc.Find(); bin != "" {
		handlerConfig.Canvas = canvasrpc.New(bin, st.CanvasRoot())
	} else if servedBy == "factory" {
		fmt.Fprintf(os.Stderr, "codeaf factory serve: no `canvas` program beside codeaf, on PATH or in $%s; this organization keeps no canvases\n", canvasrpc.BinEnv)
	}
	if servedBy == "factory" && mode == api.FactoryTeam {
		// THE TEAM SERVER NEVER WRITES TO GITHUB, even with a host override.
		handlerConfig.ChangeAssignee = nil
		st.AskMainAgent(factory.TeamManagerCanHelp)
	}
	// An organization's server mails its invites only when told how to send
	// mail; without it an invite is a link to copy, and People says so.
	if servedBy == "factory" && mode == api.FactoryTeam && !host.appHosted {
		send, err := serve.SMTPMailer(env.Get("CODEAF_SMTP_URL"), env.Get("CODEAF_SMTP_FROM"))
		if err != nil {
			return nil, fmt.Errorf("CODEAF_SMTP_URL: %w", err)
		}
		handlerConfig.SendMail = send
	}
	handler := serve.New(seam, handlerConfig)
	// A job's task is read from the job, so its workstream hears when a job's
	// write moves the task (serve.JobWritten). Each service opens its own
	// store, so this is the store's only observer.
	st.ObserveWrites(handler.JobWritten)
	server := &http.Server{
		Handler: handler, ReadHeaderTimeout: 10 * time.Second,
		// Long polls and change streams must end with the service, otherwise
		// graceful shutdown waits on clients that are waiting on this process.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	// Every listener reports its end here; only the first is read, so the
	// channel holds one per listener and none of them blocks on the send.
	s := &factoryService{url: address, public: public, server: server, handler: handler, done: make(chan error, 2),
		discovery: filepath.Join(st.Root(), "serve.json")}
	served := listener
	if secure.on() {
		local, notes, err := s.serveTLS(ctx, secure, listener)
		if err != nil {
			return nil, err
		}
		served, s.notes = local, notes
	} else if !factoryLoopbackListen(listener.Addr().String()) && host.secure != nil && len(secure.proxies) == 0 {
		// A LISTED PROXY IS THE OPERATOR SAYING HTTPS ENDS IN FRONT OF THIS
		// PROCESS, so the warning would only tell them what they set up on
		// purpose, at every start of a Compose or Railway stack. With none
		// listed the plain socket is the only way in and the warning stands.
		s.notes = append(s.notes, "warning: serving plain HTTP on "+listener.Addr().String()+
			"; access tokens and sign-in sessions cross the network unencrypted. Serve HTTPS with tls: auto and a domain, "+
			"or put a reverse proxy that serves HTTPS in front and list it in trusted_proxies (the manual: hosting a team factory over HTTPS)")
	}
	s.running.Store(true)
	guard.Go("factory HTTP service", func() {
		err := server.Serve(served)
		s.running.Store(false)
		s.done <- err
	})
	if host.appHosted {
		s.discovery = ""
		return s, nil
	}
	body, err := json.Marshal(factoryDiscovery{URL: s.url, PID: os.Getpid(), Token: token})
	if err == nil {
		err = writeFactoryPrivate(s.discovery, append(body, '\n'))
	}
	if err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

// The hosted settings are checked before the organization server starts accepting connections.
func hostedFactorySettings(hosted *serve.HostedConfig, st *store.Store, get func(string) string) error {
	hosted.Heartbeat = serve.DefaultHostedHeartbeat
	if raw := strings.TrimSpace(get("CODEAF_HOSTED_HEARTBEAT")); raw != "" {
		interval, err := time.ParseDuration(raw)
		if err != nil || interval < time.Second || interval > time.Minute {
			return errors.New("CODEAF_HOSTED_HEARTBEAT must be a duration from 1s to 1m, such as 5s")
		}
		hosted.Heartbeat = interval
	}
	return hostedP1Settings(hosted, st, get)
}

// serveTLS serves HTTPS on the public listener, and answers the plain-HTTP
// local listener it opens in its place for serve.json.
//
// THIS MACHINE'S OWN CLIENTS KEEP PLAIN HTTP ON LOOPBACK. The certificate names
// the domain, never 127.0.0.1, so a window or `revoke-sessions` dialling the
// loopback address over HTTPS would be refused; a loopback socket never
// crosses a network, so it has nothing for TLS to protect.
func (s *factoryService) serveTLS(ctx context.Context, secure factoryTLS, listener net.Listener) (net.Listener, []string, error) {
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	config, door, err := secure.serverTLS(port)
	if err != nil {
		return nil, nil, err
	}
	local, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, nil, err
	}
	s.url = "http://" + local.Addr().String()
	s.server.TLSConfig = config
	guard.Go("factory HTTPS service", func() { s.done <- s.server.ServeTLS(listener, "", "") })
	var notes []string
	if secure.mode == factoryTLSAuto {
		notes = append(notes, "the certificate for "+secure.domain+" is requested on the first HTTPS connection, renewed on its own, and kept in "+secure.cacheDir)
	}
	if secure.redirect != "" {
		plain, err := net.Listen("tcp", secure.redirect)
		switch {
		case err == nil:
			s.door = &http.Server{Handler: door, ReadHeaderTimeout: 10 * time.Second,
				BaseContext: func(net.Listener) context.Context { return ctx }}
			guard.Go("factory HTTP redirect", func() { _ = s.door.Serve(plain) })
		case secure.mode == factoryTLSAuto && port != "443":
			notes = append(notes, "warning: cannot listen on "+secure.redirect+" ("+err.Error()+
				"), and certificates need port 80 or HTTPS on port 443; no certificate can be issued until one of them is reachable")
		case secure.mode == factoryTLSAuto:
			notes = append(notes, "port 80 is not available, so certificates are proven on port 443 alone and plain HTTP is not redirected")
		}
	}
	return local, notes, nil
}

// close stops serving and takes the receipt down, so nobody discovers a
// service that is gone.
func (s *factoryService) close() {
	s.running.Store(false)
	if s.discovery != "" {
		_ = os.Remove(s.discovery)
	}
	_ = s.server.Close()
	if s.door != nil {
		_ = s.door.Close()
	}
	s.handler.Close()
	if s.discovery != "" {
		stopFactoryLoaders("")
	}
}

// factoryFileLock coordinates service discovery and token writes across
// processes. A second service must not replace the first service's receipt.
func factoryFileLock(path string, nonBlocking bool) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return func() {}, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return func() {}, err
	}
	if err := filelock.Lock(f, true, nonBlocking); err != nil {
		f.Close()
		if filelock.IsBusy(err) {
			return func() {}, errors.New("a factory service is already running for this codeaf home")
		}
		return func() {}, err
	}
	return func() { _ = filelock.Unlock(f); _ = f.Close() }, nil
}
