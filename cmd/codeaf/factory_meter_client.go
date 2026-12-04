package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/provider"
)

// factoryMeterClient is the runner's side of the organization's Factory model
// door (internal/factory/serve/factory_meter.go). Before a job's step is sent
// to a reasoner node, the runner registers the job's grant, so the node's
// model calls are attributed to the job and held to its budget; after the run
// it copies what the nodes spent into the job's books, where the job budget's
// own stop sees it, and ends the grant.
//
// Nil (CODEAF_FACTORY_METER_URL or the runner's access unset) is a Factory with
// no door: a solo factory, which calls its provider with its own key.
type factoryMeterClient struct {
	base, token string
	client      *http.Client

	// held is when the runner last knew the door to hold each job's access,
	// so the runner's own calls for a job ask the door once in a while, not on
	// every call.
	mu   sync.Mutex
	held map[int]time.Time
}

// factoryMeterHeldFor is how long the runner trusts that the door holds a
// job's access before it asks again; well under the door's grant lifetime.
const factoryMeterHeldFor = 10 * time.Minute

const factoryMeterOpenFailed = "The organization's model door could not open this job's model access, so the step was not sent."

func newFactoryMeterClient(get func(string) string) *factoryMeterClient {
	base := strings.TrimRight(strings.TrimSpace(get("CODEAF_FACTORY_METER_URL")), "/")
	token := strings.TrimSpace(get("CODEAF_FACTORY_RUNNER_MODEL_TOKEN"))
	if base == "" || token == "" {
		return nil
	}
	return &factoryMeterClient{base: base, token: token, client: &http.Client{Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// factoryMeterService is the Factory service a reasoner node runs as: SWE-AF
// registers as the node swe-planner.
func factoryMeterService(node string) string {
	if node == "swe-planner" {
		return "swe-af"
	}
	return node
}

// factoryMeterRole reads what a step's reasoner does for the job from the
// reasoner's own name (the part after the node's), never the node's: SWE-AF's
// node is swe-planner and it builds.
func factoryMeterRole(target string) string {
	_, reasoner, found := strings.Cut(target, ".")
	if !found {
		reasoner = target
	}
	lower := strings.ToLower(reasoner)
	switch {
	case strings.Contains(lower, "review") || strings.Contains(lower, "check") || strings.Contains(lower, "verify"):
		return "checker"
	case strings.Contains(lower, "plan"):
		return "planner"
	}
	return "worker"
}

// factoryMeterGrant is the grant a job's step registers: whose the job's
// spend is, its repo and team, its budget, and the node the step goes to. The
// person is the one the organization's ledger and a phone's day count the job
// as ([factory.SpendPerson]), so "mine" is the same jobs in the meter.
func factoryMeterGrant(it factory.Item, step, target string) api.FactoryModelGrant {
	node, _, _ := strings.Cut(target, ".")
	return api.FactoryModelGrant{Job: it.ID, Step: step, Role: factoryMeterRole(target), Repo: it.Repo, StartedBy: factory.SpendPerson(it),
		Team: it.Product, Services: []string{factoryMeterService(node), serve.FactoryRunner}, BudgetUSD: max(it.Cap, 0)}
}

func (c *factoryMeterClient) do(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return factoryMeterStatus(res.StatusCode)
	}
	if out != nil {
		return json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(out)
	}
	return nil
}

// open registers the step's grant and answers ctx carrying the job's own
// access, which the step hands its node ([afTypedInput]). Its error is the
// sentence the step fails with: a step whose node calls would be held to no
// job is never sent.
func (c *factoryMeterClient) open(ctx context.Context, it factory.Item, step, target string) (context.Context, error) {
	if c == nil {
		return ctx, nil
	}
	var access api.FactoryModelAccess
	if err := c.do(ctx, http.MethodPost, api.FactoryModelAccessPath, factoryMeterGrant(it, step, target), &access); err != nil {
		return ctx, fmt.Errorf("%s (%v)", factoryMeterOpenFailed, err)
	}
	c.holds(it.ID, true)
	ctx = context.WithValue(ctx, factoryJobGitAccessKey{}, strings.TrimSpace(access.GitToken))
	return context.WithValue(ctx, factoryModelAccessKey{}, strings.TrimSpace(access.Token)), nil
}

// factoryJobGitAccessKey carries the job's own git access (cfg_…) a step's
// grant was opened with: what a node that declares git_access is handed on
// the server runner, never its model access.
type factoryJobGitAccessKey struct{}

func (c *factoryMeterClient) holds(job int, held bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !held {
		delete(c.held, job)
		return
	}
	if c.held == nil {
		c.held = map[int]time.Time{}
	}
	c.held[job] = time.Now()
}

// heldRecently says the runner knew the door to hold job's access lately.
func (c *factoryMeterClient) heldRecently(job int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	at, ok := c.held[job]
	return ok && time.Since(at) < factoryMeterHeldFor
}

// jobOpener is what the runner's own model calls for a job ask before they go
// to the door ([provider.SetFactoryJobOpener]): it makes sure the door holds
// the job's access, opening it for the runner's calls alone when it does not
// (before the job's first step, between steps, after its last). Access the
// door already holds, a step's or a paused job's, is left as it is, so a job
// paused at a cap stays paused.
func (c *factoryMeterClient) jobOpener(lookup func(int) (factory.Item, error)) func(context.Context, int) error {
	return func(ctx context.Context, job int) error {
		if c.heldRecently(job) {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()
		var state api.FactoryModelGrantState
		err := c.do(ctx, http.MethodGet, fmt.Sprintf("%s/%d", api.FactoryModelAccessPath, job), nil, &state)
		var status factoryMeterStatus
		switch {
		case err == nil:
			c.holds(job, true)
			return nil
		case !errors.As(err, &status) || int(status) != http.StatusNotFound:
			return err
		}
		it, err := lookup(job)
		if err != nil {
			return fmt.Errorf("factory job %d is not this runner's: %w", job, err)
		}
		if it.State == factory.StateNeedsYou && factory.QuestionKind(it) == factory.NeedsSpendingLimit {
			return fmt.Errorf("factory job %d is paused at a spending limit", job)
		}
		grant := factoryMeterGrant(it, "", "")
		grant.Services = []string{serve.FactoryRunner}
		if err := c.do(ctx, http.MethodPost, api.FactoryModelAccessPath, grant, &api.FactoryModelAccess{}); err != nil {
			return err
		}
		c.holds(job, true)
		return nil
	}
}

// factoryMeterStatus is a door answer that was not a success.
type factoryMeterStatus int

func (s factoryMeterStatus) Error() string { return fmt.Sprintf("the model door answered %d", int(s)) }

// factoryModelAccessField is the input field a reasoner declares to be handed
// its job's own access (cfj_…) with each step. A node that declares it calls
// the model door with that access, so its calls are booked to the job exactly,
// even while other jobs run on the same node. The access is the job's alone,
// ends with the step, and is never a provider key.
const factoryModelAccessField = "model_access"

type factoryModelAccessKey struct{}

// factoryModelAccess is the job's own access a step's ctx carries, empty when
// the Factory has no model door.
func factoryModelAccess(ctx context.Context) string {
	token, _ := ctx.Value(factoryModelAccessKey{}).(string)
	return token
}

// settle copies what the nodes spent on the job into its books and ends the
// grant. It answers the limit that capped the job, nil when none did: the job's
// own budget as its sentence, which the job's budget stop asks about, and a
// repo, team or organization cap as a [factory.SpendCapStop], which the floor
// pauses the job and asks about. It runs on its own context: a step that was stopped still owes its
// books the money its nodes spent.
func (c *factoryMeterClient) settle(items *store.Store, job int) error {
	if c == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var state api.FactoryModelGrantState
	grant := fmt.Sprintf("%s/%d", api.FactoryModelAccessPath, job)
	if err := c.do(ctx, http.MethodGet, grant, nil, &state); err != nil {
		log.Printf("factory meter: job %d: could not read what its nodes spent: %v", job, err)
		return nil
	}
	if items != nil {
		if err := items.Update(job, func(it *factory.Item) error {
			it.NodeSpent = max(it.NodeSpent, state.NodeSpentUSD)
			// The organization's default job budget stopped a job with none of
			// its own: it becomes the job's, so the job's budget stop asks.
			if state.State == api.FactoryGrantCapped && state.Limit == api.FactoryLimitJob && it.Cap <= 0 {
				it.Cap = state.BudgetUSD
			}
			return nil
		}); err != nil {
			log.Printf("factory meter: job %d: could not book $%.6f its nodes spent: %v", job, state.NodeSpentUSD, err)
		}
	}
	// A capped grant stays: the door then refuses every call for the paused
	// job, the runner's own included, until a step opens it again.
	if state.State != api.FactoryGrantCapped {
		c.holds(job, false)
		if err := c.do(ctx, http.MethodDelete, grant, nil, nil); err != nil {
			log.Printf("factory meter: job %d: could not end its model access: %v", job, err)
		}
	}
	switch {
	case state.State != api.FactoryGrantCapped:
		return nil
	case state.Limit == api.FactoryLimitRepo || state.Limit == api.FactoryLimitTeam || state.Limit == api.FactoryLimitOrg:
		return factory.SpendCapStop{Limit: state.Limit, Words: state.Words, QuoteUSD: state.QuoteUSD}
	}
	return errors.New(state.Words)
}

// capClear asks the door whether the repo, team and organization caps now
// leave room for the quote a cap refused: the zero stop when they do, else
// the cap still in the way. Nil (no door) is always clear.
func (c *factoryMeterClient) capClear(ctx context.Context, it factory.Item, stop factory.SpendCapStop) (factory.SpendCapStop, error) {
	if c == nil {
		return factory.SpendCapStop{}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var state api.FactoryModelGrantState
	check := api.FactoryCapCheck{Grant: factoryMeterGrant(it, "", ""), QuoteUSD: stop.QuoteUSD}
	if err := c.do(ctx, http.MethodPost, api.FactoryCapCheckPath, check, &state); err != nil {
		return factory.SpendCapStop{}, err
	}
	if state.State != api.FactoryGrantCapped {
		return factory.SpendCapStop{}, nil
	}
	return factory.SpendCapStop{Limit: state.Limit, Words: state.Words, QuoteUSD: stop.QuoteUSD}, nil
}

// factoryJobOpeners is the one opener the process hands the provider
// ([provider.SetFactoryJobOpener]) for every runner worker it runs at once:
// each worker adds the jobs it can open while it runs, and a job is opened by
// the first worker that has it.
var factoryJobOpeners struct {
	mu   sync.Mutex
	next int
	open map[int]func(context.Context, int) (bool, error)
}

// addFactoryJobOpener adds a worker's opener: has says whether the job is the
// worker's. The answer removes it when the worker stops.
func addFactoryJobOpener(has func(int) bool, open func(context.Context, int) error) func() {
	o := &factoryJobOpeners
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.open == nil {
		o.open = map[int]func(context.Context, int) (bool, error){}
	}
	o.next++
	key := o.next
	o.open[key] = func(ctx context.Context, job int) (bool, error) {
		if !has(job) {
			return false, nil
		}
		return true, open(ctx, job)
	}
	if len(o.open) == 1 {
		provider.SetFactoryJobOpener(openFactoryJob)
	}
	return func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		delete(o.open, key)
		if len(o.open) == 0 {
			provider.SetFactoryJobOpener(nil)
		}
	}
}

func openFactoryJob(ctx context.Context, job int) error {
	for _, open := range factoryJobOpenersNow() {
		if mine, err := open(ctx, job); mine {
			return err
		}
	}
	return fmt.Errorf("factory job %d is not this runner's", job)
}

// factoryJobOpenersNow is every worker's opener, oldest first.
func factoryJobOpenersNow() []func(context.Context, int) (bool, error) {
	o := &factoryJobOpeners
	o.mu.Lock()
	defer o.mu.Unlock()
	keys := slices.Sorted(maps.Keys(o.open))
	opens := make([]func(context.Context, int) (bool, error), 0, len(keys))
	for _, k := range keys {
		opens = append(opens, o.open[k])
	}
	return opens
}
