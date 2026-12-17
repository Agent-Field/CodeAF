package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/googleroute"
	"github.com/Agent-Field/codeaf/internal/lane"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/redact"
	"github.com/Agent-Field/codeaf/internal/roles"
)

// THE AFI BRAIN'S MODEL CALLS (wire.Completer) go through the provider's
// quote check like every other priced Afi call: the call is priced at the
// route's published rates from its prompt's byte bound and its whole output
// allowance, that price is cleared against the person's daily limit, and
// only then is it sent, under a strict quote on that one model. The model is
// the configured provider's own (the afi role's binding in models.roles,
// else the background ladder down to the person's model, or the one-model
// pin), never a name written here, and the key never leaves the provider
// config: it is not logged, printed or put in a prompt, and no prompt is
// logged either. Spend is booked in the same usage ledger the daily limit
// reads (factoryAIAccounting).

func init() {
	roles.Register(roles.RoleAfi, roles.TierLow, "Afi's reading of what arrives for you")
}

// afiModelFor is the model the brain's calls go to under settings: the one
// model when there is one, else the afi role's binding in models.roles, else
// the ladder every background seat follows (a small-work row the person
// wrote, then their model).
func afiModelFor(settings config.Config) (string, error) {
	return factoryRoleModel(settings, roles.RoleAfi)
}

// afiPinned says the role pins row binds the afi role to a model.
func afiPinned(profileDir string) bool {
	pins, err := config.ParseModelRoles(config.ModelRolesAt(profileDir))
	return err == nil && strings.TrimSpace(pins[string(roles.RoleAfi)]) != ""
}

// afiModelNow is the model the brain's next call resolves to, read from the
// settings file alone (no provider, no price), for afi.brain.status; "" when
// it can't be read.
func afiModelNow() string {
	model, _ := afiRouteNow()
	return model
}

func afiRouteNow() (string, bool) {
	settings, err := config.LoadKeyless()
	if err != nil {
		return "", false
	}
	settings.Model = v3TalkModel("", settings)
	model, err := afiModelFor(settings)
	if err != nil {
		return "", false
	}
	bare, _ := roles.SplitEffort(model)
	service, wire := settings.Sources.OrDefault(settings.APIKey, settings.BaseURL).For(bare)
	return model, googleroute.SafeModel(service, wire)
}

// afiMaxOutput bounds one brain call's output.
const afiMaxOutput = 4000

// afiRoute is where a call goes and what it costs there.
type afiRoute struct {
	Settings config.Config
	Client   provider.Config
	// Rates are USD per token, as the provider publishes them.
	Rates catalog.TextRates
}

func afiClientSafe(client provider.Config) bool {
	if client.SourceID == modelsource.DefaultID && client.Direct {
		return false
	}
	return googleroute.SafeAddressModel(client.SourceID, client.BaseURL, client.Model)
}

// afiCompleter is the host's wire.Completer.
type afiCompleter struct {
	// route reads the configured provider, its model and its rates.
	route func(context.Context) (afiRoute, error)
	// room refuses a price the daily limit cannot cover.
	room func(usd float64) error
	// send makes the one quoted call.
	send func(ctx context.Context, r afiRoute, q *provider.QuoteBudget, messages []ai.Message, maxTokens int, format *ai.ResponseFormat) (*ai.Response, error)
}

var _ wire.Completer = (*afiCompleter)(nil)

// Text runs one priced call and answers its text and confirmed cost.
func (c *afiCompleter) Text(ctx context.Context, req wire.TextRequest) (string, float64, error) {
	if req.MaxTokens <= 0 || req.MaxTokens > afiMaxOutput {
		return "", 0, fmt.Errorf("afibrain: a model call needs an output bound of 1 to %d tokens", afiMaxOutput)
	}
	if strings.TrimSpace(req.User) == "" {
		return "", 0, errors.New("afibrain: a model call needs words to send")
	}
	var format *ai.ResponseFormat
	if len(req.Schema) > 0 {
		if !json.Valid(req.Schema) {
			return "", 0, errors.New("afibrain: the call's schema is not JSON")
		}
		format = &ai.ResponseFormat{Type: "json_schema", JSONSchema: &ai.JSONSchema{Name: "afi_brain", Schema: req.Schema}}
	}
	r, err := c.route(ctx)
	if err != nil {
		return "", 0, err
	}
	if r.Client.Model == "" {
		return "", 0, errors.New("afibrain: no model is configured")
	}
	if !afiClientSafe(r.Client) {
		return "", 0, errors.New(googleroute.AfiIdle)
	}
	messages := []ai.Message{judgeMessage("system", req.System), judgeMessage("user", req.User)}
	quote, err := afiQuote(r, messages, format, req.MaxTokens)
	if err != nil {
		return "", 0, err
	}
	if err := c.room(quote.USD); err != nil {
		return "", 0, err
	}
	reply, err := c.send(ctx, r, quote, messages, req.MaxTokens, format)
	cost, confirmed := afiConfirmedCost(reply)
	if err != nil {
		if !confirmed && !provider.IsQuoteRefusal(err) {
			// It may have been charged; count the whole quote.
			cost = quote.USD
		}
		return "", cost, fmt.Errorf("afibrain: the model call failed: %s", redact.Secrets(err.Error()))
	}
	if !confirmed {
		return "", quote.USD, errors.New("afibrain: the provider did not confirm the call's cost")
	}
	if !afiQuotedModel(r.Settings, r.Client.Model, reply.Model) || len(reply.Choices) != 1 {
		return "", cost, errors.New("afibrain: the reply did not come from the quoted model")
	}
	return strings.TrimSpace(reply.Text()), cost, nil
}

// afiQuotedModel reports whether a reply came from the model the call was
// quoted for: the configured id itself, or, for a floating id
// ("~vendor/model-latest"), the alias target the router serves it as and the
// quote was priced by (provider.Config.PricedModel).
func afiQuotedModel(settings config.Config, quoted, got string) bool {
	if got == quoted {
		return true
	}
	if !strings.HasPrefix(quoted, "~") || settings.Models == nil {
		return false
	}
	row, ok := settings.Models.Model(quoted)
	target := strings.TrimPrefix(strings.TrimSpace(row.AliasTarget), "~")
	if !ok || target == "" {
		return false
	}
	if got == target {
		return true
	}
	// The router may name the dated slug of the same model ("…-0731" is "…-20260731").
	served, ok := settings.Models.Model(target)
	return ok && served.CanonicalSlug != "" && got == served.CanonicalSlug
}

// triageRates is the route's model and published rates, per million tokens,
// for triage to price a call before it asks for one.
func (c *afiCompleter) triageRates(ctx context.Context) (triage.Rates, error) {
	r, err := c.route(ctx)
	if err != nil {
		return triage.Rates{}, err
	}
	return triage.Rates{Model: r.Client.Model, InPerM: r.Rates.Input * 1e6, OutPerM: r.Rates.Output * 1e6, PerCall: r.Rates.Request}, nil
}

// afiQuote prices a call before it is sent: every prompt byte as a token,
// the schema, and the whole output allowance, at the route's rates.
func afiQuote(r afiRoute, messages []ai.Message, format *ai.ResponseFormat, maxTokens int) (*provider.QuoteBudget, error) {
	bound, err := provider.QuotedPromptTokenBound(messages)
	if err != nil {
		return nil, err
	}
	if format != nil {
		shape, err := json.Marshal(format)
		if err != nil {
			return nil, err
		}
		bound += len(shape)
	}
	if r.Rates.Input < 0 || r.Rates.Output <= 0 || r.Rates.Request < 0 {
		return nil, errors.New("afibrain: the model has no published price")
	}
	usd := float64(bound)*r.Rates.Input + float64(maxTokens)*r.Rates.Output + r.Rates.Request
	return &provider.QuoteBudget{
		ID: "afi-brain", Model: r.Client.Model, USD: usd, StrictLimit: true,
		PromptPerMillion: r.Rates.Input * 1e6, CompletionPerMillion: r.Rates.Output * 1e6,
	}, nil
}

func afiConfirmedCost(reply *ai.Response) (float64, bool) {
	if reply == nil || reply.Usage == nil || reply.Usage.Cost == nil {
		return 0, false
	}
	return *reply.Usage.Cost, true
}

// afiProviderSend is the one send: the quote rides on the context, the call
// is tagged as the brain's auxiliary work, and its usage is booked.
func afiProviderSend(ctx context.Context, r afiRoute, q *provider.QuoteBudget, messages []ai.Message, maxTokens int, format *ai.ResponseFormat) (*ai.Response, error) {
	cc := r.Client
	cc.OverflowOnPlanPause = false
	client, err := provider.NewClient(cc)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	ctx = provider.WithGoogleData(ctx)
	ctx = provider.WithQuoteBudget(provider.WithCallTag(provider.WithRole(ctx, lane.RoleAuxiliary), "afi_brain"), q)
	// The quote bounds completion tokens; a reasoning default could spend
	// the whole allowance before any answer.
	ctx = provider.WithRequiredReasoningEffort(ctx, provider.EffortOff)
	ctx, record := factoryAIAccounting(ctx, r.Settings, cc.Model, "afi.brain", nil)
	reply, err := client.CompleteWithMessages(ctx, messages, ai.WithMaxTokens(maxTokens), func(req *ai.Request) error {
		req.ResponseFormat = format
		return nil
	})
	record(reply)
	return reply, err
}

// afiCompleterFor is the backend's completer: its configured provider and
// model, its daily limit and its usage ledger.
func (b *appBackend) afiCompleterFor() *afiCompleter {
	return &afiCompleter{
		route: func(context.Context) (afiRoute, error) {
			settings, err := b.roleBuildSettings()
			if err != nil {
				return afiRoute{}, err
			}
			model, err := afiModelFor(settings)
			if err != nil {
				return afiRoute{}, err
			}
			cc := settings.ClientConfig(model)
			if !afiClientSafe(cc) {
				return afiRoute{}, errors.New(googleroute.AfiIdle)
			}
			rates, known := roleDraftRates(settings, cc)
			if !known {
				return afiRoute{}, errors.New("afibrain: the configured model has no available price")
			}
			return afiRoute{Settings: settings, Client: cc, Rates: rates}, nil
		},
		room: func(usd float64) error {
			now := b.now()
			limit, err := b.dayCap(now)
			if err != nil {
				return err
			}
			if limit <= 0 {
				return nil
			}
			spent, err := b.spentTodayChecked(now)
			if err != nil {
				return err
			}
			if spent+usd > limit {
				return errors.New("afibrain: this call would pass your daily spending limit")
			}
			return nil
		},
		send: afiProviderSend,
	}
}
