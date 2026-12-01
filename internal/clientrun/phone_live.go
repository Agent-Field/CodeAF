package clientrun

import (
	"context"
	"crypto/ecdh"
	"encoding/json"
	"io"
	"slices"
	"time"

	"golang.org/x/crypto/curve25519"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientproto"
	"github.com/Agent-Field/codeaf/internal/directory"
	"github.com/Agent-Field/codeaf/internal/relay"
)

const (
	phoneFirstReadTimeout = 10 * time.Second
	phoneNextReadTimeout  = 25 * time.Second
	phoneReadsPerStream   = 128
)

func (r *Runner) serveLive(ctx context.Context) {
	for ctx.Err() == nil {
		if len(r.active()) != 0 {
			secret := r.secretKey()
			key, err := ecdh.X25519().NewPrivateKey(secret[:])
			if err == nil {
				registration, err := relay.Register(ctx, r.cfg.Relay, key)
				if err == nil {
					r.acceptPhoneStreams(ctx, registration)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(refreshEvery):
		}
	}
}

func (r *Runner) acceptPhoneStreams(ctx context.Context, registration *relay.Registration) {
	defer registration.Close()
	stop := context.AfterFunc(ctx, func() { _ = registration.Close() })
	defer stop()
	idleCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		ticker := time.NewTicker(refreshEvery)
		defer ticker.Stop()
		for {
			select {
			case <-idleCtx.Done():
				return
			case <-ticker.C:
				if len(r.active()) == 0 {
					_ = registration.Close()
					return
				}
			}
		}
	}()
	// The carrier already caps concurrent streams. Each is closed on timeout,
	// including a dial that never sends credentials or reads its reply.
	for ctx.Err() == nil {
		stream, err := registration.Accept()
		if err != nil {
			return
		}
		go r.servePhoneStream(ctx, stream)
	}
}

func (r *Runner) servePhoneStream(ctx context.Context, stream io.ReadWriteCloser) {
	defer stream.Close()
	timeout := phoneFirstReadTimeout
	var client string
	for range phoneReadsPerStream {
		if !r.servePhoneRequest(ctx, stream, timeout, &client) {
			return
		}
		timeout = phoneNextReadTimeout
	}
}

func (r *Runner) servePhoneRequest(ctx context.Context, stream io.ReadWriteCloser, timeout time.Duration, boundClient *string) bool {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = stream.Close() })
	defer stop()
	challenge, err := clientproto.NewNonce()
	if err != nil {
		return false
	}
	if n, err := stream.Write(challenge[:]); err != nil || n != len(challenge) {
		return false
	}
	body, err := clientproto.ReadLiveFrame(stream, clientproto.MaxLiveRequest)
	if err != nil || len(body) <= clientproto.LiveClientIDSize {
		return false
	}
	client := string(body[:clientproto.LiveClientIDSize])
	if *boundClient != "" && *boundClient != client {
		return false
	}
	sealed := body[clientproto.LiveClientIDSize:]
	self := r.cfg.Signer.Cert().DeviceID()
	secret := r.secretKey()
	peer, reply, ok := r.authenticatedPhoneRead(ctx, client, self, *challenge, sealed, &secret)
	if !ok {
		return false
	}
	*boundClient = client
	response, err := clientproto.SealLiveReply(*challenge, client, self, reply, &peer, &secret)
	if err == nil && len(response) > clientproto.MaxLiveReply {
		reply.Result = nil
		reply.Error = "response_too_large"
		response, err = clientproto.SealLiveReply(*challenge, client, self, reply, &peer, &secret)
	}
	return err == nil && clientproto.WriteLiveFrame(stream, response, clientproto.MaxLiveReply) == nil
}

func (r *Runner) authenticatedPhoneRead(ctx context.Context, client, self string, challenge [clientproto.NonceSize]byte, sealed []byte, secret *[32]byte) ([32]byte, clientproto.LiveReply, bool) {
	var peer [32]byte
	var reply clientproto.LiveReply
	// Authenticate against the cached grant before doing directory I/O. A fresh
	// listing and enrollment check then prevent a stale grant or lease being used.
	r.mu.Lock()
	cached, ok := r.enrolled[client]
	r.mu.Unlock()
	if !ok || len(cached.BoxPub) != len(peer) {
		return peer, reply, false
	}
	copy(peer[:], cached.BoxPub)
	if _, err := curve25519.X25519(secret[:], peer[:]); err != nil {
		return peer, reply, false
	}
	req, err := clientproto.OpenLiveRequest(challenge, client, self, sealed, &peer, secret)
	if err != nil {
		return peer, reply, false
	}
	r.run.Lock()
	defer r.run.Unlock()
	if ctx.Err() != nil {
		return peer, reply, false
	}
	listing, err := r.cfg.Directory.List(ctx)
	if err != nil || r.checkDirectoryListing(listing) != nil {
		reply.Error = "directory_unavailable"
		return peer, reply, true
	}
	rows, err := r.fetchEnrollments(ctx)
	if err != nil {
		reply.Error = "directory_unavailable"
		return peer, reply, true
	}
	if _, err := r.admitEnrollments(listing, rows); err != nil {
		reply.Error = "directory_unavailable"
		return peer, reply, true
	}
	r.mu.Lock()
	latest, ok := r.enrolled[client]
	c := r.clientOfLocked(client, latest)
	r.mu.Unlock()
	if !ok || !slices.Equal(latest.BoxPub, peer[:]) || !r.clientStillServed(listing, client) {
		reply.Error = "grant_unavailable"
		return peer, reply, true
	}
	return peer, r.liveRead(c, listing, req), true
}

func (r *Runner) permits(client string) (watch, drive bool) {
	if r.cfg.Permit != nil {
		return r.cfg.Permit(client)
	}
	return true, true
}

func (r *Runner) liveRead(c Client, listing directory.Listing, req clientproto.LiveRequest) (reply clientproto.LiveReply) {
	watch, drive := r.permits(c.ID)
	reply.Watch = watch && len(c.Reads) != 0
	reply.Type = drive && len(c.Methods) != 0
	if len(req.Params) == 0 {
		req.Params = json.RawMessage("{}")
	}
	var value any
	if req.Method == "phone.capabilities" {
		if strictJSON(req.Params, &struct{}{}) != nil {
			reply.Error = "bad_call"
			return
		}
		reads, writes := []string{}, []string{}
		if reply.Watch {
			for _, method := range liveMethods {
				if allowsLiveRead(c, method) && hasPhoneCatalog(r.cfg.Engine, method) {
					reads = append(reads, method)
				}
			}
		}
		if reply.Type {
			for _, method := range clientproto.PhoneMethods() {
				if slices.Contains(c.Methods, method) {
					writes = append(writes, method)
				}
			}
		}
		capabilities := map[string]any{"v": clientproto.LiveVersion, "reads": reads, "queue_writes": writes}
		if r.phonePush != nil {
			capabilities["push"] = 1
		}
		value = capabilities
	} else if req.Method == "phone.push.register" || req.Method == "phone.push.revoke" {
		result, reason := r.phonePushRequest(c, req, reply.Watch)
		if reason != "" {
			reply.Error = reason
			return
		}
		value = result
	} else {
		if !reply.Watch {
			reply.Error = "watch_denied"
			return
		}
		if !allowsLiveRead(c, req.Method) {
			reply.Error = "method_denied"
			return
		}
		result, reason := r.readPhoneResource(c, listing, req)
		if reason != "" {
			reply.Error = reason
			return
		}
		value = result
	}
	result, err := json.Marshal(value)
	if err != nil {
		reply.Error = "failed"
		return
	}
	reply.Result = result
	return
}

var liveMethods = []string{"agents.list", "agents.entries", "asks.list", "inbox.list", "tasks.list", "spend.today", "phone.events", "phone.needs", "phone.changes", "phone.receipt", "phone.receipts", "phone.start.rules", "phone.start.quote", "phone.models", "phone.history", "phone.history.index", "phone.search", "phone.projects", "phone.tasks", "phone.crews", "phone.crew.log", "phone.factory", "phone.runners", clientproto.ReadLibrary, clientproto.ReadArtifacts, clientproto.ReadStanding, "phone.library.search", "phone.roles", "phone.skills", "phone.library.ask.quote", "phone.evidence", "phone.aside.quote"}

func allowsLiveRead(c Client, method string) bool {
	switch method {
	case "phone.evidence":
		return allowsLiveRead(c, "phone.needs")
	case "phone.aside.quote":
		return allowsLiveRead(c, "phone.evidence") && slices.Contains(c.Methods, clientproto.MethodAside)
	case "phone.receipt", "phone.receipts":
		return slices.Contains(c.Methods, clientproto.MethodDecision) || slices.Contains(c.Methods, clientproto.MethodStart) || slices.Contains(c.Methods, clientproto.MethodWork) || slices.Contains(c.Methods, clientproto.MethodAside)
	case "phone.start.rules", "phone.start.quote", "phone.models":
		return slices.Contains(c.Methods, clientproto.MethodStart)
	case "phone.projects", "phone.crews", "phone.crew.log":
		return slices.Contains(c.Methods, clientproto.MethodWork) && slices.Contains(c.Reads, "agents.list")
	case "phone.tasks":
		return slices.Contains(c.Methods, clientproto.MethodWork) && slices.Contains(c.Reads, "tasks.list")
	case clientproto.ReadArtifacts:
		return slices.Contains(c.Reads, method) && slices.Contains(c.Reads, "agents.entries")
	case "phone.library.ask.quote":
		return slices.Contains(c.Reads, clientproto.ReadLibrary) && slices.Contains(c.Methods, clientproto.MethodAside)
	case "phone.library.search", "phone.roles", "phone.skills":
		return slices.Contains(c.Reads, clientproto.ReadLibrary)
	case "phone.factory", "phone.runners":
		return slices.Contains(c.Methods, clientproto.MethodWork)
	case "phone.needs":
		return slices.Contains(c.Reads, "inbox.list") || slices.Contains(c.Methods, clientproto.MethodWork)
	case "phone.changes":
		return allowsLiveRead(c, "phone.needs") || slices.Contains(c.Reads, "agents.list") || slices.Contains(c.Reads, "spend.today")
	case "phone.events", "phone.history", "phone.history.index", "phone.search":
		return slices.Contains(c.Reads, "agents.entries")
	}
	return slices.Contains(liveMethods, method) && slices.Contains(c.Reads, method)
}

func (r *Runner) readPhoneResource(c Client, listing directory.Listing, req clientproto.LiveRequest) (any, string) {
	if r.cfg.Engine == nil {
		return nil, "unavailable"
	}
	switch req.Method {
	case clientproto.ReadStanding:
		return r.phoneStanding(c, req.Params)
	case clientproto.ReadArtifacts:
		return r.phoneArtifacts(req.Params, r.held(listing))
	case clientproto.ReadLibrary:
		return r.phoneLibrary(req.Params)
	case "phone.library.ask.quote":
		return r.quotePhoneLibrary(c, req.Params)
	case "phone.library.search":
		return r.phoneLibrarySearch(req.Params)
	case "phone.roles", "phone.skills":
		return r.phoneDirectory(req.Method, req.Params)
	case "phone.runners":
		return r.phoneRunners(req.Params)
	case "phone.evidence", "phone.aside.quote":
		return r.phoneAsideRead(c, listing, req)
	case "phone.projects", "phone.tasks", "phone.crews", "phone.crew.log", "phone.factory":
		return r.readPhoneWork(c, listing, req)
	case "phone.history", "phone.history.index":
		return r.phoneHistory(listing, req)
	case "phone.search":
		return r.searchPhoneHistory(listing, req)
	case "phone.start.rules":
		var p struct {
			V int `json:"v"`
		}
		if strictJSON(req.Params, &p) != nil || p.V < 0 || p.V > phoneStartRulesVersion {
			return nil, "bad_call"
		}
		return r.phoneStartRules(c, max(1, p.V)), ""
	case "phone.start.quote":
		return r.quotePhoneStart(c, listing, req.Params)
	case "phone.models":
		return r.phoneModels(req.Params)
	}
	if req.Method == "phone.receipts" {
		return r.phoneReceipts(c, req.Params)
	}
	if req.Method == "phone.receipt" {
		return r.phoneReceipt(c, listing, req)
	}
	if req.Method == "phone.needs" || req.Method == "phone.changes" {
		return r.personalFeed(c, listing, req)
	}
	var p struct {
		ID     string `json:"id"`
		Before string `json:"before"`
		Limit  int    `json:"limit"`
		Cursor string `json:"cursor"`
	}
	if strictJSON(req.Params, &p) != nil || p.Limit < 0 || p.Limit > phoneEntryLimit ||
		len(p.ID) > clientproto.MaxOutcomeAgent || len(p.Before) > clientproto.MaxOutcomeAgent || len(p.Cursor) > 96 {
		return nil, "bad_call"
	}
	if p.Limit == 0 {
		p.Limit = phoneEntryLimit
	}
	if req.Method != "agents.entries" && p.Before != "" || req.Method != "phone.events" && p.Cursor != "" {
		return nil, "bad_call"
	}
	if req.Method != "agents.list" && req.Method != "spend.today" && !slices.Contains(r.held(listing), p.ID) {
		return nil, "not_holder"
	}
	var result any
	var err error
	switch req.Method {
	case "phone.events":
		return r.phoneEvents(c, p.ID, p.Cursor, p.Limit)
	case "agents.list":
		if p.ID != "" {
			return nil, "bad_call"
		}
		return r.phoneAgents(listing, p.Limit)
	case "inbox.list":
		var rows []Envelope
		rows, err = r.globalSnapshots(req.Method, []string{p.ID})
		if err == nil {
			result = rows[0].Result
		}
	case "agents.entries":
		result, err = appwire.Call(r.cfg.Engine, req.Method, mustJSON(appwire.EntriesParams{ID: p.ID, Before: p.Before, Limit: p.Limit}))
	case "spend.today":
		if p.ID != "" {
			return nil, "bad_call"
		}
		result, err = appwire.Call(r.cfg.Engine, req.Method, nil)
	default:
		result, err = appwire.Call(r.cfg.Engine, req.Method, mustJSON(appwire.AgentParams{Agent: p.ID}))
	}
	if isAppwireNotFound(err) {
		return nil, "not_holder"
	}
	if err != nil {
		return nil, "failed"
	}
	return result, ""
}

func (r *Runner) phoneAgents(listing directory.Listing, limit int) (any, string) {
	rows, err := r.cfg.Engine.ListAgents("")
	if err != nil {
		return nil, "failed"
	}
	held := r.held(listing)
	rows = slices.DeleteFunc(slices.Clone(rows), func(a appwire.Agent) bool { return !slices.Contains(held, a.ID) })
	return map[string]any{"agents": rows[:min(limit, len(rows))], "more": len(rows) > limit}, ""
}
