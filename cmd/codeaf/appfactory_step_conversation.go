package main

import (
	"context"
	"net/url"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

var _ appwire.FactoryJobStepConversationReader = (*appBackend)(nil)

// FactoryJobStepConversation reads one kept round of a job's step
// conversation from the factory that holds the job, through the same
// credentialed read as the job itself, so the factory's own rule on who may
// see the job decides. It writes nothing.
func (b *appBackend) FactoryJobStepConversation(ctx context.Context, p appwire.FactoryJobStepConversationParams) (appwire.FactoryJobStepConversation, error) {
	q := url.Values{}
	if p.Round > 0 {
		q.Set("round", strconv.Itoa(p.Round))
	}
	if p.Cursor > 0 {
		q.Set("cursor", strconv.Itoa(p.Cursor))
	}
	path := "/v1/jobs/" + strconv.Itoa(p.Job) + "/steps/" + url.PathEscape(p.Step) + "/conversation"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var page api.StepConversationPage
	if err := b.factoryHub().read(ctx, p.Factory, path, appFactoryBody, &page); err != nil {
		return appwire.FactoryJobStepConversation{}, err
	}
	return appwire.FactoryJobStepConversation{Factory: p.Factory, Job: p.Job, Step: page.Step, Round: page.Round, Rounds: page.Rounds, Entries: page.Entries, Cut: page.Cut, Cursor: page.Cursor, Next: page.Next}, nil
}
