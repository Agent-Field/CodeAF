package serve

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
	"github.com/Agent-Field/codeaf/internal/provider"
)

const afiAskSeedPrefix = "Ask context:\n"

type afiAskInput struct {
	Since      factory.AfiAskSince `json:"-"`
	SinceKnown bool                `json:"-"`
	Scope      string              `json:"-"`
	Key        string              `json:"-"`
	Version    string              `json:"-"`
	Title      string
	Question   string
	Detail     string
	Kind       string
	Options    []factory.TaskAskOption
	Tail       []string
	Sources    []factory.AfiAskSource
}

var (
	errAskContextMissing   = errors.New("ask not found")
	errAskContextHidden    = errors.New("ask is outside your read scope")
	errAskContextAmbiguous = errors.New("use the scoped ask id from the needs feed")
	errAskContextBusy      = errors.New("Afi is already summarizing this ask")
	errAskContextCap       = errors.New("Afi's daily cap would be exceeded")
)

func (h *Handler) afiAskContext(w http.ResponseWriter, r *http.Request) {
	if _, _, out, ok := h.resolveAfiAskContext(w, r); ok {
		h.write(w, http.StatusOK, out)
	}
}

func (h *Handler) afiAskThread(w http.ResponseWriter, r *http.Request) {
	v, input, out, ok := h.resolveAfiAskContext(w, r)
	if !ok {
		return
	}
	ws, err := h.ensureSpace(v.Handle)
	if h.failed(w, err) {
		return
	}
	seed, err := json.Marshal(out)
	if h.failed(w, err) {
		return
	}
	row, err := h.keepChat(v, ws, v.Handle, chatTitleFrom(input.Question), "", "", "", nil, nil, []api.AgentEntry{
		{Kind: api.AgentEntryPerson, By: v.Handle, Text: input.Question},
		{Kind: api.AgentEntryAgent, Text: afiAskSeedPrefix + string(seed)},
	})
	if !h.failed(w, err) {
		h.write(w, http.StatusCreated, factory.AfiAskThread{ThreadID: row.ID})
	}
}

func (h *Handler) resolveAfiAskContext(w http.ResponseWriter, r *http.Request) (Viewer, afiAskInput, factory.AfiAskContext, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	v, ok := h.afiViewer(w, r)
	if !ok {
		return v, afiAskInput{}, factory.AfiAskContext{}, false
	}
	id := r.PathValue("id")
	input, err := h.readAfiAskInput(r, v, id)
	if h.afiAskContextFailed(w, err) {
		return v, input, factory.AfiAskContext{}, false
	}
	out, err := h.summarizeAfiAsk(r, v, id, input)
	return v, input, out, !h.afiAskContextFailed(w, err)
}

func (h *Handler) afiAskContextFailed(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, errAfiQuote):
		h.fail(w, http.StatusConflict, "Afi needs an active quote for the Ask context model")
	case errors.Is(err, errAskContextProvider):
		h.fail(w, http.StatusBadGateway, err.Error())
	case errors.Is(err, errAskContextMissing):
		h.fail(w, http.StatusNotFound, err.Error())
	case errors.Is(err, errAskContextHidden):
		h.fail(w, http.StatusForbidden, err.Error())
	case errors.Is(err, errAskContextBusy), errors.Is(err, errAskContextAmbiguous):
		h.fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, errAskContextCap):
		h.fail(w, http.StatusTooManyRequests, err.Error())
	default:
		return h.afiSpendPolicyRefused(w, err) || h.failed(w, err)
	}
	return true
}

func (h *Handler) readAfiAskInput(r *http.Request, v Viewer, id string) (afiAskInput, error) {
	if strings.HasPrefix(id, "chat:") {
		return h.readAfiHostedAsk(r, v, id)
	}
	if strings.HasPrefix(id, "job:") || afiJobQuestionID(id) {
		return h.readAfiJobAsk(r, v, id)
	}
	// Task ask IDs can contain a timestamp without a task ID. The scoped
	// phone decision ID disambiguates asks created on the same clock tick.
	spaces, err := h.config.Store.Workstreams()
	if err != nil {
		return afiAskInput{}, err
	}
	var matched afiAskInput
	hidden := false
	for _, ws := range spaces {
		if strings.HasPrefix(id, "task:") && !strings.HasPrefix(id, "task:"+ws.ID+":") {
			continue
		}
		tasks, err := h.config.Store.WorkstreamTasks(ws.ID)
		if err != nil {
			return afiAskInput{}, err
		}
		for _, task := range tasks {
			if _, job := factory.IsJobTask(task.ID); job {
				continue
			}
			prefix := "task:" + ws.ID + ":" + task.ID + ":"
			askID := strings.TrimPrefix(id, prefix)
			ask, _, open := factory.FindAsk(task, askID)
			if !open || ask.ID != askID {
				continue
			}
			if !v.canSee(ws) || !factory.MayAnswerAsk(task, ask.ID, taskActor(v, ws), taskFallback(ws), h.clock()) {
				hidden = true
				continue
			}
			if matched.Key != "" {
				return afiAskInput{}, errAskContextAmbiguous
			}
			matched, err = h.afiTaskAskInput(v, ws, task, ask, prefix+ask.ID)
			if err != nil {
				return afiAskInput{}, err
			}
		}
	}
	if matched.Key != "" {
		return matched, nil
	}
	if hidden {
		return afiAskInput{}, errAskContextHidden
	}
	return afiAskInput{}, errAskContextMissing
}

func (h *Handler) afiTaskAskInput(v Viewer, ws factory.OrgWorkstream, task factory.WorkstreamTask, ask factory.TaskAsk, key string) (afiAskInput, error) {
	in := afiAskInput{Scope: ws.ID, Key: key, Version: strconv.Itoa(task.Rev), Kind: "task decision",
		Sources: []factory.AfiAskSource{{Kind: "task", ID: task.ID, Label: phonefeed.DisplayText(task.Title, 240), At: task.UpdatedAt}}}
	in.setAsk(task.Title, ask)
	events, err := h.config.Store.WorkstreamTaskEvents(ws.ID, task.ID)
	if err != nil {
		return in, err
	}
	for _, event := range events[max(0, len(events)-4):] {
		by := event.By.Name
		if event.By.Kind == factory.TaskByPerson && event.By.ID != "" {
			by = "@" + factory.NormalizeHandle(event.By.ID)
		}
		in.addMessage(event.ID, by, event.Text, event.At)
	}
	files, err := h.config.Store.WorkstreamFiles(ws.ID)
	if err != nil {
		return in, err
	}
	live, _, err := h.filesAsRead(ws, v, files, "")
	if err != nil {
		return in, err
	}
	related := make(map[string]bool)
	for _, file := range live {
		if file.FromTask != task.ID && !slices.ContainsFunc(task.Results, func(result factory.TaskResult) bool { return result.FileID == file.ID }) {
			continue
		}
		related[file.ID] = true
		if len(in.Sources) < 10 {
			in.Sources = append(in.Sources, factory.AfiAskSource{Kind: "file", ID: file.ID, Label: phonefeed.DisplayText(file.Name, 160)})
		}
	}
	if task.CameFrom.ChatID == "" {
		messages, files, known, err := h.config.Store.TaskActivitySinceRead(ws.ID, task.ID, v.Handle)
		if err != nil {
			return in, err
		}
		in.SinceKnown = known
		in.Since.Messages = messages
		for _, id := range files {
			if related[id] {
				in.Since.Files++
			}
		}
	}
	if task.CameFrom.ChatID != "" {
		transcript, found, err := h.readAccessTranscript(v, chatKind, task.CameFrom.ChatID, 0)
		if err != nil {
			return in, err
		}
		if found {
			in.Sources = append(in.Sources, factory.AfiAskSource{Kind: "chat", ID: task.CameFrom.ChatID, Label: "Source chat"})
			for _, line := range transcript.Entries[max(0, len(transcript.Entries)-4):] {
				if line.Kind == api.AgentEntryPerson || line.Kind == api.AgentEntryAgent {
					in.addMessage(task.CameFrom.ChatID+":"+strconv.Itoa(line.Seq), line.By, line.Text, line.At)
				}
			}
		}
	}
	return in, nil
}

func afiJobQuestionID(id string) bool {
	number, _, _ := strings.Cut(strings.TrimPrefix(id, "q"), ":")
	n, err := strconv.Atoi(number)
	return strings.HasPrefix(id, "q") && err == nil && n > 0
}

func (h *Handler) readAfiJobAsk(r *http.Request, v Viewer, id string) (afiAskInput, error) {
	number, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(id, "job:"), "q"), ":")
	n, err := strconv.Atoi(number)
	if err != nil || n <= 0 {
		return afiAskInput{}, errAskContextMissing
	}
	job, err := h.config.Store.Get(n)
	if errors.Is(err, store.ErrNotFound) {
		return afiAskInput{}, errAskContextMissing
	}
	if err != nil {
		return afiAskInput{}, err
	}
	if !factory.IsIssueJob(job) {
		return afiAskInput{}, errAskContextMissing
	}
	if !h.repoVisible(r, itemRepo(job)) || !h.jobVisible(r, job) || factory.IsDismissed(job, v.Handle) {
		return afiAskInput{}, errAskContextHidden
	}
	ask := factory.JobTaskAsk(job)
	need := api.FromItem(job).NeedsYou
	if ask == nil || need == nil {
		return afiAskInput{}, errAskContextMissing
	}
	questionID := ""
	if need.Question != nil {
		questionID = need.Question.ID
	}
	if id != ask.ID && id != questionID && id != "job:"+number && id != "job:"+number+":decision" {
		return afiAskInput{}, errAskContextMissing
	}
	in := afiAskInput{Scope: h.jobWorkstreamID(job), Key: ask.ID, Version: job.Changed.UTC().Format(time.RFC3339Nano), Kind: need.Kind,
		Sources: []factory.AfiAskSource{{Kind: "job", ID: number, Label: phonefeed.DisplayText(job.Title, 240)}}}
	can := api.CanFor(job, v.Handle, h.clock())
	if can.SpendAnswer || can.Approve || can.Merge || can.RetryPublish {
		ask.Options = afiJobChoices(job, can, need)
	} else if need.Question != nil && len(need.Question.Options) > 0 {
		ask.Options = nil
		for _, choice := range need.Question.Options {
			ask.Options = append(ask.Options, factory.TaskAskOption{Label: choice})
		}
	}
	in.setAsk(job.Title, *ask)
	if job.PullRequest != nil && job.PullRequest.Number > 0 {
		ref := fmt.Sprintf("%s#%d", job.Repo, job.PullRequest.Number)
		in.Sources = append(in.Sources, factory.AfiAskSource{Kind: "pr", ID: ref, Label: ref})
	}
	for _, message := range job.Thread[max(0, len(job.Thread)-6):] {
		in.addMessage(message.ID, message.From, message.Text, message.At.UTC().Format(time.RFC3339Nano))
	}
	for _, name := range itemFiles(job) {
		if len(in.Sources) >= 12 {
			break
		}
		in.Sources = append(in.Sources, factory.AfiAskSource{Kind: "file", ID: name, Label: phonefeed.DisplayText(name, 160)})
	}
	return in, nil
}

func afiJobChoices(job factory.Item, can api.Can, need *api.NeedsYou) []factory.TaskAskOption {
	if can.SpendAnswer {
		next := factory.NextJobCap(job)
		if next > 0 {
			return []factory.TaskAskOption{
				{Label: "Raise budget", Decides: fmt.Sprintf("Raises the job's limit to $%.2f and lets it continue.", next)},
				{Label: "Stop", Decides: "Stops the job at its current limit."},
			}
		}
	}
	var out []factory.TaskAskOption
	for _, choice := range []struct {
		allowed       bool
		label, effect string
	}{
		{can.Approve, "Approve", "Lets the job continue past this approval."},
		{can.RequestChanges, "Ask for changes", "Returns the work with your feedback."},
		{can.RejectPlan, "Send back", "Returns to the " + need.BackTo + " step for revision."},
		{can.Reject, "Reject", "Rejects this approval and ends the job."},
		{can.Merge, "Merge", "Merges the job's pull request."},
		{can.RetryPublish, "Retry publishing", "Retries publishing the job's changes."},
	} {
		if choice.allowed {
			out = append(out, factory.TaskAskOption{Label: choice.label, Decides: choice.effect})
		}
	}
	return out
}

func (in *afiAskInput) setAsk(title string, ask factory.TaskAsk) {
	in.Title = phonefeed.DisplayText(title, 240)
	in.Question = phonefeed.DisplayText(ask.Title, 650)
	in.Detail = phonefeed.DisplayText(ask.Detail, 650)
	for _, option := range ask.Options[:min(len(ask.Options), 12)] {
		in.Options = append(in.Options, factory.TaskAskOption{
			Label: phonefeed.DisplayText(option.Label, 120), Decides: phonefeed.DisplayText(option.Decides, 160), Words: option.Words,
		})
	}
}

func (in *afiAskInput) addMessage(id, by, text, at string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	in.Tail = append(in.Tail, phonefeed.DisplayText(by, 50)+": "+phonefeed.DisplayText(text, 230))
	if id != "" {
		in.Sources = append(in.Sources, factory.AfiAskSource{Kind: "message", ID: id, Label: phonefeed.DisplayText(text, 100), At: at})
	}
}

var errAskContextProvider = errors.New("Afi could not generate a valid Ask context")

func (h *Handler) summarizeAfiAsk(r *http.Request, v Viewer, id string, input afiAskInput) (factory.AfiAskContext, error) {
	var out factory.AfiAskContext
	raw, err := json.Marshal(input)
	if err != nil {
		return out, err
	}
	revision := fmt.Sprintf("%x", sha256.Sum256(append(raw, input.Version...)))
	st := h.config.Store
	all, err := st.AfiViewers()
	if err != nil {
		return out, err
	}
	state := all[v.Handle]
	if cache := state.AskContexts[input.Key]; cache.Revision == revision && !cache.Context.GeneratedAt.IsZero() {
		out = cache.Context
		out.AskID, out.Cached, out.CostUSD = id, true, 0
		out.Since, out.SinceKnown = input.Since, input.SinceKnown
		return out, nil
	}

	const model = factory.AfiAskContextModel
	q := state.Brief.Quote
	now := h.clock()
	key := h.orgModelKey()
	if q.ID == "" || q.Model != model || q.Overrun != nil || state.AskContextHeldQuote == q.ID || !now.Before(q.ExpiresAt) ||
		h.config.AfiAskContextRun == nil || h.config.AfiBriefPrice == nil || key == "" {
		return out, errAfiQuote
	}
	if input.Scope != "" {
		if err := h.checkAfiSpend(input.Scope, v.Handle, true); err != nil {
			return out, err
		}
	}
	priceCtx, cancelPrice := context.WithTimeout(r.Context(), 15*time.Second)
	price, err := h.config.AfiBriefPrice(priceCtx, key, model)
	cancelPrice()
	approved := state.Brief.Price
	if err != nil || !(price.Prompt >= 0 && price.Input >= 0 && price.Completion >= 0) ||
		max(price.Prompt, price.Input) > max(approved.Prompt, approved.Input) || price.Completion > approved.Completion {
		return out, errAfiQuote
	}
	price.RunUSD = (max(approved.Prompt, approved.Input)*float64(len(raw)+1024) +
		approved.Completion*factory.AfiAskContextMaxTokens) / 1e6
	if !(price.RunUSD > 0 && price.RunUSD <= q.RunUSD) {
		return out, errAfiQuote
	}
	spending, err := st.Spending()
	if err != nil {
		return out, err
	}
	if spending.AutoStartMaxUSD != nil && price.RunUSD > *spending.AutoStartMaxUSD {
		return out, errAskContextCap
	}
	if err := h.checkAfiAskCurrent(r, v, id, input); err != nil {
		return out, err
	}

	price.QuoteID = q.ID + ":ask:" + rand.Text()
	now = h.clock()
	err = st.EditAfi(v.Handle, func(cur *store.AfiViewer) error {
		cache := cur.AskContexts[input.Key]
		if cache.Revision == revision && !cache.Context.GeneratedAt.IsZero() {
			out = cache.Context
			out.AskID, out.Cached, out.CostUSD = id, true, 0
			out.Since, out.SinceKnown = input.Since, input.SinceKnown
			return errAskContextCached
		}
		if now.Before(cache.PendingUntil) {
			return errAskContextBusy
		}
		current := cur.Brief.Quote
		if current.ID != q.ID || current.Rev != q.Rev || current.Overrun != nil || cur.AskContextHeldQuote == q.ID || !now.Before(current.ExpiresAt) {
			return errAfiQuote
		}
		spent := price.RunUSD
		for _, debit := range cur.Debits {
			if !debit.At.Before(now.Add(-24 * time.Hour)) {
				spent += debit.USD
			}
		}
		if spent > current.DailyCapUSD {
			return errAskContextCap
		}
		if cur.AskContexts == nil {
			cur.AskContexts = make(map[string]store.AfiAskCache)
		}
		for id, cache := range cur.AskContexts {
			if cache.Context.GeneratedAt.Before(now.Add(-7*24*time.Hour)) && !now.Before(cache.PendingUntil) {
				delete(cur.AskContexts, id)
			}
		}
		cur.AskContexts[input.Key] = store.AfiAskCache{Revision: revision, PendingUntil: now.Add(2 * time.Minute)}
		cur.Debits = append(cur.Debits, store.AfiDebit{ID: price.QuoteID, At: now, USD: price.RunUSD})
		return nil
	})
	if errors.Is(err, errAskContextCached) {
		return out, nil
	}
	if err != nil {
		return out, err
	}

	call, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	reply, served, cost, runErr := h.config.AfiAskContextRun(call, key, model, string(raw), price)
	valid := runErr == nil && (served == model || served == model+"-1017") && cost >= 0 && cost <= price.RunUSD && decodeAfiAskSummary(reply, input.Options, &out)
	out.AskID, out.Sources, out.Model, out.CostUSD, out.GeneratedAt = id, input.Sources, served, cost, h.clock()
	out.Since, out.SinceKnown = input.Since, input.SinceKnown
	knownCost := cost >= 0 && !math.IsInf(cost, 0) && (runErr == nil || cost > 0 ||
		errors.Is(runErr, provider.ErrQuotePrompt) || errors.Is(runErr, provider.ErrQuoteUnsupported))
	err = st.EditAfi(v.Handle, func(cur *store.AfiViewer) error {
		if knownCost {
			for i := range cur.Debits {
				if cur.Debits[i].ID == price.QuoteID {
					cur.Debits[i].USD = cost
				}
			}
		}
		if cur.Brief.Quote.ID == q.ID && (!knownCost || cost > price.RunUSD*(1+provider.QuoteOverrunMargin)) {
			cur.Brief.Quote.NextRun = time.Time{}
			cur.AskContextHeldQuote = q.ID
			if knownCost {
				cur.Brief.Quote.Overrun = &factory.AfiQuoteOverrun{QuoteID: price.QuoteID, Model: model,
					ApprovedUSD: price.RunUSD, CeilingUSD: price.RunUSD * (1 + provider.QuoteOverrunMargin), ActualUSD: cost}
			}
		}
		if pending := cur.AskContexts[input.Key]; pending.Revision == revision && pending.PendingUntil.Equal(now.Add(2*time.Minute)) {
			delete(cur.AskContexts, input.Key)
			if valid {
				cur.AskContexts[input.Key] = store.AfiAskCache{Revision: revision, Context: out}
			}
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	if !valid {
		return out, errAskContextProvider
	}
	return out, h.checkAfiAskCurrent(r, v, id, input)
}

var errAskContextCached = errors.New("ask context cached")

func (h *Handler) checkAfiAskCurrent(r *http.Request, v Viewer, id string, old afiAskInput) error {
	current, err := h.itemViewer(r)
	if err != nil {
		return err
	}
	if !current.Member || current.Handle != v.Handle {
		return errAskContextHidden
	}
	current.Operator = false
	in, err := h.readAfiAskInput(r, current, id)
	if err != nil {
		return err
	}
	if in.Key != old.Key || in.Version != old.Version || phonefeed.Revision(in) != phonefeed.Revision(old) {
		return errAskContextBusy
	}
	return r.Context().Err()
}

func decodeAfiAskSummary(raw string, options []factory.TaskAskOption, out *factory.AfiAskContext) bool {
	var summary struct {
		Happened []string
		Why      string
		Outcomes []factory.AfiAskOutcome
	}
	if json.Unmarshal([]byte(raw), &summary) != nil || len(summary.Happened) < 2 || len(summary.Happened) > 4 ||
		strings.TrimSpace(summary.Why) == "" || len(summary.Outcomes) != len(options) {
		return false
	}
	short := func(text string) bool {
		n := len(strings.Fields(text))
		return n > 0 && n <= 20
	}
	for _, bullet := range summary.Happened {
		if !short(bullet) {
			return false
		}
	}
	for i, outcome := range summary.Outcomes {
		if outcome.Answer != options[i].Label || len(outcome.Effects) == 0 || len(outcome.Effects) > 4 {
			return false
		}
		for _, effect := range outcome.Effects {
			if !short(effect) {
				return false
			}
		}
	}
	out.Happened, out.Why, out.Outcomes = summary.Happened, summary.Why, append([]factory.AfiAskOutcome{}, summary.Outcomes...)
	return true
}
