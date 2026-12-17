package main

import (
	"context"
	"encoding/json"
	"net/http"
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
	return appwire.FactoryJobStepConversation{Factory: p.Factory, Job: p.Job, Step: page.Step, Round: page.Round, Rounds: page.Rounds, Entries: page.Entries, Cut: page.Cut, Cursor: page.Cursor, Next: page.Next, Messages: page.Messages}, nil
}

var _ appwire.FactoryJobStepMessenger = (*appBackend)(nil)

// FactoryJobStepMessage carries a person's words for a job's running step to
// the factory that holds the job, which keeps them for the step's runner and
// decides who may send. It makes one write.
func (b *appBackend) FactoryJobStepMessage(ctx context.Context, p appwire.FactoryJobStepMessageParams) (appwire.FactoryJobStepMessageSent, error) {
	h := b.factoryHub()
	data, err := h.sendWrite(ctx, h.client, http.MethodPost, p.Factory, "/v1/jobs/"+strconv.Itoa(p.Job)+"/step_message", api.StepMessageSend{Step: p.Step, Text: p.Text, Round: p.Round})
	if err != nil {
		return appwire.FactoryJobStepMessageSent{}, err
	}
	var out api.StepMessageSent
	if json.Unmarshal(data, &out) != nil || out.ID == "" || out.Job != p.Job {
		return appwire.FactoryJobStepMessageSent{}, appwire.Errorf(appwire.CodeUncertain, "the factory did not confirm the message; read the step's conversation before sending again")
	}
	return appwire.FactoryJobStepMessageSent{Factory: p.Factory, Job: out.Job, Step: out.Step, ID: out.ID}, nil
}

var _ appwire.FactoryClaimFileReader = (*appBackend)(nil)

// FactoryClaimFile reads one file a job's claims name, with its bytes, from
// the factory that keeps the job, through the same credentialed read as the
// job itself, so the factory's own rule on who may see the job decides. It
// writes nothing.
func (b *appBackend) FactoryClaimFile(ctx context.Context, p appwire.FactoryClaimFileParams) (appwire.FactoryClaimFile, error) {
	var out api.ClaimFileData
	path := "/v1/jobs/" + strconv.Itoa(p.Job) + "/files/" + url.PathEscape(p.File)
	if err := b.factoryHub().read(ctx, p.Factory, path, api.ClaimFileReadMaxBytes, &out); err != nil {
		return appwire.FactoryClaimFile{}, err
	}
	return appwire.FactoryClaimFile{Name: out.Name, Media: out.Media, Size: out.Size, Data: out.Data}, nil
}
