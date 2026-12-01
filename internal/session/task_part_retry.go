package session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/crewroute"
	"github.com/Agent-Field/codeaf/internal/plandb"
	"github.com/Agent-Field/codeaf/internal/provider"
)

type TaskPartRetry struct {
	PartID   string  `json:"part_id"`
	Revision string  `json:"rev,omitempty"`
	CapUSD   float64 `json:"cap_usd"`
	QuoteID  string  `json:"quote_id,omitempty"`
	Estimate bool    `json:"estimate,omitempty"`
}

type TaskPartOutcome struct {
	ID     string `json:"id"`
	State  string `json:"state"`
	Result string `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

type TaskPartRetryResult struct {
	Revision  string            `json:"rev"`
	Model     string            `json:"model"`
	QuoteID   string            `json:"quote_id,omitempty"`
	USD       float64           `json:"usd"`
	ExpiresAt time.Time         `json:"expires_at,omitzero"`
	Attempt   uint64            `json:"attempt,omitempty"`
	Siblings  []TaskPartOutcome `json:"siblings"`
}

type taskPartQuote struct {
	run, revision, part, model string
	cap                        float64
	expires                    time.Time
}
type taskPartPlan struct {
	source plandb.Task
	brief  string
	ground string
	at     string
	model  string
	rev    string
	others []TaskPartOutcome
}

func (a *Agent) taskPartPlan(ctx context.Context, runID, partID string) (taskPartPlan, error) {
	row, err := a.partRetryRun(runID)
	if err != nil {
		return taskPartPlan{}, err
	}
	source, tasks, err := a.retainedTaskPart(runID, partID)
	if err != nil {
		return taskPartPlan{}, err
	}
	ground, at, err := partRetryCommit(ctx, row.Copy, source)
	if err != nil {
		return taskPartPlan{}, err
	}
	encoded, err := json.Marshal(tasks)
	if err != nil {
		return taskPartPlan{}, err
	}
	digest := sha256.Sum256(append(encoded, at...))
	brief, siblings := partRetryInputs(source, tasks)
	return taskPartPlan{source: source, brief: brief, ground: ground, at: at,
		model: partRetryModelOf(row, source), rev: hex.EncodeToString(digest[:]), others: siblings}, nil
}

func (a *Agent) partRetryRun(runID string) (TaskNotice, error) {
	if WorkspaceOwnershipEnabled(a.config.Place) {
		return TaskNotice{}, refuse(TaskRoutingUnavailable, "part retry needs a retained single-repository run")
	}
	n, err := strconv.ParseUint(runID, 10, 64)
	if err != nil || n == 0 {
		return TaskNotice{}, refuse(TaskRoutingNotFound, "no such run")
	}
	row, ok := a.appRunRow(n)
	if !ok || !row.State.settled() || row.Copy == nil || row.Copy.Mode != TaskModeWorktree ||
		row.WorkspaceSet != nil || row.Program != "" || row.Remote != nil {
		return TaskNotice{}, refuse(TaskRoutingNotFound, "choose a settled local run with a retained repository copy")
	}
	return row, nil
}

func (a *Agent) retainedTaskPart(runID, partID string) (plandb.Task, []*plandb.Task, error) {
	stores, plan, closeStores := a.openPlanReadHandles()
	defer closeStores()
	if plan == nil {
		return plandb.Task{}, nil, refuse(TaskRoutingNotFound, "the retained run plan is unavailable")
	}
	store, root := planTaskIn(stores, plan.chat, runID)
	if root == nil || store.RootID() != root.ID || !terminalStoreStatus(root.Status) {
		return plandb.Task{}, nil, refuse(TaskRoutingNotFound, "the retained run plan is unavailable")
	}
	tasks := store.Tasks(plandb.Filter{Chat: plan.chat})
	partID = planTaskID(partID)
	for _, task := range tasks {
		if task.ID == partID && task.ID != root.ID && !task.Composite && terminalStoreStatus(task.Status) &&
			(task.Role == plandb.RoleWork || task.Role == plandb.RoleCheck) {
			return *task, tasks, nil
		}
	}
	return plandb.Task{}, nil, refuse(TaskRoutingNotFound, "choose a finished worker or checker part")
}

func partRetryInputs(part plandb.Task, tasks []*plandb.Task) (string, []TaskPartOutcome) {
	deps := make(map[string]bool, len(part.Dependencies))
	for _, dep := range part.Dependencies {
		deps[dep.TaskID] = true
	}
	var brief strings.Builder
	brief.WriteString(part.Description)
	if part.Acceptance != "" {
		fmt.Fprintf(&brief, "\n\nAcceptance: %s", part.Acceptance)
	}
	siblings := []TaskPartOutcome{}
	for _, task := range tasks {
		if !terminalStoreStatus(task.Status) {
			continue
		}
		if deps[task.ID] {
			fmt.Fprintf(&brief, "\n\nRetained dependency %q (%s): %s", task.Title, task.Status, appStepText(task.Result))
			if task.Error != "" {
				fmt.Fprintf(&brief, "\n%s", appStepText(task.Error))
			}
		}
		if task.ID != part.ID && task.ParentID == part.ParentID {
			siblings = append(siblings, TaskPartOutcome{
				ID: planStoreID(task.ID), State: string(task.Status), Result: task.Result, Error: task.Error,
			})
		}
	}
	return brief.String(), siblings
}

func partRetryModelOf(row TaskNotice, part plandb.Task) string {
	model := part.Model
	if model == "" && row.Crew != nil {
		if part.Role == plandb.RoleCheck {
			model = row.Crew.Seat(crewroute.Checker).Send
		} else {
			model = row.Crew.Seat(crewroute.Worker).Send
		}
	}
	if model == "" && row.CrewState != nil {
		model = row.CrewState.OneModel
	}
	if model == "" && part.Role == plandb.RoleWork {
		model = row.Model
	}
	return model
}

func partRetryCommit(ctx context.Context, copy *TaskCopyRecord, part plandb.Task) (ground, at string, err error) {
	ground = copy.Ground
	if ground == "" {
		ground = copy.Root
	}
	// Workers and checkers both need the retained checkout, including work
	// already committed by their siblings. The quote binds the resolved commit.
	ref := copy.CheckBase
	if copy.Branch != "" {
		ref = "refs/heads/" + copy.Branch
	} else if part.Role == plandb.RoleCheck || len(part.Dependencies) != 0 {
		ref = ""
	}
	if ref == "" || ground == "" {
		return "", "", refuse(TaskRoutingUnavailable, "the retained run has no source commit")
	}
	out, err := exec.CommandContext(ctx, "git", "-C", ground, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}").Output()
	if err != nil {
		return "", "", refuse(TaskRoutingUnavailable, "the retained run's source commit is unavailable")
	}
	return ground, strings.TrimSpace(string(out)), nil
}

func (a *Agent) rerunTaskPart(ctx context.Context, id string, p TaskPartRetry) (TaskRoutingResult, error) {
	if p.PartID == "" || p.CapUSD <= 0 || math.IsNaN(p.CapUSD) || math.IsInf(p.CapUSD, 0) {
		return TaskRoutingResult{}, refuse(TaskRoutingBadAction, "part ID and positive cap are required")
	}
	// The same admission lock protects source snapshot comparison, quote
	// consumption and registration of the new run.
	epoch, err := a.beltAdmissionEpoch()
	if err != nil {
		return TaskRoutingResult{}, err
	}
	a.lockBeltStart()
	defer a.beltStartMu.Unlock()
	if err := a.checkBeltAdmission(epoch); err != nil {
		return TaskRoutingResult{}, err
	}
	part, err := a.taskPartPlan(ctx, id, p.PartID)
	if err != nil {
		return TaskRoutingResult{}, err
	}
	return a.quoteOrStartTaskPart(ctx, id, p, part)
}

func (a *Agent) quoteOrStartTaskPart(ctx context.Context, id string, p TaskPartRetry, part taskPartPlan) (TaskRoutingResult, error) {
	if (p.Revision != "" || !p.Estimate) && p.Revision != part.rev {
		return TaskRoutingResult{}, refuse(TaskRoutingBadAction, "stale part revision; read the estimate again")
	}
	usd, err := a.priceTaskPartRetry(part, p.CapUSD)
	if err != nil {
		return TaskRoutingResult{}, err
	}
	result := TaskPartRetryResult{Revision: part.rev, Model: part.model, USD: usd, Siblings: part.others}
	now := a.taskClockNow()
	want := taskPartQuote{run: id, revision: part.rev, part: p.PartID, model: part.model, cap: p.CapUSD}
	if p.Estimate {
		if err := a.keepPartQuote(now, want, &result); err != nil {
			return TaskRoutingResult{}, err
		}
		return TaskRoutingResult{Part: &result}, nil
	}
	book := &a.taskRouting
	quote, exists := book.partQuotes[p.QuoteID]
	want.expires = quote.expires
	if !exists || quote != want || !now.Before(quote.expires) {
		return TaskRoutingResult{}, refuse(TaskRoutingBadAction, "approve a current quote for this part")
	}
	result.Attempt, err = a.startTaskPartRetry(ctx, want, part)
	if err != nil {
		return TaskRoutingResult{}, err
	}
	delete(book.partQuotes, p.QuoteID)
	return TaskRoutingResult{Part: &result}, nil
}

func (a *Agent) priceTaskPartRetry(part taskPartPlan, capUSD float64) (float64, error) {
	in, out, known := a.partRetryPrice(part.model)
	if !known {
		return 0, refuse(TaskRoutingUnavailable, "the part has no available priced model")
	}
	if err := a.admitPartModel(part); err != nil {
		return 0, err
	}
	usd := in*(8000+float64(len(part.brief))/4) + out*2000
	limit, _ := config.CrewTaskSpendCap(a.config.ProfileDir)
	if capUSD < usd || (limit > 0 && capUSD > limit) {
		return 0, refuse(TaskRoutingBadAction, "the retry cap does not fit the estimate or task limit")
	}
	return usd, nil
}

func (a *Agent) keepPartQuote(now time.Time, quote taskPartQuote, result *TaskPartRetryResult) error {
	book := &a.taskRouting
	for id, q := range book.partQuotes {
		if !now.Before(q.expires) {
			delete(book.partQuotes, id)
		}
	}
	if len(book.partQuotes) >= 128 {
		return refuse(TaskRoutingBusy, "too many pending part estimates")
	}
	if book.partQuotes == nil {
		book.partQuotes = make(map[string]taskPartQuote)
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return err
	}
	quote.expires = now.Add(2 * time.Minute)
	result.QuoteID, result.ExpiresAt = hex.EncodeToString(token[:]), quote.expires
	book.partQuotes[result.QuoteID] = quote
	return nil
}

func (a *Agent) startTaskPartRetry(ctx context.Context, quote taskPartQuote, part taskPartPlan) (uint64, error) {
	engine, g := chatRunEngine, a.graph()
	if engine == nil || g == nil || g.planPath() == "" {
		return 0, errRunRoadUnavailable
	}
	admission, err := a.partRetryAdmission(g, quote.cap)
	if err != nil {
		return 0, err
	}
	stand := taskStand{dir: part.ground, mode: TaskModeWorktree, frozen: part.at}
	if why := standHeldRefusal(stand, a.config.Workspace); why != "" {
		return 0, refuse(TaskRoutingBusy, "%s", why)
	}
	id := g.reserve()
	retry := &plandb.PartRetry{Run: quote.run, Part: part.source.ID, Role: part.source.Role, Model: part.model, USD: quote.cap,
		Checks: part.source.Checks}
	ctx = context.WithValue(context.WithoutCancel(ctx), taskPartRetryContext{}, retry)
	if _, err := a.startAdmittedBeltRun(ctx, engine, g, g.planPath(), strconv.FormatUint(id, 10), id,
		"Retry "+part.source.Title, part.brief, stand, "", nil, nil, admission); err != nil {
		return 0, err
	}
	return id, nil
}

func (a *Agent) partRetryAdmission(g *TaskGraph, capUSD float64) (RunAdmission, error) {
	a.beltMu.Lock()
	busy := a.beltRun != nil
	a.beltMu.Unlock()
	if busy {
		return nil, refuse(TaskRoutingBusy, "wait for the current run before retrying a part")
	}
	admission := newRunAdmission(a.config.TaskMaxLoad, a.config.TaskMinFreeMB, a.config.ProfileDir, g.lanes)
	if admission != nil && !admission.MayStart() {
		return nil, refuse(TaskRoutingBusy, "this machine cannot start another run now")
	}
	if rail := a.railCap(0); rail > 0 && capUSD > rail-a.Usage().CostUSD {
		return nil, refuse(TaskRoutingBadAction, "the retry cap exceeds the remaining conversation allowance")
	}
	return admission, nil
}

type taskPartRetryContext struct{}

func (a *Agent) partRetryPrice(model string) (float64, float64, bool) {
	if model == "" || !a.servesModel(model) || a.config.ModelPrice == nil {
		return 0, 0, false
	}
	in, out, ok := a.config.ModelPrice(model)
	return in, out, ok && in >= 0 && out >= 0 && !math.IsInf(in, 0) && !math.IsInf(out, 0)
}

func (a *Agent) admitPartModel(part taskPartPlan) error {
	if a.config.RouteCrew == nil {
		if a.config.OneModel && a.Model() != part.model {
			return refuse(TaskRoutingUnavailable, "the recorded model is outside the conversation's current model policy")
		}
		return nil
	}
	seat := crewroute.Worker
	if part.source.Role == plandb.RoleCheck {
		seat = crewroute.Checker
	}
	d, err := a.config.RouteCrew(config.CrewAsk{
		Task:  crewTaskText(part.source.Title, part.source.Description),
		Sends: map[crewroute.Seat]string{seat: part.model},
		Repo:  part.ground, ChatModel: a.Model(),
	})
	if err != nil {
		return routeRefusal(err)
	}
	if d.Seat(seat).Send != part.model {
		return refuse(TaskRoutingUnavailable, "the recorded model is unavailable under the current crew policy")
	}
	return nil
}

// A part approval is for a named model. Neither a healthy-model ladder nor a
// transport fallback can use that approval for a different model.
type partRetryCompleter struct {
	agent *Agent
	model string
}

func (c partRetryCompleter) CompleteWithMessages(ctx context.Context, messages []ai.Message, options ...ai.Option) (*ai.Response, error) {
	_, wire := c.agent.liveSources().For(c.model)
	if wire == "" {
		wire = c.model
	}
	ctx = provider.WithRequiredModel(ctx, wire)
	ctx = context.WithValue(ctx, conversationModelsKey{}, ConversationModels{Main: c.model})
	return c.agent.completeWithModel(ctx, purposeInherited, messages, c.model, options...)
}
