package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientrun"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/phoneaside"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
	"github.com/Agent-Field/codeaf/internal/phoneops"
	"github.com/Agent-Field/codeaf/internal/session"
)

func (b *appBackend) PhoneProjects(held []string) ([]clientrun.PhoneProject, error) {
	agents, err := b.ListAgents("")
	if err != nil {
		return nil, err
	}
	byID := map[string]clientrun.PhoneProject{}
	for _, a := range agents {
		if !slices.Contains(held, a.ID) || a.Workspace == "" || a.Hosted != nil || a.FactoryOwned {
			continue
		}
		var file string
		b.locked(func() {
			if attached := b.agents[a.ID]; attached != nil {
				file = attached.transcript
			}
		})
		var id string
		if file != "" {
			id = session.WorkstreamAt(session.DirOf(file))
		}
		if id == "" {
			id = "project:" + phonefeed.Revision(filepath.Clean(a.Workspace))
		}
		row := byID[id]
		row.ID, row.Title = id, phonefeed.DisplayText(filepath.Base(a.Workspace), 240)
		row.Chats = append(row.Chats, a.ID)
		byID[id] = row
	}
	out := make([]clientrun.PhoneProject, 0, len(byID))
	for _, row := range byID {
		out = append(out, row)
	}
	return out, nil
}

func (b *appBackend) phoneFactoryID(ctx context.Context) (string, error) {
	b.resumeLocal(ctx)
	id := b.localFactoryID()
	if id == "" {
		return "", appwire.Errorf(appwire.CodeFactoryNotServing, "Start Personal Factory on this computer to file a backlog job.")
	}
	return id, nil
}

func (b *appBackend) PhoneFactoryServing() bool {
	b.local.mu.Lock()
	defer b.local.mu.Unlock()
	return b.local.running && !b.local.closed
}

func (b *appBackend) PhoneFactoryQueue(ctx context.Context) (api.Queue, error) {
	id, err := b.phoneFactoryID(ctx)
	if err != nil {
		return api.Queue{}, err
	}
	return b.FactoryQueue(ctx, id)
}

func (b *appBackend) PhoneFactoryRunners(ctx context.Context) (api.Runners, error) {
	id, err := b.phoneFactoryID(ctx)
	if err != nil {
		return api.Runners{}, err
	}
	return b.FactoryRunners(ctx, id)
}

func (b *appBackend) PhoneFactoryJob(ctx context.Context, job int) (api.Job, error) {
	id, err := b.phoneFactoryID(ctx)
	if err != nil {
		return api.Job{}, err
	}
	return b.FactoryJob(ctx, id, job)
}

func (b *appBackend) PhoneFactoryNeeds(ctx context.Context) ([]phonefeed.Row, error) {
	id, err := b.phoneFactoryID(ctx)
	if err != nil {
		return nil, err
	}
	var rows []phonefeed.Row
	path := "/v1/phone/needs"
	for {
		var page phonefeed.Page
		if err := b.factoryHub().read(ctx, id, path, appFactoryBody, &page); err != nil {
			return nil, err
		}
		rows = append(rows, page.Rows...)
		if page.Next == "" {
			return rows, nil
		}
		path = "/v1/phone/needs?cursor=" + page.Next
	}
}

func (b *appBackend) PhoneFactoryDecide(ctx context.Context, batch phoneops.Batch) (phoneops.Result, error) {
	id, err := b.phoneFactoryID(ctx)
	if err != nil {
		return phoneops.Result{}, err
	}
	hub := b.factoryHub()
	row, token, err := hub.credentialed(ctx, id)
	if err != nil {
		return phoneops.Result{}, err
	}
	if !row.Local {
		return phoneops.Result{}, appwire.Errorf(appwire.CodeForbidden, "only this computer's Factory is available here")
	}
	reply, err := hub.send(ctx, row.URL, token, http.MethodPost, "/v1/phone/decide", batch, appFactoryBody, nil)
	if err != nil {
		return phoneops.Result{}, err
	}
	if reply.status != http.StatusOK {
		return phoneops.Result{}, appFactoryFailure(reply)
	}
	var out phoneops.Result
	err = json.Unmarshal(reply.body, &out)
	return out, err
}

func (b *appBackend) PhoneFactoryCreate(ctx context.Context, p appwire.FactoryJobCreateParams) (int, error) {
	id, err := b.phoneFactoryID(ctx)
	if err != nil {
		return 0, err
	}
	p.Factory = id
	out, err := b.FactoryJobCreate(ctx, p)
	return out.Job, err
}

func (b *appBackend) PhoneFactoryControl(ctx context.Context, job, version int, action string, on bool) error {
	id, err := b.phoneFactoryID(ctx)
	if err != nil {
		return err
	}
	p := appwire.FactoryJobActionParams{Factory: id, Job: job, Expect: &api.Expect{Version: &version}}
	switch action {
	case "pause":
		_, err = b.FactoryJobHold(ctx, p)
	case "resume":
		_, err = b.FactoryJobResume(ctx, p)
	case "stop":
		_, err = b.FactoryJobStop(ctx, p)
	case "follow":
		_, err = b.FactoryJobFollow(ctx, appwire.FactoryJobFollowParams{Factory: id, Job: job, On: &on})
	default:
		return appwire.Errorf(appwire.CodeBadParams, "unknown control for job %s", strconv.Itoa(job))
	}
	return err
}

var _ clientrun.PhoneFactory = (*appBackend)(nil)

func (b *appBackend) PhoneFactoryEvidence(ctx context.Context, a phoneaside.Anchor) (phoneaside.Evidence, error) {
	id, err := b.phoneFactoryID(ctx)
	if err != nil {
		return phoneaside.Evidence{}, phoneaside.ErrMissing
	}
	p := url.Values{"id": {a.ID}, "revision": {a.Revision}}
	var out phoneaside.Evidence
	err = b.factoryHub().read(ctx, id, "/v1/phone/evidence?"+p.Encode(), appFactoryBody, &out)
	if isAppPhoneCode(err, appwire.CodeNotFound) {
		return out, phoneaside.ErrMissing
	}
	if isAppPhoneCode(err, appwire.CodeConflict) {
		return out, phoneaside.ErrStale
	}
	return out, err
}

func isAppPhoneCode(err error, code string) bool {
	var wire *appwire.Error
	return errors.As(err, &wire) && wire.Code == code
}
