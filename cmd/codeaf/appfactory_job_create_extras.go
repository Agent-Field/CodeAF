package main

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

type factoryCreateKey struct{}
type factoryCreateClientID struct{}

// setFactoryCreateHeaders is used only by the create's write, never its later read.
func setFactoryCreateHeaders(req *http.Request) {
	if key, _ := req.Context().Value(factoryCreateKey{}).(string); key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	if id, _ := req.Context().Value(factoryCreateClientID{}).(string); id != "" {
		req.Header.Set(api.JobCreateClientIDHeader, id)
	}
}

func factoryCreateBody(p appwire.FactoryJobCreateParams) api.NewJob {
	body := api.NewJob{
		Repo: p.Repo, Title: p.Title, Text: p.Text, Source: factory.AskApp,
		Assignee: p.Assignee, Pipeline: p.Pipeline, Issue: p.OpenIssue,
		Group: p.Group, Milestone: p.Milestone, Budget: p.Budget,
		SplitFrom: p.SplitFrom, Workstream: p.Workstream, Folder: p.Folder,
		FromTask: p.FromTask,
	}
	if p.Handoff != nil {
		body.Source, body.FromRef, body.HandoffQuote = "hand-off", p.Handoff, p.HandoffQuote
	}
	if p.Start == "now" {
		body.Start = "now"
	}
	return body
}

// createJob sends one create. A KEY GOES ONLY TO A FACTORY THAT SAYS
// keyed_create (api.FeatureKeyedCreate). An older factory keeps every keyed
// answer for a day, a refusal or a 5xx included, so a create it refused once
// could not run again under its key; a keyed create to it is refused as too
// old before any create is sent. The factory is asked on each keyed create, so
// a factory replaced since factory.capabilities answered is caught here.
func (h *appFactoryHub) createJob(ctx context.Context, p appwire.FactoryJobCreateParams) (appFactoryAnswer, error) {
	path := "/v1/jobs"
	if p.OpenIssue {
		path = "/v1/issues"
	}
	if p.Key != "" {
		keeps, err := h.keepsCreateKeys(ctx, p.Factory)
		if err != nil {
			return appFactoryAnswer{}, err
		}
		if !keeps {
			return appFactoryAnswer{}, tooOldRefusal()
		}
	}
	// A FACTORY THAT DOES NOT SAY job_from_task WOULD MAKE THE JOB AND LEAVE
	// THE TASK beside it, so from_task goes only to one that says it.
	if p.FromTask != "" {
		says, err := h.factorySays(ctx, p.Factory, api.FeatureJobFromTask)
		if err != nil {
			return appFactoryAnswer{}, err
		}
		if !says {
			return appFactoryAnswer{}, tooOldRefusal()
		}
	}
	if p.ClientID != "" {
		if err := h.requireCreateStatus(ctx, p.Factory); err != nil {
			return appFactoryAnswer{}, err
		}
		ctx = context.WithValue(ctx, factoryCreateClientID{}, p.ClientID)
	}
	ctx = context.WithValue(ctx, factoryCreateKey{}, p.Key)
	return h.write(ctx, p.Factory, path, factoryCreateBody(p))
}

var _ appwire.FactoryCreateKeys = (*appBackend)(nil)

// FactoryKeepsCreateKeys is factory.capabilities' create_key for one factory:
// whether it says keyed_create now. A factory that cannot be asked is false,
// so an app sends no key and reads the queue after an uncertain create.
func (b *appBackend) FactoryKeepsCreateKeys(ctx context.Context, id string) bool {
	keeps, _ := b.factoryHub().keepsCreateKeys(ctx, id)
	return keeps
}

// keepsCreateKeys is whether the factory's GET /v1/features lists
// keyed_create. A factory older than the route keeps none; any other failure
// to ask is the read's own error. A connection this engine does not hold is
// its own not_found, never a factory's 404, so it is looked up first.
func (h *appFactoryHub) keepsCreateKeys(ctx context.Context, id string) (bool, error) {
	if _, _, err := h.lookup(id); err != nil {
		return false, err
	}
	var out api.Features
	err := h.read(ctx, id, appFactoryFeaturesRoute, appFactorySmall, &out)
	if notFound(err) {
		return false, nil
	}
	return err == nil && slices.Contains(out.Features, api.FeatureKeyedCreate), err
}

// factorySays is whether the factory's GET /v1/features lists word; a
// factory older than the route lists nothing.
func (h *appFactoryHub) factorySays(ctx context.Context, id, word string) (bool, error) {
	if _, _, err := h.lookup(id); err != nil {
		return false, err
	}
	var out api.Features
	err := h.read(ctx, id, appFactoryFeaturesRoute, appFactorySmall, &out)
	if notFound(err) {
		return false, nil
	}
	return err == nil && slices.Contains(out.Features, word), err
}

// tooOldRefusal is the too-old refusal with its reason, so an app tells it
// from any other conflict.
func tooOldRefusal() error {
	err := factoryTooOld()
	var refusal *appwire.Error
	if errors.As(err, &refusal) {
		refusal.Detail = &appwire.FactoryRefusal{Reason: appwire.FactoryReasonTooOld}
	}
	return err
}

func factoryCreateFailure(req *http.Request, reply appFactoryReply) error {
	err := appFactoryActionFailure(reply)
	if _, create := req.Context().Value(factoryCreateKey{}).(string); !create {
		return err
	}
	// An issue create route the Factory lacks: a 405, since every Factory that
	// serves /v1/issues takes POST there, or the mux's own 404. The current
	// Factory's JSON 404, "repository not found", keeps its not_found mapping.
	missing := req.URL.Path == "/v1/issues" &&
		(reply.status == http.StatusMethodNotAllowed || reply.status == http.StatusNotFound && missingRouteBody(reply.body))
	unknown := reply.status == http.StatusUnprocessableEntity && unknownFactoryField(err, "group", "milestone", "budget", "issue", "split_from")
	if !missing && !unknown {
		return err
	}
	return tooOldRefusal()
}

func (h *appFactoryHub) requireCreateStatus(ctx context.Context, id string) error {
	if _, _, err := h.lookup(id); err != nil {
		return err
	}
	var out api.Features
	err := h.read(ctx, id, appFactoryFeaturesRoute, appFactorySmall, &out)
	if notFound(err) || (err == nil && !slices.Contains(out.Features, api.FeatureJobCreateStatus)) {
		return tooOldRefusal()
	}
	return err
}

func (b *appBackend) FactoryJobCreateStatus(ctx context.Context, p appwire.FactoryJobCreateStatusParams) (api.JobCreateStatus, error) {
	out, err := b.factoryHub().jobCreateStatus(ctx, p)
	return out.JobCreateStatus, err
}

type appFactoryCreateStatus struct {
	Factory api.Factory `json:"factory"`
	api.JobCreateStatus
}

func (h *appFactoryHub) jobCreateStatus(ctx context.Context, p appwire.FactoryJobCreateStatusParams) (appFactoryCreateStatus, error) {
	var out appFactoryCreateStatus
	if err := h.requireCreateStatus(ctx, p.Factory); err != nil {
		return out, err
	}
	path := "/v1/jobs/create-status?" + url.Values{"client_id": {p.ClientID}}.Encode()
	if err := h.read(ctx, p.Factory, path, appFactorySmall, &out); err != nil {
		return out, err
	}
	valid := (out.State == "created" && out.Job > 0) ||
		((out.State == "pending" || out.State == "absent") && out.Job == 0)
	if out.ClientID != p.ClientID || !valid {
		return appFactoryCreateStatus{}, appwire.Errorf(appwire.CodeUncertain, "the factory did not confirm this client_id's status")
	}
	return out, nil
}
