package main

import (
	"context"
	"errors"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
)

// LinkUnfurlLocal previews a link in a Personal chat for a site the person
// allowed, with the organization route's own guarded fetch.
func (b *appBackend) LinkUnfurlLocal(p factory.OrgLinkUnfurl) (factory.OrgLinkPreview, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	out, err := serve.FetchLinkPreview(ctx, p.URL, p.ConsentSite)
	switch {
	case errors.Is(err, serve.ErrLinkPreviewURL):
		return out, appwire.Errorf(appwire.CodeBadParams, "%s", err)
	case errors.Is(err, serve.ErrLinkPreviewConsent):
		return out, appwire.Errorf(appwire.CodeForbidden, "%s", err)
	case err != nil:
		return out, appwire.Errorf(appwire.CodeEngine, "%s", err)
	}
	return out, nil
}
