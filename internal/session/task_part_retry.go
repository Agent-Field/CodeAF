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
	var result taskPartPlan
	n, err := strconv.ParseUint(runID, 10, 64)
	if err != nil || n == 0 {
		return result, refuse(TaskRoutingNotFound, "no such run")
	}
	row, ok := a.appRunRow(n)
	if !ok || !row.State.settled() || row.Copy == nil || row.Copy.Mode != TaskModeWorktree ||
		row.WorkspaceSet != nil || row.Program != "" || row.Remote != nil {
		return result, refuse(TaskRoutingNotFound, "choose a settled local run with a retained repository copy")
	}
	stores, plan, closeStores := a.openPlanReadHandles()
	defer closeStores()
	if plan == nil {
		return result, refuse(TaskRoutingNotFound, "the retained run plan is unavailable")
	}
	store, root := planTaskIn(stores, plan.chat, runID)
	if root == nil || store.RootID() != root.ID || !terminalStoreStatus(root.Status) {
		return result, refuse(TaskRoutingNotFound, "the retained run plan is unavailable")
	}
	tasks := store.Tasks(plandb.Filter{Chat: plan.chat})
	if len(tasks) < 2 {
		return result, refuse(TaskRoutingNotFound, "the run has no retained parts")
	}
	partID = planTaskID(partID)
	result.others = []TaskPartOutcome{}
	for _, task := range tasks {
		if task.ID == partID {
			result.source = *task
		}
	}
	t := result.source
	if t.ID == "" || t.ID == root.ID || t.Composite || !terminalStoreStatus(t.Status) ||
		(t.Role != plandb.RoleWork && t.Role != plandb.RoleCheck) {
		return result, refuse(TaskRoutingNotFound, "choose a finished worker or checker part")
	}
	deps := make(map[string]bool, len(t.Dependencies))
	for _, dep := range t.Dependencies {
		deps[dep.TaskID] = true
	}
	var brief strings.Builder
	brief.WriteString(t.Description)
	if t.Acceptance != "" {
		fmt.Fprintf(&brief, "\n\nAcceptance: %s", t.Acceptance)
	}
	for _, task := range tasks {
		if deps[task.ID] && terminalStoreStatus(task.Status) {
			fmt.Fprintf(&brief, "\n\nRetained dependency %q (%s): %s", task.Title, task.Status, appStepText(task.Result))
			if task.Error != "" {
				fmt.Fprintf(&brief, "\n%s", appStepText(task.Error))
			}
		}
		if task.ID != t.ID && task.ParentID == t.ParentID && terminalStoreStatus(task.Status) {
			result.others = append(result.others, TaskPartOutcome{
				ID: planStoreID(task.ID), State: string(task.Status), Result: task.Result, Error: task.Error,
			})
		}
	}
	result.brief = brief.String()
	result.model = t.Model
	if result.model == "" && row.Crew != nil {
		if t.Role == plandb.RoleCheck {
			result.model = row.Crew.Seat(crewroute.Checker).Send
		} else {
			result.model = row.Crew.Seat(crewroute.Worker).Send
		}
	}
	if result.model == "" && row.CrewState != nil {
		result.model = row.CrewState.OneModel
	}
	if result.model == "" && t.Role == plandb.RoleWork {
		result.model = row.Model
	}
	result.ground = row.Copy.Ground
	if result.ground == "" {
		result.ground = row.Copy.Root
	}
	// Workers and checkers both need the retained checkout, including work
	// already committed by their siblings. The quote binds the resolved commit.
	ref := row.Copy.CheckBase
	if row.Copy.Branch != "" {
		ref = "refs/heads/" + row.Copy.Branch
	} else if t.Role == plandb.RoleCheck || len(t.Dependencies) != 0 {
		ref = ""
	}
	if ref == "" || result.ground == "" {
		return result, refuse(TaskRoutingUnavailable, "the retained run has no source commit")
	}
	out, err := exec.CommandContext(ctx, "git", "-C", result.ground, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}").Output()
	if err != nil {
		return result, refuse(TaskRoutingUnavailable, "the retained run's source commit is unavailable")
	}
	result.at = strings.TrimSpace(string(out))
	encoded, err := json.Marshal(tasks)
	if err != nil {
		return result, err
	}
	digest := sha256.Sum256(append(encoded, result.at...))
	result.rev = hex.EncodeToString(digest[:])
	return result, nil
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
	if (p.Revision != "" || !p.Estimate) && p.Revision != part.rev {
		return TaskRoutingResult{}, refuse(TaskRoutingBadAction, "stale part revision; read the estimate again")
	}
	in, out, known := a.partRetryPrice(part.model)
	if !known {
		return TaskRoutingResult{}, refuse(TaskRoutingUnavailable, "the part has no available priced model")
	}
	if err := a.admitPartModel(part); err != nil {
		return TaskRoutingResult{}, err
	}
	usd := in*(8000+float64(len(part.brief))/4) + out*2000
	limit, _ := config.CrewTaskSpendCap(a.config.ProfileDir)
	if p.CapUSD < usd || (limit > 0 && p.CapUSD > limit) {
		return TaskRoutingResult{}, refuse(TaskRoutingBadAction, "the retry cap does not fit the estimate or task limit")
	}
	result := TaskPartRetryResult{Revision: part.rev, Model: part.model, USD: usd, Siblings: part.others}
	book := &a.taskRouting
	now := a.taskClockNow()
	want := taskPartQuote{run: id, revision: part.rev, part: p.PartID, model: part.model, cap: p.CapUSD}
	if p.Estimate {
		for id, q := range book.partQuotes {
			if !now.Before(q.expires) {
				delete(book.partQuotes, id)
			}
		}
		if len(book.partQuotes) >= 128 {
			return TaskRoutingResult{}, refuse(TaskRoutingBusy, "too many pending part estimates")
		}
		if book.partQuotes == nil {
			book.partQuotes = make(map[string]taskPartQuote)
		}
		var token [16]byte
		if _, err := rand.Read(token[:]); err != nil {
			return TaskRoutingResult{}, err
		}
		want.expires = now.Add(2 * time.Minute)
		result.QuoteID, result.ExpiresAt = hex.EncodeToString(token[:]), want.expires
		book.partQuotes[result.QuoteID] = want
		return TaskRoutingResult{Part: &result}, nil
	}
	quote, exists := book.partQuotes[p.QuoteID]
	want.expires = quote.expires
	if !exists || quote != want || !now.Before(quote.expires) {
		return TaskRoutingResult{}, refuse(TaskRoutingBadAction, "approve a current quote for this part")
	}
	engine, g := chatRunEngine, a.graph()
	if engine == nil || g == nil || g.planPath() == "" {
		return TaskRoutingResult{}, errRunRoadUnavailable
	}
	a.beltMu.Lock()
	busy := a.beltRun != nil
	a.beltMu.Unlock()
	if busy {
		return TaskRoutingResult{}, refuse(TaskRoutingBusy, "wait for the current run before retrying a part")
	}
	admission := newRunAdmission(a.config.TaskMaxLoad, a.config.TaskMinFreeMB, a.config.ProfileDir, g.lanes)
	if admission != nil && !admission.MayStart() {
		return TaskRoutingResult{}, refuse(TaskRoutingBusy, "this machine cannot start another run now")
	}
	if remaining := a.railCap(0); remaining > 0 && p.CapUSD > remaining-a.Usage().CostUSD {
		return TaskRoutingResult{}, refuse(TaskRoutingBadAction, "the retry cap exceeds the remaining conversation allowance")
	}
	idNew := g.reserve()
	stand := taskStand{dir: part.ground, mode: TaskModeWorktree, frozen: part.at}
	if WorkspaceOwnershipEnabled(a.config.Place) {
		return TaskRoutingResult{}, refuse(TaskRoutingUnavailable, "part retry needs a retained single-repository run")
	}
	if why := standHeldRefusal(stand, a.config.Workspace); why != "" {
		return TaskRoutingResult{}, refuse(TaskRoutingBusy, "%s", why)
	}
	retry := &plandb.PartRetry{Run: id, Part: part.source.ID, Role: part.source.Role, Model: part.model, USD: p.CapUSD,
		Checks: part.source.Checks}
	ctx = context.WithValue(context.WithoutCancel(ctx), taskPartRetryContext{}, retry)
	if _, err := a.startAdmittedBeltRun(ctx, engine, g, g.planPath(), strconv.FormatUint(idNew, 10), idNew,
		"Retry "+part.source.Title, part.brief, stand, "", nil, nil, admission); err != nil {
		return TaskRoutingResult{}, err
	}
	delete(book.partQuotes, p.QuoteID)
	result.Attempt = idNew
	return TaskRoutingResult{Part: &result}, nil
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
	ctx, err := provider.WithActualAttemptObserver(ctx, partRetryModel(wire))
	if err != nil {
		return nil, err
	}
	ctx = context.WithValue(ctx, conversationModelsKey{}, ConversationModels{Main: c.model})
	return c.agent.completeWithModel(ctx, purposeInherited, messages, c.model, append(options, ai.WithModel(c.model))...)
}

type partRetryModel string

func (m partRetryModel) BeforeAttempt(_ context.Context, info provider.ActualAttemptInfo) (provider.ActualAttemptToken, error) {
	if info.SelectedModel != string(m) {
		return nil, refuse(TaskRoutingUnavailable, "the approved model is unavailable for this part")
	}
	return partRetryModelReceipt{}, nil
}

type partRetryModelReceipt struct{}

func (partRetryModelReceipt) EndTransport(provider.TransportEnd)             {}
func (partRetryModelReceipt) ObserveFinancial(provider.FinancialObservation) {}
