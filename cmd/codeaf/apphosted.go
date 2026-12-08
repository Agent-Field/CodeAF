package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/remote"
	"github.com/Agent-Field/codeaf/internal/session"
)

type appHostedRef struct {
	org, session string
}

type appHostedOpen struct {
	ref  appHostedRef
	door *orgDoor
	// expect is the project the wire holds the chat's first message to
	// ("" for none), nil for a wire that holds nothing (resumeHostedAgent).
	expect *string
}

type appHostedLink struct {
	door   *orgDoor
	client *remote.Client
	// expect is what the wire still holds its first message to; nil once
	// that message went, or for a wire that never held one.
	expect *string
}

type appHostedRow struct {
	orgSession
	// Title is the chat's own title. The server sends it only on a row that opens the chat
	// (its own, or one shared with this person), so a list names the chat before it is opened.
	Title      string `json:"title"`
	Workstream string `json:"workstream"`
	Owner      string `json:"owner"`
	OwnerName  string `json:"owner_name"`
	Role       string `json:"role"`
	Access     string `json:"access"`
	// Verbs is what the server's policy lets this person do in the chat, as it stood when the
	// list was read. The server is the only party that decides it.
	Verbs []string `json:"verbs"`
	// Repeated is a create's answer with the chat an earlier create under the same key made
	// (api.FeatureOrgHostedCreateKey).
	Repeated bool `json:"repeated"`
}

func (o appHostedOpen) dial(ask appOpenAsk) (*appConn, error) {
	var query url.Values
	if o.expect != nil {
		query = url.Values{"expect_project": {*o.expect}}
	}
	socket, err := o.door.openWith(context.Background(), o.ref.session, query)
	if err != nil {
		return nil, appHostedDoorError(o.door, err)
	}
	// The HTTP upgrade and the conversation hello each need an end to their wait.
	_ = socket.SetDeadline(time.Now().Add(orgCallWithin))
	hello := remote.Hello{Launch: appLaunchShape(ask), Window: true}
	client, err := remote.Dial(socket, o.door.host, hello)
	if err != nil {
		_ = socket.Close()
		if words, refused := remote.RefusalSentence(err); refused {
			return nil, appHostedWords(appwire.CodeConflict, o.door, words)
		}
		return nil, appHostedDoorError(o.door, o.door.unreachable())
	}
	_ = socket.SetDeadline(time.Time{})
	conn := appConnOf(client, func() { _ = client.Close() }, false)
	// Paths in the welcome name the server's disk. The app must never open them.
	conn.Workspace, conn.Transcript = "", ""
	conn.hosted = &appHostedLink{door: o.door, client: client, expect: o.expect}
	return conn, nil
}

func (b *appBackend) hostedDoor(ctx context.Context, org string) (*orgDoor, error) {
	hub := b.factoryHub()
	if hub == nil {
		return nil, appwire.Errorf(appwire.CodeClosed, "codeaf is shutting down")
	}
	row, held, err := hub.lookup(org)
	if err != nil {
		return nil, appwire.Errorf(appwire.CodeBadParams, "There is no such organization connection.")
	}
	host := orgHostName(row.URL)
	if held == "" {
		return nil, appHostedSignIn(host)
	}
	// A hosted call must never start a local factory to obtain credentials.
	ctx = context.WithValue(ctx, appFactoryPassiveRead{}, true)
	row, token, err := hub.credentialed(ctx, org)
	if err != nil || token == "" {
		return nil, appHostedSignIn(host)
	}
	base, err := factoryURL(row.URL)
	if err != nil || (strings.HasPrefix(base, "http://") && !factoryLoopback(base)) {
		return nil, appwire.Errorf(appwire.CodeBadParams, "Use https:// for %s.", host)
	}
	return orgDoorWith(base, token, nil), nil
}

func appHostedSignIn(host string) error {
	return appwire.Errorf(appwire.CodeSignedOut, "Sign in to %s first.", host)
}

func appHostedWords(code string, door *orgDoor, text string) error {
	// Preserve the server's sentence when it carries no sign-in.
	if strings.Contains(text, door.token) {
		text = door.clean(text)
	}
	if text == "" {
		text = door.host + " could not answer."
	}
	return appwire.Errorf(code, "%s", text)
}

func appHostedDoorError(door *orgDoor, err error) error {
	var call *orgDoorError
	if errors.As(err, &call) {
		switch call.status {
		case 0:
			return appHostedWords(appwire.CodeUnreachable, door, call.words)
		case http.StatusUnauthorized:
			return appHostedSignIn(door.host)
		case http.StatusForbidden:
			// A 403 IS NOT ALWAYS A MISSING SIGN-IN. The person is signed in and
			// the server refused this one chat, in a sentence of its own that
			// says why: a chat that read a canvas its owner can no longer open
			// (api.ReasonSourceUnavailable). "Sign in first" would send them to
			// do something that changes nothing, so the server's sentence is
			// passed through with its reason. Any other 403 keeps the sign-in
			// wording, as before.
			if call.reason == api.ReasonSourceUnavailable && call.serverSaid {
				return &appwire.Error{Code: appwire.CodeForbidden, Message: door.clean(call.words),
					Detail: appwire.FactoryRefusal{Reason: call.reason}}
			}
			return appHostedSignIn(door.host)
		case http.StatusBadRequest:
			return appHostedWords(appwire.CodeBadParams, door, call.words)
		}
	}
	return appHostedWords(appwire.CodeConflict, door, err.Error())
}

// sendError is wireError for a message handed to the chat. A send whose wire
// died, or whose answer did not come in time, may have been taken: it is an
// [appUnsureSend], which reads as the same wire error to every caller that
// does not ask. A refusal the chat's computer answered is not.
func (link *appHostedLink) sendError(err error) error {
	out := link.wireError(err)
	if out != nil && (link.client.Err() != nil || errors.Is(err, remote.ErrLate)) {
		return &appUnsureSend{err: out}
	}
	return out
}

func (link *appHostedLink) wireError(err error) error {
	if err == nil {
		return nil
	}
	if link.client.Err() != nil {
		return appHostedDoorError(link.door, link.door.unreachable())
	}
	return appHostedWords(appwire.CodeConflict, link.door, err.Error())
}

// HostedChatDoors names what this backend's hosted chats take beyond a
// message: files with one (sendHosted, createHostedAgent), a message queued
// behind a running turn (sendHostedLocked), the organization's models
// (setHostedModel), delete (deleteHostedAgent) and a create held to the
// account its start was tried as (hostedSignedInAs).
func (b *appBackend) HostedChatDoors() []string {
	return []string{appwire.FeatureHostedAttachments, appwire.FeatureHostedQueue, appwire.FeatureHostedModels, appwire.FeatureHostedDelete, appwire.FeatureHostedProject, appwire.FeatureHostedCaller}
}

func (b *appBackend) RefuseHostedAction(org string) error {
	return appwire.Errorf(appwire.CodeBadParams, "That is not available for a chat on %s.", b.hostedHost(org))
}

func (b *appBackend) hostedHost(org string) string {
	if hub := b.factoryHub(); hub != nil {
		row, _, _ := hub.lookup(org)
		return orgHostName(row.URL)
	}
	return orgHostName("")
}

func (b *appBackend) hostedCredentialStillHeld(org string, door *orgDoor) error {
	row, token, err := b.factoryHub().lookup(org)
	switch {
	case err != nil || token == "":
		return appHostedSignIn(door.host)
	case token != door.token || !sameOrigin(door.base, row.URL):
		return appHostedSignInChanged(door.host)
	}
	return nil
}

func appHostedSignInChanged(host string) error {
	return appwire.Errorf(appwire.CodeConflict, "The sign-in to %s changed. Try again.", host)
}

// hostedSignedInAs refuses a create whose start was tried as another account
// than the one door's own sign-in names: the server is asked who that very
// sign-in is (GET /v1/me), so the answer is about the credential the create
// goes on, never another one acquired beside it. Nothing is looked up, made
// or sent after a refusal. An empty expect asks nothing (a window older than
// agents.hosted.caller).
func (b *appBackend) hostedSignedInAs(ctx context.Context, door *orgDoor, expect string) error {
	if expect == "" {
		return nil
	}
	var me struct {
		Handle string `json:"handle"`
	}
	if err := door.call(ctx, http.MethodGet, "/v1/me", &me); err != nil {
		return appHostedDoorError(door, err)
	}
	if handle := factory.NormalizeHandle(me.Handle); handle == "" || handle != factory.NormalizeHandle(expect) {
		return &appwire.Error{Code: appwire.CodeConflict,
			Message: "Another account is signed in to " + door.host + " now. Nothing was sent.",
			Detail:  appwire.HostedCallerChanged{Reason: appwire.ReasonHostedCallerChanged}}
	}
	return nil
}

// appHostedCallerChanged is whether err is hostedSignedInAs's refusal.
func appHostedCallerChanged(err error) bool {
	var wire *appwire.Error
	if !errors.As(err, &wire) {
		return false
	}
	_, changed := wire.Detail.(appwire.HostedCallerChanged)
	return changed
}

// appHostedSender is the account a create's first message must go as, and
// the door whose sign-in was last seen to name it. ONE CREATE IS ONE
// ACCOUNT: the door checked as the create began is the one its record lookup,
// its create and its wire use while the organization's sign-in is still that
// one. A sign-in renewed since (by the person, or by a refresh) is asked
// again before a wire is opened with it, or an open one used: the same
// account goes on, another is refused. A window that names no account (older
// than agents.hosted.caller) has nothing to ask about, so its create is held
// to the one sign-in it began with.
type appHostedSender struct {
	handle string
	door   *orgDoor
}

// appHostedSenderOf is the sender a create's first message is held to.
func appHostedSenderOf(ask appwire.CreateAsk, door *orgDoor) *appHostedSender {
	return &appHostedSender{handle: ask.Caller, door: door}
}

// heldTo checks door may carry the sender's message: it is the door already
// checked, or its own sign-in names the same account.
func (s *appHostedSender) heldTo(ctx context.Context, b *appBackend, door *orgDoor) error {
	if s == nil || (door.token == s.door.token && sameOrigin(door.base, s.door.base)) {
		return nil
	}
	if s.handle == "" {
		return appHostedSignInChanged(door.host)
	}
	if err := b.hostedSignedInAs(ctx, door, s.handle); err != nil {
		return err
	}
	s.door = door
	return nil
}

// appHostedVerbs keeps the verbs this program knows, in their fixed order, from what the server
// said a person may do. A server that said nothing (an older build, or a chat the list did not
// carry) leaves view only, and that is safe because it only hides controls: the server's wire
// refuses every call the person has no right to whatever this window shows, so a missing verb
// can cost a button and never lends a right. Nothing here works a verb out from a role name,
// because the organization's roles and policy are its own to change.
func appHostedVerbs(said []string) []string {
	held := make([]string, 0, len(acl.Verbs))
	for _, verb := range acl.Verbs {
		if slices.Contains(said, verb) {
			held = append(held, verb)
		}
	}
	if len(held) == 0 {
		return []string{acl.VerbView}
	}
	return held
}

func appHostedFacts(ref appHostedRef, row appHostedRow, own bool, door *orgDoor) *appwire.HostedFacts {
	facts := &appwire.HostedFacts{Org: ref.org, Session: ref.session, Workstream: row.Workstream, Note: door.clean(row.Warning), Verbs: appHostedVerbs(row.Verbs)}
	if !own {
		facts.Owner, facts.OwnerName, facts.Role = door.clean(row.Owner), door.clean(row.OwnerName), door.clean(row.Role)
	}
	return facts
}

func appHostedRowView(org string, row appHostedRow, own bool, door *orgDoor) appwire.Agent {
	state := appwire.StateIdle
	if row.State == "stopped" {
		state = appwire.StateStopped
	}
	at := row.LastActive.Time
	if at.IsZero() {
		at = row.Created.Time
	}
	return appwire.Agent{
		ID: appwire.HostedAgentID(row.ID, org), Title: door.clean(row.Title), State: state, UpdatedAt: at, LastActiveAt: row.LastActive.Time,
		Hosted: appHostedFacts(appHostedRef{org: org, session: row.ID}, row, own, door),
	}
}

func (b *appBackend) readHostedList(ctx context.Context, org string, door *orgDoor) (appwire.HostedListResult, error) {
	var list struct {
		Sessions []appHostedRow             `json:"sessions"`
		Shared   []appHostedRow             `json:"shared"`
		Hosting  map[string]json.RawMessage `json:"hosting"`
	}
	callErr := door.call(ctx, http.MethodGet, orgSessionsPath, &list)
	if callErr != nil {
		// With hosted chats off, the server has no list route: a bare 404, or an organization server's
		// own sentence for a route it lacks (api.EndpointNotFound, whose words never change). Any other
		// 404 sentence is the server refusing this person, and is shown.
		var refusal *orgDoorError
		if !errors.As(callErr, &refusal) || refusal.status != http.StatusNotFound || (refusal.serverSaid && refusal.words != api.EndpointNotFound) {
			return appwire.HostedListResult{}, appHostedDoorError(door, callErr)
		}
	}
	if err := b.hostedCredentialStillHeld(org, door); err != nil {
		return appwire.HostedListResult{}, err
	}
	agents := make([]appwire.Agent, 0, len(list.Sessions)+len(list.Shared))
	for _, row := range list.Sessions {
		if appwire.ValidHostedSessionID(row.ID) && row.Access != "operator" {
			agents = append(agents, appHostedRowView(org, row, true, door))
		}
	}
	for _, row := range list.Shared {
		if appwire.ValidHostedSessionID(row.ID) && row.Access == "shared" {
			agents = append(agents, appHostedRowView(org, row, false, door))
		}
	}
	return appwire.HostedListResult{Agents: agents, Available: callErr == nil, Hosting: list.Hosting}, nil
}

func (b *appBackend) HostedList(org string) (appwire.HostedListResult, error) {
	ctx := context.Background()
	door, err := b.hostedDoor(ctx, org)
	if err != nil {
		return appwire.HostedListResult{}, err
	}
	defer door.http.CloseIdleConnections()
	result, err := b.readHostedList(ctx, org, door)
	if err != nil {
		return appwire.HostedListResult{}, err
	}
	agents := result.Agents
	slices.SortStableFunc(agents, func(a, b appwire.Agent) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	b.locked(func() {
		for i := range agents {
			row := &agents[i]
			a := b.hostedAgents[row.ID]
			if a == nil {
				continue
			}
			// The server has confirmed that this caller can read the chat. The open chat's own title is
			// the newer word; until it has one, the list's stands.
			if a.view.Title != "" {
				row.Title = a.view.Title
			}
			if a.live != nil && a.live.conn.hosted.door.token == door.token && sameOrigin(a.live.conn.hosted.door.base, door.base) {
				a.view.Hosted = row.Hosted
				row.State = a.view.State
			}
		}
	})
	return result, nil
}

func (b *appBackend) findHosted(id string, ref appHostedRef) (*appAgent, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closing {
		return nil, appwire.Errorf(appwire.CodeClosed, "codeaf is shutting down")
	}
	if b.hostedAgents == nil {
		b.hostedAgents = make(map[string]*appAgent)
	}
	a := b.hostedAgents[id]
	if a == nil {
		a = &appAgent{
			hosted: &ref,
			view: appwire.Agent{
				ID: id, State: appwire.StateIdle,
				Hosted: &appwire.HostedFacts{Org: ref.org, Session: ref.session, Verbs: []string{acl.VerbView}},
			},
		}
		b.hostedAgents[id] = a
	}
	return a, nil
}

func (b *appBackend) createHostedAgent(ask appwire.CreateAsk) (appwire.Agent, error) {
	ctx := context.Background()
	door, err := b.hostedDoor(ctx, ask.Org)
	if err != nil {
		return appwire.Agent{}, err
	}
	defer door.http.CloseIdleConnections()
	paths := make([]string, 0, len(ask.Attachments))
	for _, source := range ask.Attachments {
		if source.Kind != appwire.AttachFile {
			return appwire.Agent{}, appHostedAttachments(door.host)
		}
		paths = append(paths, source.Path)
	}
	files, err := readHostedMessageFiles(paths)
	if err != nil {
		return appwire.Agent{}, err
	}
	// A hosted conversation keeps no reads, as its agents.send refuses them.
	if len(ask.Reads) != 0 {
		return appwire.Agent{}, b.RefuseHostedAction(ask.Org)
	}
	if err := (session.Submission{ClientID: ask.ClientID}).Check(); err != nil {
		return appwire.Agent{}, appEngineError(err)
	}
	op, err := appHostedOperation(ask)
	if err != nil {
		return appwire.Agent{}, err
	}
	if b.isClosing() {
		return appwire.Agent{}, appwire.Errorf(appwire.CodeClosed, "codeaf is shutting down")
	}
	// A START GOES ONLY AS THE ACCOUNT IT WAS TRIED AS. The window says who
	// that is (caller); the server says who door's sign-in is. Every later
	// step of this create uses door, and the wire its first message goes on,
	// opened now or already open, is held to that account again
	// (hostedFirstWireLocked).
	if err := b.hostedSignedInAs(ctx, door, ask.Caller); err != nil {
		return appwire.Agent{}, err
	}
	if ask.Chat != "" {
		return b.resumeHostedAgent(ctx, door, ask, files)
	}
	features, err := appHostedFeatures(ctx, door)
	if err != nil {
		return appwire.Agent{}, err
	}
	if ask.Workstream != "" {
		if err := appHostedFilesOnCreate(door, features); err != nil {
			return appwire.Agent{}, err
		}
	}
	// ONE START MAKES ONE CHAT, whatever happened to an earlier try's answer.
	// A try under a start this app already made a chat for is given that
	// chat. A server that keeps create keys is sent the start's name and
	// answers a repeat with its chat; an older one, or one an earlier try never
	// sent that name, is asked first, by its list, whether the earlier try made
	// one (apphosted_record.go).
	keyed := slices.Contains(features, api.FeatureOrgHostedCreateKey)
	var who appHostedCaller
	if op != "" {
		// Only this account's own starts are looked at: another account
		// signed in here since is a new start of its own.
		if who, err = b.hostedCaller(ctx, door); err != nil {
			return appwire.Agent{}, err
		}
		kept, found := b.hostedCreateOf(ask.Org, who, op)
		// With none, a start an earlier build kept for no account keeps its
		// uncertainty; its chat, which may be another account's, is never
		// opened (apphosted_record.go).
		legacy := false
		if !found {
			kept, found = b.hostedLegacyCreateOf(ask.Org, op)
			legacy = found
		}
		switch {
		case found && !kept.sameAsk(ask):
			return appwire.Agent{}, appwire.Errorf(appwire.CodeConflict, "%s", api.HostedCreateKeyReused)
		case legacy && kept.Chat != "" && !ask.Resend:
			return appwire.Agent{}, appHostedCreateUnconfirmed(door)
		case found && kept.Chat != "" && !ask.Resend:
			ask.Chat = kept.Chat
			return b.resumeHostedAgent(ctx, door, ask, files)
		case found && kept.Chat == "" && !(keyed && kept.Keyed) && !ask.Resend:
			// The server was never sent this start's key, whatever it keeps now.
			if err := b.hostedCreateMayBeMade(ctx, door, kept.Started); err != nil {
				return appwire.Agent{}, err
			}
		}
		// A start this app never tried, or one the person chose to make
		// again (resend), begins now; a lost try's start keeps its time, so
		// the next look at the list still covers it.
		if !found || kept.Chat != "" || ask.Resend {
			kept = appHostedCreate{Workstream: ask.Workstream, Model: ask.Model, ClientID: ask.ClientID, Started: b.now()}
		}
		// A resend goes under a key of its own, which the next try never sends.
		kept.Keyed = keyed && !ask.Resend
		b.keepHostedCreate(ask.Org, who, op, kept, false)
	}
	var row appHostedRow
	path := orgSessionsPath
	query := url.Values{}
	if ask.Workstream != "" {
		query.Set("workstream", ask.Workstream)
	}
	if ask.Model != "" {
		query.Set("model", ask.Model)
	}
	if keyed && op != "" {
		// A new chat the person asked for is sent under a key of its own, so
		// the server never answers it with the one before it.
		key := op
		if ask.Resend {
			key = "resend-" + rand.Text()
		}
		query.Set("operation", key)
		query.Set("client_id", ask.ClientID)
	}
	if len(query) != 0 {
		path += "?" + query.Encode()
	}
	if err := door.call(ctx, http.MethodPost, path, &row); err != nil {
		if op != "" && appHostedRefusedOutright(err) {
			b.keepHostedCreate(ask.Org, who, op, appHostedCreate{}, true)
		}
		return appwire.Agent{}, appHostedDoorError(door, err)
	}
	if !appwire.ValidHostedSessionID(row.ID) {
		return appwire.Agent{}, appwire.Errorf(appwire.CodeConflict, "%s sent back something this program cannot use.", door.host)
	}
	// THE CHAT IS MADE FROM HERE ON. Every later failure names it
	// (appHostedChatMade), so the window keeps the draft and sends it to this
	// chat rather than making another one each time it tries again.
	view := appHostedRowView(ask.Org, row, true, door)
	if op != "" {
		b.keepHostedCreate(ask.Org, who, op, appHostedCreate{Chat: view.ID, Workstream: ask.Workstream, Model: ask.Model, ClientID: ask.ClientID, Started: b.now()}, false)
	}
	// A REPEAT IS A CHAT AN EARLIER TRY MADE, which may already hold its first
	// message: it is given it as any made chat is, checked first.
	if row.Repeated {
		ask.Chat = view.ID
		return b.resumeHostedAgent(ctx, door, ask, files)
	}
	// A CHAT THAT IS NOT WHERE IT WAS ASKED TO BE IS GIVEN NOTHING. The first
	// message starts work as soon as it lands, so a server that answered with
	// no project, or another one, would have that work run outside the project
	// the person picked. The chat is named, and nothing is attached or sent.
	if row.Workstream != ask.Workstream {
		return appwire.Agent{}, appHostedMisplaced(view.ID, ask.Workstream, row.Workstream, door)
	}
	a, err := b.find(view.ID)
	if err != nil {
		return appwire.Agent{}, appHostedChatMade(view.ID, err)
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	words := strings.TrimSpace(ask.Text)
	first := words != "" || len(files) > 0
	var expect *string
	if first {
		expect = appHostedExpect(features, ask.Workstream)
	}
	// The chat is listed from the moment it is made, so an ordinary open may
	// already hold a wire to it: the same gate as a resumed start decides
	// whether that wire may carry the first message.
	live, err := b.hostedFirstWireLocked(a, ask, door, view.ID, expect, &view)
	if err != nil {
		return appwire.Agent{}, err
	}
	if first {
		if err := b.sendFirstLocked(ctx, a, live, ask, view.ID, words, files); err != nil {
			return appwire.Agent{}, err
		}
	}
	b.locked(func() { view = a.view })
	return view, nil
}

// appHostedExpect is the project a made chat's first message is held to on
// its wire, where the organization's server holds it
// (api.FeatureOrgHostedFirstTurnPlace); nil where it does not.
func appHostedExpect(features []string, project string) *string {
	if !slices.Contains(features, api.FeatureOrgHostedFirstTurnPlace) {
		return nil
	}
	return &project
}

// sendFirstLocked sends a made chat's first message and names the chat on
// every failure (appHostedChatMade).
//
// ON A SESSION HOST THAT KEEPS NO MESSAGE IDS THE SEND IS RECORDED BEFORE IT
// GOES (noteHostedFirstSend), and the record kept unless the host refused it
// outright: a later try, in this process or after a restart, then reads the
// chat before it sends anything, and never sends it again on its own.
//
// A MESSAGE THE SERVER HELD BACK BECAUSE THE CHAT MOVED is a misplaced chat:
// where it is now, as its sender can see it, and nothing was sent.
func (b *appBackend) sendFirstLocked(ctx context.Context, a *appAgent, live *appLive, ask appwire.CreateAsk, chat, words string, files []remote.WireFile) error {
	legacy := !hostedKeepsClientIDs(live)
	if legacy {
		b.noteHostedFirstSend(chat, ask.ClientID, false, false)
	}
	_, err := b.sendHostedLocked(a, live, chat, appwire.AgentMessage{Text: words, Said: ask.Said, ClientID: ask.ClientID}, files)
	switch {
	case err == nil:
		live.conn.hosted.expect = nil
		if legacy {
			b.noteHostedFirstSend(chat, ask.ClientID, true, false)
		}
		return nil
	case legacy && !appSendUnsure(err):
		b.noteHostedFirstSend(chat, ask.ClientID, false, true)
	}
	b.releaseHeldWire(a, live)
	if appHostedMovedBeforeSend(err) {
		return b.hostedMovedBeforeSend(ctx, live.conn.hosted.door, ask, chat)
	}
	return b.hostedFirstFailed(live, chat, err)
}

// releaseHeldWire lets go of a wire whose first message is still held to a
// project: a later message on it is the person's own, and goes as on any wire.
func (b *appBackend) releaseHeldWire(a *appAgent, live *appLive) {
	if live.conn.hosted.expect != nil {
		b.release(a)
	}
}

// hostedMovedBeforeSend is the misplaced chat a first message held back by
// the server names: where the server's list files it for its sender now. A
// chat the list still shows where it was asked to be was moved somewhere its
// sender cannot see, and is named as misplaced in that same place, which
// names nothing.
func (b *appBackend) hostedMovedBeforeSend(ctx context.Context, door *orgDoor, ask appwire.CreateAsk, chat string) error {
	filed := ask.Workstream
	if list, err := b.readHostedList(ctx, ask.Org, door); err == nil {
		for _, row := range list.Agents {
			if row.ID == chat {
				filed = row.Hosted.Workstream
			}
		}
	}
	return &appwire.Error{Code: appwire.CodeConflict, Message: "The chat was moved before its first message went. Nothing was sent to it.",
		Detail: appwire.HostedChatMade{Reason: appwire.ReasonHostedChatMade, Agent: chat, Misplaced: true, Workstream: filed}}
}

// hostedFirstFailed is a first message that did not go to a made chat, named
// as appHostedChatMade names it. A send that may have reached the chat on a
// session host that keeps no message ids is Unconfirmed: sendFirstLocked has
// recorded it, so a later try to the same chat under the same client id reads
// the chat before it sends anything.
func (b *appBackend) hostedFirstFailed(live *appLive, chat string, err error) error {
	out := appHostedChatMade(chat, err)
	if !appSendUnsure(err) || hostedKeepsClientIDs(live) {
		return out
	}
	var wire *appwire.Error
	if errors.As(out, &wire) {
		made := wire.Detail.(appwire.HostedChatMade)
		made.Unconfirmed = true
		wire.Detail = made
	}
	return out
}

// hostedKeepsClientIDs is whether a hosted chat's session host keeps the
// client id a message was sent under, so a message it already took can be
// found again by it (hostedHolds).
func hostedKeepsClientIDs(live *appLive) bool {
	return live.conn.hosted.client.Agent().OrgMessagesKnown() || appKeptClientID(live.conn.Conv, "client") != ""
}

// appHostedMisplaced is a made chat that is not filed where its create asked:
// the server answered or lists it in another project, or in none.
func appHostedMisplaced(chat, asked, filed string, door *orgDoor) error {
	words := door.host + " made the chat outside the project it was asked for. Nothing was sent to it."
	if asked == "" {
		words = door.host + " filed the chat in a project it was not asked for. Nothing was sent to it."
	}
	return &appwire.Error{Code: appwire.CodeConflict, Message: words,
		Detail: appwire.HostedChatMade{Reason: appwire.ReasonHostedChatMade, Agent: chat, Misplaced: true, Workstream: filed}}
}

// resumeHostedAgent is agents.create with chat: the first message of a chat an
// earlier create made and could not give it. Nothing is made. A message the
// chat already holds or waits on under the same client id is not sent again:
// that earlier send was taken and only its answer was lost.
//
// THE CHAT MUST STILL BE WHERE THE FIRST CREATE ASKED. Its project is read
// from the server's own list before anything is attached; a chat moved since,
// or never filed where it was asked, is named as misplaced and given nothing.
// The list shows no project its reader cannot see, so where the server holds
// a first message to its project (api.FeatureOrgHostedFirstTurnPlace) the
// wire is opened holding it to the project asked for, and the server checks
// where the chat is filed as the message passes, under the lock its moves
// take: a move between this list and the send still sends nothing.
//
// A SESSION HOST THAT KEEPS NO MESSAGE IDS CANNOT SAY WHETHER IT TOOK THE
// MESSAGE, so its absence is not proof the send failed. The chat is opened
// and read first: a message from the person with the same words is the one
// sent, and nothing goes; a chat with nothing from the person, after a send
// that was refused outright, is sent the message; anything else, a send this
// app recorded (in this process or before a restart) or the caller's own
// word that it may have gone (Unconfirmed), is answered Unconfirmed and
// sends nothing until the caller asks again with resend.
func (b *appBackend) resumeHostedAgent(ctx context.Context, door *orgDoor, ask appwire.CreateAsk, files []remote.WireFile) (appwire.Agent, error) {
	if _, org, ok := appwire.ParseHostedAgentID(ask.Chat); !ok || org != ask.Org {
		return appwire.Agent{}, appwire.Errorf(appwire.CodeBadParams, "chat is not a chat on this organization's server")
	}
	if ask.ClientID == "" {
		return appwire.Agent{}, appwire.Errorf(appwire.CodeBadParams, "a first message sent again needs the client_id it was first sent with")
	}
	if err := b.hostedStillFiled(ctx, door, ask); err != nil {
		return appwire.Agent{}, err
	}
	words := strings.TrimSpace(ask.Text)
	var expect *string
	if words != "" || len(files) > 0 {
		features, err := appHostedFeatures(ctx, door)
		if err != nil {
			return appwire.Agent{}, appHostedChatMade(ask.Chat, err)
		}
		expect = appHostedExpect(features, ask.Workstream)
	}
	a, err := b.find(ask.Chat)
	if err != nil {
		return appwire.Agent{}, appHostedChatMade(ask.Chat, err)
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	live, err := b.hostedFirstWireLocked(a, ask, door, ask.Chat, expect, nil)
	if err != nil {
		return appwire.Agent{}, err
	}
	if (words != "" || len(files) > 0) && !b.hostedHolds(a, live, ask.ClientID) {
		switch err := b.hostedMaySendAgain(live, ask, words); {
		case errors.Is(err, hostedAlreadySent):
			if !hostedKeepsClientIDs(live) {
				b.noteHostedFirstSend(ask.Chat, ask.ClientID, true, false)
			}
		case err != nil:
			b.releaseHeldWire(a, live)
			return appwire.Agent{}, err
		default:
			if err := b.sendFirstLocked(ctx, a, live, ask, ask.Chat, words, files); err != nil {
				return appwire.Agent{}, err
			}
		}
	}
	b.releaseHeldWire(a, live)
	var view appwire.Agent
	b.locked(func() { view = a.view })
	return view, nil
}

// hostedStillFiled checks a made chat is filed in the project its first
// create asked for, by the server's own list, before the chat is attached.
func (b *appBackend) hostedStillFiled(ctx context.Context, door *orgDoor, ask appwire.CreateAsk) error {
	list, err := b.readHostedList(ctx, ask.Org, door)
	if err != nil {
		return appHostedChatMade(ask.Chat, err)
	}
	for _, row := range list.Agents {
		if row.ID != ask.Chat {
			continue
		}
		if filed := row.Hosted.Workstream; filed != ask.Workstream {
			return appHostedMisplaced(ask.Chat, ask.Workstream, filed, door)
		}
		return nil
	}
	return appHostedChatMade(ask.Chat, appwire.Errorf(appwire.CodeNotFound, "%s does not list this chat for you any more, so where it is can't be checked. Nothing was sent to it.", door.host))
}

// hostedMaySendAgain is nil where the first message may go to a made chat
// again: a host that keeps message ids (it answers a repeated id with the
// first send's answer, and hostedHolds found nothing), a deliberate resend,
// or a chat that shows nothing from the person after a send that was refused
// outright. A send this app saw arrive is hostedAlreadySent. Otherwise the
// earlier send may have arrived, and nothing goes.
func (b *appBackend) hostedMaySendAgain(live *appLive, ask appwire.CreateAsk, words string) error {
	if ask.Resend || hostedKeepsClientIDs(live) {
		return nil
	}
	known, sent := b.hostedFirstSendOf(ask.Chat, ask.ClientID)
	if sent {
		return hostedAlreadySent
	}
	unsure := known || ask.Unconfirmed
	record, err := live.conn.hosted.client.Agent().ReadHistory()
	if err == nil && hostedRecordSays(record, words) {
		return hostedAlreadySent
	}
	if err == nil && !unsure && !hostedRecordHasPerson(record) {
		return nil
	}
	return &appwire.Error{Code: appwire.CodeUncertain,
		Message: "This chat may already have its first message, and its session host can't say. Open the chat to check before you send it again.",
		Detail:  appwire.HostedChatMade{Reason: appwire.ReasonHostedChatMade, Agent: ask.Chat, Unconfirmed: true}}
}

// hostedAlreadySent is hostedMaySendAgain's word for a message the chat
// already shows: the resume succeeds and sends nothing.
var hostedAlreadySent = errors.New("the chat already shows this message")

// hostedRecordSays is whether a chat's record holds a message from the person
// in exactly these words.
func hostedRecordSays(record session.Record, words string) bool {
	for _, entries := range [][]session.DisplayEntry{record.Entries, record.Earlier} {
		for _, entry := range entries {
			if entry.Role == "user" && strings.TrimSpace(entry.Text) == words {
				return true
			}
		}
	}
	return false
}

// hostedRecordHasPerson is whether a chat's record holds any message from the
// person.
func hostedRecordHasPerson(record session.Record) bool {
	for _, entries := range [][]session.DisplayEntry{record.Entries, record.Earlier} {
		for _, entry := range entries {
			if entry.Role == "user" || entry.Person != nil {
				return true
			}
		}
	}
	return false
}

// hostedHolds is whether a hosted chat already has the message sent under
// clientID: waiting in this window or on the chat's computer, or in its
// transcript. A transcript that cannot be read says no; the session host
// still answers a repeated client id with the first send's answer.
func (b *appBackend) hostedHolds(a *appAgent, live *appLive, clientID string) bool {
	waiting := false
	b.locked(func() {
		waiting = slices.ContainsFunc(a.queue, func(q appQueued) bool { return q.clientID == clientID })
	})
	link := live.conn.hosted
	if list := link.client.Welcome().OrgQueued; waiting || (list != nil && slices.Contains(*list, clientID)) {
		return true
	}
	record, err := link.client.Agent().ReadHistory()
	return err == nil && hostedRecordHas(record, clientID)
}

// hostedRecordHas is whether a chat's record holds a message sent under clientID.
func hostedRecordHas(record session.Record, clientID string) bool {
	for _, entries := range [][]session.DisplayEntry{record.Entries, record.Earlier} {
		for _, entry := range entries {
			if entry.Person != nil && entry.Person.ClientID == clientID {
				return true
			}
		}
	}
	return false
}

// appHostedChatMade is a failure that came after the organization's server
// made a chat: its code and words are the failure's own, and its detail names
// the chat (appwire.HostedChatMade).
func appHostedChatMade(id string, err error) error {
	out := &appwire.Error{Code: appwire.CodeEngine, Message: err.Error()}
	var said *appwire.Error
	if errors.As(err, &said) {
		out.Code, out.Message, out.Changed = said.Code, said.Message, said.Changed
	}
	out.Detail = appwire.HostedChatMade{Reason: appwire.ReasonHostedChatMade, Agent: id}
	return out
}

// appHostedFilesOnCreate refuses a chat started in a project on a server that
// does not file it there as it makes it. Only a server whose GET /v1/features
// lists org_coding_chat_project reads ?workstream= on create; an older one
// makes the chat, drops the project and runs the first message outside it. A
// server older than the route lists nothing.
func appHostedFilesOnCreate(door *orgDoor, features []string) error {
	if !slices.Contains(features, api.FeatureOrgCodingChatProject) {
		return appwire.Errorf(appwire.CodeUnknownMethod, "%s can't start a chat in a project yet. Start it outside the project, or ask your admin to update the server.", door.host)
	}
	return nil
}

func (b *appBackend) openHostedAgent(id string, warm bool) (appwire.Agent, error) {
	a, err := b.find(id)
	if err != nil {
		return appwire.Agent{}, err
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	var view appwire.Agent
	b.locked(func() { view = a.view })
	if warm && view.State == appwire.StateClosed {
		return appwire.Agent{}, b.RefuseHostedAction(a.hosted.org)
	}
	if _, err := b.ensureHosted(a); err != nil {
		return appwire.Agent{}, err
	}
	b.locked(func() { view = a.view })
	return view, nil
}

// ensureHosted acquires a wire under the agent's gate and checks the held
// caller on every action so a changed sign-in cannot reuse a previous view.
func (b *appBackend) ensureHosted(a *appAgent) (*appLive, error) {
	return b.ensureHostedAt(a, nil, nil, nil)
}

// hostedFirstWireLocked is the wire a made chat's first message goes on: THE
// ONE GATE every first message passes, from a fresh create and from a resumed
// one alike, so the two can never check different things. The caller holds
// a.gate, so nothing attaches to the chat between this check and the send.
//
// AN OPEN WIRE IS USED ONLY WHERE IT CARRIES WHAT THIS SEND REQUIRES. The
// server lists a chat from the moment it makes it, so an ordinary open may
// attach to it before the create's answer is back, with no hold on its first
// message and with whatever sign-in is held then. That wire is used only
// where its sign-in is the start's account (appHostedSender) and it holds the
// message to expect; otherwise it is let go and a wire with both is opened.
// A fresh create's own answer (made) describes the chat for that new wire; a
// resumed start (made nil) reads the list for it.
//
// Another account is refused as caller_changed, and nothing is sent; any
// other failure names the chat (appHostedChatMade).
func (b *appBackend) hostedFirstWireLocked(a *appAgent, ask appwire.CreateAsk, door *orgDoor, chat string, expect *string, made *appwire.Agent) (*appLive, error) {
	live, err := b.ensureHostedAt(a, expect, appHostedSenderOf(ask, door), made)
	if appHostedCallerChanged(err) {
		return nil, err
	}
	if err != nil {
		return nil, appHostedChatMade(chat, err)
	}
	return live, nil
}

// ensureHostedAt is ensureHosted with a wire that holds the chat's first
// message to expect, where expect is not nil: a wire open without that hold
// is let go and opened again with it. With a sender, the sign-in the wire
// goes on (an open one's or a new one's) is held to the sender's account
// first: nothing is opened or reused for another account, and an open wire
// another account holds is left as it is. made, where not nil, is the chat a
// new wire attaches as, in place of the list's row.
func (b *appBackend) ensureHostedAt(a *appAgent, expect *string, sender *appHostedSender, made *appwire.Agent) (*appLive, error) {
	var id string
	b.locked(func() { id = a.view.ID })
	door, err := b.hostedDoor(context.Background(), a.hosted.org)
	live := b.liveOf(a)
	if live != nil && (err != nil || live.conn.hosted.client.Err() != nil || live.conn.hosted.door.token != door.token || !sameOrigin(live.conn.hosted.door.base, door.base)) {
		b.release(a)
		live = nil
	}
	if err != nil {
		return nil, err
	}
	defer door.http.CloseIdleConnections()
	if err := sender.heldTo(context.Background(), b, door); err != nil {
		return nil, err
	}
	if live != nil && (expect == nil || (live.conn.hosted.expect != nil && *live.conn.hosted.expect == *expect)) {
		return live, nil
	}
	if made != nil {
		return b.attachHostedAt(a, door, made, expect)
	}
	// An id can come from an earlier app process. The server supplies its current
	// sharing facts, and the wire itself still decides whether the chat opens.
	list, err := b.readHostedList(context.Background(), a.hosted.org, door)
	if err != nil {
		return nil, err
	}
	if !list.Available {
		return nil, b.RefuseHostedAction(a.hosted.org)
	}
	for _, row := range list.Agents {
		if row.ID == id {
			return b.attachHostedAt(a, door, &row, expect)
		}
	}
	unknown := appwire.Agent{ID: id, Hosted: appHostedFacts(*a.hosted, appHostedRow{}, false, door)}
	return b.attachHostedAt(a, door, &unknown, expect)
}

// attachHostedAt opens a new wire to the chat with door and publishes a
// remote view without introducing any local ownership. The wire holds the
// chat's first message to expect, where expect is not nil. The caller holds
// a.gate. ONLY ensureHostedAt DECIDES WHETHER AN OPEN WIRE MAY BE USED: a wire
// still held here is let go, never handed out unchecked.
func (b *appBackend) attachHostedAt(a *appAgent, door *orgDoor, view *appwire.Agent, expect *string) (*appLive, error) {
	b.release(a)
	if b.isClosing() {
		return nil, appwire.Errorf(appwire.CodeClosed, "codeaf is shutting down")
	}
	ask := appOpenAsk{Hosted: &appHostedOpen{ref: *a.hosted, door: door, expect: expect}, ClockS: appProposedClockS}
	_ = b.state.read(func(f *appStateFile) { ask.ClockS = f.clock() })
	conn, err := b.open(ask)
	if err != nil {
		return nil, err
	}
	if err := b.hostedCredentialStillHeld(a.hosted.org, door); err != nil {
		conn.Release()
		return nil, err
	}

	live := b.newLive(conn, b.hostedEmit)
	live.lanesDone = nil
	startTitles := b.prepareTitles(a, live)
	title, model := conn.Conv.Title(), conn.Conv.Model()
	if welcome := conn.hosted.client.Welcome(); welcome.Facts == nil {
		// Older welcomes carry the chat's name and model directly.
		title, model = welcome.Title, welcome.Model
	}
	view.Title, view.Model = door.clean(title), door.clean(model)
	view.State, view.Context = appwire.StateIdle, appContextOf(conn.Conv)
	accepted := false
	b.locked(func() {
		if b.closing {
			return
		}
		a.view, a.live, a.users, a.marks = *view, live, conn.UserMessages, nil
		accepted = true
	})
	if !accepted {
		if live.stopTitles != nil {
			live.stopTitles()
		}
		conn.Release()
		live.box.Close()
		return nil, appwire.Errorf(appwire.CodeClosed, "codeaf is shutting down")
	}
	b.hostedEmit.Emit(appwire.EventAgentChanged, appwire.AgentChanged{Agent: *view})
	startTitles()
	questions, stop := conn.Conv.WatchQuestions()
	live.stopAsks = stop
	live.stopWakes = b.watchWakes(a, live)
	b.reconcileHostedQueue(a, live)
	live.stopPasses = b.watchPasses(a, live)
	guard.Go("app/hosted asks", func() {
		defer close(live.asksDone)
		for event := range questions {
			b.questionEvent(a, view.ID, live, event)
		}
		b.died(a, live)
	})
	return live, nil
}

// setHostedModel is called under the agent's gate, as are the other hosted writes.
func (b *appBackend) setHostedModel(a *appAgent, model string) (appwire.Agent, error) {
	live, err := b.ensureHosted(a)
	if err != nil {
		return appwire.Agent{}, err
	}
	var view appwire.Agent
	b.locked(func() { view = a.view })
	if facts := view.Hosted; facts == nil || facts.Owner != "" || !slices.Contains(facts.Verbs, "run") {
		return appwire.Agent{}, b.RefuseHostedAction(a.hosted.org)
	}
	link := live.conn.hosted
	list, err := b.readHostedList(context.Background(), a.hosted.org, link.door)
	if err != nil {
		return appwire.Agent{}, err
	}
	var models []string
	if json.Unmarshal(list.Hosting["models"], &models) != nil || !slices.Contains(models, model) {
		return appwire.Agent{}, appwire.Errorf(appwire.CodeBadParams, "This model is not enabled for sessions in this organization.")
	}
	if err := link.client.Agent().SetHostedModel(model); err != nil {
		return appwire.Agent{}, appEngineError(err)
	}
	b.locked(func() {
		a.view.Model = model
		view = a.view
	})
	b.hostedEmit.Emit(appwire.EventAgentChanged, appwire.AgentChanged{Agent: view})
	view.Unread = b.unreadOf(view.ID)
	return view, nil
}

func appHostedAttachments(host string) error {
	return appwire.Errorf(appwire.CodeBadParams, "Attachments cannot go to a chat on %s yet.", host)
}

func appHostedSaid(text string, said *string, from string) *appSending {
	if said == nil && from == "" {
		return nil
	}
	if said != nil {
		text = *said
	}
	return &appSending{text: text, from: from}
}

func (b *appBackend) sendHosted(id string, message appwire.AgentMessage) (uint64, error) {
	a, err := b.find(id)
	if err != nil {
		return 0, err
	}
	if message.Submission != nil {
		return 0, appHostedAttachments(b.hostedHost(a.hosted.org))
	}
	if err := appwire.CheckAttachIDs(message.Attachments); err != nil {
		return 0, err
	}
	if len(message.Reads) != 0 {
		return 0, b.RefuseHostedAction(a.hosted.org)
	}
	if err := (session.Submission{ClientID: message.ClientID}).Check(); err != nil {
		return 0, appEngineError(err)
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	live, err := b.ensureHosted(a)
	if err != nil {
		return 0, err
	}
	paths := make([]string, 0, len(message.Attachments))
	for _, attachmentID := range message.Attachments {
		var attachment appAttach
		var ok bool
		b.locked(func() { attachment, ok = a.attach[attachmentID] })
		if !ok {
			return 0, appwire.Errorf(appwire.CodeNotFound, "there is no attachment %s", attachmentID)
		}
		paths = append(paths, attachment.view.Path)
	}
	files, err := readHostedMessageFiles(paths)
	if err != nil {
		return 0, err
	}
	turn, err := b.sendHostedLocked(a, live, id, message, files)
	if err == nil {
		b.locked(func() {
			for _, attachmentID := range message.Attachments {
				delete(a.attach, attachmentID)
			}
		})
	}
	return turn, err
}

func readHostedMessageFiles(paths []string) ([]remote.WireFile, error) {
	files := make([]remote.WireFile, 0, len(paths))
	remaining := remote.SessionFileMax
	for _, path := range paths {
		data, err := readSelectedSessionFile(path)
		if err != nil {
			return nil, err
		}
		remaining -= len(data)
		if remaining < 0 {
			return nil, appwire.Errorf(appwire.CodeBadParams, "A hosted message can attach up to 16 MB of files in total.")
		}
		files = append(files, remote.WireFile{Name: filepath.Base(path), Bytes: data})
	}
	return files, nil
}

func (b *appBackend) sendHostedLocked(a *appAgent, live *appLive, id string, message appwire.AgentMessage, files []remote.WireFile) (uint64, error) {
	shown := appHostedSaid(message.Text, message.Said, message.From)
	shared := live.conn.hosted.client.Agent()
	if len(files) > 0 {
		if !shared.OrgMessageFilesKnown() {
			return 0, appwire.Errorf(appwire.CodeUnknownMethod, "Update the session host before sending attachments.")
		}
		if message.ClientID == "" {
			message.ClientID = "attachment-" + rand.Text()
		}
	}
	if !shared.OrgMessagesKnown() || message.ClientID == "" {
		return b.startLocked(a, message.Text, message.ClientID, shown)
	}
	submission := appSubmission(message.Text, shown)
	submission.ClientID = message.ClientID
	// The first turn can start while this call's acknowledgement is in flight.
	// Publish queue state under the same lock used when adopting that turn.
	b.locked(func() {
		a.queue = append(a.queue, appQueued{id: message.ClientID, text: message.Text, clientID: message.ClientID, shown: shown})
		b.emit.Emit(appwire.EventQueueChanged, appwire.QueueChanged{Agent: id, Queued: appQueuedOf(a.queue)})
	})
	if err := shared.SendOrgMessage(submission, files...); err != nil {
		b.removeOrgQueue(a, message.ClientID)
		return 0, live.conn.hosted.sendError(err)
	}
	return 0, nil
}

// hostedQueuedDidNotRun is said of a message that was waiting on a hosted chat
// when this window lost the chat, and that the chat's computer neither ran nor
// still holds when the window comes back.
const hostedQueuedDidNotRun = "This message was waiting to be sent and did not run. Send it again if it is still needed."

// reconcileHostedQueue brings what this window shows as waiting on a hosted
// chat back in line with the chat's computer, on every attach.
//
// A waiting message leaves the list when its turn's frame arrives, carrying
// its client ID (watchWakes). A window that was away when that happened (a
// laptop asleep, a dropped connection) never sees the frame: the transcript it
// reads on the way back shows the message and its answer, and the composer
// went on showing it as waiting for ever, with no way to clear it, because a
// hosted chat's queue is not the app's to edit. So each attach asks:
//
//   - the welcome's list of what still waits there ([remote.Welcome.OrgQueued]):
//     a message on it stays;
//   - the transcript: a message in it has run, and leaves the list quietly;
//   - neither: it was stopped before it ran while nobody was told, so it leaves
//     the list and the person is told, with its words, as they would have been
//     had the window been there.
//
// An older session host says nothing about what waits. Then only a message
// the transcript shows is removed, and nothing is reported as not run.
func (b *appBackend) reconcileHostedQueue(a *appAgent, live *appLive) {
	var queued []appQueued
	var id string
	b.locked(func() { queued, id = slices.Clone(a.queue), a.view.ID })
	if len(queued) == 0 {
		return
	}
	link := live.conn.hosted
	waiting, known := map[string]bool{}, false
	if list := link.client.Welcome().OrgQueued; list != nil {
		known = true
		for _, clientID := range *list {
			waiting[clientID] = true
		}
	}
	record, err := link.client.Agent().ReadHistory()
	ran := func(clientID string) bool { return hostedRecordHas(record, clientID) }
	gone, stopped := map[string]bool{}, []appQueued{}
	for _, q := range queued {
		switch {
		case q.clientID == "" || waiting[q.clientID]:
		case err == nil && ran(q.clientID):
			gone[q.clientID] = true
		case known:
			// It no longer waits. With the transcript unread there is no
			// telling whether it ran, so nothing is said of it.
			gone[q.clientID] = true
			if err == nil {
				stopped = append(stopped, q)
			}
		}
	}
	if len(gone) == 0 {
		return
	}
	b.locked(func() {
		a.queue = slices.DeleteFunc(a.queue, func(q appQueued) bool { return gone[q.clientID] })
		b.emit.Emit(appwire.EventQueueChanged, appwire.QueueChanged{Agent: id, Queued: appQueuedOf(a.queue)})
	})
	for _, q := range stopped {
		said := q.text
		if q.shown != nil {
			said = q.shown.text
		}
		b.emit.Emit(appwire.EventEntryAdded, appwire.EntryAdded{Entry: appwire.Entry{
			ID: "queue-error:" + q.clientID, Agent: id, Kind: appwire.EntryError,
			At: b.now(), Text: hostedQueuedDidNotRun + "\n\n" + said,
		}})
	}
}

func (b *appBackend) removeOrgQueue(a *appAgent, clientID string) {
	if clientID == "" {
		return
	}
	b.locked(func() {
		for i, queued := range a.queue {
			if queued.clientID != clientID {
				continue
			}
			a.queue = append(a.queue[:i], a.queue[i+1:]...)
			b.emit.Emit(appwire.EventQueueChanged, appwire.QueueChanged{Agent: a.view.ID, Queued: appQueuedOf(a.queue)})
			return
		}
	})
}

func (b *appBackend) hostedEntries(a *appAgent, before string, limit int) (appwire.EntriesResult, error) {
	a.gate.Lock()
	defer a.gate.Unlock()
	live, err := b.ensureHosted(a)
	if err != nil {
		return appwire.EntriesResult{}, err
	}
	link := live.conn.hosted
	record, err := link.client.Agent().ReadHistory()
	if err != nil {
		return appwire.EntriesResult{}, link.wireError(err)
	}
	var id string
	var at time.Time
	marks := map[int]appTurnMark{}
	b.locked(func() {
		id, at = a.view.ID, a.view.UpdatedAt
		for n, mark := range a.marks {
			marks[n] = mark
		}
	})
	entries, more, err := appEntryPage(id, record, at, marks, before, limit, nil)
	return appwire.EntriesResult{Entries: entries, More: more}, err
}

func (b *appBackend) deleteHostedAgent(id string) error {
	a, err := b.find(id)
	if err != nil {
		return err
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	ctx := context.Background()
	door, err := b.hostedDoor(ctx, a.hosted.org)
	if err != nil {
		return err
	}
	defer door.http.CloseIdleConnections()
	if err := door.call(ctx, http.MethodDelete, orgSessionsPath+"/"+a.hosted.session, nil); err != nil {
		return appHostedDoorError(door, err)
	}
	b.release(a)
	b.locked(func() { delete(b.hostedAgents, id) })
	return nil
}

func (b *appBackend) stopHosted(id string) error {
	a, err := b.find(id)
	if err != nil {
		return err
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	live, err := b.ensureHosted(a)
	if err != nil {
		return err
	}
	link := live.conn.hosted
	b.locked(func() { live.stopping = live.running })
	if err := link.client.Agent().InterruptWithinErr(session.StopGrace); err != nil {
		b.locked(func() { live.stopping = false })
		return link.wireError(err)
	}
	return nil
}

func (b *appBackend) listHostedAsks(id string) ([]appwire.Ask, error) {
	a, err := b.find(id)
	if err != nil {
		return nil, err
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	live, err := b.ensureHosted(a)
	if err != nil {
		return nil, err
	}
	questions := live.conn.hosted.client.Agent().OpenQuestions()
	asks := make([]appwire.Ask, 0, len(questions))
	for _, q := range questions {
		ask := appAskOf(id, q)
		appAskFacts(id, &ask, q)
		asks = append(asks, ask)
	}
	return asks, nil
}

func (b *appBackend) answerHostedAsk(id, askID, option, text, scope string, secretDoor bool) error {
	a, err := b.find(id)
	if err != nil {
		return err
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	live, err := b.ensureHosted(a)
	if err != nil {
		return err
	}
	link := live.conn.hosted
	for _, q := range link.client.Agent().OpenQuestions() {
		if appAskID(id, q) != askID {
			continue
		}
		if secretDoor && !q.SecretAnswer() {
			return appwire.Errorf(appwire.CodeBadParams, "That question does not take a secret.")
		}
		if !secretDoor && q.SecretAnswer() && strings.TrimSpace(text) != "" {
			return appwire.Errorf(appwire.CodeBadParams, "Use the secret field to answer this question.")
		}
		if option == appwire.OptionAlways || scope != "" {
			return b.RefuseHostedAction(a.hosted.org)
		}
		key, err := appValidateQuestionAnswer(askID, q, option, text, scope)
		if err != nil {
			return err
		}
		answer := session.Answer{Kind: q.Kind, ID: q.ID, Ref: q.Ref, Ask: q.Ask, Key: key, Change: strings.TrimSpace(text)}
		if key != "" {
			answer.Picked = []string{key}
		}
		b.locked(func() { live.answered[askID] = appAnsweredMark + option })
		if err := link.client.Agent().ResolveQuestion(answer); err != nil {
			b.locked(func() { delete(live.answered, askID) })
			return link.wireError(err)
		}
		return nil
	}
	return appwire.Errorf(appwire.CodeNotFound, "That question is no longer open.")
}

// An org question belongs to the org's feed for the person allowed to answer.
func (b *appBackend) noteHostedQuestion(a *appAgent, ask appwire.Ask) {
	if a.hosted == nil || ask.Title == "" {
		return
	}
	ref := *a.hosted
	var title string
	b.locked(func() {
		if a.view.Hosted != nil && slices.Contains(a.view.Hosted.Verbs, acl.VerbAnswer) {
			title = a.view.Title
		}
	})
	if title == "" {
		return
	}
	preview := ask.Detail
	if ask.Secret != nil {
		preview = ""
	}
	truncate := func(text string, limit int) string {
		runes := []rune(text)
		if len(runes) > limit {
			return string(runes[:limit])
		}
		return text
	}
	notice := factory.ActivityNotice{
		ID: "chat/" + ref.session + "/ask/" + ask.ID, At: b.now().UnixMilli(),
		Title: truncate(ask.Title, 256), Source: truncate(title, 256), Preview: truncate(preview, 2048),
		Target: factory.ActivityTarget{Kind: "chat", Object: ref.session, Sub: ask.ID},
	}
	guard.Go("app/hosted-question-activity", func() {
		ctx, cancel := context.WithTimeout(context.Background(), orgCallWithin)
		defer cancel()
		_ = b.FactoryOrgCall(ctx, ref.org, appwire.OrgRequest{Method: http.MethodPost, Path: "/v1/profile/activity",
			Body: factory.ActivityUpdate{Notices: []factory.ActivityNotice{notice}}}, nil)
	})
}
