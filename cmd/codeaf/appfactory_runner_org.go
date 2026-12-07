package main

import (
	"context"
	"net/http"
	"net/url"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// appFactoryRunnerOrgRoute is where the factory takes whose a runner is.
const appFactoryRunnerOrgRoute = "/v1/org/runners/"

// FactoryRunnerOrg sends factory.runner_org once, as the connection's own
// caller. The factory decides who may (the operator of a team factory, for a
// runner of theirs); a refusal it proves wrote nothing is answered as such,
// and anything else unconfirmed is uncertain.
func (b *appBackend) FactoryRunnerOrg(ctx context.Context, p appwire.FactoryRunnerOrgParams) (appwire.FactoryRunnerOrgDone, error) {
	none := appwire.FactoryRunnerOrgDone{}
	h := b.factoryHub()
	release, err := h.claimAdmin(p.Factory)
	if err != nil {
		return none, err
	}
	defer release()
	who, err := b.heldWho(ctx, p.Factory)
	if err != nil {
		return none, err
	}
	if !h.callerIs(p.Factory, who.token) {
		return none, runnerSignInChanged()
	}
	r, err := h.linkDo(ctx, who, http.MethodPut, appFactoryRunnerOrgRoute+url.PathEscape(p.Runner), api.RunnerOrg{Org: *p.Org}, appFactorySmall)
	switch {
	case err == errLinkNotSent:
		return none, appwire.Errorf(appwire.CodeUnreachable, "the factory is not answering; nothing was changed")
	case err != nil:
		return none, runnerSlotsUncertain()
	}
	if !h.callerIs(p.Factory, who.token) {
		return none, appwire.Errorf(appwire.CodeUncertain, "the sign-in changed while this was saving, and the result is not known; read the computers before trying again")
	}
	if r.provedNoWrite() {
		return none, linkRefusal(r, "that computer is not listed")
	}
	if !completedAdminStatus(r.status) {
		return none, runnerSlotsUncertain()
	}
	h.touch(p.Factory)
	return appwire.FactoryRunnerOrgDone{Factory: p.Factory, Runner: p.Runner, Org: *p.Org}, nil
}
