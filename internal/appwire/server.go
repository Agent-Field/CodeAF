package appwire

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/effort"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/session"
)

// writerQueue is how many frames may wait for stdout before a sender waits.
// It bounds the memory a stalled reader can make this process hold, and it is
// never what the engine's own read loops wait on: those hand their events to
// an [Outbox], whose sender is the one that waits here.
const writerQueue = 1024

// MaxEntries is the most transcript entries one agents.entries answers, and
// what a request that names no limit gets.
const MaxEntries = 200

// handlerGrace is how long a leaving process waits for calls still in flight
// to answer after the engine has been closed under them. A call that has not
// answered by then is abandoned; the process is exiting either way.
const handlerGrace = 2 * time.Second

// Server is one stdio connection to the app: the one writer, the sequence
// counter, and the dispatch table.
type Server struct {
	frames chan frame

	// mu guards closed against a late Emit. A sender holds the read lock while
	// it queues, and the leaving process takes the write lock before it closes
	// the queue, so no frame is ever sent on a closed channel.
	mu     sync.RWMutex
	closed bool
	// greeted is whether the hello has been queued. Until it has, every other
	// frame waits in early: the app refuses a connection whose first line is
	// not the hello, and the backend can emit before Serve has built it (a
	// slow start's idle sweep, a crew opening its members).
	greeted bool
	early   []frame

	wrote chan struct{}
	err   error
}

// NewServer starts the writer over out. Every line this process writes to the
// app goes through it, so the sequence numbers are assigned in exactly the
// order the lines leave.
func NewServer(out io.Writer) *Server {
	s := &Server{frames: make(chan frame, writerQueue), wrote: make(chan struct{})}
	go s.write(out)
	return s
}

// write is the one writer. It encodes each frame once, writes it to a
// buffered stdout, and flushes when nothing else is waiting: a burst of frames
// is one system call, and a lone frame leaves at once.
func (s *Server) write(out io.Writer) {
	defer close(s.wrote)
	buffered := bufio.NewWriterSize(out, 64<<10)
	var seq uint64
	put := func(f frame) {
		if s.err != nil {
			return
		}
		number := uint64(0)
		if f.event != "" {
			seq++
			number = seq
		}
		line, err := f.encode(number)
		if err != nil {
			// A value that cannot be encoded is a bug in this binary, and the
			// app is still owed an answer to the request that produced it.
			if f.event != "" {
				return
			}
			line, _ = frame{id: f.id, err: Errorf(CodeEngine, "the answer could not be encoded: %v", err)}.encode(0)
		}
		line = append(line, '\n')
		if _, err := buffered.Write(line); err != nil {
			s.err = err
		}
	}
	for f := range s.frames {
		put(f)
	drain:
		for {
			select {
			case next, ok := <-s.frames:
				if !ok {
					break drain
				}
				put(next)
			default:
				break drain
			}
		}
		if s.err == nil {
			if err := buffered.Flush(); err != nil {
				s.err = err
			}
		}
	}
	if s.err == nil {
		_ = buffered.Flush()
	}
}

// Emit queues one event. It is safe from any goroutine, and after the server
// has closed it drops the event: the app has stopped reading.
func (s *Server) Emit(event string, data any) {
	s.send(frame{event: event, data: data})
}

// EmitContext lets a lifecycle-owned background sender cancel its queue wait.
// Cancellation drops that event; frames already queued keep their wire order.
func (s *Server) EmitContext(ctx context.Context, event string, data any) {
	s.sendContext(ctx, frame{event: event, data: data})
}

func (s *Server) send(f frame) {
	s.sendContext(context.Background(), f)
}

func (s *Server) sendContext(ctx context.Context, f frame) {
	if ctx.Err() != nil {
		return
	}
	put := func(f frame) {
		select {
		case <-ctx.Done():
		case s.frames <- f:
		}
	}
	s.mu.RLock()
	if s.greeted || s.closed {
		defer s.mu.RUnlock()
		if !s.closed {
			put(f)
		}
		return
	}
	s.mu.RUnlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.closed:
	case s.greeted:
		put(f)
	case f.event == EventHello:
		s.greeted = true
		put(f)
		for _, held := range s.early {
			put(held)
		}
		s.early = nil
	default:
		s.early = append(s.early, f)
	}
}

// finish closes the queue and waits for every queued line to be written.
func (s *Server) finish() {
	s.mu.Lock()
	if !s.closed {
		// A server that never said hello still writes what was emitted to it.
		for _, held := range s.early {
			s.frames <- held
		}
		s.early = nil
		s.closed = true
		close(s.frames)
	}
	s.mu.Unlock()
	<-s.wrote
}

type request struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

func connectionHello(hello Hello, engine Engine) Hello {
	hello.Contract = Contract
	hello.Methods = methodNames()
	// Copy the caller's words as given. Seeding the set from that copy keeps
	// duplicates in the prefix while preventing another copy of those words.
	hello.Features = slices.Clone(hello.Features)
	hello.featureSet = make(map[string]struct{}, len(hello.Features))
	for _, word := range hello.Features {
		hello.featureSet[word] = struct{}{}
	}
	hello = withFeature(hello, FeatureHelloMethods)
	hello = withEngineFeatures(hello, engine)
	hello.featureSet = nil
	return hello
}

func withEngineFeatures(hello Hello, engine Engine) Hello {
	if _, ok := engine.(PairedClientManager); ok {
		hello = withFeature(hello, "clients.manage")
	}
	if _, ok := engine.(ChatEntryPageReader); ok {
		hello = withFeature(hello, FeatureEntriesOlder)
	}
	hello = withProviderInstancesFeature(hello, engine)
	hello = withFeature(hello, FeatureAgentEffortRungs)
	hello = withCollectionsFeature(hello, engine)
	hello = withKnowledgeFeature(hello, engine)
	hello = withRoleLibraryFeature(hello, engine)
	hello = withRoleLikeCountFeature(hello, engine)
	hello = withMessageReadsFeature(hello, engine)
	hello = withEntryAuthorFeature(hello, engine)
	hello = withEntryThinkingFeature(hello, engine)
	hello = withEntryTotalsFeature(hello, engine)
	hello = withTurnFactsFeatures(hello, engine)
	hello = withWorkGraphFeature(hello, engine)
	hello = withSlashCatalogFeature(hello, engine)
	hello = withSyncFeatures(hello, engine)
	hello = withSkillsFeatures(hello, engine)
	hello = withLocalLinksFeature(hello, engine)
	hello = withHostedFeatures(hello, engine)
	hello = withPluginsFeature(hello, engine)
	hello = withHealthFeature(hello, engine)
	hello = withManualCorpusFeature(hello, engine)
	hello = withMachinePolicyFeatures(hello, engine)
	hello = withSessionActionsFeature(hello, engine)
	hello = withRunHarnessFeature(hello, engine)
	hello = withConversationFeatures(hello, engine)
	hello = withCrewsOverviewFeature(hello, engine)
	hello = withCrewsOrganizeFeature(hello, engine)
	hello = withArchivePreflightFeature(hello, engine)
	if _, ok := engine.(Worker); ok {
		hello = withFeature(hello, FeatureTasksBranchFacts)
		hello = withFeature(hello, FeatureTasksChecks)
	}
	hello = withReplySuggestionFeature(hello, engine)
	hello = withUnreadFeature(hello, engine)
	hello = withAgentScopeFeature(hello, engine)
	hello = withBigRoundFeatures(hello, engine)
	hello = withAgentWorkstreamFeature(hello, engine)
	hello = withAppToolsOnlySetFeature(hello, engine)
	hello = withOffComputerFeature(hello, engine)
	hello = withErrandFeature(hello, engine)
	hello = withClientToolsFeature(hello, engine)
	hello = withAsksDrawnFeature(hello, engine)
	hello = withAsksContextFeature(hello, engine)
	hello = withBigWork3Features(hello, engine)
	if _, ok := engine.(modelAvailabilityReader); ok {
		hello = withFeature(hello, FeatureModelAvailability)
	}
	if _, ok := engine.(chatPictures); ok {
		hello = withFeature(hello, FeatureChatPictures)
		hello = withFeature(hello, FeatureChatPictureTaskAttribution)
	}
	if _, ok := engine.(approvalBatchAnswerer); ok {
		hello = withFeature(hello, FeatureAnswerApprovalBatch)
	}
	hello = withInboxDismissFeature(hello, engine)
	hello = withTaskModelsAuxiliaryFeature(hello, engine)
	hello = withTaskModelsDefaultFeature(hello, engine)
	hello = withMemorySettingsFeature(hello, engine)
	hello = withManualMemoryNotesFeature(hello, engine)
	hello = withAfiTopicsFeature(hello, engine)
	hello = withAfiMessagesFeature(hello, engine)
	hello = withRemoteControlSettingsFeature(hello, engine)
	hello = withAfiMailTriageSettingsFeature(hello, engine)
	hello = withYouSettingsFeature(hello, engine)
	if _, ok := engine.(SpendReporter); ok {
		hello = withFeature(hello, FeatureSpendReportProvider)
	}
	hello = withTaskModelsInsightFeature(hello, engine)
	hello = withTaskModelsFactsFeatures(hello, engine)
	hello = withPictureMakersFeature(hello, engine)
	hello = withProcessFeatures(hello, engine)
	hello = withProcessActionFeature(hello, engine)
	hello = withMemoryAppliesFeature(hello, engine)
	hello = withDevicesFeatures(hello, engine)
	hello = withPairFeatures(hello, engine)
	hello = withChatsFeatures(hello, engine)
	if _, ok := engine.(CheckoutFileReader); ok {
		hello = withFeature(hello, "checkout.read")
	}
	if _, ok := engine.(factoryChatHandoffQuoter); ok {
		hello = withFeature(hello, api.FeatureChatHandoffStart)
	}
	if _, ok := engine.(FactoryChatHandoffWriter); ok {
		hello = withFeature(hello, "factory.chat_handoff")
	}
	if _, ok := engine.(OrgLocalConversationSharer); ok {
		hello = withFeature(hello, "org_local_conversation_share")
	}
	hello = withFactoryFeature(hello, engine)
	hello = withSearchJobsFeature(hello, engine)
	hello = withFactoryActorFeature(hello, engine)
	hello = withFactoryIntakeFeature(hello, engine)
	hello = withFactoryJobContextFeature(hello, engine)
	hello = withFactoryJobStepRerunModelFeature(hello, engine)
	hello = withFactoryRoundSentBackByFeature(hello, engine)
	hello = withFactoryStepCopiesFeature(hello, engine)
	hello = withFactoryStepPassedAnyFeature(hello, engine)
	hello = withFactoryJobStartedByFeature(hello, engine)
	hello = withFactoryRepoKeeperFeature(hello, engine)
	hello = withFactoryRepoBranchPrefixFeature(hello, engine)
	hello = withFactoryRepoRemoveFeature(hello, engine)
	hello = withFactoryStepCheckResultsFeature(hello, engine)
	hello = withOrgReadinessFeature(hello, engine)
	hello = withFactoryOrgSpendFeature(hello, engine)
	hello = withFactoryCheckRunTimesFeature(hello, engine)
	hello = withFactoryPRForgeTitleFeature(hello, engine)
	hello = withFactoryStepWholeFeature(hello, engine)
	hello = withFactoryJobHeldByPersonFeature(hello, engine)
	hello = withFactoryJobPlanSummaryFeature(hello, engine)
	hello = withFactoryPRReviewCommentsFeature(hello, engine)
	hello = withFactoryJobWorkstreamFeature(hello, engine)
	hello = withFactoryOrgAgentEstimateFeature(hello, engine)
	hello = withFactoryJobStepRerunFromFeature(hello, engine)
	hello = withFactoryLibraryStepRenameFeature(hello, engine)
	hello = withFactoryJobStepEditFeature(hello, engine)
	hello = withFactoryJobStepEditMaxFeature(hello, engine)
	hello = withFactoryJobStepEditWhenFeature(hello, engine)
	if _, ok := engine.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryStepSkipped)
	}
	hello = withFactoryJobStepEditModelFeature(hello, engine)
	hello = withFactoryIssueCommentFeature(hello, engine)
	hello = withFactoryJobRejectPlanFeature(hello, engine)
	hello = withFactoryJobRejectFeature(hello, engine)
	hello = withFactoryJobPRReadyFeature(hello, engine)
	hello = withFactoryJobOpenPRFeature(hello, engine)
	hello = withFactoryJobBriefSeenFeature(hello, engine)
	hello = withFactoryPublishAnywayFeature(hello, engine)
	hello = withFactoryAcceptStepFeature(hello, engine)
	hello = withFactoryJobReapproveFeature(hello, engine)
	hello = withFactoryJobScheduledStartFeature(hello, engine)
	hello = withFactoryQueueForecastFeature(hello, engine)
	hello = withOnboardSearchFeatures(hello, engine)
	hello = withFactoryJobChatsFeature(hello, engine)
	hello = withFactoryJobStepConversationFeature(hello, engine)
	hello = withFactoryClaimFileFeature(hello, engine)
	hello = withFactoryJobStepMessageFeature(hello, engine)
	hello = withFactoryAgentFieldRunFeature(hello, engine)
	hello = withFactoryAgentFieldReasonersFeature(hello, engine)
	hello = withFactoryJobAnswerFeature(hello, engine)
	hello = withFactoryForemanOpenFeature(hello, engine)
	hello = withFactoryForemanFreshFeature(hello, engine)
	hello = withFactoryJobProtectedFeature(hello, engine)
	hello = withFactoryClaimRoundFeature(hello, engine)
	hello = withCompetenceGridFeature(hello, engine)
	hello = withFactoryEffortModelsFeature(hello, engine)
	hello = withFactoryUsageFeature(hello, engine)
	hello = withFactoryEstimateFeature(hello, engine)
	hello = withFactoryScoutFeature(hello, engine)
	hello = withFactoryReadOnArrivalFeature(hello, engine)
	hello = withFactoryRunnerPricesFeature(hello, engine)
	hello = withFactoryJobFromTaskFeature(hello, engine)
	hello = withFactoryPipelineAboutFeature(hello, engine)
	hello = withFactoryRunnerMachineFeature(hello, engine)
	hello = withFactoryRunnerModelFeature(hello, engine)
	hello = withFactoryRoundTestsFeature(hello, engine)
	hello = withFactoryRoundTestCasesFeature(hello, engine)
	hello = withFactoryRoundModelCostsFeature(hello, engine)
	hello = withFactoryRerunModelEstimateFeature(hello, engine)
	hello = withFactoryReadFeature(hello, engine)
	hello = withFactoryEstimateNewFeature(hello, engine)
	hello = withFactoryJobBriefFeature(hello, engine)
	hello = withFactoryRepoReadFeature(hello, engine)
	hello = withFactoryJobBriefWriterFeature(hello, engine)
	hello = withFactoryRepoReadFeature(hello, engine)
	hello = withFactoryJobBriefSpotFeature(hello, engine)
	hello = withFactoryJobFollowFeature(hello, engine)
	hello = withFactoryTryResultFeature(hello, engine)
	hello = withFactoryRepoCheckoutFeature(hello, engine)
	hello = withFactoryJobAreaFeature(hello, engine)
	hello = withFactoryJobSetRepoFeature(hello, engine)
	hello = withFactoryJobFactsFeatures(hello, engine)
	hello = withFactoryRenameFeature(hello, engine)
	hello = withFactoryJiraFeature(hello, engine)
	hello = withFactoryJiraReadEveryFeature(hello, engine)
	hello = withFactoryAgentFieldFeature(hello, engine)
	hello = withFactoryAgentFieldTriggersFeature(hello, engine)
	hello = withFactoryRefreshFeature(hello, engine)
	hello = withWork2Features(hello, engine)
	hello = withFactoryLocalFeature(hello, engine)
	hello = withFactorySetupContinueFeature(hello, engine)
	hello = withFactorySetupGitHubFeature(hello, engine)
	hello = withFactorySetupFolderCheckFeature(hello, engine)
	hello = withTaskPartRetry(hello, engine)
	hello = withOrdersMadeFeature(hello, engine)
	hello = withOrdersAlwaysFeature(hello, engine)
	hello = withOrdersDeleteFeature(hello, engine)
	hello = withWorkstreamOrdersFeature(hello, engine)
	hello = withOrderEstimateFeature(hello, engine)
	hello = withOrderFeatures(hello, engine)
	hello = withFactoryAdminFeature(hello, engine)
	hello = withFactorySessionsFeature(hello, engine)
	hello = withCredentialsFeature(hello, engine)
	hello = withFactoryLinksFeature(hello, engine)
	hello = withFactoryPasswordFeature(hello, engine)
	hello = withFactoryPasskeyFeature(hello, engine)
	hello = withFactoryReposManageFeature(hello, engine)
	hello = withFactoryReposRefreshFeature(hello, engine)
	hello = withFactoryRunnerManageFeature(hello, engine)
	hello = withFactoryRunnerOrgFeature(hello, engine)
	hello = withFactoryRunHistoryFeature(hello, engine)
	hello = withFactoryRulesFeature(hello, engine)
	hello = withFactoryGitHubStatusFeature(hello, engine)
	hello = withFactoryRoutesFeature(hello, engine)
	hello = withFactoryAISearchFeature(hello, engine)
	hello = withFactoryLibraryFeature(hello, engine)
	hello = withFactoryPipelineStartersFeature(hello, engine)
	hello = withFactorySpendingFeature(hello, engine)
	hello = withFactoryOutboxFeature(hello, engine)
	hello = withFactoryGoAheadFeature(hello, engine)
	if _, ok := engine.(factoryJobCreateReader); ok {
		hello = withFeature(hello, FeatureFactoryJobCreateStatus)
	}
	hello = withFactoryOrgFeature(hello, engine)
	hello = withFactoryOrgPresenceFeature(hello, engine)
	hello = withFactoryOrgDocsFeature(hello, engine)
	hello = withFactoryOrgPartsFeature(hello, engine)
	hello = withFactoryOrgTasksFeature(hello, engine)
	hello = withFactoryOrgAgentModelFeature(hello, engine)
	hello = withFactoryOrgOrdersFeature(hello, engine)
	hello = withFactoryOrgInvitesFeature(hello, engine)
	hello = withFactoryOrgPageCommentsFeature(hello, engine)
	hello = withFactoryOrgCanvasFeature(hello, engine)
	hello = withFactoryOrgFilesFeature(hello, engine)
	hello = withFactoryOrgMySpaceFeature(hello, engine)
	hello = withFactoryOrgAccessFeature(hello, engine)
	hello = withFactoryOrgActivityFeature(hello, engine)
	hello = withInboxMarksFeature(hello, engine)
	hello = withFactoryOrgProfileAppearanceFeature(hello, engine)
	hello = withFactoryOrgBotsFeature(hello, engine)
	hello = withFactoryOrgAgentsFeature(hello, engine)
	hello = withFactoryOrgLibraryFeature(hello, engine)
	hello = withFactoryPipelinePRFeature(hello, engine)
	hello = withFactoryPipelinePRUpdateFeature(hello, engine)
	hello = withFactoryPipelinePRsFeature(hello, engine)
	hello = withFactoryPipelineEditFeature(hello, engine)
	hello = withFactoryPipelineSourceRefFeature(hello, engine)
	hello = withFactoryPipelineCopyFeature(hello, engine)
	hello = withFactoryRepoIssuesFeature(hello, engine)
	hello = withFactorySpendByRepoFeature(hello, engine)
	hello = withFactoryPipelinePerformanceFeature(hello, engine)
	hello = withFactorySpendByModelFeature(hello, engine)
	hello = withFactoryJobEventsFeature(hello, engine)
	hello = withFactoryRepoFactsFeature(hello, engine)
	hello = withFactoryPipelineStepStatsFeature(hello, engine)
	return hello
}

// Serve is the whole lifetime of the connection: the hello line first, then
// requests until stdin ends, the context is cancelled, or the app asks for
// shutdown. Every way out closes the engine and writes every queued line
// before it returns.
func (s *Server) Serve(ctx context.Context, in io.Reader, hello Hello, engine Engine) error {
	s.Emit(EventHello, connectionHello(hello, engine))
	if warmer, ok := engine.(Warmer); ok {
		go warmer.Warm()
	}

	lines := make(chan []byte)
	readErr := make(chan error, 1)
	stop := make(chan struct{})
	go func() {
		reader := bufio.NewReaderSize(in, 64<<10)
		for {
			line, err := reader.ReadBytes('\n')
			if len(line) > 0 {
				select {
				case lines <- line:
				case <-stop:
					return
				}
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					err = nil
				}
				readErr <- err
				return
			}
		}
	}()

	calls, cancel := context.WithCancel(ctx)
	var inflight sync.WaitGroup
	var result error
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case result = <-readErr:
			break loop
		case line := <-lines:
			if s.handle(calls, line, engine, &inflight) {
				break loop
			}
		}
	}
	close(stop)
	cancel()
	_ = engine.Close()
	waited := make(chan struct{})
	go func() { inflight.Wait(); close(waited) }()
	select {
	case <-waited:
	case <-time.After(handlerGrace):
	}
	s.finish()
	if result == nil {
		result = s.err
	}
	return result
}

// handle answers one line, and reports whether it was the request to leave.
func (s *Server) handle(ctx context.Context, line []byte, engine Engine, inflight *sync.WaitGroup) bool {
	text := strings.TrimSpace(string(line))
	if text == "" {
		return false
	}
	var req request
	if err := json.Unmarshal([]byte(text), &req); err != nil {
		s.Emit(EventLog, Log{Level: "warn", Message: "a line that is not a JSON object was ignored"})
		return false
	}
	var id uint64
	if len(req.ID) == 0 || json.Unmarshal(req.ID, &id) != nil {
		s.Emit(EventLog, Log{Level: "warn", Message: "a request without a numeric id was ignored"})
		return false
	}
	if req.Method == "shutdown" {
		s.send(frame{id: id, result: struct{}{}})
		return true
	}
	method, ok := methods[req.Method]
	if !ok {
		s.send(frame{id: id, err: Errorf(CodeUnknownMethod, "there is no method named %q", req.Method)})
		return false
	}
	params := req.Params
	if len(params) == 0 || string(params) == "null" {
		params = json.RawMessage("{}")
	}
	if strings.TrimSpace(string(params))[0] != '{' {
		s.send(frame{id: id, err: Errorf(CodeBadParams, "params must be an object")})
		return false
	}
	// An engine that keeps live views of other computers is told of every
	// agents.* call as it arrives, so a view that is being used is not detached
	// for being idle. Telling it never waits and never changes the answer.
	if noter, ok := engine.(CallNoter); ok && strings.HasPrefix(req.Method, "agents.") {
		noter.NoteCall(req.Method, params)
	}
	inflight.Add(1)
	go func() {
		defer inflight.Done()
		var result any
		err := hostedActionRefusal(engine, req.Method, params)
		if err == nil {
			result, err = method.call(engine, params)
		}
		if ctx.Err() != nil && err != nil {
			err = Errorf(CodeClosed, "codeaf is shutting down")
		}
		if err != nil {
			var wire *Error
			if !errors.As(err, &wire) {
				wire = &Error{Code: CodeEngine, Message: err.Error()}
			}
			s.send(frame{id: id, err: wire})
			return
		}
		s.send(frame{id: id, result: result})
	}()
	return false
}

// methods is the dispatch table. shutdown is not in it: it is answered by the
// loop itself, because it ends the loop.
var methods = map[string]method{
	"agents.tools_set":   typed(setClientTools),
	"agents.tool_result": typed(answerClientTool),
	"ping":               typed(func(Engine, struct{}) (*Empty, error) { return &Empty{}, nil }),
	"agents.list": typed(func(e Engine, p AgentsListParams) (*AgentsResult, error) {
		// A STATE AND A QUERY are answered by an engine that keeps them.
		if t, ok := e.(Tidier); ok {
			switch p.State {
			case "", ListOpen, ListClosed, ListArchived, ListAll:
			default:
				return nil, Errorf(CodeBadParams, "state is open, closed, archived or all")
			}
			agents, err := t.ListAgentsIn(p.Workspace, p.State, p.Query)
			if err != nil {
				return nil, err
			}
			return &AgentsResult{nonNil(agents)}, nil
		}
		agents, err := e.ListAgents(p.Workspace)
		if err != nil {
			return nil, err
		}
		return &AgentsResult{nonNil(agents)}, nil
	}),
	"agents.create": typed(func(e Engine, p CreateAsk) (*agentResult, error) {
		if p.BudgetUSD != nil && *p.BudgetUSD < 0 {
			return nil, Errorf(CodeBadParams, "budget_usd cannot be negative")
		}
		if p.Org != "" {
			if _, ok := e.(HostedChats); !ok {
				return nil, Errorf(CodeUnknownMethod, "this engine does not serve organization chats")
			}
			if len(p.Reads) > 0 {
				return nil, Errorf(CodeBadParams, "reads go with a chat on this computer")
			}
			// An organization's chat runs on its server and never had this
			// computer to be kept off; saying so beats a word that does nothing.
			if p.AppToolsOnly {
				return nil, Errorf(CodeBadParams, "app_tools_only goes with a chat on this computer")
			}
			if p.OffComputer {
				return nil, Errorf(CodeBadParams, "off_computer goes with a chat on this computer")
			}
		} else if err := CheckAttachSources(p.Attachments); err != nil {
			return nil, err
		}
		if p.Effort != "" {
			rung, ok := effort.Parse(p.Effort)
			if !ok {
				return nil, Errorf(CodeBadParams, "effort is low, medium or high")
			}
			p.Effort = rung.String()
		}
		if p.ApprovalPosture != "" {
			posture, ok := AppApprovalPosture(p.ApprovalPosture)
			if !ok {
				return nil, Errorf(CodeBadParams, "approval_posture is ask, guardian, allow or auto")
			}
			p.ApprovalPosture = posture
		}
		createdBy, err := CheckCreatedBy(p.CreatedBy)
		if err != nil {
			return nil, err
		}
		p.CreatedBy = createdBy
		agent, err := e.CreateAgent(p)
		if err != nil {
			return nil, err
		}
		return &agentResult{agent}, nil
	}),
	"agents.entries": typed(func(e Engine, p EntriesParams) (*EntriesResult, error) {
		if strings.TrimSpace(p.ID) == "" {
			return nil, Errorf(CodeBadParams, "agents.entries needs an id")
		}
		if p.Limit < 0 {
			return nil, Errorf(CodeBadParams, "limit cannot be negative")
		}
		if p.Limit == 0 || p.Limit > MaxEntries {
			p.Limit = MaxEntries
		}
		if strings.TrimSpace(p.Around) != "" {
			if p.Before != "" {
				return nil, Errorf(CodeBadParams, "agents.entries takes before or around, not both")
			}
			reader, ok := e.(ChatEntryAroundReader)
			if !ok {
				return nil, Errorf(CodeBadParams, "this engine cannot read around an entry")
			}
			result, err := reader.EntriesAround(p.ID, strings.TrimSpace(p.Around), p.Limit)
			result.Entries = nonNil(result.Entries)
			return &result, err
		}
		if reader, ok := e.(ChatEntryPageReader); ok {
			result, err := reader.EntriesWithFallback(p.ID, p.Before, p.Limit)
			result.Entries = nonNil(result.Entries)
			return &result, err
		}
		entries, more, err := e.Entries(p.ID, p.Before, p.Limit)
		if err != nil {
			return nil, err
		}
		return &EntriesResult{Entries: nonNil(entries), More: more}, nil
	}),
	"agents.set_models": typed(func(e Engine, p struct {
		ID   string `json:"id"`
		Main string `json:"main"`
		// Fallback LEFT OUT KEEPS THE CONVERSATION'S CURRENT FALLBACK; an
		// explicit "" is no fallback. A client that changes only the main
		// model cannot wipe the fallback by not naming it.
		Fallback *string `json:"fallback,omitempty"`
	}) (*agentResult, error) {
		if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.Main) == "" {
			return nil, Errorf(CodeBadParams, "choose a conversation and main model")
		}
		if p.Fallback == nil {
			keeper, ok := e.(interface {
				SetConversationMain(string, string) (Agent, error)
			})
			if !ok {
				return nil, Errorf(CodeBadParams, "keeping the fallback requires a newer engine; send fallback")
			}
			agent, err := keeper.SetConversationMain(p.ID, p.Main)
			if err != nil {
				return nil, err
			}
			return &agentResult{agent}, nil
		}
		door, ok := e.(interface {
			SetConversationModels(string, session.ConversationModels) (Agent, error)
		})
		if !ok {
			return nil, Errorf(CodeBadParams, "main/fallback selection requires a newer engine")
		}
		agent, err := door.SetConversationModels(p.ID, session.ConversationModels{Main: p.Main, Fallback: *p.Fallback})
		if err != nil {
			return nil, err
		}
		return &agentResult{agent}, nil
	}),
	"agents.set_model": typed(func(e Engine, p struct {
		Automatic *bool  `json:"automatic,omitempty"`
		ID        string `json:"id"`
		Model     string `json:"model"`
	}) (*agentResult, error) {
		if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.Model) == "" {
			return nil, Errorf(CodeBadParams, "agents.set_model needs an id and a model")
		}
		if p.Automatic != nil {
			door, ok := e.(interface{ SetAutomaticModels(string, bool) error })
			if !ok {
				return nil, Errorf(CodeBadParams, "automatic model selection is unsupported")
			}
			if err := door.SetAutomaticModels(p.ID, *p.Automatic); err != nil {
				return nil, err
			}
		}
		agent, err := e.SetModel(p.ID, strings.TrimSpace(p.Model))
		if err != nil {
			return nil, err
		}
		return &agentResult{agent}, nil
	}),
	"agents.set_effort": typed(func(e Engine, p struct {
		ID     string `json:"id"`
		Effort string `json:"effort" enum:"auto,low,medium,high,xhigh,max"`
	}) (*agentResult, error) {
		rung, ok := effort.Parse(p.Effort)
		if strings.TrimSpace(p.ID) == "" {
			return nil, Errorf(CodeBadParams, "agents.set_effort needs an id")
		}
		if !ok {
			return nil, Errorf(CodeBadParams, "effort is low, medium or high")
		}
		agent, err := e.SetEffort(p.ID, rung.String())
		if err != nil {
			return nil, err
		}
		return &agentResult{agent}, nil
	}),
	// Block is never set from the app: it is Settings' answer, and a chat that
	// wants it follows Settings. auto hands the conversation back to Settings.
	"agents.set_approval_posture": typed(func(e Engine, p struct {
		ID      string `json:"id"`
		Posture string `json:"posture" enum:"ask,guardian,allow,auto"`
	}) (*agentResult, error) {
		if strings.TrimSpace(p.ID) == "" {
			return nil, Errorf(CodeBadParams, "agents.set_approval_posture needs an id")
		}
		posture, ok := AppApprovalPosture(p.Posture)
		if !ok {
			return nil, Errorf(CodeBadParams, "posture is ask, guardian, allow or auto")
		}
		door, ok := e.(interface {
			SetApprovalPosture(id, posture string) (Agent, error)
		})
		if !ok {
			return nil, Errorf(CodeBadParams, "approval postures require a newer engine")
		}
		agent, err := door.SetApprovalPosture(p.ID, posture)
		if err != nil {
			return nil, err
		}
		return &agentResult{agent}, nil
	}),
	// agents.continue carries on, once, a chat the app's quit or close stopped
	// mid-turn ([Agent.Interrupted]).
	"agents.continue": typed(func(e Engine, p IDParams) (*agentResult, error) {
		id, err := required("id", p.ID)
		if err != nil {
			return nil, err
		}
		door, ok := e.(interface {
			ContinueInterrupted(id string) (Agent, error)
		})
		if !ok {
			return nil, Errorf(CodeBadParams, "continuing an interrupted chat requires a newer engine")
		}
		agent, err := door.ContinueInterrupted(id)
		if err != nil {
			return nil, err
		}
		return &agentResult{agent}, nil
	}),
	"agents.retry": typed(func(e Engine, p IDParams) (*TurnResult, error) {
		id, err := required("id", p.ID)
		if err != nil {
			return nil, err
		}
		turn, err := e.Retry(id)
		if err != nil {
			return nil, err
		}
		return &TurnResult{Turn: turn}, nil
	}),
	"models.list": typed(func(e Engine, _ struct{}) (*ModelsResult, error) {
		models, err := e.ListModels()
		if err != nil {
			return nil, err
		}
		return &ModelsResult{nonNil(models)}, nil
	}),
	"settings.get": typed(func(e Engine, _ struct{}) (*SettingsResult, error) {
		settings, err := e.Settings()
		if err != nil {
			return nil, err
		}
		return &SettingsResult{settings}, nil
	}),
	"spend.today": typed(func(e Engine, _ struct{}) (*SpendResult, error) {
		spend, err := e.SpendToday()
		if err != nil {
			return nil, err
		}
		return &SpendResult{spend}, nil
	}),
	"agents.open": typed(func(e Engine, p struct {
		ID string `json:"id"`
		// Warm is a window's guess at a view: it never reopens a closed agent ([WarmOpener]).
		Warm bool `json:"warm,omitempty"`
	}) (*agentResult, error) {
		id, err := required("id", p.ID)
		if err != nil {
			return nil, err
		}
		open := e.OpenAgent
		if p.Warm {
			w, ok := e.(WarmOpener)
			if !ok {
				return nil, Errorf(CodeBadParams, "a warm open requires a newer engine")
			}
			open = w.WarmAgent
		}
		agent, err := open(id)
		if err != nil {
			return nil, err
		}
		return &agentResult{agent}, nil
	}),
	"agents.send": typed(func(e Engine, p struct {
		ID          string        `json:"id"`
		Text        string        `json:"text"`
		Said        *string       `json:"said"`
		ClientID    string        `json:"client_id"`
		Attachments []string      `json:"attachments"`
		Reads       []MessageRead `json:"reads"`
		// Submission names which attachments go as pictures and what was marked
		// on them (media_submission.go).
		Submission *MessageSubmission `json:"submission,omitempty"`
		// From names who sent the message on the person's behalf, such as
		// "afi"; the entry keeps it and the model is told in one line.
		From               string                 `json:"from,omitempty"`
		ProjectTaskContext *ProjectTaskContextRef `json:"project_task_context,omitempty"`
	}) (*TurnResult, error) {
		if strings.TrimSpace(p.ID) == "" {
			return nil, Errorf(CodeBadParams, "agents.send needs an id")
		}
		from, err := CheckMessageFrom(p.From)
		if err != nil {
			return nil, err
		}
		// Attachments alone are a message: their words are the turn's.
		if strings.TrimSpace(p.Text) == "" && len(p.Attachments) == 0 {
			return nil, Errorf(CodeBadParams, "agents.send needs some text")
		}
		contextRef := p.ProjectTaskContext
		if contextRef != nil {
			if contextRef.ExpectedSigner != "" && !supportsSignedProjectTaskContext(e) {
				return nil, Errorf(CodeUnknownMethod, "this engine cannot confirm the task chat's signer")
			}
			if !supportsProjectTaskContext(e) {
				contextRef = nil
			} else if _, _, err := contextRef.Request(); err != nil {
				return nil, err
			}
		}
		message := AgentMessage{
			Text: p.Text, Said: p.Said, ClientID: p.ClientID, Attachments: p.Attachments,
			Reads: p.Reads, Submission: p.Submission, From: from, ProjectTaskContext: contextRef,
		}
		var turn uint64
		if p.Submission != nil {
			// THE PICTURES ARE SENT WITH THE MESSAGE OR THE MESSAGE IS NOT SENT: an
			// engine with no door for them refuses before it reads anything, and
			// the staged attachments stay staged.
			c, ok := e.(ComposedSender)
			if !ok {
				return nil, Errorf(CodeUnknownMethod, "this engine does not serve agents.send with pictures")
			}
			if err := CheckAttachIDs(p.Attachments); err != nil {
				return nil, err
			}
			if err := p.Submission.Check(p.Attachments); err != nil {
				return nil, err
			}
			receipt, err := c.SendComposed(p.ID, message)
			if err != nil {
				return nil, err
			}
			return &TurnResult{Turn: receipt.Turn, MessageID: receipt.MessageID, Delivery: receipt.Delivery, SeenBy: receipt.SeenBy, Queued: receipt.Queued}, nil
		}
		if p.Said != nil || len(p.Reads) > 0 || from != "" || contextRef != nil {
			// WHAT THE MESSAGE CARRIED IS SENT WITH IT OR NOT AT ALL: an engine
			// with no door for it refuses, rather than running the words and
			// keeping a message the person did not send.
			s, ok := e.(MessageSender)
			if !ok {
				return nil, Errorf(CodeUnknownMethod, "this engine does not serve agents.send with said, reads or from")
			}
			if err := CheckAttachIDs(p.Attachments); err != nil {
				return nil, err
			}
			turn, err = s.SendMessage(p.ID, message)
		} else if len(p.Attachments) > 0 {
			t, terr := talker(e, "agents.send with attachments")
			if terr != nil {
				return nil, terr
			}
			if err := CheckAttachIDs(p.Attachments); err != nil {
				return nil, err
			}
			turn, err = t.SendWith(p.ID, p.Text, p.ClientID, p.Attachments)
		} else {
			turn, err = e.Send(p.ID, p.Text, p.ClientID)
		}
		if err != nil {
			return nil, err
		}
		return &TurnResult{Turn: turn}, nil
	}),
	"agents.stop": typed(func(e Engine, p IDParams) (*Empty, error) {
		id, err := required("id", p.ID)
		if err != nil {
			return nil, err
		}
		return done(e.Stop(id))
	}),
	"agents.close": typed(func(e Engine, p IDParams) (*Empty, error) {
		id, err := required("id", p.ID)
		if err != nil {
			return nil, err
		}
		return done(e.CloseAgent(id))
	}),
	"asks.list": typed(func(e Engine, p AgentParams) (*AsksResult, error) {
		id, err := required("agent", p.Agent)
		if err != nil {
			return nil, err
		}
		asks, err := e.ListAsks(id)
		if err != nil {
			return nil, err
		}
		return &AsksResult{nonNil(asks)}, nil
	}),
	"asks.answer": typed(func(e Engine, p struct {
		Scope     string `json:"scope"`
		Agent     string `json:"agent"`
		ID        string `json:"id"`
		Option    string `json:"option"`
		Text      string `json:"text"`
		Why       string `json:"why"`
		BatchItem string `json:"batch_item"`
		Later     bool   `json:"later"`
		YouDecide bool   `json:"you_decide"`
		// Answers is question id to option id or words, for an ask with
		// several questions.
		Answers map[string]string `json:"answers"`
	}) (*Empty, error) {
		if strings.TrimSpace(p.Agent) == "" || strings.TrimSpace(p.ID) == "" {
			return nil, Errorf(CodeBadParams, "asks.answer needs an agent and an id")
		}
		if strings.TrimSpace(p.Option) == "" && strings.TrimSpace(p.Text) == "" && !p.Later && !p.YouDecide && len(p.Answers) == 0 {
			return nil, Errorf(CodeBadParams, "asks.answer needs an option, some text, answers, later or you_decide")
		}
		if t, ok := e.(Talker); ok {
			return done(t.AnswerAskWith(p.Agent, p.ID, AskAnswer{
				Scope: p.Scope, Option: strings.TrimSpace(p.Option), Text: p.Text, Why: p.Why, BatchItem: p.BatchItem, Later: p.Later, YouDecide: p.YouDecide, Answers: p.Answers,
			}))
		}
		if p.Scope != "" || p.Later || p.YouDecide || p.BatchItem != "" || p.Why != "" || len(p.Answers) > 0 {
			return nil, Errorf(CodeBadParams, "this engine answers with an option and words only")
		}
		return done(e.AnswerAsk(p.Agent, p.ID, strings.TrimSpace(p.Option), p.Text))
	}),
	"tasks.list": typed(func(e Engine, p AgentParams) (*TasksResult, error) {
		id, err := required("agent", p.Agent)
		if err != nil {
			return nil, err
		}
		tasks, err := e.ListTasks(id)
		if err != nil {
			return nil, err
		}
		return &TasksResult{nonNil(tasks)}, nil
	}),
	"crews.list": typed(func(e Engine, p struct {
		Closed bool `json:"closed"`
	}) (*CrewsResult, error) {
		var crews []Crew
		var err error
		if c, ok := e.(Crewer); ok {
			crews, err = c.CrewList(p.Closed)
		} else {
			crews, err = e.ListCrews()
		}
		if err != nil {
			return nil, err
		}
		return crewsResult(crews), nil
	}),
}

// The answers of the methods above that are not answered by a type of their
// own elsewhere.
type (
	AgentsListParams struct {
		Workspace string `json:"workspace"`
		State     string `json:"state" enum:"open,closed,archived,all"`
		Query     string `json:"query"`
	}
	EntriesParams struct {
		ID     string `json:"id"`
		Before string `json:"before"`
		Limit  int    `json:"limit"`
		// Around is an entry id: the page holds that entry with up to half
		// the limit of the entries after it, and older ones before. Hello
		// word `agents.entries_around`.
		Around string `json:"around,omitempty"`
	}
	AgentsResult struct {
		Agents []Agent `json:"agents"`
	}
	EntriesResult struct {
		Entries []Entry `json:"entries"`
		More    bool    `json:"more"`
		// Older counts the conversation's own entries before this page, when
		// this computer reads it (hello agents.entries_older); service notices
		// are not counted, and a remote, hosted or live page leaves it absent.
		Older *int `json:"older,omitempty"`
		// RemoteHead identifies the saved page. LocalFallback says a remote
		// page could not be read and this page came from the retained journal.
		RemoteHead    string `json:"remote_head,omitempty"`
		LocalFallback bool   `json:"local_fallback,omitempty"`
		// Messages is the whole transcript's totals on a page read from this
		// engine's own journal (FeatureEntryTotals), absent otherwise.
		Messages *EntryTotals `json:"messages,omitempty"`
		// After says newer entries follow an around page.
		After bool `json:"after,omitempty"`
	}
	TurnResult struct {
		Turn uint64 `json:"turn"`
		// MessageID, Delivery, SeenBy and Queued answer an agents.send that
		// carried a submission (media_submission.go) and are otherwise absent.
		MessageID string `json:"message_id,omitempty"`
		Delivery  string `json:"delivery,omitempty" enum:"text,image,description"`
		SeenBy    string `json:"seen_by,omitempty"`
		Queued    bool   `json:"queued,omitempty"`
	}
	ModelsResult struct {
		Models []Model `json:"models"`
	}
	SettingsResult struct {
		Settings Settings `json:"settings"`
	}
	SpendResult struct {
		Spend Spend `json:"spend"`
	}
	AsksResult struct {
		Asks []Ask `json:"asks"`
	}
	TasksResult struct {
		Tasks []Task `json:"tasks"`
	}
	CrewsResult struct {
		Crews []Crew `json:"crews"`
		// Agents is how many agents the listed crews hold now, each counted
		// once even when it is in several of them.
		Agents *int `json:"agents,omitempty"`
	}
)

type agentResult struct {
	Agent Agent `json:"agent"`
}

// decode reads params into v, answering bad_params when their shape is wrong.
func decode(raw json.RawMessage, v any) error {
	if err := json.Unmarshal(raw, v); err != nil {
		return Errorf(CodeBadParams, "the params could not be read: %v", err)
	}
	return nil
}

// nonNil keeps an empty list a list on the wire, never null.
func nonNil[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// FeatureEntriesOlder says agents.entries answers older on a page this
// computer reads.
const FeatureEntriesOlder = "agents.entries_older"
