package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/factory/tokens"
	"github.com/Agent-Field/codeaf/internal/home"
)

type appHostedOrgs struct {
	mu       sync.Mutex
	closed   bool
	services map[string]*factoryService
}

func (o *appHostedOrgs) keep(id string, service *factoryService) {
	if o.services == nil {
		o.services = make(map[string]*factoryService)
	}
	o.services[id] = service
}

func hostedOrgRoot(id string) string {
	return filepath.Join(home.Dir(), "organizations", id)
}

func hostedOrgTokens(id string) string {
	return filepath.Join(hostedOrgRoot(id), "access.json")
}

func startHostedOrg(listener net.Listener, id string) (*factoryService, error) {
	floor, err := store.Open(hostedOrgRoot(id))
	if err != nil {
		return nil, err
	}
	trust := false
	token := hostedOrgSecret()
	coverSecret(token)
	path := hostedOrgTokens(id)
	return startFactoryService(context.Background(), floor, factoryServerSeam(floor, path, nil), listener,
		token, path, factoryHostConfig{Mode: api.FactoryTeam, LoopbackTrust: &trust, appHosted: true})
}

func hostedOrgSecret() string {
	var raw [32]byte
	_, _ = rand.Read(raw[:]) // crypto/rand fills the buffer or terminates the process.
	return hex.EncodeToString(raw[:])
}

func (b *appBackend) CreateLocalOrganization(ctx context.Context, name string) (appwire.OrgCreateLocalResult, error) {
	var out appwire.OrgCreateLocalResult
	name, err := factory.NormalizeName(name)
	if err != nil || name == "" {
		return out, appwire.Errorf(appwire.CodeBadParams, "enter an organization name of 1 to %d characters without control characters", factory.MaxNameChars)
	}
	o := &b.hostedOrgs
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed || b.isClosing() {
		return out, appwire.Errorf(appwire.CodeClosed, "the engine is stopping")
	}
	h := b.factoryHub()
	rows, err := h.snapshot()
	if err != nil {
		return out, err
	}
	if len(rows) >= appwire.MaxFactoryConnections {
		return out, appwire.Errorf(appwire.CodeBusy, "this app is attached to as many factories as it can be")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return out, appwire.Errorf(appwire.CodeEngine, "the organization could not listen on this computer")
	}
	address := "http://" + listener.Addr().String()
	id := appFactoryID(address)
	root := hostedOrgRoot(id)
	if err := os.MkdirAll(filepath.Dir(root), 0700); err != nil {
		listener.Close()
		return out, appwire.Errorf(appwire.CodeEngine, "the organization folder could not be opened")
	}
	if err := os.Mkdir(root, 0700); err != nil {
		listener.Close()
		return out, appwire.Errorf(appwire.CodeConflict, "this organization address is already saved. Try again.")
	}
	var service *factoryService
	committed := false
	defer func() {
		if !committed {
			if service != nil {
				service.close()
			}
			listener.Close()
			_ = os.RemoveAll(root) // only the new directory this call created
		}
	}()

	invite, err := tokens.MintPrivateOperator(hostedOrgTokens(id), h.now())
	if err != nil {
		return out, appwire.Errorf(appwire.CodeEngine, "the organization could not prepare its first owner")
	}
	service, err = startHostedOrg(listener, id)
	if err != nil {
		return out, appwire.Errorf(appwire.CodeEngine, "the organization service could not start")
	}
	password := hostedOrgSecret()
	coverSecret(invite.Token, password)
	query := url.Values{"url": {address}, "operator": {"true"}}
	link := "codeaf://factory/join?" + query.Encode() + "#token=" + url.QueryEscape(invite.Token)
	reply, err := h.send(ctx, address, "", http.MethodPost, "/v1/factory-access", api.FactoryAccessRequest{
		Verb: "sign_up", Link: link, Username: "owner", Password: password, Name: "Owner", WantDevice: h.keepsDevices(),
	}, appFactorySmall, nil)
	if err != nil {
		return out, err
	}
	var access api.FactoryAccess
	if reply.status != http.StatusOK || json.Unmarshal(reply.body, &access) != nil || access.State != "joined" || access.AccessToken == "" {
		return out, appwire.Errorf(appwire.CodeEngine, "the organization could not sign in its first owner")
	}
	coverSecret(access.AccessToken, access.DeviceToken)
	for _, change := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPut, "/v1/org", api.OrgProfilePut{Name: &name}},
		{http.MethodPost, "/v1/org/setup/by-hand", nil},
	} {
		reply, err := h.send(ctx, address, access.AccessToken, change.method, change.path, change.body, appFactorySmall, nil)
		if err != nil {
			return out, err
		}
		if reply.status != http.StatusOK {
			return out, appFactoryFailure(reply)
		}
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || len(h.rows) >= appwire.MaxFactoryConnections {
		return out, appwire.Errorf(appwire.CodeBusy, "the organization connection could not be saved")
	}
	for _, row := range h.rows {
		if row.ID == id {
			return out, appwire.Errorf(appwire.CodeConflict, "this organization address is already saved. Try again.")
		}
	}
	h.rows = append(h.rows, appFactoryRow{ID: id, URL: address, Name: name, Mode: api.FactoryTeam, Hosted: true})
	if err := h.save(); err != nil {
		h.rows = h.rows[:len(h.rows)-1]
		return out, err
	}
	h.holdDeviceLocked(id, access.DeviceToken)
	session := appFactorySession{token: access.AccessToken}
	h.sessions[id] = session
	h.keepSessionLocked(id, address, session)
	o.keep(id, service)
	committed = true
	return appwire.OrgCreateLocalResult{Connection: id}, nil
}

// Reclaim the same loopback listener before accepting a saved credential.
func (b *appBackend) resumeHostedOrgs(_ context.Context) map[string]bool {
	o := &b.hostedOrgs
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed || b.isClosing() {
		return nil
	}
	rows, err := b.factoryHub().snapshot()
	if err != nil {
		return nil
	}
	running := make(map[string]bool)
	for _, row := range rows {
		if !row.Hosted {
			continue
		}
		if service := o.services[row.ID]; service != nil {
			running[row.ID] = service.running.Load()
			continue
		}
		address, ok := strings.CutPrefix(row.URL, "http://127.0.0.1:")
		if !ok {
			continue
		}
		claim, err := tokens.LoadOperator(hostedOrgTokens(row.ID))
		if err != nil || claim.Login == "" {
			continue
		}
		listener, err := net.Listen("tcp", "127.0.0.1:"+address)
		if err != nil {
			continue
		}
		service, err := startHostedOrg(listener, row.ID)
		if err != nil {
			listener.Close()
			continue
		}
		o.keep(row.ID, service)
		running[row.ID] = true
	}
	return running
}

func (b *appBackend) closeHostedOrgs() {
	o := &b.hostedOrgs
	o.mu.Lock()
	defer o.mu.Unlock()
	o.closed = true
	for _, service := range o.services {
		service.close()
	}
	o.services = nil
}
