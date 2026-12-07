package main

// ── codeaf app: WHO LAST CHANGED A PIPELINE FILE ────────────────────────────
//
// The engine's half of appwire.FactoryPipelineLastChangeReader: ONE GET to the
// factory's fixed route /v1/repos/{owner}/{repo}/pipeline/last-change as the
// caller who holds the connection now, exactly as factory.pipeline_prs reads.
// The answer is checked, not trusted: the repository and path must be the ones
// asked for, a file state must name a 40-hex commit and a time, and names are
// cleaned to one bounded line.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

var _ appwire.FactoryPipelineLastChangeReader = (*appBackend)(nil)

const (
	appFactoryPipelineLastChangeSuffix  = "/pipeline/last-change"
	appFactoryPipelineLastChangeTimeout = 70 * time.Second
	appFactoryPipelineLastChangeLimit   = 64 << 10
)

var errPipelineLastChangeUnreadable = appwire.Errorf(appwire.CodeEngine, "the factory sent a pipeline history this app cannot use")

func (b *appBackend) FactoryPipelineLastChange(ctx context.Context, p appwire.FactoryPipelineLastChangeParams) (appwire.FactoryPipelineLastChange, error) {
	h := b.factoryHub()
	who, err := b.heldWho(ctx, p.Factory)
	if err != nil {
		return appwire.FactoryPipelineLastChange{}, err
	}
	if !h.callerIs(p.Factory, who.token) {
		return appwire.FactoryPipelineLastChange{}, appwire.Errorf(appwire.CodeConflict, "the sign-in changed while this was loading; try again")
	}
	owner, name, _ := strings.Cut(p.Repo, "/")
	path := appFactoryRepoRoute + url.PathEscape(owner) + "/" + url.PathEscape(name) + appFactoryPipelineLastChangeSuffix
	client := *h.client
	client.Timeout = appFactoryPipelineLastChangeTimeout
	r, err := h.linkDoWith(ctx, &client, who, http.MethodGet, path, nil, appFactoryPipelineLastChangeLimit)
	switch {
	case err == errLinkNotSent:
		return appwire.FactoryPipelineLastChange{}, appwire.Errorf(appwire.CodeUnreachable, "the factory is not answering")
	case err != nil:
		return appwire.FactoryPipelineLastChange{}, appwire.Errorf(appwire.CodeUnreachable, "the factory did not answer the read; nothing was written")
	}
	if err := h.staleCredential(p.Factory, who.token); err != nil {
		return appwire.FactoryPipelineLastChange{}, err
	}
	out, err := classifyPipelineLastChange(r, p)
	if err == nil {
		h.touch(p.Factory)
	}
	return out, err
}

// classifyPipelineLastChange believes a reply only in its documented shape.
func classifyPipelineLastChange(r linkReply, p appwire.FactoryPipelineLastChangeParams) (appwire.FactoryPipelineLastChange, error) {
	if r.bodyBad {
		return appwire.FactoryPipelineLastChange{}, errPipelineLastChangeUnreadable
	}
	if r.status != http.StatusOK {
		return appwire.FactoryPipelineLastChange{}, pipelineSourceFailure(r, appwire.FactoryPipelineSourceParams{Factory: p.Factory, Repo: p.Repo})
	}
	var got api.PipelineLastChange
	if json.Unmarshal(r.body, &got) != nil || got.Repo != p.Repo || got.Path != factory.PipelineFile {
		return appwire.FactoryPipelineLastChange{}, errPipelineLastChangeUnreadable
	}
	out := appwire.FactoryPipelineLastChange{Factory: p.Factory, Repo: p.Repo, Path: got.Path, State: got.State}
	switch got.State {
	case api.PipelineEditMissing:
		if got.SHA != "" || got.By != "" || got.ByName != "" || got.At != nil {
			return appwire.FactoryPipelineLastChange{}, errPipelineLastChangeUnreadable
		}
	case api.PipelineEditFile:
		if !appwire.ValidPipelinePRCommit(got.SHA) || got.At == nil || got.At.IsZero() {
			return appwire.FactoryPipelineLastChange{}, errPipelineLastChangeUnreadable
		}
		at := got.At.UTC()
		out.SHA, out.At = got.SHA, &at
		out.By, out.ByName = cleanLinkText(got.By, 39), cleanLinkText(got.ByName, 100)
	default:
		return appwire.FactoryPipelineLastChange{}, errPipelineLastChangeUnreadable
	}
	return out, nil
}
