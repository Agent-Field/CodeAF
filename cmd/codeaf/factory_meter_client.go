package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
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
}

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
		return fmt.Errorf("the model door answered %d", res.StatusCode)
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
	return context.WithValue(ctx, factoryModelAccessKey{}, strings.TrimSpace(access.Token)), nil
}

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
	if err := c.do(ctx, http.MethodDelete, grant, nil, nil); err != nil {
		log.Printf("factory meter: job %d: could not end its model access: %v", job, err)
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
