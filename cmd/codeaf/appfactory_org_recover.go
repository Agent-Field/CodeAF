package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/tokens"
)

// RecoverLocalOrganizationOwner uses the hosting engine's access to its own
// organization files to issue a password reset. The HTTP server consumes the
// reset and issues a regular session, as it does for any password account.
func (b *appBackend) RecoverLocalOrganizationOwner(ctx context.Context, id string) error {
	h := b.factoryHub()
	release, err := h.claimAdmin(id)
	if err != nil {
		return err
	}
	defer release()
	row, bearer, err := h.lookup(id)
	if err != nil {
		return err
	}
	if !row.Hosted || row.ID != appFactoryID(row.URL) || !strings.HasPrefix(row.URL, "http://127.0.0.1:") {
		return appwire.Errorf(appwire.CodeForbidden, "Only the computer hosting this organization can recover its owner.")
	}
	if !b.resumeHostedOrgs(ctx)[id] {
		return appwire.Errorf(appwire.CodeConflict, "This organization is not running on this computer.")
	}
	o := &b.hostedOrgs
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed {
		return appwire.Errorf(appwire.CodeClosed, "the engine is stopping")
	}
	if bearer != "" {
		reply, err := h.send(ctx, row.URL, bearer, http.MethodGet, "/v1/me", nil, appFactorySmall, nil)
		if err != nil {
			return err
		}
		if reply.status != http.StatusUnauthorized {
			return appwire.Errorf(appwire.CodeConflict, "Sign out of this organization before recovering its owner.")
		}
	}

	path := hostedOrgTokens(id)
	claim, err := tokens.LoadOperator(path)
	if err != nil || claim.Login == "" {
		return appwire.Errorf(appwire.CodeConflict, "This organization has no claimed owner.")
	}
	minted, err := tokens.Mint()
	if err != nil {
		return appwire.Errorf(appwire.CodeEngine, "The owner reset could not be prepared.")
	}
	password := hostedOrgSecret()
	coverSecret(minted.Token, password)
	now := h.now()
	reset := tokens.Reset{ID: "rst_" + strings.TrimPrefix(minted.ID, "tok_"), Handle: claim.Login, CreatedBy: claim.Login,
		Created: now, Expires: now.Add(tokens.ResetLinkTTL)}
	if err := tokens.AddReset(path, reset, minted.Token); err != nil {
		return appwire.Errorf(appwire.CodeEngine, "The owner reset could not be prepared.")
	}
	query := url.Values{"url": {row.URL}, "reset": {"true"}}
	link := "codeaf://factory/join?" + query.Encode() + "#token=" + url.QueryEscape(minted.Token)
	reply, err := h.send(ctx, row.URL, "", http.MethodPost, "/v1/factory-access", api.FactoryAccessRequest{
		Verb: "reset", Link: link, Password: password, WantDevice: h.keepsDevices(),
	}, appFactorySmall, nil)
	if err != nil {
		return err
	}
	var access api.FactoryAccess
	if reply.status != http.StatusOK || json.Unmarshal(reply.body, &access) != nil || access.State != "joined" || access.AccessToken == "" {
		return appwire.Errorf(appwire.CodeEngine, "The organization could not sign in its owner.")
	}
	coverSecret(access.AccessToken, access.DeviceToken)
	h.holdDevice(id, access.DeviceToken)
	h.holdAt(id, row.URL, access.AccessToken, 0)
	h.touch(id)
	return nil
}
